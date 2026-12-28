package configs

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPrepare(t *testing.T) {
	p, err := Prepare("ios", "", "conf t\r\n!\r\ninterface Gi1\r\n\tshutdown\r\n description a\r\n!\r\nend\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Lines, []string{"interface Gi1", " shutdown", " description a"}) || p.Before[0] != "configure terminal" || p.After[0] != "end" || p.Whole || p.Save != "write memory" ||
		len(p.Risks) != 1 || p.Risks[0] != (Risk{1, "cut"}) {
		t.Errorf("%+v", p)
	}
	if p, err := Prepare("junos", "", "configure\nset system host-name \"a b\"\ndelete vlans x\ncommit\n"); err != nil || len(p.Lines) != 2 || !p.Whole || !slices.Equal(p.After, []string{"top", "commit", "exit configuration-mode"}) || p.Risks[0] != (Risk{1, "lose"}) {
		t.Errorf("%+v %v", p, err)
	}
	for _, x := range [][2]string{
		{"", "a"}, {"nobody", "a"}, {"sros", "admin save"}, {"sros", "router\nexit all\nvprn 1"}, {"vrp", "vlan 1\ncommit\nvlan 2"}, {"vrp", "clear configuration candidate"}, {"panos", "set a"}, {"ios", "\n!\n"}, {"ios", "end"}, {"ios", "vlan 1\nend\nwrite memory"}, {"ios", "vlan 1\nend\nvlan 2"}, {"junos", "set a\ncomm"}, {"junos", "roll 0"}, {"iosxr", "do reload"}, {"iosxr", "hostname a\ncommi"}, {"comware", "vlan 1\nsave force"}, {"ios", "banner motd ^C\nhello"}, {"ios", "banner motd ^C\nhel^lo\n^C"}, {"ios", "banner motd #\nport #1\nreload\n#"}, {"ios", "banner motd #\nhi\n# reload"}, {"ios", "banner motd hi\nthere"}, {"ios", "banner motd ^C\nwhat?\n^C"}, {"asa", "banner motd a\x03"}, {"ios", "description what?"},
		{"ios", "a\x1bb"}, {"ios", "a\x03"}, {"ios", strings.Repeat("a", 2000)}, {"ios", strings.Repeat("a\n", 6000)}, {"eos", "banner motd\nx"}, {"eos", "banner motd hello"},
		{"junos", "set a\ncommit\nset b"}, {"junos", "set a \"b\nc\""}, {"junos", "run request system reboot"}, {"iosxr", "commit\nhostname a\ncommit\nhostname b"},
		{"fortios", "config system global\nset hostname a"}, {"fortios", "end"}, {"fortios", "config a\nend\nexit"}, {"routeros", "/ip address add \\\naddress=1"}, {"routeros", "/quit"},
	} {
		if p, err := Prepare(x[0], "", x[1]); err == nil {
			t.Errorf("%s %q: %+v", x[0], x[1], p)
		}
	}
	for _, x := range [][2]string{{"ios", "banner motd ^Chello^C"}, {"ios", "banner motd #hello#"}, {"ios", "description 24\" screen"}, {"asa", "banner motd hello"}, {"eos", "no banner motd"}, {"fortios", "config a\nedit \"x\"\nset b \"c \\\" d\"\nnext\nend"}} {
		if _, err := Prepare(x[0], "", x[1]); err != nil {
			t.Errorf("%s %q: %v", x[0], x[1], err)
		}
	}
	for l, why := range map[string]string{"reload": "lose", "do reload in 5": "lose", "no vlan 10": "lose", "write erase": "lose", "default interface Gi1": "lose", "ip address 10.0.0.1 255.0.0.0": "cut", "no ip route 0.0.0.0 0.0.0.0 10.0.0.1": "lose",
		"switchport trunk allowed vlan 10": "cut", "switchport trunk allowed vlan add 10": "", "description shutdown soon": "", "switchport access vlan 10": "", "no shutdown": "", "name reload": ""} {
		p, err := Prepare("ios", "", l)
		if err != nil {
			t.Fatal(l, err)
		}
		if got := append(p.Risks, Risk{})[0].Why; got != why {
			t.Errorf("%q: %q, want %q", l, got, why)
		}
	}
}

func testCertificate(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "geekterm-test"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})))
}

