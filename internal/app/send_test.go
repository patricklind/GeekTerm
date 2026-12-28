package app

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

// A change goes to a simulated switch over a real connection and terminal.
func TestSendChange(t *testing.T) {
	keyring.MockInit()
	ctx, cancel := context.WithCancel(context.Background())
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	defer cancel()
	s := NewConfigService(c)
	told := make(chan Change, 100)
	s.told = func(x Change) { told <- x }
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var mu sync.Mutex
	var got []string
	serve := func(n net.Conn) {
		prompt, vlans := "sw1#", "vlan 10\r\n"
		fmt.Fprint(n, "\r\n"+prompt)
		for r := bufio.NewReader(n); ; {
			cmd, err := r.ReadString('\r')
			if err != nil {
				return
			}
			fmt.Fprint(n, strings.TrimSuffix(cmd, "\r")+"\r\n")
			cmd = strings.TrimSpace(cmd)
			mu.Lock()
			got = append(got, cmd)
			mu.Unlock()
			switch {
			case cmd == "show version":
				fmt.Fprint(n, "Cisco IOS Software, Version 15.2\r\n")
			case cmd == "show running-config":
				fmt.Fprint(n, "hostname sw1\r\n"+vlans+"end\r\n")
			case cmd == "configure terminal":
				fmt.Fprint(n, "Enter configuration commands, one per line.  End with CNTL/Z.\r\n")
				prompt = "sw1(config)#"
			case cmd == "end":
				prompt = "sw1#"
			case cmd == "write memory":
				fmt.Fprint(n, "Building configuration...\r\n[OK]\r\n")
			case strings.HasPrefix(cmd, "vlan ") && cmd != "vlan 9999":
				vlans, prompt = vlans+cmd+"\r\n", "sw1(config-vlan)#"
			default:
				fmt.Fprint(n, "      ^\r\n% Invalid input detected at '^' marker.\r\n\r\n")
			}
			fmt.Fprint(n, prompt)
		}
	}
	go func() {
		for {
			n, err := l.Accept()
			if err != nil {
				return
			}
			go serve(n)
		}
	}()
	port := l.Addr().(*net.TCPAddr).Port
	x := &sessions.Session{Name: "sw1", Protocol: sessions.ProtocolTCP, Host: "127.0.0.1", Settings: sessions.Settings{Port: &port, AllowPlaintext: true}}
	if err := c.Sessions.Save(ctx, x); err != nil {
		t.Fatal(err)
	}
	connect := func() string {
		w := &tube{ctx: ctx, in: make(chan []byte, 10), term: make(chan string, 1)}
		open, _ := json.Marshal(map[string]any{"type": "open", "sessionId": x.ID, "cols": 80, "rows": 24})
		w.in <- append([]byte{1}, open...)
		go c.Engine.Serve(w)
		return <-w.term
	}
	term := connect()
	free := func() {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if tap, err := c.Engine.Attach(ctx, term); err == nil {
				tap.Close()
				return
			}
		}
		t.Fatal("it did not end")
	}
	free()
	if p := s.PlanChange(ctx, []string{term, "gone"}, "vlan 20"); p[0].Error == "" || p[1].Error == "" {
		t.Errorf("unknown equipment: %+v", p)
	}
	time.Sleep(200 * time.Millisecond)
	s.Take([]string{term})
	time.Sleep(100 * time.Millisecond)
	free()
	if p := s.PlanChange(ctx, []string{term}, "vlan 20\n"); p[0].Error != "" || p[0].Plan.Kind != "ios" || p[0].Prompt != "sw1#" {
		t.Fatalf("%+v", p)
	}
	if f := s.SendChange(ctx, []ChangeTo{{term, "ios", "sw1#"}}, "no vlan 10", false, false); f[term] == "" {
		t.Error("a risky line was sent without permission")
	}
	prompt := "sw1#"
	send := func(kind, text string, keep bool) Change {
		t.Helper()
		if f := s.SendChange(ctx, []ChangeTo{{term, kind, prompt}}, text, keep, true); len(f) > 0 {
			t.Fatal(f)
		}
		for {
			select {
			case e := <-told:
				if e.State != "running" {
					free()
					return e
				}
			case <-time.After(30 * time.Second):
				t.Fatal("it did not end")
			}
		}
	}
	if e := send("eos", "vlan 5", false); e.State != "failed" || e.Before != nil {
		t.Errorf("another kind: %+v", e)
	}
	prompt = "sw2#"
	if e := send("ios", "vlan 5", false); e.State != "failed" || e.Before != nil || e.Name != "sw1" {
		t.Errorf("another device: %+v", e)
	}
	prompt = "sw1#"
	e := send("ios", "vlan 20\nvlan 30", true)
	if e.State != "done" || e.Lines != 2 || e.Same || e.Before == nil || e.After == nil {
		t.Fatalf("%+v", e)
	}
	if d, err := s.Compare(ctx, e.Before.ID, e.After.ID); err != nil || d.Added != 2 || d.Removed != 0 {
		t.Error(d, err)
	}
	if e := send("ios", "vlan 40\nvlan 9999\nvlan 50", true); e.State != "failed" || e.Lines != 1 || e.After == nil || e.Same || !strings.Contains(e.Error, "refused at line 2") {
		t.Errorf("%+v", e)
	}
	// They are taken one at a time, and the rest are left alone after a mistake.
	other := connect()
	time.Sleep(300 * time.Millisecond)
	if p := s.PlanChange(ctx, []string{term, other}, "vlan 60"); p[0].Error != "" || !strings.Contains(p[1].Error, "only sent to once") {
		t.Errorf("%+v", p)
	}
	both := func(text string) map[string]Change {
		t.Helper()
		ends := map[string]Change{}
		if f := s.SendChange(ctx, []ChangeTo{{term, "ios", "sw1#"}, {other, "ios", "sw1#"}}, text, false, true); len(f) > 0 {
			t.Fatal(f)
		}
		for len(ends) < 2 {
			select {
			case e := <-told:
				if e.State != "running" {
					ends[e.Term] = e
				} else if e.Term == other && e.Step != "waiting" && ends[term].State != "done" {
					t.Errorf("the second began before the first was done: %+v", e)
				}
			case <-time.After(30 * time.Second):
				t.Fatal("it did not end")
			}
		}
		free()
		return ends
	}
	if e := both("vlan 60"); e[term].State != "done" || e[other].State != "done" {
		t.Errorf("%+v", e)
	}
	if e := both("vlan 70\nvlan 9999"); e[term].State != "failed" || e[other].State != "failed" || e[other].Before != nil || !strings.Contains(e[other].Error, "nothing was sent here") {
		t.Errorf("%+v", e)
	}
	mu.Lock()
	all := strings.Join(got, "|")
	mu.Unlock()
	if strings.Count(all, "vlan 70") != 1 || strings.Contains(all, "vlan 50") || strings.Contains(all, "vlan 5|") || strings.Contains(all, "no vlan") || strings.Count(all, "write memory") != 1 || !strings.Contains(all, "|configure terminal|vlan 20|vlan 30|end|write memory|show running-config") {
		t.Error(all)
	}
	var audit string
	rows, _ := c.DB.QueryContext(ctx, "SELECT detail FROM audit_events")
	for rows.Next() {
		var d string
		rows.Scan(&d)
		audit += d
	}
	rows.Close()
	if strings.Contains(audit, "vlan") {
		t.Error("the text is in the audit log")
	}
}
