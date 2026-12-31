package credentials

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zalando/go-keyring"
)

// Provider resolves references of one URI scheme.
type Provider interface {
	Scheme() string
	Validate(ref string) error
	Resolve(ctx context.Context, ref string) (*Secret, error)
}

type Registry struct{ byScheme map[string]Provider }

func NewRegistry(ps ...Provider) *Registry {
	r := &Registry{map[string]Provider{}}
	for _, p := range ps {
		r.byScheme[p.Scheme()] = p
	}
	return r
}

func (r *Registry) find(ref string) (Provider, error) {
	scheme, _, ok := strings.Cut(ref, "://")
	if p := r.byScheme[scheme]; ok && p != nil {
		return p, nil
	}
	return nil, errors.New("not a supported secret reference (expected op://, bw://, keepassxc://, vault:// or keychain://)")
}

func (r *Registry) Validate(ref string) error {
	p, err := r.find(ref)
	if err != nil {
		return err
	}
	return p.Validate(ref)
}

func (r *Registry) Resolve(ctx context.Context, ref string) (*Secret, error) {
	p, err := r.find(ref)
	if err != nil {
		return nil, err
	}
	if err := p.Validate(ref); err != nil {
		return nil, err
	}
	return p.Resolve(ctx, ref)
}

// Browser is a password manager that can list what it has. place is where to
// look, for those that have more than one.
type Browser interface {
	Provider
	Search(ctx context.Context, place, q string) ([]OPEntry, error)
	Fields(ctx context.Context, place, id string) ([]OPField, error)
}

func (r *Registry) Browser(scheme string) (Browser, error) {
	if b, ok := r.byScheme[scheme].(Browser); ok {
		return b, nil
	}
	return nil, errors.New("this password manager has no list")
}

// Unlock opens a password manager with what the user typed.
func (r *Registry) Unlock(ctx context.Context, scheme, place string, pw *Secret) error {
	defer pw.Wipe()
	b, err := r.Browser(scheme)
	if err != nil {
		return err
	}
	first := true
	_, err = b.Search(WithAsk(ctx, func(_ context.Context, u Unlock) (*Secret, error) {
		if !first {
			return nil, errors.New(u.Detail)
		}
		first = false
		return NewSecret(bytes.Clone(pw.Bytes())), nil
	}), place, "")
	return err
}

// Lock forgets everything that opens a password manager.
func (r *Registry) Lock() {
	for _, p := range r.byScheme {
		if l, ok := p.(interface{ Lock() }); ok {
			l.Lock()
		}
	}
}

// ---- operating system credential store ----

const (
	keychainScheme  = "keychain"
	keychainService = "GeekTerm"
)

// Keychain uses macOS Keychain, Windows Credential Manager or Linux Secret Service.
type Keychain struct{}

func (Keychain) Scheme() string { return keychainScheme }

func (Keychain) Validate(ref string) error {
	if uuid.Validate(strings.TrimPrefix(ref, keychainScheme+"://")) != nil {
		return errors.New("malformed keychain reference")
	}
	return nil
}

// ErrNotInKeychain is for a reference that was made on another computer, or
// whose value has been removed.
var ErrNotInKeychain error = notInKeychain{}

type notInKeychain struct{}

func (notInKeychain) Error() string {
	return "it is not in the keychain of this computer; type it again and save it"
}
func (notInKeychain) Unwrap() error { return keyring.ErrNotFound }

func (Keychain) Resolve(_ context.Context, ref string) (*Secret, error) {
	v, err := keyring.Get(keychainService, strings.TrimPrefix(ref, keychainScheme+"://"))
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, ErrNotInKeychain
	} else if err != nil {
		return nil, fmt.Errorf("system credential store: %w", err)
	}
	return NewSecret([]byte(v)), nil
}

// Store saves value under a new reference.
func (Keychain) Store(value string) (string, error) {
	// Windows Credential Manager rejects entries above 2,560 bytes. Check
	// before calling it so the user gets a clear, stable error. Other operating
	// systems have different limits and report their own errors below.
	if tooLongForKeychain(runtime.GOOS, len(value)) {
		return "", errors.New("this is too long for the password store of the computer; keep it in a password manager instead")
	}
	id := uuid.NewString()
	if err := keyring.Set(keychainService, id, value); errors.Is(err, keyring.ErrSetDataTooBig) {
		return "", errors.New("this is too long for the password store of the computer; keep it in a password manager instead")
	} else if err != nil {
		return "", fmt.Errorf("system credential store: %w", err)
	}
	return keychainScheme + "://" + id, nil
}

func tooLongForKeychain(goos string, size int) bool {
	return goos == "windows" && size > 2560
}

func (Keychain) Delete(ref string) error {
	return keyring.Delete(keychainService, strings.TrimPrefix(ref, keychainScheme+"://"))
}

// ---- 1Password ----

// OnePassword drives the official `op` CLI, which asks the 1Password desktop
// app for authorization. GeekTerm never sees the account password.
type OnePassword struct {
	Path string // override for tests; empty means search
}

func (OnePassword) Scheme() string { return "op" }

var opRef = regexp.MustCompile(`^op://[^/\x00-\x1f]+/[^/\x00-\x1f]+/[^\x00-\x1f]+$`)

func (OnePassword) Validate(ref string) error {
	if !opRef.MatchString(ref) {
		return errors.New("expected op://vault/item/field")
	}
	return nil
}

