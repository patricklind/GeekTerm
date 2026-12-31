package terminal

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/database"
	"github.com/geekterm/geekterm/internal/security"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
)

type fakeStream struct {
	ctx    context.Context
	cancel context.CancelFunc
	in     chan []byte
	out    chan []byte
	data   atomic.Int64
}

func newStream() *fakeStream {
	c, cancel := context.WithCancel(context.Background())
	return &fakeStream{ctx: c, cancel: cancel, in: make(chan []byte, 64), out: make(chan []byte, 4096)}
}
func (f *fakeStream) Context() context.Context { return f.ctx }
func (f *fakeStream) Send(b []byte) error {
	if b[0] == frameData {
		f.data.Add(int64(len(b) - 1))
	}
	select {
	case f.out <- b:
		return nil
	case <-f.ctx.Done():
		return errors.New("closed")
	}
}
func (f *fakeStream) Receive() ([]byte, error) {
	select {
	case b := <-f.in:
		return b, nil
	case <-f.ctx.Done():
		return nil, errors.New("closed")
	}
}
func (f *fakeStream) ctl(v any) {
	b, _ := json.Marshal(v)
	f.in <- append([]byte{frameControl}, b...)
}
func (f *fakeStream) typed(s string) { f.in <- append([]byte{frameData}, s...) }

type client struct {
	*fakeStream
	screen bytes.Buffer
	raw    bytes.Buffer // every control frame
	ack    bool
	limit  time.Duration // for each thing that is waited for; 20 seconds if not set
}

// until runs a minimal frontend until cond holds.
func (c *client) until(t testing.TB, what string, cond func(event) bool) event {
	t.Helper()
	to := time.After(cmp.Or(c.limit, 20*time.Second))
	for {
		select {
		case b := <-c.out:
			var ev event
			if b[0] == frameData {
				c.screen.Write(b[1:])
				if c.ack {
					c.ctl(map[string]any{"type": "ack", "bytes": len(b) - 1})
				}
			} else {
				c.raw.Write(b[1:])
				json.Unmarshal(b[1:], &ev)
				if ev.Question != nil && ev.Question.Kind == "hostkey" {
					c.ctl(map[string]any{"type": "reply", "id": ev.ID, "ok": true})
				}
			}
			if cond(ev) {
				return ev
			}
		case <-to:
			t.Fatalf("timeout waiting for %s; events %s", what, c.raw.String())
		}
	}
}

type vault struct{}

func (vault) Resolve(context.Context, string) (*credentials.Secret, error) {
	return credentials.NewSecret([]byte("s3cret-value")), nil
}

func setup(t testing.TB, n int) (*Engine, []*sessions.Session) {
	ctx := context.Background()
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	st, err := sessions.NewStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	srv := testssh.Start(t, testssh.Options{Password: "s3cret-value"})
	prof := credentials.NewStore(db, credentials.NewRegistry(credentials.OnePassword{}))
	p := &credentials.Profile{Name: "p", Username: "admin", PasswordRef: "op://a/b/c", AgentSocket: "none"}
	if err := prof.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	on := true
	var list []*sessions.Session
	for range n {
		list = append(list, &sessions.Session{Name: "../../evil name", Protocol: "ssh", Host: srv.Host,
			Settings: sessions.Settings{Port: &srv.Port, CredentialID: &p.ID, LogEnabled: &on}})
	}
	if err := st.Save(ctx, list...); err != nil {
		t.Fatal(err)
	}
	logs := filepath.Join(t.TempDir(), "logs")
	return &Engine{Sessions: st, Profiles: prof, Secrets: vault{}, NoDefaultKeys: true, LogDir: func() string { return logs },
		HostKeys: &security.HostKeys{Path: filepath.Join(t.TempDir(), "kh")}}, list
}

func (e *Engine) start(id string) (*client, chan struct{}) {
	c := &client{fakeStream: newStream(), ack: true}
	done := make(chan struct{})
	go func() { e.Serve(c.fakeStream); close(done) }()
	c.ctl(map[string]any{"type": "open", "sessionId": id, "cols": 80, "rows": 24})
	return c, done
}

func connected(e event) bool { return e.State == "connected" }

