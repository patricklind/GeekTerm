package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/files"
	"github.com/geekterm/geekterm/internal/keys"
	"github.com/geekterm/geekterm/internal/modem"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// These tests use the programs of others, in the containers of test/lab. Run
// them with "make lab".
type lab struct {
	t      *testing.T
	c      *Core
	ctx    context.Context
	pw     string
	events chan ModemEvent
	modem  *ModemService
	jump   string // the session of the first server
}

func newLab(t *testing.T) *lab {
	pw := os.Getenv("LAB_PASSWORD")
	if pw == "" {
		t.Skip("needs the containers; run make lab")
	}
	if os.Getenv("SSH_AUTH_SOCK") != "" {
		t.Fatal("not with the keys of whoever runs this; run make lab")
	}
	x := newQuiet(t)
	x.pw = pw
	x.jump = x.session("server", sessions.ProtocolSSH, "127.0.0.1", 22022, nil)
	return x
}

// newQuiet makes one that uses no containers.
func newQuiet(t *testing.T) *lab {
	keyring.MockInit()
	ctx, cancel := context.WithCancel(context.Background())
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); c.Close() })
	x := &lab{t: t, c: c, ctx: ctx, pw: "s3cret", events: make(chan ModemEvent, 1000)}
	c.Engine.NoDefaultKeys = true
	x.modem = NewModemService(c, NewFileService(c))
	x.modem.emit = func(e ModemEvent) {
		if e.State != "running" {
			x.events <- e
		}
	}
	return x
}

func (x *lab) session(name, protocol, host string, port int, more func(*sessions.Settings)) string {
	x.t.Helper()
	user := "lab"
	s := &sessions.Session{Name: name, Protocol: protocol, Host: host, Settings: sessions.Settings{Port: &port, Username: &user, AllowPlaintext: protocol == sessions.ProtocolTelnet}}
	if more != nil {
		more(&s.Settings)
	}
	if err := x.c.Sessions.Save(x.ctx, s); err != nil {
		x.t.Fatal(err)
	}
	return s.ID
}

type screen struct {
	x      *lab
	w      *tube
	term   string
	mu     sync.Mutex
	text   bytes.Buffer
	asked  []connection.Question
	failed string
	n      int
}

// open connects, and answers as a user who knows the password.
func (x *lab) open(id string) *screen {
	return x.openTerminal(fmt.Appendf(nil, "\x01"+`{"type":"open","sessionId":%q,"cols":120,"rows":40}`, id))
}

func (x *lab) openQuick(host string, port int, user string) *screen {
	return x.openTerminal(fmt.Appendf(nil, "\x01"+`{"type":"open","quick":{"host":%q,"port":%d,"user":%q},"cols":120,"rows":40}`, host, port, user))
}

func (x *lab) openTerminal(open []byte) *screen {
	x.t.Helper()
	s := &screen{x: x}
	s.w = &tube{ctx: x.ctx, in: make(chan []byte, 1000), term: make(chan string, 1)}
	bad := make(chan string, 1)
	s.w.seen = func(b []byte) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if b[0] == 0 {
			s.text.Write(b[1:])
			return
		}
		var e struct {
			Type, State, Error string
			ID                 int
			Question           *connection.Question
		}
		json.Unmarshal(b[1:], &e)
		if e.Question != nil {
			s.asked = append(s.asked, *e.Question)
			var v []string
			for range e.Question.Fields {
				v = append(v, x.pw)
			}
			a, _ := json.Marshal(map[string]any{"type": "reply", "id": e.ID, "ok": e.Question.Kind != "hostkey-changed", "values": v})
			s.w.in <- append([]byte{1}, a...)
		}
		if e.State != "" && e.State != "connected" && e.State != "connecting" {
			select {
			case bad <- string(b[1:]):
			default:
			}
		}
	}
	s.w.in <- open
	go x.c.Engine.Serve(s.w)
	select {
	case s.term = <-s.w.term:
	case s.failed = <-bad:
	case <-time.After(30 * time.Second):
		x.t.Fatal("no connection")
	}
	if s.failed == "" && s.asked != nil {
		time.Sleep(200 * time.Millisecond) // a login throws away what comes too early
	}
	return s
}

func (s *screen) typed(b string) { s.w.in <- append([]byte{0}, b...) }