func TestCertificateImport(t *testing.T) {
	text := "crypto pki import trustpoint certificate\n" + testCertificate(t)
	p, err := Prepare("ios", "sw#", text)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.texts) != 1 || p.texts[0] != len(p.Lines) || p.Lines[len(p.Lines)-1] != "quit" || !slices.Equal(p.Risks, []Risk{{0, "certificate"}}) {
		t.Fatalf("unsafe or incomplete certificate plan: %+v", p)
	}
	for _, bad := range []string{
		"crypto pki import trustpoint certificate\n-----BEGIN CERTIFICATE-----\nnot base64\n-----END CERTIFICATE-----",
		"crypto pki import trustpoint certificate\n-----BEGIN CERTIFICATE-----\nmissing end",
		"crypto pki authenticate trustpoint\n-----BEGIN CERTIFICATE-----\nnot sent\n-----END CERTIFICATE-----",
	} {
		if p, err := Prepare("ios", "sw#", bad); err == nil {
			t.Errorf("accepted unsafe or incomplete text: %+v", p)
		}
	}
}

// box is simulated equipment. Its prompt follows from where it stands.
type box struct {
	prompt string
	run    func(b *box, cmd string) (string, error)
	got    []string
	denies string // what it says to a banner that it does not take
}

func (b *box) Prompt() string { return b.prompt }
func (b *box) Run(cmd string, _ time.Duration) (string, error) {
	b.got = append(b.got, strings.TrimSpace(cmd))
	return b.run(b, strings.TrimSpace(cmd))
}

func (b *box) Text(lines []string, _ time.Duration) (string, bool, error) {
	if b.denies != "" {
		b.got = append(b.got, lines[0])
		return strings.TrimPrefix(b.denies, "-"), false, nil
	}
	b.got = append(b.got, "text:"+strings.Join(lines, "/"))
	return "", true, nil
}

func cisco(b *box, cmd string) (string, error) {
	switch {
	case cmd == "configure terminal":
		b.prompt = "sw(config)#"
	case cmd == "end", cmd == "exit" && b.prompt == "sw(config)#":
		b.prompt = "sw#"
	case cmd == "exit":
		b.prompt = "sw(config)#"
	case strings.HasPrefix(cmd, "interface"):
		b.prompt = "sw(config-if)#"
	case cmd == "wrong":
		return "        ^\n% Invalid input detected at '^' marker.\n", nil
	case cmd == "portfast":
		return "%Warning: portfast should only be enabled on ports\n connected to a single host.\n", nil
	case cmd == "asks":
		return "", errors.New("the prompt did not come back")
	}
	return "", nil
}

