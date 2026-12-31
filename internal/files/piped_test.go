package files

import (
	"net"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// piped is a manager whose terminal "t" has a server made of handlers.
func piped(t *testing.T, h sftp.Handlers) *Manager {
	t.Helper()
	a, z := net.Pipe()
	t.Cleanup(func() { a.Close(); z.Close() })
	go sftp.NewRequestServer(z, h).Serve()
	c, err := sftp.NewClientPipe(a, a)
	if err != nil {
		t.Fatal(err)
	}
	ch := &channel{c: c}
	ch.once.Do(func() {})
	return &Manager{
		Client: func(string) (*ssh.Client, error) { return nil, nil },
		Place:  func(string) string { return "here" },
		open:   map[string]*channel{"t": ch},
	}
}

// finished waits for the last transfer of the terminal "t".
func finished(t *testing.T, m *Manager) Transfer {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if l := m.Transfers("t"); len(l) > 0 && ended(l[len(l)-1].State) {
			return l[len(l)-1]
		}
	}
	t.Fatalf("not finished: %+v", m.Transfers("t"))
	return Transfer{}
}