func (s *screen) until(want string) string {
	s.x.t.Helper()
	for end := time.Now().Add(40 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		s.mu.Lock()
		text := s.text.String()
		if i := strings.Index(text, want); i >= 0 {
			s.text.Reset()
			s.text.WriteString(text[i+len(want):])
			s.mu.Unlock()
			return text[:i]
		}
		s.mu.Unlock()
		if time.Now().After(end) {
			s.x.t.Fatalf("no %q in %q", want, text[max(0, len(text)-2000):])
		}
	}
}

// run runs a command and returns what it wrote.
func (s *screen) run(cmd string) string {
	s.x.t.Helper()
	s.n++
	// The quotes keep the marks from being found in the echo of the command.
	s.typed(fmt.Sprintf("echo 'A''%d'; %s; echo 'Z''%d'\r", s.n, cmd, s.n))
	s.until(fmt.Sprintf("A%d\r\n", s.n))
	return s.until(fmt.Sprintf("Z%d\r\n", s.n))
}

func (s *screen) login() {
	s.until("login: ")
	s.typed("lab\r")
	s.until("assword: ")
	s.typed(s.x.pw + "\r")
	s.until("$ ")
}

func (x *lab) ended(state string) ModemEvent {
	x.t.Helper()
	select {
	case e := <-x.events:
		if e.State != state {
			x.t.Errorf("%+v", e)
		}
		return e
	case <-time.After(90 * time.Second):
		x.t.Fatal("the transfer does not end")
	}
	return ModemEvent{}
}

func sum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

type way struct {
	name, protocol string
	port           int
}

var ways = []way{{"openssh", sessions.ProtocolSSH, 22022}, {"dropbear", sessions.ProtocolSSH, 22024}, {"telnet", sessions.ProtocolTelnet, 22025}}

// each runs do in a terminal of its own for each way and name, all at once:
// the programs wait up to ten seconds between their first signs of life.
func each(t *testing.T, names []string, do func(x *lab, s *screen, name string)) {
	for _, w := range ways {
		for _, name := range names {
			t.Run(w.name+"/"+name, func(t *testing.T) {
				t.Parallel()
				x := newLab(t)
				host, port := "127.0.0.1", w.port
				// See the Makefile: the way past the proxy of Docker.
				if direct := os.Getenv("LAB_TELNET"); direct != "" && w.protocol == sessions.ProtocolTelnet {
					host, port = direct, 23
				}
				s := x.open(x.session(w.name, w.protocol, host, port, nil))
				if s.failed != "" {
					t.Fatal(s.failed)
				}
				if w.protocol == sessions.ProtocolTelnet {
					s.login()
				}
				s.run(`d=$(mktemp -d); cd "$d"`)
				do(x, s, name)
				s.run(`cd; rm -rf "$d"`)
			})
		}
	}
}

// start types a command that begins a transfer. END follows when it is over.
// It waits for the first words of the program: one that begins after telnetd
// was told to leave every byte alone takes that for how the terminal was, and
// puts it back so.
func (s *screen) start(cmd string) {
	s.x.t.Helper()
	s.typed("echo 'BEG''IN'; " + cmd + "; echo 'EN''D'$?\r")
	s.until("BEGIN\r\n")
	for end := time.Now().Add(40 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		s.mu.Lock()
		begun := s.text.Len() > 0
		s.mu.Unlock()
		if begun {
			break
		}
		if time.Now().After(end) {
			s.x.t.Fatalf("%q does not begin", cmd)
		}
	}
	time.Sleep(150 * time.Millisecond) // it may have more to say
}

// samples makes files of the sizes that are at the edges of a packet.
func samples(t *testing.T) (string, []int) {
	dir, sizes := t.TempDir(), []int{0, 1, 128, 1024, 300_000}
	for _, size := range sizes {
		body := make([]byte, size)
		rand.New(rand.NewSource(int64(size))).Read(body)
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d", size)), body, 0o600)
	}
	return dir, sizes
}

