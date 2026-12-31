package connection

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
)

// relay joins both ends until either closes.
func relay(a, b net.Conn) {
	go func() { io.Copy(a, b); a.Close() }()
	io.Copy(b, a)
	b.Close()
}

// proxyServer accepts one kind of proxy traffic and reports the names asked for.
func proxyServer(t *testing.T, kind, user, pass, to string) (addr string, asked chan string) {
	asked = make(chan string, 8)
	tg := listen(t, func(c net.Conn) {
		r := bufio.NewReader(c)
		take := func(n int) []byte { b := make([]byte, n); io.ReadFull(r, b); return b }
		var ok []byte
		switch kind {
		case "http":
			req, err := http.ReadRequest(r)
			if err != nil {
				return
			}
			u, p, _ := (&http.Request{Header: http.Header{"Authorization": req.Header["Proxy-Authorization"]}}).BasicAuth()
			if user != "" && (u != user || p != pass) {
				io.WriteString(c, "HTTP/1.1 407 Login\r\nProxy-Authenticate: Basic realm=\"x\"\r\nConnection: close\r\n\r\n")
				return
			}
			asked <- req.Host
			ok = []byte("HTTP/1.1 200 OK\r\nX: y\r\n\r\n")
		case "socks4":
			b := take(8)
			if id, _ := r.ReadString(0); id != user+"\x00" {
				c.Write([]byte{0, 93, 0, 0, 0, 0, 0, 0})
				return
			}
			name, _ := r.ReadString(0)
			asked <- strings.TrimSuffix(name, "\x00") + ":" + strconv.Itoa(int(b[2])<<8|int(b[3]))
			ok = []byte{0, 90, 0, 0, 0, 0, 0, 0}
		case "socks5":
			take(int(take(2)[1]))
			if user != "" {
				c.Write([]byte{5, 2})
				u := string(take(int(take(2)[1])))
				if p := string(take(int(take(1)[0]))); u != user || p != pass {
					c.Write([]byte{1, 1})
					return
				}
				c.Write([]byte{1, 0})
			} else {
				c.Write([]byte{5, 0})
			}
			b := take(4)
			var host string
			switch b[3] {
			case 1:
				host = net.IP(take(4)).String()
			case 3:
				host = string(take(int(take(1)[0])))
			case 4:
				host = net.IP(take(16)).String()
			}
			p := take(2)
			asked <- net.JoinHostPort(host, strconv.Itoa(int(p[0])<<8|int(p[1])))
			ok = []byte{5, 0, 0, 3, 3, 'a', 'b', 'c', 0, 1} // an address of another kind
		}
		out, err := net.Dial("tcp", to)
		if err != nil {
			return
		}
		c.Write(ok)
		relay(c, out)
	})
	return net.JoinHostPort(tg.Host, strconv.Itoa(tg.Port)), asked
}

func proxied(t *testing.T, kind, user string) (*Dialer, *ui, Target, chan string) {
	srv := testssh.Start(t, testssh.Options{Password: "s3cret"})
	addr, asked := proxyServer(t, kind, user, "s3cret", net.JoinHostPort(srv.Host, strconv.Itoa(srv.Port)))
	d, u := dialer(t, yes)
	// The name does not exist: only the proxy can know where it is.
	tg := Target{Host: "switch.invalid", Port: 22, Username: "admin", TimeoutSec: 5, Proxy: kind + "://" + addr,
		Profile: &credentials.Profile{PasswordRef: "op://a/b/pw"}}
	return d, u, tg, asked
}