func TestSend(t *testing.T) {
	type want struct {
		lines        int
		undone, asks bool
		err          string
		got          string
	}
	junos := func(commit string) func(b *box, cmd string) (string, error) {
		return func(b *box, cmd string) (string, error) {
			switch cmd {
			case "configure exclusive":
				b.prompt = "u@r#"
				return "Entering configuration mode\n\n[edit]", nil
			case "exit configuration-mode":
				b.prompt = "u@r>"
			case "commit":
				return commit, nil
			case "set wrong":
				return "       ^\nsyntax error.\n\n[edit]", nil
			}
			return "\n[edit]", nil
		}
	}
	forti := func(b *box, cmd string) (string, error) {
		word, _, _ := strings.Cut(cmd, " ")
		switch word {
		case "config":
			b.prompt = "fw (x) #"
		case "end", "abort":
			b.prompt = "fw #"
		case "wrong":
			return "command parse error before 'wrong'\nCommand fail. Return code -61", nil
		}
		return "", nil
	}
	huawei := func(commit string) func(b *box, cmd string) (string, error) {
		return func(b *box, cmd string) (string, error) {
			switch cmd {
			case "system-view":
				b.prompt = "[~h]"
			case "commit":
				if commit == "" {
					b.prompt = "[~h-vlan10]"
				}
				return commit, nil
			case "clear configuration candidate":
				b.prompt = "[~h]"
			case "return":
				b.prompt = "<h>"
			case "wrong":
				return "           ^\nError: Unrecognized command found at '^' position.", nil
			default:
				b.prompt = "[*h-vlan10]"
			}
			return "", nil
		}
	}
	nokia := func(commit string) func(b *box, cmd string) (string, error) {
		at := "\n[/]"
		return func(_ *box, cmd string) (string, error) {
			out := ""
			switch cmd {
			case "edit-config exclusive":
				at, out = "\n(ex)[/]", "INFO: CLI #2060: Entering exclusive configuration mode\nINFO: CLI #2061: Uncommitted changes are discarded on configuration mode exit\n"
			case "/configure":
				at = "\n(ex)[/configure]"
			case "exit all":
				at = strings.Replace(at, "/configure", "/", 1)
			case "discard":
				at = "\n(ex)[/]"
			case "commit":
				if out = commit; out == "" {
					at = "\n(ex)[/]"
				}
			case "quit-config":
				at, out = "\n[/]", "INFO: CLI #2064: Exiting exclusive configuration mode\n"
			case "wrong":
				out = "      ^^^^^\nMINOR: MGMT_CORE #2201: Unknown element - 'wrong'\n"
			default:
				at = "\n*(ex)[/configure]"
			}
			return out + at, nil
		}
	}
	for name, x := range map[string]struct {
		kind, prompt, text string
		run                func(*box, string) (string, error)
		want               want
	}{
		"all":            {"ios", "sw#", "interface Gi1\nportfast", cisco, want{2, false, false, "", "configure terminal|interface Gi1|portfast|end"}},
		"refused":        {"ios", "sw#", "interface Gi1\nwrong\nshutdown", cisco, want{1, false, false, "refused at line 2: % Invalid input", "configure terminal|interface Gi1|wrong|end"}},
		"leaves":         {"ios", "sw#", "interface Gi1\nexit\nexit\nreload", cisco, want{3, false, false, "line 3 left the configuration", "configure terminal|interface Gi1|exit|exit"}},
		"asks":           {"ios", "sw#", "asks\nshutdown", cisco, want{0, false, true, "after line 1", "configure terminal|asks"}},
		"no rights":      {"ios", "sw>", "shutdown", func(b *box, _ string) (string, error) { return "% Invalid input", nil }, want{0, true, false, "did not open", "configure terminal"}},
		"candidate":      {"junos", "u@r>", "set vlans a", junos("commit complete"), want{1, false, false, "", "configure exclusive|set vlans a|top|commit|exit configuration-mode"}},
		"commit refused": {"junos", "u@r>", "set vlans a", junos("error: commit failed: (statements constraint check failed)"), want{1, true, false, "did not accept", "configure exclusive|set vlans a|top|commit|top|rollback 0|exit configuration-mode"}},
		"commit silent":  {"junos", "u@r>", "set vlans a", junos("warning: something"), want{1, true, false, "did not accept", "configure exclusive|set vlans a|top|commit|top|rollback 0|exit configuration-mode"}},
		"candidate line": {"junos", "u@r>", "set a\nset wrong", junos(""), want{1, true, false, "refused at line 2", "configure exclusive|set a|set wrong|top|rollback 0|exit configuration-mode"}},
		"blocks":         {"fortios", "fw #", "config x\nset a\nend", forti, want{3, false, false, "", "config x|set a|end"}},
		"block refused":  {"fortios", "fw #", "config x\nwrong\nend", forti, want{1, false, false, "refused at line 2", "config x|wrong|abort"}},
		"already inside": {"ios", "sw(config-if)#", "shutdown", cisco, want{0, true, false, "already stands", ""}},
		"controller": {"aoscx", "(A) #", "vlan 10\nexit\nexit\nreload", func(b *box, cmd string) (string, error) {
			b.prompt = map[string]string{"configure terminal": "(A) (config) #", "vlan 10": "(A) (config-vlan) #"}[cmd]
			if len(b.got) == 3 {
				b.prompt = "(A) (config) #"
			} else if b.prompt == "" {
				b.prompt = "(A) #"
			}
			return "", nil
		}, want{3, false, false, "line 3 left the configuration", "configure terminal|vlan 10|exit|exit"}},
		"partly committed": {"junos", "u@r>", "set vlans a", junos("node0:\ncommit complete\nnode1:\nerror: could not connect"), want{1, false, false, "was committed, but", "configure exclusive|set vlans a|top|commit|exit configuration-mode"}},
		"new host name": {"fortios", "fw #", "config system global\nset hostname new\nend", func(b *box, cmd string) (string, error) {
			b.prompt = map[string]string{"end": "new #"}[cmd]
			if b.prompt == "" {
				b.prompt = "fw (global) #"
			}
			return "", nil
		}, want{3, false, false, "", "config system global|set hostname new|end"}},
		"menu": {"routeros", "[a@r] /ip>", "/ip address add address=192.0.2.1/24 interface=ether2", func(b *box, _ string) (string, error) { b.prompt = "[a@r] >"; return "", nil }, want{1, false, false, "", "/|/ip address add address=192.0.2.1/24 interface=ether2|/"}},
		"huawei waits": {"vrp", "<h>", "vlan 10", func(b *box, cmd string) (string, error) {
			b.prompt = map[string]string{"system-view": "[*h]"}[cmd]
			return "", nil
		}, want{0, true, false, "wait for a commit", "system-view"}},
		"huawei commits":       {"vrp", "<h>", "vlan 10\n description a", huawei(""), want{2, false, false, "", "system-view|vlan 10|description a|commit|return"}},
		"huawei refuses":       {"vrp", "<h>", "vlan 10\nwrong", huawei(""), want{1, true, false, "refused at line 2", "system-view|vlan 10|wrong|clear configuration candidate|return"}},
		"huawei cannot commit": {"vrp", "<h>", "vlan 10", huawei("Something odd"), want{1, true, false, "did not accept", "system-view|vlan 10|commit|clear configuration candidate|return"}},
		"huawei at once": {"vrp", "<h>", "vlan 10", func(b *box, cmd string) (string, error) {
			b.prompt = map[string]string{"system-view": "[h]", "vlan 10": "[h-vlan10]", "return": "<h>"}[cmd]
			return "", nil
		}, want{1, false, false, "", "system-view|vlan 10|return"}},
		"nokia older": {"sros", "A:pe1#", "router\n interface \"a\"\nexit", func(b *box, cmd string) (string, error) {
			b.prompt = map[string]string{"/configure": "A:pe1>config#", "router": "A:pe1>config>router#", "interface \"a\"": "*A:pe1>config>router>if$", "exit": "*A:pe1>config>router#", "exit all": "*A:pe1#"}[cmd]
			return "", nil
		}, want{3, false, false, "", "/configure|router|interface \"a\"|exit|exit all"}},
		"nokia":           {"sros", "A:admin@pe1#", "configure\nrouter \"Base\" interface \"a\" admin-state enable\ncommit", nokia(""), want{1, false, false, "", "edit-config exclusive|/configure|router \"Base\" interface \"a\" admin-state enable|exit all|commit|quit-config"}},
		"nokia refuses":   {"sros", "A:admin@pe1#", "good\nwrong", nokia(""), want{1, true, false, "refused at line 2: MINOR", "edit-config exclusive|/configure|good|wrong|exit all|discard|quit-config"}},
		"nokia no commit": {"sros", "A:admin@pe1#", "good", nokia("MINOR: LOG #12: configure log - Inconsistent Value error"), want{1, true, false, "did not accept", "edit-config exclusive|/configure|good|exit all|commit|exit all|discard|quit-config"}},
		"nokia is busy": {"sros", "A:admin@pe1#", "good", func(*box, string) (string, error) {
			return "MINOR: MGMT_CORE #2052: Exclusive datastore access unavailable\n\n[/]", nil
		}, want{0, true, false, "did not open", "edit-config exclusive"}},
		"nokia has changes": {"sros", "A:admin@pe1#", "good", func(*box, string) (string, error) { return "\n*(ex)[/]", nil }, want{0, true, false, "wait for a commit", "edit-config exclusive"}},
		"banner":            {"ios", "sw#", "banner motd ^C\n! hello\n\n% Invalid input\n^C\nportfast", cisco, want{6, false, false, "", "configure terminal|text:banner motd ^C/! hello//% Invalid input/^C|portfast|end"}},
		"banner of arista":  {"eos", "sw#", "banner motd\nend\nEOF\nvlan 1", cisco, want{4, false, false, "", "configure terminal|text:banner motd/end/EOF|vlan 1|end"}},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := Prepare(x.kind, x.prompt, x.text)
			if err != nil {
				t.Fatal(err)
			}
			b := &box{prompt: x.prompt, run: x.run}
			var said []string
			d, err := Send(b, p, func(_ int, s string) { said = append(said, s) })
			if d.Lines != x.want.lines || d.Undone != x.want.undone || d.Asks != x.want.asks || strings.Join(b.got, "|") != x.want.got {
				t.Errorf("%+v %q", d, b.got)
			}
			if (err == nil) != (x.want.err == "") || err != nil && !strings.Contains(err.Error(), x.want.err) {
				t.Error(err)
			}
			if name == "all" && !strings.Contains(said[1], "portfast should") {
				t.Errorf("%q", said)
			}
		})
	}
}