func TestLabTransfers(t *testing.T) {
	programs := map[string]struct{ rz, sz string }{
		modem.Z: {"rz", "sz"}, modem.Y: {"rz --ymodem", "sz --ymodem"}, modem.XK: {"rz -X", "sz -X -k"}, modem.X: {"rz -X", "sz -X"},
	}
	each(t, []string{modem.Z, modem.Y, modem.XK, modem.X}, func(x *lab, s *screen, id string) {
		t, p := x.t, programs[id]
		dir, sizes := samples(t)
		xm := id == modem.X || id == modem.XK
		for _, size := range sizes {
			if xm && size == 0 {
				continue // the programs do not agree on what that is
			}
			name := fmt.Sprintf("f%d", size)
			body, _ := os.ReadFile(filepath.Join(dir, name))
			cmd := p.rz
			if xm {
				cmd += " " + name
			}
			s.start(cmd)
			if err := x.modem.send(s.term, id, []string{filepath.Join(dir, name)}); err != nil {
				t.Fatal(err)
			}
			x.ended("done")
			s.until("END")
			if got := s.run(fmt.Sprintf("head -c %d %s | sha256sum; ls -l %s", size, name, name)); !strings.Contains(got, sum(body)) {
				t.Fatalf("%s sent: %q", name, got)
			}
			// And back.
			in := t.TempDir()
			s.start(p.sz + " " + name)
			if err := x.modem.receive(s.term, id, name, in); err != nil {
				t.Fatal(err)
			}
			x.ended("done")
			s.until("END")
			got, err := os.ReadFile(filepath.Join(in, name))
			if err != nil || len(got) < size || !bytes.Equal(got[:size], body) || !xm && len(got) != size {
				t.Fatalf("%s received: %d bytes, %v", name, len(got), err)
			}
		}
	})
}

// readAnyCase reads a file that Kermit may have given a name in capitals, which
// is the same name on macOS but not on Linux.
func readAnyCase(dir, name string) ([]byte, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if strings.EqualFold(f.Name(), name) {
			return os.ReadFile(filepath.Join(dir, f.Name()))
		}
	}
	return nil, fmt.Errorf("%s is not among %v", name, files)
}

// Two Kermit programs that others wrote. The small server has one of them.
func TestLabKermit(t *testing.T) {
	programs := map[string]struct{ get, put string }{
		"gkermit": {"gkermit -r", "gkermit -i -s"}, "gkermit -p e": {"gkermit -p e -r", "gkermit -p e -i -s"},
		"gkermit -e 94": {"gkermit -e 94 -b 1 -r", "gkermit -e 94 -b 1 -i -s"},
		"kermit":        {"kermit -r", "kermit -i -s"}, "kermit -b 2": {"kermit -C 'set block 2, set rec packet 200, receive, exit'", "kermit -C 'set block 2, set streaming off, set window 1, set file type binary, send %s, exit'"},
	}
	each(t, []string{"gkermit", "gkermit -p e", "gkermit -e 94", "kermit", "kermit -b 2"}, func(x *lab, s *screen, id string) {
		t, p := x.t, programs[id]
		if strings.Contains(s.run("command -v kermit || echo none"), "none") && strings.HasPrefix(id, "kermit") {
			t.Skip("not there")
		}
		how := modem.K
		if strings.Contains(id, "-p") {
			how = modem.K7
		}
		dir, sizes := samples(t)
		for _, size := range sizes {
			name := fmt.Sprintf("f%d", size)
			body, _ := os.ReadFile(filepath.Join(dir, name))
			s.start(p.get)
			began := time.Now()
			if err := x.modem.send(s.term, how, []string{filepath.Join(dir, name)}); err != nil {
				t.Fatal(err)
			}
			x.ended("done")
			s.until("END0")
			if got := s.run("sha256sum " + name + "; ls -l"); !strings.Contains(got, sum(body)) {
				t.Fatalf("%s sent: %q", name, got)
			}
			up := time.Since(began)
			in := t.TempDir()
			if strings.Contains(p.put, "%s") {
				s.start(fmt.Sprintf(p.put, name))
			} else {
				s.start(p.put + " " + name)
			}
			if err := x.modem.receive(s.term, how, "", in); err != nil {
				t.Fatal(err)
			}
			x.ended("done")
			s.until("END0")
			if got, err := readAnyCase(in, name); err != nil || !bytes.Equal(got, body) {
				t.Fatalf("%s received: %d bytes, %v", name, len(got), err)
			}
			t.Log(name, up, time.Since(began)-up)
		}
		// Several at once, and a text file, which the program may change on the way.
		text := []byte("hostname sw1\n! æøå\nend\n")
		os.WriteFile(filepath.Join(dir, "run.cfg"), text, 0o600)
		os.WriteFile(filepath.Join(dir, "more"), text, 0o600)
		s.start(p.get)
		x.modem.send(s.term, how, []string{filepath.Join(dir, "run.cfg"), filepath.Join(dir, "more")})
		x.ended("done")
		s.until("END0")
		if got := s.run("cat run.cfg | sha256sum"); !strings.Contains(got, sum(text)) {
			t.Errorf("%q", got)
		}
		in := t.TempDir()
		s.start(strings.Fields(p.get)[0] + " -s run.cfg f128")
		x.modem.receive(s.term, modem.K, "", in)
		if e := x.ended("done"); len(e.Saved) != 2 {
			t.Errorf("%+v", e)
		}
		s.until("END0")
		if got, _ := readAnyCase(in, "run.cfg"); !bytes.Equal(got, text) {
			t.Errorf("%q", got)
		}
	})
}

