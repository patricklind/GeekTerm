package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/google/uuid"
)

// Proxy finds a saved proxy. One that is gone is an error: the session must
// not connect directly instead.
func (c *Core) Proxy(ctx context.Context, id string) (*sessions.Proxy, error) {
	list, err := setting[sessions.Proxy](ctx, c, "proxies")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], list[i].Check()
		}
	}
	return nil, sessions.ErrNoProxy
}

func (s *SystemService) Proxies(ctx context.Context) ([]sessions.Proxy, error) {
	return setting[sessions.Proxy](ctx, s.c, "proxies")
}

// SaveProxy adds a proxy, or changes it for every session that uses it.
func (s *SystemService) SaveProxy(ctx context.Context, p, before sessions.Proxy) (*sessions.Proxy, error) {
	if err := p.Check(); err != nil {
		return nil, err
	}
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	if p.CredentialID != "" {
		if _, err := s.c.Profiles.Get(ctx, p.CredentialID); err != nil {
			return nil, err
		}
	}
	list, err := repair[sessions.Proxy](ctx, s.c, "proxies")
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(list, func(x sessions.Proxy) bool { return x.ID != p.ID && strings.EqualFold(x.Name, p.Name) }) {
		return nil, errors.New("there is already a proxy with that name")
	}
	i := slices.IndexFunc(list, func(x sessions.Proxy) bool { return x.ID == p.ID })
	switch {
	case p.ID == "" && len(list) >= 200:
		return nil, errors.New("too many proxies")
	case p.ID == "":
		p.ID = uuid.NewString()
		list = append(list, p)
	case i < 0:
		return nil, errors.New("the proxy was deleted in another window")
	case list[i] != before:
		return nil, errors.New("the proxy was changed in another window; close it and open it again")
	default:
		list[i] = p
	}
	slices.SortStableFunc(list, func(a, b sessions.Proxy) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	if err := s.put(ctx, "proxies", list); err != nil {
		return nil, err
	}
	_ = s.c.DB.Audit(ctx, "proxy.saved", p.Name+" "+p.Address)
	return &p, nil
}

// DeleteProxy refuses while something uses it.
func (s *SystemService) DeleteProxy(ctx context.Context, id string) error {
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	n, err := s.c.Sessions.ProxyUses(ctx, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("the proxy is used by %d sessions or folders", n)
	}
	list, err := repair[sessions.Proxy](ctx, s.c, "proxies")
	if err != nil {
		return err
	}
	return s.put(ctx, "proxies", slices.DeleteFunc(list, func(x sessions.Proxy) bool { return x.ID == id }))
}