func TestSSHThroughProxies(t *testing.T) {
	for _, c := range []struct{ kind, user string }{{"http", ""}, {"http", "bob"}, {"socks5", ""}, {"socks5", "bob"}, {"socks4", ""}, {"socks4", "bob"}} {
		t.Run(c.kind+c.user, func(t *testing.T) {
			d, u, tg, asked := proxied(t, c.kind, c.user)
			if c.user != "" {
				tg.ProxyProfile = &credentials.Profile{Username: c.user, PasswordRef: "op://a/b/pw"}
			}
			conn, err := d.SSH(context.Background(), []Target{tg}, "xterm", 80, 24)
			if err != nil {
				t.Fatal(err)
			}
			conn.Close()
			if got := <-asked; got != "switch.invalid:22" {
				t.Fatal(got)
			}
			said := strings.Join(u.notices, "\n")
			if strings.Contains(said, "login to the proxy is not encrypted") != (c.user != "") || strings.Contains(said, "s3cret") {
				t.Fatal(said)
			}
		})
	}
}

func TestProxyLoginIsAskedForAndRejected(t *testing.T) {
	for _, kind := range []string{"http", "socks5"} {
		d, u, tg, _ := proxied(t, kind, "bob")
		u.reply = func(q Question) Answer { return Answer{OK: true, Values: []string{"wrong"}} }
		_, err := d.SSH(context.Background(), []Target{tg}, "xterm", 80, 24)
		if err == nil || !strings.Contains(err.Error(), "rejected the login") {
			t.Fatal(kind, err)
		}
		// The session's own profile must not be offered to the proxy.
		if len(u.asked) != 2 || !strings.HasPrefix(u.asked[0].Host, "127.0.0.1:") {
			t.Fatal(kind, u.asked)
		}
	}
}

