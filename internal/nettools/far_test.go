package nettools

import (
	"context"
	"crypto/ed25519"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
)

func TestFarCommands(t *testing.T) {
	for _, x := range []struct {
		server, tool, host string
		p                  Probe
		want               string
	}{
		{"SSH-2.0-OpenSSH_10.0", "ping", " 10.0.0.1 ", Probe{Count: 5}, "ping -c 5 10.0.0.1"},
		{"SSH-2.0-OpenSSH_10.0", "ping", "[2001:db8::1]", Probe{Size: 1400}, "ping -c 3600 -s 1400 2001:db8::1"},
		{"SSH-2.0-OpenSSH_for_Windows_9.5", "ping", "sw_1.example", Probe{Count: 5, Size: 100}, "ping -n 5 -l 100 sw_1.example"},
		{"SSH-2.0-OpenSSH_for_Windows_9.5", "trace", "sw1", Probe{}, "tracert -d sw1"},
		{"x", "trace", "sw1", Probe{}, "traceroute -n sw1|tracepath -n sw1"},
	} {
		if got, err := farCommands(x.server, x.tool, x.host, x.p); err != nil || strings.Join(got, "|") != x.want {
			t.Errorf("%+v: %q %v", x, got, err)
		}
	}
	for _, h := range []string{"", "-f", "a;reboot", "a b", "$(id)", "`id`", "a|b", "a&b", "a\nb", "a>b", "a'b", `a"b`, `a\b`, "a%b", "~", "*", "ø", strings.Repeat("a", 300)} {
		if got, err := farCommands("x", "ping", h, Probe{}); err == nil {
			t.Errorf("%q gave %q", h, got)
		}
	}
	for _, p := range []Probe{{Count: -1}, {Count: 10001}, {Size: 65001}, {Whole: true}} {
		if _, err := farCommands("x", "ping", "a", p); err == nil {
			t.Errorf("%+v", p)
		}
	}
}

func TestFar(t *testing.T) {
	gone := make(chan bool, 1)
	srv := testssh.Start(t, testssh.Options{Password: "pw", Exec: func(cmd string, c ssh.Channel) uint32 {
		switch cmd {
		case "ping -c 2 sw1":
			io.WriteString(c, "64 bytes from sw1\r\n\x1b[31m2 received\r\n")
			return 1 // as when nothing answers
		case "traceroute -n sw1":
			io.WriteString(c, "sh: traceroute: not found\r\n")
			return 127
		case "tracepath -n sw1":
			io.WriteString(c, " 1: 10.0.0.1\r\n")
			return 0
		case "ping -c 3600 sw1":
			io.WriteString(c, "one\r\n")
			io.Copy(io.Discard, c)
			gone <- true
			return 0
		}
		return 127
	}})
	cl, err := ssh.Dial("tcp", srv.Addr, &ssh.ClientConfig{User: "a", Auth: []ssh.AuthMethod{ssh.Password("pw")}, HostKeyCallback: ssh.FixedHostKey(srv.Key.PublicKey())})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	run := func(ctx context.Context, tool, host string, p Probe, each func(string)) (string, error) {
		var got []string
		err := Far(ctx, cl, tool, host, p, func(s string) { got = append(got, s); each(s) })
		return strings.Join(got, "|"), err
	}
	all := func(string) {}
	if got, err := run(t.Context(), "ping", "sw1", Probe{Count: 2}, all); err != nil || got != "$ ping -c 2 sw1|64 bytes from sw1|[31m2 received" {
		t.Error(got, err)
	}
	if got, err := run(t.Context(), "trace", "sw1", Probe{}, all); err != nil || !strings.HasSuffix(got, "$ tracepath -n sw1| 1: 10.0.0.1") {
		t.Error(got, err)
	}
	if _, err := run(t.Context(), "trace", "sw2", Probe{}, all); err == nil {
		t.Error("no program, and no word of it")
	}
	ctx, stop := context.WithCancel(t.Context())
	if got, err := run(ctx, "ping", "sw1", Probe{}, func(s string) {
		if s == "one" {
			stop()
		}
	}); err != nil || got != "$ ping -c 3600 sw1|one" {
		t.Error(got, err)
	}
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Error("the program on the server was not ended")
	}
}

// A server that never answers must not keep the tool from being stopped.
func TestFarStopsWhileOpening(t *testing.T) {
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	asked, closed := make(chan ssh.NewChannel, 1), make(chan bool, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		conf := &ssh.ServerConfig{NoClientAuth: true}
		conf.AddHostKey(signer)
		_, channels, requests, err := ssh.NewServerConn(c, conf)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(requests)
		for n := range channels {
			asked <- n
		}
	}()
	cl, err := ssh.Dial("tcp", l.Addr().String(), &ssh.ClientConfig{User: "a", HostKeyCallback: ssh.FixedHostKey(signer.PublicKey())})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Far(ctx, cl, "ping", "sw1", Probe{}, func(string) {}) }()
	n := <-asked
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it waited for the server")
	}
	// The session that comes too late is closed, and the connection is not.
	ch, requests, err := n.Accept()
	if err != nil {
		t.Fatal(err)
	}
	go ssh.DiscardRequests(requests)
	go func() { io.Copy(io.Discard, ch); closed <- true }()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Error("the late session was left open")
	}
	if _, _, err := cl.SendRequest("still there", true, nil); err != nil {
		t.Error("the connection of the terminal was closed:", err)
	}
}