// The text of a banner that was refused would be commands.
func TestRefusedBanner(t *testing.T) {
	for denies, want := range map[string]string{"% Authorization failed.": "refused at line 2: % Authorization failed.", "-": "refused at line 2: the equipment did not ask"} {
		p, err := Prepare("ios", "sw#", "vlan 1\nbanner motd ^C\nno vlan 10\n^C\nvlan 2")
		if err != nil {
			t.Fatal(err)
		}
		b := &box{prompt: "sw#", run: cisco, denies: denies}
		d, err := Send(b, p, func(int, string) {})
		if err == nil || !strings.Contains(err.Error(), want) || d.Lines != 1 || strings.Join(b.got, "|") != "configure terminal|vlan 1|banner motd ^C|end" {
			t.Errorf("%v %+v %q", err, d, b.got)
		}
	}
}

func TestSendCertificate(t *testing.T) {
	text := "crypto pki import trustpoint certificate\n" + testCertificate(t)
	p, err := Prepare("ios", "sw#", text)
	if err != nil {
		t.Fatal(err)
	}
	b := &box{prompt: "sw#", run: cisco}
	d, err := Send(b, p, func(int, string) {})
	want := "configure terminal|text:" + strings.Join(p.Lines, "/") + "|end"
	if err != nil || d.Lines != len(p.Lines) || strings.Join(b.got, "|") != want {
		t.Fatalf("Send certificate: %+v, %v, %q", d, err, b.got)
	}
}

