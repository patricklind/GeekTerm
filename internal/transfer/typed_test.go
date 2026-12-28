package transfer

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/geekterm/geekterm/internal/testssh"
)

// Written from published examples of the formats, not by the program itself.
const typedXML = `<?xml version="1.0" encoding="UTF-8"?>
<Config version="3.0">
	<key name="Global"><string name="Hostname">not a session</string></key>
	<key name="Sessions">
		<key name="Default"><string name="Hostname"></string><string name="Protocol Name">SSH2</string></key>
		<key name="Core &amp; edge">
			<key name="gate">
				<string name="Hostname">10.0.0.1</string><string name="Protocol Name">SSH2</string>
				<dword name="[SSH2] Port">2222</dword><string name="Username">admin</string>
				<string name="Password V2">02:deadbeef</string><string name="Firewall Name">None</string>
				<string name="Emulation">VT100</string>
				<array name="Description"><string>first</string><string>second æ</string></array>
				<dword name="Use Login Script">1</dword><dword name="Enable Agent Forwarding">1</dword>
			</key>
			<key name="Deep"><key name="sw1">
				<string name="Hostname">10.0.0.2</string><string name="Protocol Name">SSH2</string>
				<string name="Firewall Name">Session:Core &amp; edge/gate</string>
				<string name="Output Transformer Name">ISO-8859-1</string>
			</key></key>
		</key>
		<key name="old"><string name="Hostname">10.0.0.3</string><string name="Protocol Name">Telnet</string><dword name="Port">2323</dword><dword name="[SSH2] Port">22</dword></key>
		<key name="con"><string name="Hostname"></string><string name="Protocol Name">Serial</string><string name="Com Port">COM3</string><dword name="Baud Rate">115200</dword><dword name="Data Bits">8</dword><dword name="Parity">2</dword><dword name="Stop Bits">2</dword><dword name="XON Flow">1</dword></key>
		<key name="behind"><string name="Hostname">10.0.0.4</string><string name="Protocol Name">SSH2</string><string name="Firewall Name">Corporate</string></key>
		<key name="lost"><string name="Hostname">10.0.0.5</string><string name="Protocol Name">SSH2</string><string name="Firewall Name">Session:gone</string></key>
		<key name="desk"><string name="Hostname">10.0.0.6</string><string name="Protocol Name">RDP</string></key>
	</key>
</Config>`