func TestSilentProxy(t *testing.T) {
	for _, kind := range []string{"http", "https", "socks4", "socks5"} {
		silent := listen(t, func(c net.Conn) { io.Copy(io.Discard, c) })
		d, _ := dialer(t, yes)
		tg := Target{Host: "x.invalid", Port: 22, TimeoutSec: 1, Proxy: kind + "://" + net.JoinHostPort(silent.Host, strconv.Itoa(silent.Port))}
		if _, err := d.SSH(context.Background(), []Target{tg}, "xterm", 80, 24); !errors.Is(err, errTimeout) {
			t.Fatal(kind, err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(50*time.Millisecond, cancel)
		tg.TimeoutSec = 30
		start := time.Now()
		if _, err := d.SSH(ctx, []Target{tg}, "xterm", 80, 24); !errors.Is(err, context.Canceled) || time.Since(start) > 5*time.Second {
			t.Fatal(kind, err)
		}
	}
}

func TestParseProxy(t *testing.T) {
	for in, want := range map[string]string{"socks5://p": "p:1080", "http://[::1]:3128": "[::1]:3128", "https://p/": "p:443"} {
		if u, err := ParseProxy(in); err != nil || u.Host != want {
			t.Error(in, u, err)
		}
	}
	for _, in := range []string{"", "p:1080", "ftp://p", "http://", "http://u:p@h", "http://h/x", "http://h?x", "http://h:0", "http://h:99999", "http://h\r\nX: y"} {
		if _, err := ParseProxy(in); err == nil {
			t.Error("accepted", in)
		}
	}
}

func FuzzProxyAnswer(f *testing.F) {
	f.Add([]byte("HTTP/1.1 200 OK\r\n\r\n"))
	f.Add([]byte{5, 2, 1, 0, 5, 0, 0, 3, 1, 'a', 0, 1})
	f.Add([]byte{0, 90, 0, 0, 0, 0, 0, 0})
	login := func() (string, string, error) { return "u", "p", nil }
	f.Fuzz(func(t *testing.T, b []byte) {
		c := func() io.ReadWriter {
			return struct {
				io.Reader
				io.Writer
			}{bytes.NewReader(b), io.Discard}
		}
		viaHTTP(c(), "h:1", "")
		viaSOCKS5(c(), "h", 1, login)
		viaSOCKS4(c(), "h", 1, "")
	})
}

func TestParseCommand(t *testing.T) {
	got, err := ParseCommand(`"C:\Program Files\x.exe" -a '%h' %h:%p "" 100%% %r`, "h; rm -rf /", "22", "bob smith")
	want := []string{`C:\Program Files\x.exe`, "-a", "h; rm -rf /", "h; rm -rf /:22", "", "100%", "bob smith"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%q %v", got, err)
	}
	for _, in := range []string{"", "  ", `x "y`, "x %", "x %z", `"" x`} {
		if _, err := ParseCommand(in, "h", "1", "r"); err == nil {
			t.Errorf("accepted %q", in)
		}
	}
	if _, err := ParseCommand("x %r", "h", "1", ""); err == nil {
		t.Error("no user name")
	}
}

// TestMain lets the test program play the part of a proxy command.
func TestMain(m *testing.M) {
	if len(os.Args) == 4 && os.Args[1] == "relay" {
		c, err := net.Dial("tcp", os.Getenv("GEEKTERM_TEST_TO"))
		if err != nil {
			os.Exit(1)
		}
		os.Stderr.WriteString("relay to " + os.Args[2] + " " + os.Args[3] + "\n")
		go func() { io.Copy(c, os.Stdin); c.Close() }()
		io.Copy(os.Stdout, c)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestSSHThroughCommand(t *testing.T) {
	srv := testssh.Start(t, testssh.Options{Password: "s3cret"})
	t.Setenv("GEEKTERM_TEST_TO", net.JoinHostPort(srv.Host, strconv.Itoa(srv.Port)))
	self, _ := os.Executable()
	d, u := dialer(t, yes)
	var audit []string
	d.Audit = func(k, v string) { audit = append(audit, k+" "+v) }
	tg := Target{Host: "switch.invalid", Port: 2222, Username: "admin", TimeoutSec: 10, ProxyCommand: `"` + self + `" relay %h %p`,
		Profile: &credentials.Profile{PasswordRef: "op://a/b/pw"}}
	c, err := d.SSH(context.Background(), []Target{tg}, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err, u.notices)
	}
	c.Close()
	if said := strings.Join(u.notices, "\n"); !strings.Contains(said, "relay to switch.invalid 2222") {
		t.Fatal(said)
	}
	if !slices.Contains(audit, "proxy.command "+self) {
		t.Fatal(audit)
	}
	tg.ProxyCommand = "geekterm-no-such-program"
	if _, err := d.SSH(context.Background(), []Target{tg}, "xterm", 80, 24); err == nil || !strings.Contains(err.Error(), "the program was not found") {
		t.Fatal(err)
	}
}

// On Windows, closing the pipe could wait forever for a Read that just began.
func TestCloseCommandWhileReading(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0") // it never says anything
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	t.Setenv("GEEKTERM_TEST_TO", l.Addr().String())
	self, _ := os.Executable()
	d, _ := dialer(t, yes)
	for i := range 10 {
		c, err := d.command(&Target{Host: "h", Port: 1, ProxyCommand: `"` + self + `" relay %h %p`})
		if err != nil {
			t.Fatal(err)
		}
		settle(c)
		read, closed := make(chan struct{}), make(chan struct{})
		go func() { c.Read(make([]byte, 1)); close(read) }()
		time.Sleep(time.Duration(i) * 5 * time.Millisecond)
		go func() { c.Close(); close(closed) }()
		for _, ch := range []chan struct{}{closed, read} {
			select {
			case <-ch:
			case <-time.After(20 * time.Second):
				t.Fatal("it hangs")
			}
		}
	}
}

func TestProxyLoginIsAskedForOnce(t *testing.T) {
	for _, kind := range []string{"http", "socks5"} {
		d, u, tg, _ := proxied(t, kind, "bob")
		d.Secrets = vault{"op://a/b/pw": "s3cret", "op://a/b/user": "admin"}
		tg.Username, tg.Profile = "", &credentials.Profile{UsernameRef: "op://a/b/user", PasswordRef: "op://a/b/pw", AgentSocket: "none"}
		u.reply = func(q Question) Answer {
			switch {
			case strings.HasPrefix(q.Kind, "hostkey"):
				return Answer{OK: true}
			case q.Fields[0].Echo:
				return Answer{OK: true, Values: []string{"bob"}}
			}
			return Answer{OK: true, Values: []string{"s3cret"}}
		}
		c, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
		if err != nil {
			t.Fatal(kind, err)
		}
		c.Close()
		logins := 0
		for _, q := range u.asked {
			if q.Kind == "auth" {
				logins++
			}
		}
		if logins != 2 { // user name and password
			t.Error(kind, logins, "questions")
		}
	}
}

func TestPasswordOnlyForBasicProxies(t *testing.T) {
	for header, want := range map[string]bool{
		`Basic realm="x"`: true, `basic`: true, `Digest realm="a", Basic realm="b"`: true,
		`Digest realm="Basic office"`: false, `Digest realm="a, basic b"`: false, `Digest realm="a\", basic "`: false, `NTLM`: false,
	} {
		near, far := net.Pipe()
		go func() {
			http.ReadRequest(bufio.NewReader(far))
			io.WriteString(far, "HTTP/1.1 407 Login\r\nProxy-Authenticate: "+header+"\r\n\r\n")
			far.Close()
		}()
		if err := viaHTTP(near, "h:1", ""); errors.Is(err, errProxyLogin) != want {
			t.Error(header, err)
		}
		near.Close()
	}
}

// What the user asked to have remembered opens the proxy the next time, but
// only that proxy, and not after its password has changed.
func TestProxyLoginIsRemembered(t *testing.T) {
	for _, kind := range []string{"http", "socks5"} {
		for _, profile := range []*credentials.Profile{nil, {Username: "bob"}} {
			d, u, tg, _ := proxied(t, kind, "bob")
			d.Memory = &credentials.Memory{}
			tg.ProxyProfile = profile
			password, remember := "s3cret", false
			u.reply = func(q Question) Answer {
				switch {
				case strings.HasPrefix(q.Kind, "hostkey"):
					return Answer{OK: true}
				case q.Fields[0].Echo:
					return Answer{OK: true, Values: []string{"bob"}}
				case !q.Remember:
					t.Error(kind, "no offer to remember")
				}
				return Answer{OK: true, Values: []string{password}, Remember: remember}
			}
			// login connects and returns how many questions about a login there were.
			login := func(tg Target, works bool) (n int) {
				t.Helper()
				u.asked = nil
				c, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
				if err == nil {
					c.Close()
				}
				if (err == nil) != works {
					t.Fatal(kind, err)
				}
				for _, q := range u.asked {
					if q.Kind == "auth" {
						n++
					}
				}
				return n
			}
			all := 2 // user name and password
			if profile != nil {
				all = 1
			}
			if n := login(tg, true); n != all {
				t.Error(kind, n)
			}
			if n := login(tg, true); n != all {
				t.Error(kind, "remembered without being told to", n)
			}
			remember, password = true, "wrong"
			login(tg, false)
			password = "s3cret"
			if n := login(tg, true); n != all {
				t.Error(kind, "a password that did not work was remembered", n)
			}
			if n := login(tg, true); n != 0 {
				t.Error(kind, "asked again", n)
			}
			// Another proxy, and another kind at the same address, get nothing.
			_, _, other, _ := proxied(t, kind, "bob")
			for _, p := range []string{other.Proxy, "https" + strings.TrimPrefix(tg.Proxy, kind)} {
				for _, at := range []string{p, tg.Proxy} {
					u, _ := ParseProxy(at)
					_, ok := d.Memory.Get("password\x00bob\x00" + u.Scheme + "://" + u.Host)
					if ok != (at == tg.Proxy) {
						t.Error(kind, at, ok)
					}
				}
			}
			other.Host, other.ProxyProfile = "other.invalid", profile
			remember = false
			if n := login(other, true); n != all {
				t.Error(kind, "another proxy got the login", n)
			}
			// The password has been changed: one question, with the reason.
			d.Memory.Put("password\x00bob\x00"+tg.Proxy, "old", d.Memory.Generation())
			if n := login(tg, true); n != 1 {
				t.Error(kind, n)
			}
			for _, q := range u.asked {
				if q.Kind == "auth" && q.Text != "The password was rejected." {
					t.Error(kind, q.Text)
				}
			}
			if n := login(tg, true); n != all {
				t.Error(kind, "the old password was kept", n)
			}
			if said := strings.Join(u.notices, "\n"); strings.Contains(said, "s3cret") || strings.Contains(said, "SSH keys") {
				t.Error(kind, said)
			}
		}
	}
}

// A login that was remembered is forgotten when the proxy does not take it, in
// whatever way it says so, and kept when something else is wrong.
func TestRememberedProxyLoginThatFails(t *testing.T) {
	srv := testssh.Start(t, testssh.Options{Password: "s3cret"})
	for _, x := range []struct {
		name, kind, bad string
		forget          bool
	}{
		{"hangs up", "socks5", "hang up", true},
		{"hangs up", "http", "hang up", true},
		{"forbidden", "http", "HTTP/1.1 403 Forbidden\r\n\r\n", true},
		{"the server is down", "socks5", "refused", false},
		{"the server is down", "http", "HTTP/1.1 502 Bad Gateway\r\n\r\n", false},
		{"no answer", "socks5", "silent", false},
		{"no answer", "http", "silent", false},
	} {
		t.Run(x.kind+" "+x.name, func(t *testing.T) {
			bad := atomic.Bool{}
			want := "s3cret"
			px := listen(t, func(c net.Conn) {
				r := bufio.NewReader(c)
				take := func(n int) []byte { b := make([]byte, n); io.ReadFull(r, b); return b }
				pass, ok := "", "HTTP/1.1 200 OK\r\n\r\n"
				if x.kind == "http" {
					req, err := http.ReadRequest(r)
					if err != nil {
						return
					}
					var sent bool
					if _, pass, sent = (&http.Request{Header: http.Header{"Authorization": req.Header["Proxy-Authorization"]}}).BasicAuth(); !sent {
						io.WriteString(c, "HTTP/1.1 407 Login\r\nProxy-Authenticate: Basic\r\n\r\n")
						return
					}
				} else {
					take(int(take(2)[1]))
					c.Write([]byte{5, 2})
					take(int(take(2)[1]))
					pass, ok = string(take(int(take(1)[0]))), "\x05\x00\x00\x01\x00\x00\x00\x00\x00\x00"
				}
				if bad.Load() && (!x.forget || pass != "new") {
					switch {
					case x.bad == "silent":
						io.Copy(io.Discard, c)
					case x.bad == "refused":
						c.Write([]byte{1, 0})
						take(4)
						take(int(take(1)[0]) + 2)
						c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
					case x.kind == "http" && x.bad != "hang up":
						io.WriteString(c, x.bad)
					}
					return
				}
				if x.kind == "socks5" {
					c.Write([]byte{1, 0})
					take(4)
					take(int(take(1)[0]) + 2)
				}
				o, err := net.Dial("tcp", srv.Addr)
				if err != nil {
					return
				}
				io.WriteString(c, ok)
				relay(c, o)
			})
			d, u := dialer(t, nil)
			d.Memory = &credentials.Memory{}
			u.reply = func(q Question) Answer {
				switch {
				case strings.HasPrefix(q.Kind, "hostkey"):
					return Answer{OK: true}
				case q.Fields[0].Echo:
					return Answer{OK: true, Values: []string{"bob"}}
				}
				return Answer{OK: true, Values: []string{want}, Remember: true}
			}
			tg := Target{Host: "switch.invalid", Port: 22, Username: "admin", TimeoutSec: 1, Profile: &credentials.Profile{PasswordRef: "op://a/b/pw"},
				Proxy: x.kind + "://" + net.JoinHostPort(px.Host, strconv.Itoa(px.Port))}
			login := func() (questions int, err error) {
				u.asked = nil
				c, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
				if err == nil {
					c.Close()
				}
				return len(u.asked), err
			}
			if _, err := login(); err != nil {
				t.Fatal(err)
			}
			bad.Store(true)
			want = "new"
			n, err := login()
			if x.forget && (n != 2 || err != nil) {
				t.Fatal("not asked once for the user name and the new password", n, err)
			} else if !x.forget && (n != 0 || err == nil) {
				t.Error("asked for a password that was right", n, err)
			}
			if x.forget && !strings.Contains(u.asked[1].Text, "does not say whether") {
				t.Errorf("the question claims to know: %q", u.asked[1].Text)
			}
			bad.Store(x.forget) // with the new password it works from now on
			if n, err := login(); n != 0 || err != nil {
				t.Error("nothing is remembered", n, err)
			}
			// The proxy cannot be reached at all.
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			tg.Proxy = x.kind + "://" + l.Addr().String()
			l.Close()
			d.Memory.Put("password\x00bob\x00"+tg.Proxy, "kept", d.Memory.Generation())
			d.Memory.Put("user\x00"+tg.Proxy, "bob", d.Memory.Generation())
			if n, err := login(); n != 0 || err == nil {
				t.Error(n, err)
			}
			if v, _ := d.Memory.Get("password\x00bob\x00" + tg.Proxy); v != "kept" {
				t.Error("a proxy that is out of reach cost the password")
			}
		})
	}
}

// The login is right, but the proxy does not allow one of the servers. That
// must not cost the password for the others, whatever the user answers.
func TestForbiddenServerKeepsTheProxyLogin(t *testing.T) {
	srv := testssh.Start(t, testssh.Options{Password: "s3cret"})
	px := listen(t, func(c net.Conn) {
		req, err := http.ReadRequest(bufio.NewReader(c))
		if err != nil {
			return
		}
		_, p, _ := (&http.Request{Header: http.Header{"Authorization": req.Header["Proxy-Authorization"]}}).BasicAuth()
		switch {
		case p != "s3cret":
			io.WriteString(c, "HTTP/1.1 407 Login\r\nProxy-Authenticate: Basic\r\n\r\n")
		case strings.HasPrefix(req.Host, "forbidden"):
			io.WriteString(c, "HTTP/1.1 403 Forbidden\r\n\r\n")
		default:
			o, err := net.Dial("tcp", srv.Addr)
			if err != nil {
				return
			}
			io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
			relay(c, o)
		}
	})
	d, u := dialer(t, nil)
	d.Memory = &credentials.Memory{}
	answer := Answer{OK: true, Values: []string{"s3cret"}, Remember: true}
	u.reply = func(q Question) Answer {
		switch {
		case strings.HasPrefix(q.Kind, "hostkey"):
			return Answer{OK: true}
		case q.Fields[0].Echo:
			return Answer{OK: true, Values: []string{"bob"}}
		}
		return answer
	}
	login := func(host string) error {
		u.asked = nil
		c, err := d.SSH(ctxT(t), []Target{{Host: host, Port: 22, Username: "admin", TimeoutSec: 5, Proxy: "http://" + net.JoinHostPort(px.Host, strconv.Itoa(px.Port)), Profile: &credentials.Profile{PasswordRef: "op://a/b/pw"}}}, "xterm", 80, 24)
		if err == nil {
			c.Close()
		}
		return err
	}
	if err := login("ok.invalid"); err != nil {
		t.Fatal(err)
	}
	for name, x := range map[string]Answer{"the same password": answer, "a wrong one": {OK: true, Values: []string{"wrong"}, Remember: true}, "cancel": {}} {
		answer = x
		if err := login("forbidden.invalid"); err == nil || len(u.asked) != 2 || strings.Contains(u.asked[1].Text, "rejected") {
			t.Errorf("%s: %v %+v", name, err, u.asked)
		}
		if n := strings.Join(u.notices, "\n"); !strings.Contains(n, "403 Forbidden") {
			t.Error("not told why", n)
		}
		if err := login("ok.invalid"); err != nil || len(u.asked) != 0 {
			t.Errorf("%s: the right password was forgotten: %v %+v", name, err, u.asked)
		}
	}
}

// The account at the proxy is replaced by another one, and the proxy hangs up on
// the old one without a word.
func TestProxyAccountIsReplaced(t *testing.T) {
	srv := testssh.Start(t, testssh.Options{Password: "s3cret"})
	for _, kind := range []string{"http", "socks5"} {
		for name, x := range map[string]struct {
			password string
			remember bool
		}{"remembered": {"new", true}, "not remembered": {"new", false}, "the same password": {"old", true}} {
			t.Run(kind+" "+name, func(t *testing.T) {
				var good atomic.Value
				good.Store("bob/old")
				px := listen(t, func(c net.Conn) {
					r := bufio.NewReader(c)
					take := func(n int) []byte { b := make([]byte, n); io.ReadFull(r, b); return b }
					ok := "HTTP/1.1 200 OK\r\n\r\n"
					if kind == "http" {
						req, err := http.ReadRequest(r)
						if err != nil {
							return
						}
						user, pass, sent := (&http.Request{Header: http.Header{"Authorization": req.Header["Proxy-Authorization"]}}).BasicAuth()
						if !sent {
							io.WriteString(c, "HTTP/1.1 407 Login\r\nProxy-Authenticate: Basic\r\n\r\n")
							return
						}
						if user+"/"+pass != good.Load() {
							return
						}
					} else {
						take(int(take(2)[1]))
						c.Write([]byte{5, 2})
						user := string(take(int(take(2)[1])))
						if user+"/"+string(take(int(take(1)[0]))) != good.Load() {
							return
						}
						c.Write([]byte{1, 0})
						take(4)
						take(int(take(1)[0]) + 2)
						ok = "\x05\x00\x00\x01\x00\x00\x00\x00\x00\x00"
					}
					o, err := net.Dial("tcp", srv.Addr)
					if err != nil {
						return
					}
					io.WriteString(c, ok)
					relay(c, o)
				})
				d, u := dialer(t, nil)
				d.Memory = &credentials.Memory{}
				user, answer := "bob", Answer{OK: true, Values: []string{"old"}, Remember: true}
				u.reply = func(q Question) Answer {
					switch {
					case strings.HasPrefix(q.Kind, "hostkey"):
						return Answer{OK: true}
					case q.Fields[0].Echo:
						return Answer{OK: true, Values: []string{user}}
					}
					return answer
				}
				place := kind + "://" + net.JoinHostPort(px.Host, strconv.Itoa(px.Port))
				login := func() (questions int, err error) {
					u.asked = nil
					c, err := d.SSH(ctxT(t), []Target{{Host: "switch.invalid", Port: 22, Username: "admin", TimeoutSec: 5, Proxy: place, Profile: &credentials.Profile{PasswordRef: "op://a/b/pw"}}}, "xterm", 80, 24)
					if err == nil {
						c.Close()
					}
					return len(u.asked), err
				}
				if _, err := login(); err != nil {
					t.Fatal(err)
				}
				good.Store("alice/" + x.password)

				// A login that does not work changes nothing.
				user, answer.Values = "carol", []string{"wrong"}
				if n, err := login(); n != 2 || err == nil {
					t.Error("a wrong login:", n, err)
				}
				if v, _ := d.Memory.Get("user\x00" + place); v != "bob" {
					t.Errorf("the user name was replaced by %q before it had worked", v)
				}
				if v, _ := d.Memory.Get("password\x00bob\x00" + place); v != "old" {
					t.Error("the password was forgotten before another one had worked")
				}

				user, answer = "alice", Answer{OK: true, Values: []string{x.password}, Remember: x.remember}
				if n, err := login(); n != 2 || err != nil {
					t.Fatal("the new account:", n, err)
				}
				if _, ok := d.Memory.Get("password\x00bob\x00" + place); ok {
					t.Error("the old password is still remembered")
				}
				want := 2
				if x.remember {
					want = 0
				}
				if n, err := login(); n != want || err != nil {
					t.Error("the time after:", n, err, "expected questions:", want)
				}
			})
		}
	}
}

// before passes connections on, and calls f when the password has arrived.
func before(t *testing.T, to, password string, f func()) string {
	tg := listen(t, func(c net.Conn) {
		o, err := net.Dial("tcp", to)
		if err != nil {
			return
		}
		go func() { io.Copy(c, o); c.Close() }()
		defer o.Close()
		b := make([]byte, 4096)
		for {
			n, err := c.Read(b)
			if bytes.Contains(b[:n], []byte(password)) {
				f()
			}
			o.Write(b[:n])
			if err != nil {
				return
			}
		}
	})
	return net.JoinHostPort(tg.Host, strconv.Itoa(tg.Port))
}

// What was typed before "Lock and Forget Passwords" is not remembered when the
// login works after it. What is typed after it is, also when the question was
// there before.
func TestRememberAroundALock(t *testing.T) {
	for _, kind := range []string{"proxy", "server", "interactive"} {
		for _, when := range []string{"after the answer", "while the question waits"} {
			var forget func()
			var lock atomic.Bool
			lock.Store(true)
			arrived := func() {
				if when == "after the answer" && lock.CompareAndSwap(true, false) {
					forget()
				}
			}
			var tg Target
			d, u := dialer(t, nil)
			switch kind {
			case "proxy":
				d, u, tg, _ = proxied(t, "socks5", "bob")
				tg.Proxy = "socks5://" + before(t, strings.TrimPrefix(tg.Proxy, "socks5://"), "s3cret", arrived)
			case "server":
				tg = target(testssh.Start(t, testssh.Options{Password: "s3cret", Config: func(c *ssh.ServerConfig) {
					check := c.PasswordCallback
					c.PasswordCallback = func(m ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) { arrived(); return check(m, p) }
				}}), nil)
			case "interactive":
				tg = target(testssh.Start(t, testssh.Options{Interactive: map[string]string{"Password: ": "s3cret", "Verification code: ": "1"}}), nil)
			}
			d.Memory = &credentials.Memory{}
			forget = d.Memory.Clear
			u.reply = func(q Question) Answer {
				if strings.HasPrefix(q.Kind, "hostkey") {
					return Answer{OK: true}
				}
				if q.Fields[0].Label == "Verification code:" {
					arrived() // the password has been sent
					return Answer{OK: true, Values: []string{"1"}}
				}
				if when == "while the question waits" && lock.CompareAndSwap(true, false) {
					forget()
				}
				if q.Fields[0].Echo {
					return Answer{OK: true, Values: []string{"bob"}}
				}
				return Answer{OK: true, Values: []string{"s3cret"}, Remember: true}
			}
			questions := func() (n int) {
				t.Helper()
				u.asked = nil
				c, err := d.SSH(ctxT(t), []Target{tg}, "xterm", 80, 24)
				if err != nil {
					t.Fatal(kind, when, err)
				}
				c.Close()
				for _, q := range u.asked {
					if q.Kind == "auth" && !strings.HasPrefix(q.Fields[0].Label, "Verif") {
						n++
					}
				}
				return n
			}
			first := questions()
			if lock.Load() {
				t.Fatal(kind, when, "it was never locked")
			}
			want := 0
			if when == "after the answer" {
				want = first
			}
			if n := questions(); n != want {
				t.Error(kind, when, "questions:", n, "expected:", want)
			}
			if n := questions(); n != 0 {
				t.Error(kind, when, "not remembered without a lock", n)
			}
		}
	}
}
