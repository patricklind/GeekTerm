package terminal

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

// recordOn types on a made-up switch, one text at a time, and gives the script.
func recordOn(t *testing.T, talk func(net.Conn), typed ...string) string {
	t.Helper()
	c, p := attachTo(t, talk)
	id := ""
	p.t.e.mu.Lock()
	id = p.t.id
	p.t.e.mu.Unlock()
	p.Close()
	time.Sleep(150 * time.Millisecond)
	if err := p.t.e.Record(id); err != nil {
		t.Fatal(err)
	}
	if err := p.t.e.Record(id); err == nil {
		t.Error("recorded twice")
	}
	for _, s := range typed {
		c.in <- append([]byte{frameData}, s...)
		time.Sleep(200 * time.Millisecond)
	}
	s, err := p.t.e.StopRecording(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.t.e.StopRecording(id); err == nil {
		t.Error("stopped twice")
	}
	return s
}

func TestRecord(t *testing.T) {
	t.Parallel()
	prompt, ask := "sw1>", ""
	dev := func(c net.Conn) {
		echoes(prompt, 0, &heard{}, func(cmd string) string {
			was := ask
			ask = ""
			switch {
			case was == "password":
				prompt = "sw1#"
			case cmd == "enable":
				ask = "password"
				return "\r\nPassword: "
			case cmd == "copy run start":
				ask = "name"
				return "\r\nDestination filename [startup-config]? "
			case cmd == "conf t":
				prompt = "sw1(config)#"
			case cmd == "end":
				prompt = "sw1#"
			case strings.HasPrefix(cmd, "show"):
				return "\r\nsome output\r\nwith # lines\r\n" + prompt
			}
			return "\r\n" + prompt
		})(c)
	}
	got := recordOn(t, dev, "enable\r", "hunter2", "\r", "show ver", "sion\r", "\r", "conf t\r", "hostname sw1\rvlan 30\rend\r", "copy run start\r", "\r", "\x03")
	want := doer + `send("enable\n")
send_password()
print(run("show version"))
do("conf t")
do("hostname sw1")
do("vlan 30")
do("end")
send("copy run start\n")
if wait("Destination filename [startup-config]?") == None:
    fail("no question: Destination filename [startup-config]?")
send("\n")
send("\x03")
`
	if got != want {
		t.Errorf("%s", got)
	}
}

// What the equipment does not repeat is not kept, whatever it asks.
func TestRecordHidden(t *testing.T) {
	t.Parallel()
	got := recordOn(t, func(c net.Conn) {
		fmt.Fprint(c, "\r\nCode word? ")
		b := make([]byte, 100)
		for {
			if _, err := c.Read(b); err != nil {
				return
			}
			fmt.Fprint(c, "\r\n1\r\n2\r\n3\r\n4\r\n5\r\n6\r\nsw1#")
		}
	}, "hunter2\r")
	if strings.Contains(got, "hunter2") || !strings.Contains(got, "could not be read") {
		t.Errorf("%q", got)
	}
}

// A password that is typed before its question comes is shown by the terminal,
// but must not be taken for a command or an answer.
func TestRecordEarlyPassword(t *testing.T) {
	t.Parallel()
	slow := func(c net.Conn) {
		fmt.Fprint(c, "\r\nbob@box$ ")
		b := make([]byte, 1)
		for n := 0; ; {
			if _, err := c.Read(b); err != nil {
				return
			}
			if b[0] == '\r' {
				if fmt.Fprint(c, "\r\n"); n > 0 {
					fmt.Fprint(c, "Password: \r\nroot@box# ")
				}
				n++
				continue
			}
			c.Write(b)
		}
	}
	for _, typed := range [][]string{{"su\r", "hunter2\r"}, {"su\rhunter2\r"}, {"su\rTr0ub#hunter2\r"}, {"su\rbob@box$hunter2\r"}} {
		if got := recordOn(t, slow, typed...); strings.Contains(got, "hunter2") || !strings.Contains(got, `"su`) {
			t.Errorf("%q: %q", typed, got)
		}
	}
}

func TestRecordNameWithSecret(t *testing.T) {
	t.Parallel()
	got := recordOn(t, echoes("token-sw1#", 0, &heard{}, func(string) string { return "\r\ntoken-sw1#" }), "conf t\r", "vlan 3\r")
	if got != doer+"do(\"conf t\")\ndo(\"vlan 3\")\n" {
		t.Errorf("%q", got)
	}
}

// A command must not become the answer to a question.
func TestAtPrompt(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]bool{"sw1#": true, "sw1(config-if)#": true, "<HUAWEI>": true, "[~HUAWEI]": true, "[admin@MikroTik] >": true, "FGT-1 (global) #": true, "user@mx1>": true, "A:pe1#": true, "bob@box:~$": true,
		"Destination filename [startup-config]?": false, "Proceed with reload? [confirm]": false, "--More--": false, "[y/n]": false, "Continue (yes/no)>": false, "": false} {
		if isPrompt(s) != want {
			t.Errorf("%q: %v", s, !want)
		}
	}
	h := &heard{}
	_, p := attachTo(t, echoes("Destination filename [startup-config]? ", 0, h, func(string) string { return "" }))
	if err := p.AtPrompt(); err == nil || h.String() != "" {
		t.Error(err, h)
	}
}