func TestAnswer(t *testing.T) {
	for _, s := range []string{
		"          ^\n% Wrong parameter found at '^' position.", "% Too many parameters found at '^' position.", "Invalid interface format at '^' marker.", "Invalid range at '^' marker.",
		"%Inconsistent address and mask", "Bad mask /24 for address 10.0.0.1", "BGP is already running; AS is 65000", "% Unavailable command (not supported on this hardware platform)",
		"Module not present for port or invalid port: 99", "Incomplete input: vlan", "invalid value for argument address:", "value of vlan-id out of range (1..4094)", "ambiguous value of interface, more than one possible value matches input",
		"     ^\nsomething is odd", "   ^", "% Unknown command: x", "Command rejected: not a trunk", "error: configuration database modified", "**** WARNING ****\nConfiguration Replication is NOT performed from Standby unit to Active unit.",
	} {
		if answer(s) == "" {
			t.Errorf("not seen: %q", s)
		}
	}
	for _, s := range []string{
		"", "%Warning: portfast should only be enabled on ports", "% Warning: x", "%Command accepted but obsolete, unreleased or unsupported; see documentation.", "% Generating 2048 bit RSA keys, keys will be non-exportable...",
		"*Mar  1 00:01:02: %LINK-3-UPDOWN: Interface Gi1, changed state to up", "%LINK-3-UPDOWN: Interface Gi1, changed state to up", "% Access VLAN does not exist. Creating vlan 10",
		"Enter configuration commands, one per line.  End with CNTL/Z.", "Entering configuration mode\n\n[edit]", "The new user (group x) was added",
	} {
		if a := answer(s); a != "" {
			t.Errorf("taken for a refusal: %q", s)
		}
	}
}