func TestSessionLifecycle(t *testing.T) {
	e, s := setup(t, 1)
	c, done := e.start(s[0].ID)
	defer c.cancel()
	c.until(t, "connected", connected)
	c.ctl(map[string]any{"type": "resize", "cols": 101, "rows": 31})
	time.Sleep(50 * time.Millisecond)
	c.typed("size\r")
	c.until(t, "resize", func(event) bool { return strings.Contains(c.screen.String(), "101x31") })
	c.typed("exit 5\r")
	ev := c.until(t, "closed", func(ev event) bool { return ev.State == "closed" })
	if ev.Text != "exit status 5" || ev.Error {
		t.Fatalf("%+v", ev)
	}
	<-done
	if strings.Contains(c.raw.String(), "s3cret-value") {
		t.Fatal("a stored secret crossed the IPC boundary")
	}
	files, _ := os.ReadDir(e.LogDir())
	if len(files) != 1 {
		t.Fatalf("log files: %v", files)
	}
	b, _ := os.ReadFile(filepath.Join(e.LogDir(), files[0].Name()))
	if !strings.Contains(string(b), "101x31") {
		t.Fatal("log is incomplete")
	}
	if r, _ := e.Sessions.Recent(context.Background()); len(r) != 1 {
		t.Fatal("not in recent list")
	}
}

// The windows are covered then, and the core must not depend on that.
func TestNothingIsTypedWhileLocked(t *testing.T) {
	e, s := setup(t, 1)
	var shut atomic.Bool
	e.Locked = shut.Load
	c, _ := e.start(s[0].ID)
	defer c.cancel()
	c.until(t, "connected", connected)
	shut.Store(true)
	c.typed("exit 3\r")
	c.in <- append([]byte{framePaste}, "exit 4\r"...)
	c.ctl(map[string]any{"type": "break"})
	c.ctl(map[string]any{"type": "resize", "cols": 90, "rows": 20})
	time.Sleep(100 * time.Millisecond)
	shut.Store(false)
	c.typed("exit 5\r")
	if ev := c.until(t, "closed", func(ev event) bool { return ev.State == "closed" }); ev.Text != "exit status 5" {
		t.Errorf("%+v", ev)
	}
	for in, want := range map[string]bool{"\x1b[12;40R": true, "\x1b[?1;2c": true, "\x1b[1;1R\r": false, "ls\r": false, "\x1b": false, "": false} {
		if answer([]byte(in)) != want {
			t.Errorf("%q", in)
		}
	}
}

func TestBackpressureAndPromptClose(t *testing.T) {
	e, s := setup(t, 1)
	c, done := e.start(s[0].ID)
	c.until(t, "connected", connected)
	c.until(t, "prompt", func(event) bool { return strings.Contains(c.screen.String(), "sim# ") })
	c.ack = false
	c.typed("flood 50000000\r")
	time.Sleep(500 * time.Millisecond)
	if n := c.data.Load(); n > window+readSize+4096 {
		t.Fatalf("%d bytes sent without acknowledgement", n)
	}
	// A stalled terminal must still be closable at once.
	c.cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("terminal did not shut down")
	}
}

// All are connected at the same time before any of them gets its output. They
// share the processors, so on a slow computer each one waits for the others.
func Test200ConcurrentSessions(t *testing.T) {
	e, s := setup(t, 200)
	before := runtime.NumGoroutine()
	var wg, up sync.WaitGroup
	up.Add(len(s))
	start := time.Now()
	for _, x := range s {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ready := sync.OnceFunc(up.Done)
			defer ready() // also when it fails, so that the others go on
			c, done := e.start(x.ID)
			defer c.cancel()
			c.limit = 2 * time.Minute
			c.until(t, "connected", connected)
			ready()
			up.Wait()
			c.typed("flood 1000000\r")
			c.until(t, "flood", func(event) bool { return strings.HasSuffix(c.screen.String(), "done\r\nsim# ") })
			c.cancel()
			<-done
		}()
	}
	wg.Wait()
	t.Logf("200 sessions, 1 MB each, in %v", time.Since(start))
	for i := 0; i < 50 && runtime.NumGoroutine() > before+10; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before+10 {
		t.Fatalf("goroutine leak: %d -> %d", before, n)
	}
}

