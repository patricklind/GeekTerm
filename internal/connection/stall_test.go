package connection

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/security"
	"github.com/geekterm/geekterm/internal/testssh"
)

// The device prints a lot, with a command in it, before it reads any more.
func TestTelnetNegotiatesDuringALargeWrite(t *testing.T) {
	cmd := true
	{
		tg := listen(t, func(c net.Conn) {
			c.SetDeadline(time.Time{})
			io.ReadFull(c, make([]byte, 1))
			time.Sleep(300 * time.Millisecond)
			if cmd {
				c.Write([]byte{iac, do, 39})
			}
			c.Write(make([]byte, 16<<20))
			io.Copy(io.Discard, c)
		})
		c, err := (&Dialer{UI: &ui{}}).Plain(context.Background(), nil, tg, Telnet, "xterm", 80, 24)
		if err != nil {
			t.Fatal(err)
		}
		c.(*plainConn).them[optEcho] = true
		go io.Copy(io.Discard, c)
		done := make(chan error, 1)
		go func() { _, err := c.Write(make([]byte, 8<<20)); done <- err }()
		select {
		case err := <-done:
			t.Logf("cmd=%v write finished %v", cmd, err)
		case <-time.After(15 * time.Second):
			t.Errorf("cmd=%v DEADLOCK after 15s", cmd)
		}
		if cmd {
			r := make(chan bool)
			go func() { c.Resize(90, 30); close(r) }()
			select {
			case <-r:
			case <-time.After(2 * time.Second):
				t.Error("Resize blocked")
			}
		}
		c.Close()
	}
}

type stall struct {
	mu   sync.Mutex
	on   bool
	cond *sync.Cond
}

func (s *stall) wait() {
	s.mu.Lock()
	for s.on {
		s.cond.Wait()
	}
	s.mu.Unlock()
}
func (s *stall) set(v bool) { s.mu.Lock(); s.on = v; s.cond.Broadcast(); s.mu.Unlock() }

func stallingProxy(t *testing.T, to string, s *stall) Target {
	return listen(t, func(c net.Conn) {
		c.SetDeadline(time.Time{})
		o, err := net.Dial("tcp", to)
		if err != nil {
			return
		}
		defer o.Close()
		cp := func(a, b net.Conn) {
			buf := make([]byte, 4096)
			for {
				s.wait()
				n, err := a.Read(buf)
				s.wait()
				if n > 0 {
					b.Write(buf[:n])
				}
				if err != nil {
					a.Close()
					b.Close()
					return
				}
			}
		}
		go cp(o, c)
		cp(c, o)
	})
}
func passwordDialer(t *testing.T) *Dialer {
	u := &ui{reply: func(q Question) Answer {
		if q.Kind == "auth" {
			return Answer{OK: true, Values: []string{"pw"}}
		}
		return Answer{OK: true}
	}}
	return &Dialer{UI: u, NoDefaultKeys: true, HostKeys: &security.HostKeys{Path: t.TempDir() + "/kh"}}
}

func TestCloseThroughAStalledJumpHost(t *testing.T) {
	st := &stall{}
	st.cond = sync.NewCond(&st.mu)
	tg := listen(t, func(c net.Conn) { c.SetDeadline(time.Time{}); c.Write([]byte("login: ")); io.Copy(io.Discard, c) })
	srv := testssh.Start(t, testssh.Options{Password: "pw"})
	j := stallingProxy(t, srv.Addr, st)
	j.Username = "admin"
	c, err := passwordDialer(t).Plain(context.Background(), []Target{j}, tg, Telnet, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "login: ")
	c.(*plainConn).them[optEcho] = true
	st.set(true)
	go c.Write(make([]byte, 8<<20))
	time.Sleep(time.Second)
	done, rd := make(chan bool), make(chan bool)
	go func() { c.Close(); close(done) }()
	go func() { c.Read(make([]byte, 1)); close(rd) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Error("Close blocked 3s")
	}
	select {
	case <-rd:
	case <-time.After(time.Second):
		t.Error("Read still blocked after Close")
	}
	st.set(false)
}

func TestCancelThroughAStalledJumpHost(t *testing.T) {
	for _, test := range []string{"cancel", "timeout"} {
		t.Run(test, func(t *testing.T) { stalledJump(t, test) })
	}
}

func stalledJump(t *testing.T, test string) {
	st := &stall{}
	st.cond = sync.NewCond(&st.mu)
	reached := make(chan bool, 1)
	mute := listen(t, func(c net.Conn) { c.SetDeadline(time.Time{}); reached <- true; io.Copy(io.Discard, c) })
	mute.Username = "x"
	mute.TimeoutSec = 2
	srv := testssh.Start(t, testssh.Options{Password: "pw"})
	j := stallingProxy(t, srv.Addr, st)
	j.Username = "admin"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := passwordDialer(t).SSH(ctx, []Target{j, mute}, "xterm", 80, 24); done <- err }()
	<-reached
	time.Sleep(300 * time.Millisecond)
	st.set(true)
	if test == "cancel" {
		cancel()
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error(test + " ignored")
	}
	st.set(false)
}

func TestLostJumpHostIsReported(t *testing.T) {
	tg := listen(t, func(c net.Conn) { c.Write([]byte("login: ")); io.Copy(io.Discard, c) })
	srv := testssh.Start(t, testssh.Options{Password: "pw"})
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	var side net.Conn
	got := make(chan bool)
	go func() {
		a, _ := l.Accept()
		side = a
		o, _ := net.Dial("tcp", srv.Addr)
		go io.Copy(o, a)
		close(got)
		io.Copy(a, o)
	}()
	j := Target{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Username: "admin", TimeoutSec: 5}
	c, err := passwordDialer(t).Plain(context.Background(), []Target{j}, tg, Telnet, "xterm", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "login: ")
	<-got
	side.(*net.TCPConn).SetLinger(0)
	side.Close()
	_, err = c.Read(make([]byte, 1))
	if s := c.Wait(); s != "connection lost" {
		t.Fatal(err, s)
	}
	c.Close()
}

// The jump host stops after the login to the last server, which itself takes
// the login and then never answers.
func TestJumpHostStallsBeforeTheTerminal(t *testing.T) {
	st := &stall{}
	st.cond = sync.NewCond(&st.mu)
	defer st.set(false)
	jump := testssh.Start(t, testssh.Options{Password: "pw"})
	mute := testssh.Start(t, testssh.Options{Password: "pw", Mute: true})
	j := stallingProxy(t, jump.Addr, st)
	j.Username = "admin"
	last := Target{Host: mute.Host, Port: mute.Port, Username: "admin", TimeoutSec: 2}
	d := passwordDialer(t)
	up := make(chan bool, 2)
	d.Audit = func(kind, _ string) {
		if kind == "ssh.connected" {
			up <- true
		}
	}
	done := make(chan error, 1)
	go func() { _, err := d.SSH(t.Context(), []Target{j, last}, "xterm", 80, 24); done <- err }()
	<-up
	<-up
	st.set(true)
	select {
	case err := <-done:
		if !errors.Is(err, errTimeout) {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Error("the time limit was ignored")
	}
}
