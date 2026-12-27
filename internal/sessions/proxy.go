package sessions

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/geekterm/geekterm/internal/connection"
)

// Proxy is one that has a name, so that many sessions can use it.
type Proxy struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Address      string `json:"address"`
	CredentialID string `json:"credentialId"` // "" asks if the proxy wants a login
}

// ErrNoProxy is for a session whose proxy is gone. It must not connect without.
var ErrNoProxy = errors.New("the saved proxy that this session uses no longer exists")

const savedProxy = "saved:"

var proxyID = regexp.MustCompile(`^[0-9a-f-]{36}$`)

// ProxyRef is what Settings.Proxy holds for a saved proxy.
func ProxyRef(id string) string { return savedProxy + id }

// SavedProxy tells which saved proxy a setting names, if it does.
func SavedProxy(setting string) (id string, ok bool) {
	id, ok = strings.CutPrefix(setting, savedProxy)
	return id, ok && proxyID.MatchString(id)
}

// Check tidies a proxy and reports whether it can be saved.
func (p *Proxy) Check() error {
	p.Name, p.Address = strings.TrimSpace(p.Name), strings.TrimSpace(p.Address)
	if p.Name == "" {
		return errors.New("name is required")
	}
	if strings.ContainsAny(p.Name, "\n\t") {
		return errors.New("name contains control characters")
	}
	if err := cleanText("name", p.Name, 64); err != nil {
		return err
	}
	_, err := connection.ParseProxy(p.Address)
	return err
}

// ProxyUses counts the sessions and folders that have chosen a saved proxy.
func (st *Store) ProxyUses(ctx context.Context, id string) (n int, err error) {
	err = st.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM sessions WHERE json_extract(settings,'$.proxy')=?1)
		+ (SELECT COUNT(*) FROM folders WHERE json_extract(settings,'$.proxy')=?1)`, ProxyRef(id)).Scan(&n)
	return
}