// Binary locates op. Apps started from the Finder get a minimal PATH, so the
// usual install locations are checked as well.
func (o OnePassword) Binary() (string, error) {
	if o.Path != "" {
		return o.Path, nil
	}
	if p, err := FindProgram("op"); err == nil {
		return p, nil
	}
	return "", errors.New("the 1Password CLI (op) is not installed")
}

// FindProgram looks in PATH and in the usual places outside it.
func FindProgram(name string) (string, error) {
	p, err := exec.LookPath(name)
	if err == nil {
		return p, nil
	}
	if runtime.GOOS != "windows" && !strings.Contains(name, "/") {
		for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin"} {
			if p, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
				return p, nil
			}
		}
	}
	return "", err
}

// ErrOPNotConnected is matched by text in the user interface (i18n.ts).
var ErrOPNotConnected = errors.New("The 1Password CLI is not connected to the 1Password app. In 1Password, open Settings > Developer and turn on “Integrate with 1Password CLI”.")

func (o OnePassword) run(ctx context.Context, args ...string) ([]byte, error) {
	bin, err := o.Binary()
	if err != nil {
		return nil, err
	}
	// Generous: the user may have to find their fingerprint reader.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = 2 * time.Second
	Quiet(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("1Password: %w", ctx.Err())
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if strings.Contains(msg, "No accounts configured") || strings.Contains(msg, "not currently signed in") {
			return nil, ErrOPNotConnected
		}
		if len(msg) > 500 {
			msg = msg[:500]
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("1Password: %s", msg)
	}
	return out, nil
}

func (o OnePassword) Resolve(ctx context.Context, ref string) (*Secret, error) {
	out, err := o.run(ctx, "read", "--no-newline", ref)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("1Password: the field is empty")
	}
	return NewSecret(out), nil
}

type OPEntry struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Info  string `json:"info"`
}

func (o OnePassword) Vaults(ctx context.Context) ([]OPEntry, error) {
	var v []struct{ ID, Name string }
	if err := o.json(ctx, &v, "vault", "list"); err != nil {
		return nil, err
	}
	out := []OPEntry{}
	for _, x := range v {
		out = append(out, OPEntry{ID: x.ID, Label: x.Name})
	}
	return out, nil
}

func (o OnePassword) Items(ctx context.Context, vault string) ([]OPEntry, error) {
	if !opID.MatchString(vault) {
		return nil, errors.New("invalid vault id")
	}
	var v []struct{ ID, Title, Category string }
	if err := o.json(ctx, &v, "item", "list", "--vault", vault); err != nil {
		return nil, err
	}
	out := []OPEntry{}
	for _, x := range v {
		out = append(out, OPEntry{x.ID, x.Title, x.Category})
	}
	return out, nil
}

var opID = regexp.MustCompile(`^[A-Za-z0-9]{10,64}$`)

type OPField struct {
	Label   string `json:"label"`
	Purpose string `json:"purpose"`
	Type    string `json:"type"`
	Ref     string `json:"ref"`
}

// Fields lists an item's fields. The CLI's JSON includes values; the struct
// below has no place for them, so they are dropped while decoding, and the
// raw buffer is wiped.
func (o OnePassword) Fields(ctx context.Context, vault, item string) ([]OPField, error) {
	if !opID.MatchString(vault) || !opID.MatchString(item) {
		return nil, errors.New("invalid vault or item id")
	}
	var v struct {
		Fields []struct{ ID, Label, Purpose, Type string }
	}
	if err := o.json(ctx, &v, "item", "get", item, "--vault", vault); err != nil {
		return nil, err
	}
	out := []OPField{}
	for _, f := range v.Fields {
		if f.ID == "" || f.Purpose == "NOTES" {
			continue
		}
		// IDs rather than names: they survive renames and need no escaping.
		ref := "op://" + vault + "/" + item + "/" + f.ID
		if f.Type == "OTP" {
			ref += "?attribute=otp"
		}
		label := f.Label
		if label == "" {
			label = f.ID
		}
		out = append(out, OPField{label, f.Purpose, f.Type, ref})
	}
	return out, nil
}

func (o OnePassword) json(ctx context.Context, dst any, args ...string) error {
	out, err := o.run(ctx, append(args, "--format", "json")...)
	if err != nil {
		return err
	}
	defer clear(out)
	if err := json.Unmarshal(out, dst); err != nil {
		return errors.New("1Password: unexpected CLI output")
	}
	return nil
}

// AgentPath maps a profile's AgentSocket to a socket path. "" means no agent.
// "~/" is the home folder.
func AgentPath(setting string) string {
	switch setting {
	case "none":
		return ""
	case "", "system":
		if runtime.GOOS == "windows" {
			return `\\.\pipe\openssh-ssh-agent`
		}
		return os.Getenv("SSH_AUTH_SOCK")
	case "1password":
		home, _ := os.UserHomeDir()
		switch runtime.GOOS {
		case "darwin":
			return filepath.Join(home, "Library/Group Containers/2BUA8C4S2C.com.1password/t/agent.sock")
		case "windows":
			return `\\.\pipe\openssh-ssh-agent`
		}
		return filepath.Join(home, ".1password/agent.sock")
	}
	// As it comes from another computer, where the home folder has another name.
	if rest, ok := strings.CutPrefix(setting, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return setting
}