// Stopped here in both directions: the program there ends, and the shell works.
func TestLabKermitStop(t *testing.T) {
	each(t, []string{"gkermit", "kermit"}, func(x *lab, s *screen, id string) {
		if strings.Contains(s.run("command -v "+id+" || echo none"), "none") {
			x.t.Skip("not there")
		}
		noise := make([]byte, 90_000_000)
		rand.New(rand.NewSource(1)).Read(noise)
		for i := range 6 { // at different places in a packet
			up := i%2 == 0
			if up {
				p := filepath.Join(x.t.TempDir(), fmt.Sprint("big", i))
				os.WriteFile(p, noise, 0o600)
				s.start(id + " -r")
				x.modem.send(s.term, modem.K, []string{p})
			} else {
				s.run("head -c 90000000 /dev/urandom > rnd")
				s.start(id + " -i -s rnd")
				x.modem.receive(s.term, modem.K, "", x.t.TempDir())
			}
			time.Sleep(time.Duration(1500+i*37) * time.Millisecond)
			x.stopAll()
			x.ended("stopped")
			time.Sleep(500 * time.Millisecond)
			s.typed("\r")
			if got := s.run("echo fine; pgrep -x " + id + " -t $(tty | cut -c6-)"); got != "fine\r\n" {
				x.t.Errorf("%v %q", up, got)
			}
		}
	})
}

// The receiver dies while a script is sent. The shell must run none of it.
func TestLabKermitReceiverDies(t *testing.T) {
	each(t, []string{"gkermit"}, func(x *lab, s *screen, id string) {
		p := filepath.Join(x.t.TempDir(), "big.sh")
		os.WriteFile(p, bytes.Repeat([]byte("; touch ran$RANDOM; touch ran\n"), 3_000_000), 0o600)
		s.typed("(sleep 2; pkill -9 -t $(tty | cut -c6-) -x gkermit) & gkermit -r\r")
		time.Sleep(200 * time.Millisecond)
		if err := x.modem.send(s.term, modem.K, []string{p}); err != nil {
			x.t.Fatal(err)
		}
		x.ended("failed")
		s.typed("\r")
		if got := s.run("ls ran* 2>/dev/null; echo ok"); got != "ok\r\n" {
			x.t.Errorf("%q", got)
		}
	})
}

// Several files at once, and one that is there already.
func TestLabSeveral(t *testing.T) {
	each(t, []string{modem.Z}, func(x *lab, s *screen, _ string) {
		t := x.t
		dir, _ := samples(t)
		s.run("echo mine > f1")
		s.start("rz")
		x.modem.send(s.term, modem.Z, []string{filepath.Join(dir, "f1"), filepath.Join(dir, "f128"), filepath.Join(dir, "f1024")})
		if e := x.ended("failed"); !strings.HasSuffix(e.Error, ": f1") {
			t.Errorf("%+v", e)
		}
		s.until("END")
		if got := s.run("cat f1; echo n=$(ls | wc -l)"); !strings.Contains(got, "mine") || !strings.Contains(got, "n=3") {
			t.Errorf("%q", got)
		}
		s.start("sz *")
		x.modem.receive(s.term, modem.Z, "", t.TempDir())
		if e := x.ended("done"); len(e.Saved) != 3 {
			t.Errorf("%+v", e)
		}
		s.until("END")
	})
}

func (x *lab) stopAll() {
	x.modem.mu.Lock()
	defer x.modem.mu.Unlock()
	for id := range x.modem.runs {
		go x.modem.Stop(id)
	}
}

// Stopped here: the program there ends, and the shell works.
func TestLabStop(t *testing.T) {
	each(t, []string{modem.Z, modem.Y}, func(x *lab, s *screen, id string) {
		s.run("truncate -s 2000000000 big") // so much that no computer is done before the stop
		s.start(map[string]string{modem.Z: "sz big", modem.Y: "sz --ymodem big"}[id])
		x.modem.receive(s.term, id, "", x.t.TempDir())
		time.Sleep(700 * time.Millisecond)
		x.stopAll()
		x.ended("stopped")
		time.Sleep(300 * time.Millisecond)
		s.typed("\r")
		if got := s.run("echo fine; pgrep -t $(tty | cut -c6-) sz"); got != "fine\r\n" {
			x.t.Errorf("%q", got)
		}
	})
}

