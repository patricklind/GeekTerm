package terminal

import (
	"context"
	"strings"
	"testing"

	"github.com/geekterm/geekterm/internal/credentials"
)

// locked is a password manager that asks for its password every time.
type locked struct{ opened chan struct{} }

func (l locked) Resolve(ctx context.Context, _ string) (*credentials.Secret, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() { <-l.opened; stop() }()
	pw, err := credentials.AskerIn(ctx)(ctx, credentials.Unlock{Name: "Bitwarden", Detail: "wrong"})
	select {
	case <-l.opened: // by another terminal
		return credentials.NewSecret([]byte("s3cret-value")), nil
	default:
	}
	if err != nil || pw.Reveal() != "master" {
		return nil, err
	}
	return credentials.NewSecret([]byte("s3cret-value")), nil
}

func TestPasswordManagerAsks(t *testing.T) {
	e, s := setup(t, 1)
	isUnlock := func(ev event) bool { return ev.Question != nil && ev.Question.Kind == "unlock" }
	for _, how := range []string{"answered", "cancelled", "withdrawn"} {
		l := locked{make(chan struct{})}
		e.Secrets = l
		c, done := e.start(s[0].ID)
		q := c.until(t, "question", isUnlock)
		if q.Question.Host != "Bitwarden" || q.Question.Text != "wrong" || len(q.Question.Fields) != 1 || q.Question.Fields[0].Echo {
			t.Errorf("%+v", q.Question)
		}
		switch how {
		case "answered":
			c.ctl(map[string]any{"type": "reply", "id": q.ID, "ok": true, "values": []string{"master"}})
			c.until(t, "connected", connected)
		case "withdrawn":
			close(l.opened)
			if ev := c.until(t, "withdrawn", func(ev event) bool { return ev.Type == "withdrawn" }); ev.ID != q.ID {
				t.Error(ev)
			}
			c.until(t, "connected", connected)
		case "cancelled":
			c.ctl(map[string]any{"type": "reply", "id": q.ID, "ok": false})
			ev := c.until(t, "closed", func(ev event) bool { return ev.State == "closed" })
			if !strings.Contains(ev.Text, "cancelled") || ev.Retry || strings.Count(c.raw.String(), `"question"`) != 2 { // type and field
				t.Error("another question followed", ev, c.raw.String())
			}
		}
		if how != "withdrawn" {
			close(l.opened)
		}
		c.cancel()
		<-done
	}
}