func TestAnyPrompt(t *testing.T) {
	for s, want := range map[string]string{
		"*A:sr1>config>router# no shutdown": "*A:sr1>config>router#", "[admin@R1] /ip/address> add a=2": "[admin@R1] /ip/address>", "FGT (interface) # edit x": "FGT (interface) #",
		"sw1#show run | inc a > b": "sw1#", "sw1>show ip": "sw1>", "[~HUAWEI-GE1/0/1]undo shutdown": "[~HUAWEI-GE1/0/1]", "<H3C>display x": "<H3C>", "RP/0/RP0/CPU0:r1(config)#commit": "RP/0/RP0/CPU0:r1(config)#", "bob@mx1> show x": "bob@mx1>",
	} {
		if got := anyPrompt.FindString(s); got != want {
			t.Errorf("%q: %q", s, got)
		}
	}
	if stem("*A:sr1>config#") != "sr1" || stem("bob@box:~$") != "bob@box" || stem("[admin@R1] /ip>") != "admin@R1" {
		t.Error("names")
	}
}

// Ctrl+Z, and a key that is the whole answer.
func TestRecordKeys(t *testing.T) {
	t.Parallel()
	got := recordOn(t, func(c net.Conn) {
		prompt, ask := "sw1(config)#", false
		fmt.Fprint(c, "\r\n"+prompt)
		b, line := make([]byte, 1), ""
		for {
			if _, err := c.Read(b); err != nil {
				return
			}
			switch {
			case ask:
				ask = false
				fmt.Fprint(c, string(b)+"\r\n"+prompt)
			case b[0] == 26:
				prompt = "sw1#"
				fmt.Fprint(c, "^Z\r\n"+prompt)
			case b[0] == '\r':
				if ask = line == "reload"; ask {
					fmt.Fprint(c, "\r\nProceed? (y/n)")
				} else {
					fmt.Fprint(c, "\r\n"+prompt)
				}
				line = ""
			default:
				line += string(b)
				c.Write(b)
			}
		}
	}, "shutdown\r", "\x1a", "write memory\r", "reload\r", "y", "clear x\r")
	want := doer + `do("shutdown")
send("\x1a")
do("write memory")
send("reload\n")
if wait("Proceed? (y/n)") == None:
    fail("no question: Proceed? (y/n)")
send("y")
do("clear x")
`
	if got != want {
		t.Errorf("%s", got)
	}
}

// Some switches place the cursor for each line.
func TestPlacedLines(t *testing.T) {
	if got := Render([]byte("vlan 1\x1bE-- MORE --, next page: Space\x1b[24;1H\x1b[2K\x1b[24;1H   untagged 1\r\nx")); got != "vlan 1\n   untagged 1\nx" {
		t.Errorf("%q", got)
	}
}