// The receiving program dies while a script is sent. The shell gets the rest,
// and must not run it.
func TestLabReceiverDies(t *testing.T) {
	t.Parallel()
	x := newLab(t)
	s := x.open(x.jump)
	s.run("rm -f ran big.sh; killall -q rz")
	p := filepath.Join(t.TempDir(), "big.sh")
	os.WriteFile(p, bytes.Repeat([]byte("echo x >> ~/ran\n"), 4_000_000), 0o600)
	s.typed("(sleep 1; pkill -9 -x rz) & rz\r")
	time.Sleep(200 * time.Millisecond)
	if err := x.modem.send(s.term, modem.Z, []string{p}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(4 * time.Second)
	x.stopAll()
	<-x.events
	s.typed("\x03")
	// Seen from another terminal: this one has a very long line to show.
	if got := x.open(x.jump).run("sleep 1; ls ran 2>&1; pgrep -x rz"); !strings.Contains(got, "No such file") || strings.Contains(got, "\n1") {
		t.Fatalf("the shell ran the file: %q", got)
	}
}

func TestLabLogin(t *testing.T) {
	t.Parallel()
	x := newLab(t)
	s := x.open(x.jump)
	if s.failed != "" || !strings.Contains(s.run("id -un"), "lab") {
		t.Fatal(s.failed)
	}
	if len(s.asked) != 2 || s.asked[0].Kind != "hostkey" {
		t.Errorf("%+v", s.asked)
	}
	// Known the next time.
	if s = x.open(x.jump); len(s.asked) != 1 || s.asked[0].Kind != "auth" {
		t.Errorf("%+v", s.asked)
	}
	if got := s.run("stty size"); !strings.Contains(got, "40 120") {
		t.Errorf("%q", got)
	}

	// Through a server to one that cannot be reached from here.
	s = x.open(x.session("inner", sessions.ProtocolSSH, "inner", 22, func(o *sessions.Settings) { o.JumpHostID = &x.jump }))
	if s.failed != "" || len(s.asked) != 3 {
		t.Fatal(s.failed, s.asked)
	}
	if got := s.run("getent hosts inner; hostname -i"); got == "" {
		t.Error("not inside")
	}

	// Old algorithms only with the user's consent for the session.
	old := x.session("old", sessions.ProtocolSSH, "127.0.0.1", 22023, nil)
	if s = x.open(old); !strings.Contains(s.failed, "legacy algorithms") || len(s.asked) != 0 {
		t.Errorf("%q %+v", s.failed, s.asked)
	}
	s = x.open(x.session("old2", sessions.ProtocolSSH, "127.0.0.1", 22023, func(o *sessions.Settings) { o.LegacyAlgorithms = true }))
	if s.failed != "" || !strings.Contains(s.run("id -un"), "lab") {
		t.Error(s.failed)
	}
	s = x.open(x.session("small", sessions.ProtocolSSH, "127.0.0.1", 22024, nil))
	if s.failed != "" || !strings.Contains(s.run("id -un"), "lab") {
		t.Error(s.failed)
	}
}

// A Telnet server behind another program's TLS, with a certificate of its own.
func TestLabTelnetTLS(t *testing.T) {
	x := newLab(t)
	id := x.session("tls", sessions.ProtocolTelnetTLS, "127.0.0.1", 22026, nil)
	for i := range 2 {
		s := x.open(id)
		if s.failed != "" {
			t.Fatal(s.failed)
		}
		if (len(s.asked) > 0) != (i == 0) {
			t.Errorf("time %d: %+v", i, s.asked)
		}
		if i == 0 && (s.asked[0].Certificate == nil || s.asked[0].Certificate.Subject != "CN=lab") {
			t.Errorf("%+v", s.asked[0])
		}
		s.login()
		if got := s.run("stty size; echo $TERM"); !strings.HasPrefix(got, "40 120") {
			t.Errorf("%q", got)
		}
		s.w.in <- []byte("\x00exit\r")
	}
}

func TestLabFiles(t *testing.T) {
	for name, port := range map[string]int{"openssh": 22022, "dropbear": 22024} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := newLab(t)
			s := x.open(x.session(name, sessions.ProtocolSSH, "127.0.0.1", port, nil))
			s.run("rm -rf files; mkdir -p files/sub")
			dir, back := t.TempDir(), t.TempDir()
			body := make([]byte, 5_000_000)
			rand.New(rand.NewSource(4)).Read(body)
			os.Mkdir(filepath.Join(dir, "up"), 0o700)
			os.WriteFile(filepath.Join(dir, "up", "æ b.bin"), body, 0o600)
			m := x.c.Files
			done := func(n int) {
				t.Helper()
				for end := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
					l := m.Transfers(s.term)
					k := 0
					for _, f := range l {
						if f.State == "done" {
							k++
						} else if f.State == "failed" {
							t.Fatalf("%+v", f)
						}
					}
					if k == n {
						return
					}
					if time.Now().After(end) {
						t.Fatalf("%+v", l)
					}
				}
			}
			if err := m.Upload(s.term, "files", m.Pick([]string{filepath.Join(dir, "up")}), false); err != nil {
				t.Fatal(err)
			}
			done(1)
			if err := m.Download(s.term, "files", []string{"up"}, back); err != nil {
				t.Fatal(err)
			}
			done(2)
			if b, _ := os.ReadFile(filepath.Join(back, "up", "æ b.bin")); !bytes.Equal(b, body) {
				t.Error("SFTP: not the same", len(b))
			}
			if err := m.Rename(x.ctx, s.term, "files", "up", "moved"); err != nil {
				t.Error(err)
			}
			if err := m.Chmod(x.ctx, s.term, "files", "moved", 0o750); err != nil {
				t.Error(err)
			}
			if err := m.PutSCP(s.term, "files/scp x.bin", m.Pick([]string{filepath.Join(dir, "up", "æ b.bin")})); err != nil {
				t.Fatal(err)
			}
			done(3)
			if err := m.GetSCP(s.term, []string{"files/scp x.bin"}, back); err != nil {
				t.Fatal(err)
			}
			done(4)
			if b, _ := os.ReadFile(filepath.Join(back, "scp x.bin")); !bytes.Equal(b, body) {
				t.Error("SCP: not the same", len(b))
			}
			// Two at a time, into a folder and back.
			small := []byte("hostname b\n")
			os.WriteFile(filepath.Join(dir, "b.cfg"), small, 0o600)
			if err := m.PutSCP(s.term, "files/sub/", m.Pick([]string{filepath.Join(dir, "up", "æ b.bin"), filepath.Join(dir, "b.cfg")})); err != nil {
				t.Fatal(err)
			}
			done(6)
			if err := m.GetSCP(s.term, []string{"files/sub/æ b.bin", "files/sub/b.cfg"}, back); err != nil {
				t.Fatal(err)
			}
			done(8)
			for name, want := range map[string][]byte{"æ b.bin": body, "b.cfg": small} {
				if b, _ := os.ReadFile(filepath.Join(back, name)); !bytes.Equal(b, want) {
					t.Errorf("SCP, several: %s is not the same (%d)", name, len(b))
				}
			}
			if err := m.Delete(x.ctx, s.term, "files", []string{"moved", "sub", "scp x.bin"}); err != nil {
				t.Error(err)
			}
			if got := s.run("ls files | wc -l"); !strings.Contains(got, "0") {
				t.Errorf("%q", got)
			}
		})
	}
}

