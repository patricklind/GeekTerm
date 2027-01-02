package terminal

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestPromptNamesTheDevice(t *testing.T) {
	for line, want := range map[string]string{
		"sw1>": "sw1", "sw1#": "sw1", "sw1# ": "sw1", "sw1(config)#": "sw1", "sw1(config-if-range)#": "sw1", "cr1.example.net#": "cr1.example.net",
		"sw1(s1)(config)#":              "sw1",
		"RP/0/RSP0/CPU0:cr1#":           "cr1",
		"RP/0/RP0/CPU0:cr1(config-if)#": "cr1",
		"asa1/pri/act#":                 "asa1", "asa1/act(config)#": "asa1",
		"lab@mx1-re0>": "mx1-re0", "lab@mx1#": "mx1", "root@mx1:RE:0%": "mx1",
		"*A:sr1#": "sr1", "*A:sr1>config>router#": "sr1", "A:admin@sr1#": "sr1",
		"<hw1>": "hw1", "HRP_M<fw1>": "fw1", "RBM_P<fw1>": "fw1",
		"admin@fw1(active)>": "fw1", "admin@fw1#": "fw1",
		"fw1 #": "fw1", "fw1 (port1) #": "fw1", "fw1 $": "fw1",
		"[admin@rb1] >": "rb1", "[admin@Core Aarhus 1] >": "Core-Aarhus-1", "[admin@Core Aarhus 2] /ip address>": "Core-Aarhus-2", "[admin@rb1] <SAFE> >": "rb1", "[admin@Core Aarhus 1] <SAFE>": "Core-Aarhus-1", "[admin@Core Aarhus 1] /ip address<SAFE>": "Core-Aarhus-1", "[admin@a/b c] >": "", "[admin@rb1] /ip address>": "rb1",
		"lab@srv1:~$": "srv1", "[lab@srv1 ~]$": "srv1", "root@srv1:/etc#": "srv1", "(venv) lab@srv1:~/x$": "srv1", "lab@srv1 ~ %": "srv1",

		"": "", "bash-5.1$": "", "sh-4.2#": "", "$": "", "#": "", "mysql>": "", "sftp>": "", "sqlite>": "", "ftp>": "", ">>>": "", "grub>": "", "Select>": "",
		"root@3f2a9c0b1d4e:/#": "", "lab@10.0.0.1:~$": "", "10.0.0.1#": "", "localhost#": "",
		"[~hw1-GigabitEthernet0/0/1]": "", "[hw1]": "",
		"[guestshell@guestshell ~]$": "", "module-3#": "", "fex-101#": "", "virsh #": "",
		"Password:": "", "login:": "", "--More--": "", "Are you sure? [confirm]": "", "sw1#show run": "", "sw1#show run | include #": "",
		"Building configuration...": "", "Continue? (y/n)>": "", "50% done #": "", `C:\Users\lab>`: "", `PS C:\Users\lab>`: "",
		"!!!!!!!!": "", "Loading image from tftp ####": "", "*Mar  1 00:01:02: %SYS-5-CONFIG_I: by lab#": "",
	} {
		if got := new(called).read(line, 0); got != want {
			t.Errorf("%q gives %q, not %q", line, got, want)
		}
	}
}

func TestPromptOnTheWay(t *testing.T) {
	d := called{name: "srv1", user: true}
	if got := d.read("cr2>", 0); got != "" {
		t.Errorf("a program in a shell is taken for %q", got)
	}
	if got := d.read("cr2#", 0); got != "cr2" {
		t.Errorf("the next device gives %q", got)
	}
	d = called{name: "cr-aarhus-north-01"}
	if got := d.read("cr-aarhus-no(config)#", 0); got != "" {
		t.Errorf("a name that is cut gives %q", got)
	}
	if got := d.read("cr-odense-nor(config)#", 0); got != "cr-odense-nor" {
		t.Errorf("another name that is cut gives %q", got)
	}
	d = called{name: "cr1"}
	if got := d.read("Erasing #", 4) + d.read("Erasing #", 4); got != "" {
		t.Errorf("progress is taken for %q", got)
	}
	if got := d.read("fw1 #", 5) + d.read("fw1 #", 6); got != "fw1" {
		t.Errorf("a prompt with a space gives %q", got)
	}
}