func TestInside(t *testing.T) {
	for _, x := range [][2]string{{"ios", "sw(config)#"}, {"ios", "sw(config-if)#"}, {"ios", "sw(dhcp-config)#"}, {"ios", "sw(vlan)#"}, {"iosxr", "RP/0/RSP0/CPU0:r1(config-if)#"}, {"asa", "asa/pri/act(config)#"}, {"eos", "sw(s1)(config)#"}, {"eos", "sw(config-s-x)#"}, {"aoscx", "sw(vlan-10)#"},
		{"aoscx", "(Aruba7010) (config) #"}, {"aoscx", "(host) *[mynode] (config) #"}, {"comware", "[H3C-GigabitEthernet1/0/1]"}, {"vrp", "HRP_M[USG6600]"}, {"junos", "u@r#"}, {"fortios", "fw (interface) #"}, {"fortios", "fw (root) $"}, {"sros", "*A:pe1>config>router#"}} {
		if !Inside(x[0], x[1]) {
			t.Error("not inside:", x)
		}
	}
	for _, x := range [][2]string{{"ios", "sw#"}, {"ios", "sw>"}, {"eos", "sw(s1)#"}, {"aoscx", "(Aruba7010) #"}, {"aoscx", "(host) [mynode] #"}, {"comware", "<H3C>"}, {"vrp", "HRP_M<USG6600>"}, {"junos", "u@r>"}, {"fortios", "fw #"}, {"routeros", "[admin@r] >"}, {"asa", "asa/act/pri#"}, {"sros", "*A:pe1#"}, {"sros", "A:pe1>show>router#"}} {
		if Inside(x[0], x[1]) {
			t.Error("inside:", x)
		}
	}
}

func TestKeep(t *testing.T) {
	for _, x := range []struct {
		kind, out string
		ok        bool
	}{{"ios", "Building configuration...\n[OK]\n", true}, {"ios", "startup-config file open failed (Device or resource busy)", false}, {"ios", "", false}, {"nxos", "[####] 100%\nCopy complete, now saving to disk (please wait)...\nCopy complete.\n", true},
		{"eos", "Copy completed successfully.\n", true}, {"aoscx", "", true}, {"aoscx", "Something went wrong", false}, {"comware", "Saved the current configuration to mainboard device successfully.\n", true}, {"junos", "", true}, {"sros-md", "Writing configuration to cf3:\\config.cfg\nSaving configuration OK\nCompleted.", true}, {"sros", "MINOR: CLI Could not write", false}} {
		err := Keep(&box{run: func(*box, string) (string, error) { return x.out, nil }}, &Plan{way: x.kind})
		if (err == nil) != x.ok {
			t.Errorf("%+v: %v", x, err)
		}
	}
}
