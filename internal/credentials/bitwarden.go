package credentials

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// Bitwarden drives the official `bw` program. The user logs in to it outside
// GeekTerm. To unlock it, the master password is passed on once, and the
// session key that comes back is kept in memory for a while.
type Bitwarden struct {
	Path string // override for tests; empty means search
	box  *box
}

func NewBitwarden(path string) *Bitwarden { return &Bitwarden{path, newBox()} }

const bitwarden = "Bitwarden"

var errBW = "the Bitwarden CLI (bw) is not installed"

// ErrBWLogin is matched by text in the user interface (i18n.ts).
var ErrBWLogin = errors.New("Bitwarden is not logged in. Run “bw login” in a terminal first.")

func (*Bitwarden) Scheme() string { return "bw" }
func (b *Bitwarden) Lock()        { b.box.lock() }

// A reference is bw://<item>/username, password, totp or field/<name>.
func (*Bitwarden) parse(ref string) (id, what, field string, err error) {
	id, what, _ = strings.Cut(strings.TrimPrefix(ref, "bw://"), "/")
	what, field, custom := strings.Cut(what, "/")
	if custom {
		field, err = url.PathUnescape(field)
	}
	ok := what == "username" || what == "password" || what == "totp"
	if err != nil || !isUUID(id) || custom != (what == "field") || custom && field == "" || !custom && !ok {
		return "", "", "", errors.New("expected bw://item/password")
	}
	return id, what, field, nil
}

// isUUID accepts the plain form only; Validate also takes others.
func isUUID(s string) bool { return len(s) == 36 && uuid.Validate(s) == nil }

func (b *Bitwarden) Validate(ref string) error {
	_, _, _, err := b.parse(ref)
	return err
}

func (b *Bitwarden) Binary() (string, error) {
	if b.Path != "" {
		return b.Path, nil
	}
	return find(errBW, "bw")
}

var bwLocked = regexp.MustCompile(`(?i)vault is locked|session key`)

// run opens the vault if needed and runs bw in it.
func (b *Bitwarden) run(ctx context.Context, args ...string) ([]byte, error) {
	bin, err := b.Binary()
	if err != nil {
		return nil, err
	}
	bw := func(ctx context.Context, env []string, args ...string) ([]byte, error) {
		out, err := program{name: bitwarden, bin: bin, env: append([]string{"BW_NOINTERACTION=true", "BW_SESSION="}, env...)}.run(ctx, args...)
		if err != nil && strings.Contains(strings.ToLower(err.Error()), "not logged in") {
			return nil, ErrBWLogin
		}
		return out, err
	}
	for again := false; ; again = true {
		key := b.box.get()
		if key == nil {
			// Before the password is asked for, not after.
			out, err := bw(ctx, nil, "status")
			if err != nil {
				return nil, err
			}
			var st struct{ Status string }
			if json.Unmarshal(out, &st) == nil && st.Status == "unauthenticated" {
				return nil, ErrBWLogin
			}
			key, err = b.box.open(ctx, Unlock{Name: bitwarden}, func(ctx context.Context, pw *Secret) ([]byte, error) {
				// In the environment, as an argument can be read by everyone.
				k, err := bw(ctx, []string{"GEEKTERM_BW=" + pw.Reveal()}, "unlock", "--raw", "--passwordenv", "GEEKTERM_BW")
				if k = line(k); err == nil && len(k) == 0 {
					err = errors.New("Bitwarden: unexpected CLI output")
				}
				return k, err
			})
			if err != nil {
				return nil, err
			}
		}
		out, err := bw(ctx, []string{"BW_SESSION=" + string(key)}, args...)
		if err != nil && !again && bwLocked.MatchString(err.Error()) { // locked by another program
			b.box.lockIf(key)
			clear(key)
			continue
		}
		clear(key)
		return out, err
	}
}

func (b *Bitwarden) Resolve(ctx context.Context, ref string) (*Secret, error) {
	id, what, field, err := b.parse(ref)
	if err != nil {
		return nil, err
	}
	if what != "field" {
		out, err := b.run(ctx, "get", what, id)
		if err != nil {
			return nil, err
		}
		return value(bitwarden, line(out))
	}
	out, err := b.run(ctx, "get", "item", id)
	if err != nil {
		return nil, err
	}
	defer clear(out)
	var item struct {
		Fields []struct {
			Name  string
			Value json.RawMessage
		}
	}
	if json.Unmarshal(out, &item) != nil {
		return nil, errors.New("Bitwarden: unexpected CLI output")
	}
	var v *string
	for _, f := range item.Fields {
		if f.Name == field && v == nil {
			_ = json.Unmarshal(f.Value, &v)
		}
		clear(f.Value)
	}
	if v == nil {
		return nil, errors.New("Bitwarden: the item has no such field")
	}
	return value(bitwarden, []byte(*v))
}

// Every letter and digit, and little else: on Windows bw can be a batch file,
// and those give other characters a meaning of their own.
var searchable = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._-]{0,99}$`)

// Search lists logins. The values that bw sends along are never decoded.
func (b *Bitwarden) Search(ctx context.Context, _, q string) ([]OPEntry, error) {
	q = strings.TrimSpace(q)
	args := []string{"list", "items"}
	if q != "" {
		if !searchable.MatchString(q) {
			return nil, errors.New("search with letters, digits, spaces and . _ - only")
		}
		args = append(args, "--search", q)
	}
	out, err := b.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	defer clear(out)
	var items []struct {
		ID, Name string
		Type     int
		Login    *struct{ Username *string }
	}
	if json.Unmarshal(out, &items) != nil {
		return nil, errors.New("Bitwarden: unexpected CLI output")
	}
	list := []OPEntry{}
	for _, x := range items {
		if isUUID(x.ID) && len(list) < maxFound {
			e := OPEntry{ID: x.ID, Label: x.Name}
			if x.Login != nil && x.Login.Username != nil {
				e.Info = *x.Login.Username
			}
			list = append(list, e)
		}
	}
	return list, nil
}

// maxFound limits what a search shows.
const maxFound = 200

// filled tells whether a value is there, and does not keep it.
type filled bool

func (f *filled) UnmarshalJSON(b []byte) error {
	*f = string(b) != "null" && string(b) != `""`
	return nil
}

func (b *Bitwarden) Fields(ctx context.Context, _, id string) ([]OPField, error) {
	if !isUUID(id) {
		return nil, errors.New("invalid item id")
	}
	out, err := b.run(ctx, "get", "item", id)
	if err != nil {
		return nil, err
	}
	defer clear(out)
	var item struct {
		Login  struct{ Username, Password, TOTP filled }
		Fields []struct {
			Name  string
			Value filled
		}
	}
	if json.Unmarshal(out, &item) != nil {
		return nil, errors.New("Bitwarden: unexpected CLI output")
	}
	list := []OPField{}
	add := func(has filled, label, what string) {
		if has {
			list = append(list, OPField{Label: label, Ref: "bw://" + id + "/" + what})
		}
	}
	add(item.Login.Username, "username", "username")
	add(item.Login.Password, "password", "password")
	add(item.Login.TOTP, "one-time code", "totp")
	for _, f := range item.Fields {
		add(f.Value && f.Name != "", f.Name, "field/"+url.PathEscape(f.Name))
	}
	return list, nil
}