func TestSquarePromptMustComeTwice(t *testing.T) {
	for line, want := range map[string]string{
		"[sw1]": "sw1", "[~sw1]": "sw1", "[*sw1-GigabitEthernet0/0/1]": "sw1", "[sw1-Vlanif10]": "sw1", "[sw-aarhus-ospf-1-area-0.0.0.0]": "sw-aarhus", "HRP_M[fw1-aaa]": "fw1", "[sw1-odd]": "sw1-odd",
		"[confirm]": "", "[OK]": "", "[yes]": "", "[10%]": "", "[12]": "", "[y/n]": "", "[lab@srv1]": "", "[ 1.5]": "",
	} {
		var d called
		if got := d.square(line, 1) + d.square(line, 1); got != "" {
			t.Errorf("%q once gives %q", line, got)
		}
		if got := squareView.ReplaceAllString(d.square(line, 2), ""); got != want {
			t.Errorf("%q gives %q, not %q", line, got, want)
		}
	}
	d := called{name: "sw1"}
	if got := d.square("[eth0]", 1) + d.square("[eth0]", 2); got != "" {
		t.Errorf("a known name is replaced with %q", got)
	}
}

func TestSquarePromptGivesWayToTheWholeName(t *testing.T) {
	t.Parallel()
	s := newStream()
	x := &term{s: s, ctx: s.ctx}
	for _, out := range []string{"\r\n[sw1]", "\r\n[sw1]", "\r\n[sw1-Vlanif10]", "\r\n<sw1>", "\r\n[sw1]"} {
		x.mu.Lock()
		x.out.see([]byte(out))
		x.seeDevice([]byte(out))
		x.mu.Unlock()
		time.Sleep(deviceQuiet + 100*time.Millisecond)
	}
	var got []string
	for len(s.out) > 0 {
		var ev event
		if err := json.Unmarshal((<-s.out)[1:], &ev); err != nil {
			t.Fatal(err)
		}
		got = append(got, ev.Text+"|"+ev.Raw)
	}
	if len(got) != 2 || got[0] != "sw1|sw1" || got[1] != "sw1|" {
		t.Errorf("told %v", got)
	}
}

func TestWholeScreenHasNoPrompt(t *testing.T) {
	var d called
	for _, x := range []struct {
		out  string
		full bool
	}{{"lab@srv1:~$ ", false}, {"\x1b[?1049h\x1b[2J", true}, {"cr2#", true}, {"\x1b[?10", true}, {"49l", false}, {"\x1b[?25l", false}, {"\x1b[?1049h", true}, {"\x1b", true}, {"[?47l", false}, {"\x1b[?1049h", true}, {"\x1bc", false}} {
		if d.screen([]byte(x.out)); d.full != x.full {
			t.Errorf("after %q the whole screen is taken: %v", x.out, d.full)
		}
	}
}

