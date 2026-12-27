package terminal

import (
	"testing"

	"github.com/geekterm/geekterm/internal/credentials"
)

// A password typed in one terminal opens the next one, if the user said so.
func TestRememberThroughTheTerminal(t *testing.T) {
	e, s := setup(t, 1)
	e.Memory = &credentials.Memory{}
	none := ""
	user := "admin"
	s[0].Settings.CredentialID, s[0].Settings.Username = &none, &user
	if err := e.Sessions.Save(t.Context(), s[0]); err != nil {
		t.Fatal(err)
	}
	auth := func(ev event) bool { return ev.Question != nil && ev.Question.Kind == "auth" }
	c, done := e.start(s[0].ID)
	q := c.until(t, "question", auth)
	if !q.Question.Remember {
		t.Error("no offer")
	}
	c.ctl(map[string]any{"type": "reply", "id": q.ID, "ok": true, "values": []string{"s3cret-value"}, "remember": true})
	c.until(t, "connected", connected)
	c2, done2 := e.start(s[0].ID)
	c2.until(t, "connected", func(ev event) bool {
		if auth(ev) {
			t.Fatal("asked again")
		}
		return connected(ev)
	})
	e.Memory.Clear()
	c3, done3 := e.start(s[0].ID)
	c3.until(t, "question", auth)
	for _, x := range []*client{c, c2, c3} {
		x.cancel()
	}
	<-done
	<-done2
	<-done3
}
