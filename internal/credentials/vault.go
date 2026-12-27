package credentials

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// Vault reads HashiCorp Vault, or OpenBao, through their own program. The
// user logs in with it outside GeekTerm, so GeekTerm holds no token.
type Vault struct {
	Path string // override for tests; empty means search
}

const vaultForm = "expected vault://server:8200/mount/path#field"

// ErrVaultLogin is matched by text in the user interface (i18n.ts).
var ErrVaultLogin = errors.New("Vault does not let you read this. Run “vault login” in a terminal, or ask for access.")

func (Vault) Scheme() string { return "vault" }

type kv struct{ address, namespace, mount, path, field string }

var plainHost = regexp.MustCompile(`^[A-Za-z0-9.:\[\]_-]+$`)

func (Vault) parse(ref string) (kv, error) {
	u, err := url.Parse(ref)
	if err != nil || u.User != nil || u.Host == "" || !plainHost.MatchString(u.Host) || u.Fragment == "" {
		return kv{}, errors.New(vaultForm)
	}
	q, err := url.ParseQuery(u.RawQuery)
	mount, path, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
	x := kv{"https://" + u.Host, q.Get("namespace"), mount, path, u.Fragment}
	// The path is the only one that is not joined to the name of an option.
	if err != nil || mount == "" || path == "" || strings.HasPrefix(path, "-") || strings.HasSuffix(path, "/") {
		return kv{}, errors.New(vaultForm)
	}
	return x, nil
}

func (v Vault) Validate(ref string) error {
	_, err := v.parse(ref)
	return err
}

func (v Vault) Binary() (string, error) {
	if v.Path != "" {
		return v.Path, nil
	}
	if p, err := FindProgram("vault"); err == nil {
		return p, nil
	}
	return find("the Vault CLI (vault) is not installed", "bao")
}

func (v Vault) Resolve(ctx context.Context, ref string) (*Secret, error) {
	x, err := v.parse(ref)
	if err != nil {
		return nil, err
	}
	bin, err := v.Binary()
	if err != nil {
		return nil, err
	}
	args := []string{"kv", "get", "-address=" + x.address, "-mount=" + x.mount, "-field=" + x.field}
	if x.namespace != "" {
		args = append(args, "-namespace="+x.namespace)
	}
	out, err := program{name: "Vault", bin: bin}.run(ctx, append(args, x.path)...)
	if err != nil {
		if s := strings.ToLower(err.Error()); strings.Contains(s, "permission denied") || strings.Contains(s, "missing client token") {
			return nil, ErrVaultLogin
		}
		return nil, err
	}
	return value("Vault", out)
}