func TestDeviceIsToldOnceForEachName(t *testing.T) {
	t.Parallel()
	s := newStream()
	x := &term{s: s, ctx: s.ctx}
	show := func(out string) {
		x.mu.Lock()
		x.out.see([]byte(out))
		x.seeDevice([]byte(out))
		x.mu.Unlock()
		time.Sleep(deviceQuiet + 100*time.Millisecond)
	}
	for _, out := range []string{"\r\nc", "r1#", "\r\ncr1#", "\r\ncr2#", "\r\ncr1(config)#"} {
		show(out)
	}
	// What is typed is not a name, also when it is shown and looks like one.
	show("\r\n")
	x.mu.Lock()
	x.typed([]byte("Hunter2#"))
	x.mu.Unlock()
	show("Hunter2#")
	// Nor the last line of a paste, which is shown on a line that comes later.
	for _, paste := range [][]string{{"\rfirst\rHunter3#"}, {"\r", "first\r", "Hunter3#"}} {
		x.mu.Lock()
		for _, p := range paste {
			x.typed([]byte(p))
		}
		x.mu.Unlock()
		show("\r\nfirst\r\nHunter3#")
	}
	x.mu.Lock()
	x.typed([]byte("\r"))
	x.mu.Unlock()
	show("\r\ncr3#")
	var got []string
	for len(s.out) > 0 {
		var ev event
		if err := json.Unmarshal((<-s.out)[1:], &ev); err != nil || ev.Type != "device" {
			t.Fatalf("%v %v", ev, err)
		}
		got = append(got, ev.Text)
	}
	if strings.Join(got, " ") != "cr1 cr2 cr1 cr3" {
		t.Errorf("told %v", got)
	}
}

func TestPastedLinesAreNoDevice(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		name, paste string
		out         []string
		want        string
	}{
		{"the last line", "first\rHunter2#", []string{"first\r\nHunter2#"}, ""},
		{"a line in the middle, shown slowly", "first\rHunter2#\rlast\r", []string{"first\r\nHunter2#", "\r\nlast\r\n"}, ""},
		{"line ends of two characters", "first\r\nHunter2#", []string{"first\r\nHunter2#"}, ""},
		{"a line after the output of another", "echo test; cat\rHunter2#", []string{"echo test; cat\r\ntest\r\nHunter2#"}, ""},
		{"a line after much output, in a bracketed paste", "\x1b[200~Hunter2#\rx\x1b[201~", []string{"1\r\n2\r\n3\r\n4\r\nHunter2#", "\r\nx"}, ""},
		{"the real prompt, which was in the paste too", "cr2#show clock\r", []string{"cr2#show clock\r\n% Invalid\r\ncr2#", "\r\ncr2#"}, "cr2"},
		{"the prompt after the paste", "first\rsecond\r", []string{"first\r\nsecond\r\n", "cr2#"}, "cr2"},
		{"the prompt after Ctrl+U and one line", "\x15enable\r", []string{"enable\r\ncr2#"}, "cr2"},
		{"the prompt after one line", "enable\r", []string{"enable\r\ncr2#"}, "cr2"},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			s := newStream()
			y := &term{s: s, ctx: s.ctx}
			y.mu.Lock()
			y.typed([]byte(x.paste))
			y.mu.Unlock()
			for _, out := range x.out {
				y.mu.Lock()
				y.out.see([]byte(out))
				y.seeDevice([]byte(out))
				y.mu.Unlock()
				time.Sleep(deviceQuiet + 100*time.Millisecond)
			}
			got := ""
			for len(s.out) > 0 {
				var ev event
				if err := json.Unmarshal((<-s.out)[1:], &ev); err != nil {
					t.Fatal(err)
				}
				got += ev.Text
			}
			if got != x.want {
				t.Errorf("told %q, not %q", got, x.want)
			}
		})
	}
}

func TestPasteInAWholeScreenHidesNoLaterPrompt(t *testing.T) {
	x := &term{}
	x.device.full = true
	x.typed([]byte("a\rb\rc\rd\r"))
	if x.device.typed != 1 {
		t.Errorf("lines up to %d are not read", x.device.typed)
	}
}

func TestUnfinishedCommandInADatabaseIsNoDevice(t *testing.T) {
	d := &called{name: "db1", user: true}
	for i, line := range []string{"postgres=#", "postgres-#", "sales-#", "sales->", "sales(#", "sales'#"} {
		if got := d.read(line, i); got != "" {
			t.Errorf("%q is %q", line, got)
		}
	}
	if got := d.read("sw-1#", 9); got != "sw-1" {
		t.Error(got)
	}
}