func TestPrintable(t *testing.T) {
	if s := Printable("a\x1b]0;x\x07b\u202ec\n"); s != "a]0;xbc\n" {
		t.Fatalf("%q", s)
	}
}

func FuzzFrames(f *testing.F) {
	f.Add([]byte{1, '{', '}'})
	f.Add([]byte(`{"type":"open","quick":{"host":"-x"}}`))
	e, _ := setup(f, 1)
	f.Fuzz(func(t *testing.T, b []byte) {
		if bytes.Contains(b, []byte("open")) {
			t.Skip() // never start real connections from fuzz input
		}
		s := newStream()
		s.in <- b
		s.in <- append([]byte{1}, b...)
		time.AfterFunc(5*time.Millisecond, s.cancel)
		e.Serve(s)
	})
}

func TestTelnetMustBeAllowed(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var hits atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			hits.Add(1)
			c.Write([]byte("login: "))
			defer c.Close()
		}
	}()
	e, _ := setup(t, 0)
	port := l.Addr().(*net.TCPAddr).Port
	s := &sessions.Session{Name: "t", Protocol: sessions.ProtocolTelnet, Host: "127.0.0.1", Settings: sessions.Settings{Port: &port}}
	if err := e.Sessions.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	c, done := e.start(s.ID)
	if ev := c.until(t, "refusal", func(ev event) bool { return ev.State == "closed" }); !ev.Error || !strings.Contains(ev.Text, "not encrypted") || hits.Load() != 0 {
		t.Fatalf("%+v, %d connections", ev, hits.Load())
	}
	c.cancel()
	<-done
	s.Settings.AllowPlaintext = true
	if err := e.Sessions.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	c, done = e.start(s.ID)
	c.until(t, "login", func(event) bool { return strings.Contains(c.screen.String(), "login: ") })
	c.cancel()
	<-done
}

// A device that stops reading must not stop the output as well.
func TestResizeDuringABlockedWrite(t *testing.T) {
	const size = 4 << 20
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		c.Write([]byte{255, 251, 1, 255, 253, 31}) // WILL ECHO, DO NAWS
		c.Write([]byte("login: "))
		io.ReadFull(c, make([]byte, 64))
		time.Sleep(500 * time.Millisecond)
		c.Write(make([]byte, size))
		c.Write([]byte("end"))
		io.Copy(io.Discard, c)
	}()
	e, _ := setup(t, 0)
	port := l.Addr().(*net.TCPAddr).Port
	s := &sessions.Session{Name: "t", Protocol: sessions.ProtocolTelnet, Host: "127.0.0.1", Settings: sessions.Settings{Port: &port, AllowPlaintext: true}}
	if err := e.Sessions.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	c, done := e.start(s.ID)
	c.until(t, "login", func(event) bool { return strings.Contains(c.screen.String(), "login: ") })
	c.in <- append([]byte{frameData}, make([]byte, maxInput/2)...)
	time.Sleep(200 * time.Millisecond)
	c.ctl(map[string]any{"type": "resize", "cols": 100, "rows": 30})
	c.until(t, "all output", func(event) bool { return bytes.HasSuffix(c.screen.Bytes(), []byte("end")) })
	c.cancel()
	<-done
}

func TestProxyBehindAJumpHostIsRefused(t *testing.T) {
	e, list := setup(t, 1)
	proxy := "http://127.0.0.1:1"
	for _, set := range []sessions.Settings{{Proxy: &proxy}, {ProxyCommand: "x"}} {
		set.JumpHostID = &list[0].ID
		s := &sessions.Session{Name: "t", Protocol: sessions.ProtocolSSH, Host: "h", Settings: set}
		if err := e.Sessions.Save(context.Background(), s); err != nil {
			t.Fatal(err)
		}
		c, done := e.start(s.ID)
		if ev := c.until(t, "refusal", func(ev event) bool { return ev.State == "closed" }); !strings.Contains(ev.Text, "both a jump host and a proxy") {
			t.Fatalf("%+v", ev)
		}
		c.cancel()
		<-done
	}
}

func TestMissingSerialPort(t *testing.T) {
	e, _ := setup(t, 0)
	s := &sessions.Session{Protocol: sessions.ProtocolSerial, Host: "/dev/cu.geekterm-none"}
	if err := e.Sessions.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	c, done := e.start(s.ID)
	if ev := c.until(t, "failure", func(ev event) bool { return ev.State == "closed" }); !ev.Error || !strings.Contains(ev.Text, s.Host) {
		t.Fatalf("%+v", ev)
	}
	c.cancel()
	<-done
}