// The server side of the connection is killed in the middle, which is what a
// network that disappears looks like to us.
func TestLabResume(t *testing.T) {
	for name, port := range map[string]int{"openssh": 22022, "dropbear": 22024} {
		for _, up := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s up %v", name, up), func(t *testing.T) {
				t.Parallel()
				x := newLab(t)
				id := x.session(name, sessions.ProtocolSSH, "127.0.0.1", port, nil)
				far, near := fmt.Sprintf("resume-%v", up), t.TempDir()
				s := x.open(id)
				s.run("rm -rf " + far + "; mkdir " + far)
				body := make([]byte, 40_000_000)
				rand.New(rand.NewSource(5)).Read(body)
				p := filepath.Join(near, "big.bin")
				os.WriteFile(p, body, 0o600)
				m := x.c.Files
				end := func(term string) (f files.Transfer) {
					t.Helper()
					for late := time.Now().Add(40 * time.Second); time.Now().Before(late); time.Sleep(5 * time.Millisecond) {
						if l := m.Transfers(term); len(l) > 0 {
							if f = l[len(l)-1]; f.State != "waiting" && f.State != "running" {
								return f
							}
						}
					}
					t.Fatalf("%+v", f)
					return
				}
				sum := fmt.Sprintf("%x", sha256.Sum256(body))
				var err error
				if up {
					err = m.Upload(s.term, far, m.Pick([]string{p}), false)
				} else {
					if err := m.Upload(s.term, far, m.Pick([]string{p}), false); err != nil {
						t.Fatal(err)
					}
					if f := end(s.term); f.State != "done" {
						t.Fatalf("%+v", f)
					}
					os.Remove(p)
					err = m.Download(s.term, far, []string{"big.bin"}, near)
				}
				if err != nil {
					t.Fatal(err)
				}
				for {
					l := m.Transfers(s.term)
					if f := l[len(l)-1]; f.State == "running" && f.Done > 6_000_000 {
						break
					} else if f.State == "failed" || f.State == "done" {
						t.Fatalf("%+v", f)
					}
				}
				// The parent of the shell is the server's process for this connection.
				s.typed("kill -9 $PPID\r")
				time.Sleep(500 * time.Millisecond)
				again := x.open(id)
				f := end(again.term)
				if !f.Resume || f.Done < 1_000_000 {
					t.Fatalf("%+v", f)
				}
				t.Logf("stopped at %d of %d", f.Done, f.Total)
				if err := m.Resume(again.term, f.ID); err != nil {
					t.Fatal(err)
				}
				if f = end(again.term); f.State != "done" || f.Done != f.Total {
					t.Fatalf("%+v", f)
				}
				if up {
					if got := again.run("sha256sum " + far + "/big.bin"); !strings.Contains(got, sum) {
						t.Error("not the same", got)
					}
				} else if b, _ := os.ReadFile(p); fmt.Sprintf("%x", sha256.Sum256(b)) != sum {
					t.Error("not the same")
				}
				again.run("rm -rf " + far)
			})
		}
	}
}

