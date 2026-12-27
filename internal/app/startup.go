package app

import (
	"context"
	"fmt"
	"slices"

	"github.com/geekterm/geekterm/internal/sessions"
)

// maxStartup is how many sessions may open by themselves when GeekTerm starts.
const maxStartup = 50

// startup is the sessions that open at the start, in their order. Those that
// have been deleted are left out.
func startup(ctx context.Context, c *Core) ([]sessions.Item, error) {
	ids, err := setting[string](ctx, c, "startup")
	if err != nil {
		return []sessions.Item{}, err
	}
	return c.Sessions.Items(ctx, ids[:min(len(ids), maxStartup)])
}

func (s *SystemService) Startup(ctx context.Context) ([]sessions.Item, error) {
	return startup(ctx, s.c)
}

// SetStartup adds sessions to those that open at the start, or takes them off.
func (s *SystemService) SetStartup(ctx context.Context, ids []string, on bool) error {
	return s.changeStartup(ctx, func(list []string) ([]string, error) {
		list = slices.DeleteFunc(list, func(id string) bool { return !on && slices.Contains(ids, id) })
		if !on {
			return list, nil
		}
		add, err := s.c.Sessions.Items(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, i := range add {
			if !slices.Contains(list, i.ID) {
				list = append(list, i.ID)
			}
		}
		if len(list) > maxStartup {
			return nil, fmt.Errorf("at most %d sessions can open at the start", maxStartup)
		}
		return list, nil
	})
}

// MoveStartup moves a session one place up or down in the order.
func (s *SystemService) MoveStartup(ctx context.Context, id string, down bool) error {
	return s.changeStartup(ctx, func(list []string) ([]string, error) {
		i := slices.Index(list, id)
		j := i - 1
		if down {
			j = i + 1
		}
		if i >= 0 && j >= 0 && j < len(list) {
			list[i], list[j] = list[j], list[i]
		}
		return list, nil
	})
}

func (s *SystemService) changeStartup(ctx context.Context, change func([]string) ([]string, error)) error {
	s.c.desk.Lock()
	defer s.c.desk.Unlock()
	saved, err := repair[string](ctx, s.c, "startup")
	if err != nil {
		return err
	}
	// Those that are gone would take up room that nobody can see.
	here, err := s.c.Sessions.Items(ctx, saved)
	if err != nil {
		return err
	}
	list := []string{}
	for _, i := range here {
		list = append(list, i.ID)
	}
	if list, err = change(list); err != nil {
		return err
	}
	return s.put(ctx, "startup", list)
}