func TestLostConnectionMayBeTriedAgain(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	reset := make(chan bool, 1)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Write([]byte("hello"))
			go func() {
				if <-reset {
					c.(*net.TCPConn).SetLinger(0) // as when a network path is lost
				}
				c.Close()
			}()
		}
	}()
	e, _ := setup(t, 0)
	port := l.Addr().(*net.TCPAddr).Port
	s := &sessions.Session{Name: "t", Protocol: sessions.ProtocolTCP, Host: "127.0.0.1", Settings: sessions.Settings{Port: &port, AllowPlaintext: true}}
	if err := e.Sessions.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	for _, lost := range []bool{true, false} {
		c, done := e.start(s.ID)
		c.until(t, "hello", func(event) bool { return strings.Contains(c.screen.String(), "hello") })
		reset <- lost
		if ev := c.until(t, "end", func(ev event) bool { return ev.State == "closed" }); ev.Retry != lost {
			t.Errorf("lost %v: %+v", lost, ev)
		}
		c.cancel()
		<-done
	}
}

func TestLogsStartedTogether(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			f, err := createLog(filepath.Join(dir, "same name.log"), false)
			if err != nil {
				t.Error(err)
				return
			}
			f.Close()
		})
	}
	wg.Wait()
	if l, _ := os.ReadDir(dir); len(l) != 50 {
		t.Errorf("%d files for 50 sessions", len(l))
	}
}

func TestFixedColumns(t *testing.T) {
	e, s := setup(t, 1)
	s[0].Settings.Columns = new(132)
	if err := e.Sessions.Save(t.Context(), s[0]); err != nil {
		t.Fatal(err)
	}
	c, _ := e.start(s[0].ID)
	defer c.cancel()
	c.until(t, "look", func(e event) bool { return e.Type == "look" && e.Columns == 132 })
	c.until(t, "connected", connected)
	c.typed("size\r")
	c.until(t, "size", func(event) bool { return strings.Contains(c.screen.String(), "132x24") })
}

// A name that was typed once is used when the terminal connects again, and
// never instead of one that the session has.
func TestTypedUserNameComesBack(t *testing.T) {
	e, _ := setup(t, 1)
	names := make(chan string, 4)
	srv := testssh.Start(t, testssh.Options{Config: func(c *ssh.ServerConfig) {
		c.PasswordCallback = func(m ssh.ConnMetadata, _ []byte) (*ssh.Permissions, error) { names <- m.User(); return nil, nil }
	}})
	at := ""
	open := func(quick map[string]any, user string) (event, []string) {
		c := &client{fakeStream: newStream(), ack: true}
		defer c.cancel()
		go e.Serve(c.fakeStream)
		c.ctl(map[string]any{"type": "open", "quick": quick, "user": user, "userAt": at, "cols": 80, "rows": 24})
		var asked []string
		ev := c.until(t, "connected", func(ev event) bool {
			if q := ev.Question; q != nil && q.Kind == "auth" {
				asked = append(asked, q.Fields[0].Label)
				c.ctl(map[string]any{"type": "reply", "id": ev.ID, "ok": true, "values": []string{"bob"}})
			}
			return connected(ev)
		})
		return ev, asked
	}
	quick := map[string]any{"host": srv.Host, "port": srv.Port}
	ev, asked := open(quick, "")
	if ev.User != "bob" || ev.UserAt == "" || len(asked) != 2 || <-names != "bob" {
		t.Errorf("%+v %q", ev, asked)
	}
	at = "another server"
	if ev, asked := open(quick, "bob"); len(asked) != 2 || <-names != "bob" {
		t.Errorf("a name for another server was used: %+v %q", ev, asked)
	}
	at = ev.UserAt
	if ev, asked := open(quick, "bob"); ev.User != "" || len(asked) != 1 || <-names != "bob" {
		t.Errorf("%+v %q", ev, asked)
	}
	quick["user"] = "admin"
	if _, asked := open(quick, "bob"); len(asked) != 1 || <-names != "admin" {
		t.Errorf("%q", asked)
	}
}