// An upload loses its connection, and GeekTerm is closed before there is
// another one. The next time the half file goes, and nothing else.
func TestLabGivenUp(t *testing.T) {
	for name, port := range map[string]int{"openssh": 22022, "dropbear": 22024} {
		for _, replace := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s replace %v", name, replace), func(t *testing.T) {
				x := newLab(t)
				id := x.session(name, sessions.ProtocolSSH, "127.0.0.1", port, nil)
				far, p := fmt.Sprintf("givenup-%v", replace), filepath.Join(t.TempDir(), "big.bin")
				s := x.open(id)
				s.run("rm -rf " + far + "; mkdir " + far + "; echo other > " + far + "/other")
				want := "other"
				if replace {
					s.run("echo old > " + far + "/big.bin")
					want = "big.bin other"
				}
				body := make([]byte, 60_000_000)
				rand.New(rand.NewSource(6)).Read(body)
				os.WriteFile(p, body, 0o600)
				m := x.c.Files
				if err := m.Upload(s.term, far, m.Pick([]string{p}), replace); err != nil {
					t.Fatal(err)
				}
				for {
					l := m.Transfers(s.term)
					if f := l[len(l)-1]; f.Done > 6_000_000 {
						break
					} else if f.State == "failed" || f.State == "done" {
						t.Fatalf("%+v", f)
					}
				}
				s.typed("kill -9 $PPID\r")
				time.Sleep(500 * time.Millisecond)
				dir := x.c.Dir
				if err := x.c.Close(); err != nil {
					t.Fatal(err)
				}
				c, err := NewCore(x.ctx, dir)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { c.Close() })
				c.Engine.NoDefaultKeys = true
				x.c = c
				if len(c.Files.Left) != 1 {
					t.Fatalf("remembered: %+v", c.Files.Left)
				}
				again := x.open(id)
				ls := "ls -A " + far + " | sort | xargs"
				if got := again.run("ls -A " + far + " | wc -l"); !strings.Contains(got, fmt.Sprint(len(strings.Fields(want))+1)) {
					t.Errorf("before: %q", got)
				}
				l, err := c.Files.List(x.ctx, again.term, far)
				if err != nil {
					t.Fatal(err)
				}
				var shown []string
				for _, e := range l.Entries {
					shown = append(shown, e.Name)
				}
				if got := strings.Join(shown, " "); got != want {
					t.Errorf("shown: %q", got)
				}
				if got := again.run(ls); !strings.Contains(got, want) || strings.Contains(got, ".geekterm-") {
					t.Errorf("afterwards: %q", got)
				}
				if v, _ := c.DB.Setting(x.ctx, leftoverSetting); v != "[]" {
					t.Errorf("still remembered: %s", v)
				}
				again.run("rm -rf " + far)
			})
		}
	}
}