func about(t *testing.T, p *Plan) string {
	t.Helper()
	folder := map[string]string{}
	for _, f := range p.Folders {
		folder[f.ID] = folder[f.ParentID] + f.Name + "/"
	}
	name := map[string]string{}
	for _, s := range p.Sessions {
		name[s.ID] = s.Name
	}
	var b strings.Builder
	for _, s := range p.Sessions {
		fmt.Fprintf(&b, "%s%s %s %s", folder[s.FolderID], s.Name, s.Protocol, s.Host)
		x := s.Settings
		if x.Port != nil {
			fmt.Fprint(&b, " port ", *x.Port)
		}
		if x.Username != nil {
			fmt.Fprint(&b, " user ", *x.Username)
		}
		if x.JumpHostID != nil {
			fmt.Fprint(&b, " via ", name[*x.JumpHostID])
		}
		if x.TermType != nil {
			fmt.Fprint(&b, " ", *x.TermType)
		}
		if x.Charset != nil {
			fmt.Fprint(&b, " ", *x.Charset)
		}
		if x.Serial != nil {
			fmt.Fprint(&b, " ", x.Serial)
		}
		if s.Description != "" {
			fmt.Fprintf(&b, " %q", s.Description)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func counts(p *Plan) string {
	var l []string
	for _, x := range p.Left {
		l = append(l, fmt.Sprint(x.What, x.Count))
		for _, i := range x.Items {
			if strings.Contains(i.Name+i.Detail, "deadbeef") {
				l = append(l, "A SECRET")
			}
		}
	}
	return strings.Join(l, " ")
}

const wantTyped = `Core & edge/gate ssh 10.0.0.1 port 2222 user admin vt100 "first\nsecond æ"
Core & edge/Deep/sw1 ssh 10.0.0.2 via gate iso-8859-1
old telnet 10.0.0.3 port 2323
con serial COM3 115200 8E2 XON/XOFF
`

func TestTypedXML(t *testing.T) {
	wide := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(strings.Replace(typedXML, "UTF-8", "UTF-16", 1))) {
		wide = append(wide, byte(u), byte(u>>8))
	}
	for name, b := range map[string][]byte{"plain": []byte(typedXML), "mark": []byte("\ufeff" + typedXML), "wide": wide} {
		path := filepath.Join(t.TempDir(), "all.xml")
		os.WriteFile(path, b, 0o600)
		p, err := Read(path)
		if err != nil {
			t.Fatal(name, err)
		}
		if got := about(t, p); got != wantTyped {
			t.Errorf("%s:\n%s", name, got)
		}
		got := counts(p)
		for _, w := range []string{"secret1", "loginSteps1", "agentForwarding1", "firewall1", "route1", "invalid1", "allowPlaintext1"} {
			if !strings.Contains(got, w) {
				t.Errorf("%s: no %s in %s", name, w, got)
			}
		}
		if strings.Contains(got, "A SECRET") || strings.Contains(fmt.Sprintf("%+v", p.Sessions), "deadbeef") || p.Name != "all" {
			t.Error(name, got, p.Name)
		}
		st, prof := stores(t)
		if v, err := p.Preview(t.Context(), st, prof); err != nil || v.Sessions != 4 || v.Folders != 2 {
			t.Errorf("%+v %v", v, err)
		}
		if n, err := p.Apply(t.Context(), st, prof, Choices{Folder: "in"}); err != nil || n != 4 {
			t.Error(n, err)
		}
	}
}

func TestTypedFolder(t *testing.T) {
	dir := t.TempDir()
	put := func(name, text string) {
		p := filepath.Join(dir, "Sessions", filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(strings.ReplaceAll(text, "\n", "\r\n")), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("Default.ini", "S:\"Hostname\"=\nS:\"Protocol Name\"=SSH2\n")
	put("__FolderData__.ini", "S:\"Folder List\"=Core & edge:\nS:\"Session List\"=\n")
	put("Core & edge/gate.ini", "\ufeffS:\"Hostname\"=10.0.0.1\nS:\"Protocol Name\"=SSH2\nD:\"[SSH2] Port\"=000008ae\nS:\"Username\"=admin\nS:\"Password V2\"=02:deadbeef\nS:\"Firewall Name\"=None\nS:\"Emulation\"=VT100\n"+
		"Z:\"Description\"=00000002\n first\n second æ\nD:\"Use Login Script\"=00000001\nB:\"Color\"=00000010\n 00 00 00 00\n")
	put("Core & edge/Deep/sw1.ini", "S:\"Hostname\"=10.0.0.2\nS:\"Protocol Name\"=SSH2\nS:\"Firewall Name\"=Session:Core & edge/gate\nS:\"Output Transformer Name\"=ISO-8859-1\n")
	put("old.ini", "S:\"Hostname\"=10.0.0.3\nS:\"Protocol Name\"=Telnet\nD:\"Port\"=00000913\nD:\"[SSH2] Port\"=00000016\n")
	put("con.ini", "S:\"Hostname\"=\nS:\"Protocol Name\"=Serial\nS:\"Com Port\"=COM3\nD:\"Baud Rate\"=0001c200\nD:\"Data Bits\"=00000008\nD:\"Parity\"=00000002\nD:\"Stop Bits\"=00000002\nD:\"XON Flow\"=00000001\n")
	put("readme.txt", "S:\"Hostname\"=no\n")
	put("other.ini", "[section]\nkey=value\n")
	want := strings.Split(strings.TrimSpace(wantTyped), "\n")
	for _, at := range []string{dir, filepath.Join(dir, "Sessions")} {
		p, err := Read(at)
		if err != nil {
			t.Fatal(err)
		}
		got := about(t, p)
		for _, w := range want {
			if !strings.Contains(got, w+"\n") {
				t.Errorf("no %q in\n%s", w, got)
			}
		}
		if len(p.Sessions) != len(want) || strings.Contains(counts(p), "A SECRET") || !strings.Contains(counts(p), "secret1") || p.Name != "Sessions" {
			t.Error(len(p.Sessions), counts(p), p.Name)
		}
	}
	if _, err := Read(t.TempDir()); err == nil || err.Error() != "no sessions were found in the folder" {
		t.Error(err)
	}
}

func TestTypedDamaged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.xml")
	for _, text := range []string{"<", "<a>", "<a><b></a>", typedXML[:900], "<html><body>hi</body></html>", `<!DOCTYPE a [<!ENTITY x SYSTEM "file:///etc/passwd">]><a><key name="Sessions"><key name="s"><string name="Hostname">&x;</string></key></key></a>`,
		strings.Repeat(`<key name="Sessions">`, 5000)} {
		os.WriteFile(path, []byte(text), 0o600)
		if p, err := Read(path); err == nil {
			t.Errorf("%.40q gave %d sessions", text, len(p.Sessions))
		}
	}
}

// A value of many lines must not be put together anew for each of them.
func TestTypedLongValue(t *testing.T) {
	start := time.Now()
	list := `<a><key name="Sessions"><key name="s"><string name="Hostname">h</string><array name="Description">` + strings.Repeat("<string>abcdefgh</string>", 250_000) + `</array></key></key></a>`
	p, err := readXML(list, "x")
	if err == nil {
		err = p.finish()
	}
	if err != nil || len(p.Sessions) != 1 || len(p.Sessions[0].Description) > maxValue {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 4*time.Second*testssh.Slow {
		t.Error("took", d)
	}
}

func FuzzTyped(f *testing.F) {
	f.Add([]byte(typedXML))
	f.Add([]byte("S:\"Hostname\"=h\r\nS:\"Protocol Name\"=SSH2\r\nD:\"[SSH2] Port\"=00000016\r\nZ:\"Description\"=00000001\r\n a\r\nS:\"Firewall Name\"=Session:x\r\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if text := xmlText(b); text != "" {
			if p, err := readXML(text, "x"); err == nil {
				_ = p.finish()
			}
		}
		if p, err := typedPlan([]*saved{readTyped(b, "x", "a/b/")}, "x"); err == nil {
			_ = p.finish()
		}
	})
}