// A saved login, a server that is trusted, and nobody to answer.
func TestLabUnattended(t *testing.T) {
	x := newLab(t)
	ref, err := NewCredentialService(x.c).StoreInKeychain(x.pw)
	if err != nil {
		t.Fatal(err)
	}
	p := &credentials.Profile{Name: "lab", Username: "lab", PasswordRef: ref}
	if err := x.c.Profiles.Save(x.ctx, p); err != nil {
		t.Fatal(err)
	}
	command := "cat /etc/passwd"
	id := x.session("saved", sessions.ProtocolSSH, "127.0.0.1", 22022, func(s *sessions.Settings) {
		s.CredentialID, s.ConfigCommand, s.Username = &p.ID, &command, nil
	})
	without := x.session("not saved", sessions.ProtocolSSH, "127.0.0.1", 22022, nil)
	s := NewConfigService(x.c)
	run := func() map[string]ScheduleResult {
		t.Helper()
		l, err := s.Schedules(x.ctx)
		if err != nil || len(l) != 1 {
			t.Fatal(l, err)
		}
		if err := s.RunSchedule(x.ctx, l[0].ID); err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if l, _ = s.Schedules(x.ctx); !l[0].Running {
				out := map[string]ScheduleResult{}
				for _, r := range l[0].Last.Results {
					out[r.Name] = r
				}
				return out
			}
		}
		t.Fatal("it did not end")
		return nil
	}
	if err := s.SaveSchedule(x.ctx, Schedule{Name: "lab", At: "02:00", Days: []int{1}, Sessions: []string{id, without}}, Schedule{}); err != nil {
		t.Fatal(err)
	}
	if r := run(); !strings.Contains(r["saved"].Error, "not known yet") || !strings.Contains(r["not saved"].Error, "not known yet") {
		t.Fatalf("a server that is not known: %+v", r)
	}
	if l, _ := x.c.HostKeys.List(); len(l) != 0 {
		t.Fatal("it was trusted with nobody there")
	}
	x.open(x.jump) // the user compares the fingerprint
	if r := run(); r["saved"].State != "first" || !strings.Contains(r["not saved"].Error, "login that is not saved") {
		t.Fatalf("%+v", r)
	}
	if r := run(); r["saved"].State != "same" {
		t.Fatalf("%+v", r)
	}
	v, err := s.Versions(x.ctx, id)
	if err != nil || len(v) != 1 {
		t.Fatal(v, err)
	}
	if text, err := s.Text(x.ctx, v[0].ID); err != nil || !strings.HasPrefix(text, "root:") || !strings.Contains(text, "\nlab:") {
		t.Errorf("%q %v", text, err)
	}
}

// OpenSSH hangs up after six keys. With the one of the session it gets in,
// although the agent has more before it.
func TestLabKeyOfTheSession(t *testing.T) {
	x := newLab(t) // not at the same time as the others: they must not see the agent
	dir, err := os.MkdirTemp("/tmp", "gt")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "a")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ring := agent.NewKeyring()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go agent.ServeAgent(ring, c)
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", sock)
	k := NewKeyService(x.c)
	var line string
	for i := range 9 {
		key, err := keys.Generate("ed25519")
		if err != nil {
			t.Fatal(err)
		}
		if err := connection.AddToAgent(x.ctx, "system", key, nil, fmt.Sprint("lab-", i), 0); err != nil {
			t.Fatal(err)
		}
		pub, _ := ssh.NewPublicKey(key.Public())
		line = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))) + " geekterm-lab-key"
	}
	list, err := k.InAgent(x.ctx, "system")
	if err != nil || len(list) != 9 {
		t.Fatal(list, err)
	}
	s := x.open(x.jump) // the password still works, after the keys
	if s.failed != "" {
		t.Fatal(s.failed)
	}
	s.run("mkdir -p -m 700 ~/.ssh; echo '" + line + "' >> ~/.ssh/authorized_keys; chmod 600 ~/.ssh/authorized_keys")
	defer s.run("sed -i /geekterm-lab-key/d ~/.ssh/authorized_keys")
	id := x.session("by key", sessions.ProtocolSSH, "127.0.0.1", 22022, func(set *sessions.Settings) { set.Key = &list[8].Key })
	by := x.open(id)
	if by.failed != "" || len(by.asked) != 0 || !strings.Contains(by.run("id -un"), "lab") {
		t.Errorf("%q %+v", by.failed, by.asked)
	}
}
