package transfer

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/geekterm/geekterm/internal/charset"
	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/sshconfig"
)

// saved is one session of PuTTY or KiTTY: names and values.
type saved struct {
	name string // as the user wrote it
	from string // the program, as jump hosts are looked up in the same one
	text map[string]string
}

// puttyFields are the only ones that are kept while reading.
var puttyFields = map[string]bool{
	"hostname": true, "portnumber": true, "protocol": true, "username": true, "publickeyfile": true, "terminaltype": true,
	"pinginterval": true, "pingintervalsecs": true, "portforwardings": true, "agentfwd": true, "remotecommand": true,
	"proxymethod": true, "proxytype": true, "proxysocksversion": true, "proxyhost": true, "proxyport": true, "proxyusername": true, "proxytelnetcommand": true,
	"serialline": true, "serialspeed": true, "serialdatabits": true, "serialstophalfbits": true, "serialparity": true, "serialflowcontrol": true, "linecodepage": true,
	"x11forward": true, "folder": true,
}

// puttySecrets are reported by name when they hold something, never by value.
var puttySecrets = map[string]string{"proxypassword": "ProxyPassword", "password": "Password"}

func (s *saved) set(key, value string) {
	key = strings.ToLower(key)
	if puttySecrets[key] != "" && value != "" {
		value = "*"
	} else if !puttyFields[key] {
		return
	}
	s.text[key] = value
}

func (s *saved) number(key string) int {
	n, _ := strconv.Atoi(s.text[key])
	return n
}

const (
	regHead  = "Windows Registry Editor Version 5.00"
	regHead4 = "REGEDIT4"
)

// registryText decodes a file from the registry editor, or returns "".
func registryText(b []byte) string {
	text := ""
	if len(b) > 2 && b[0] == 0xff && b[1] == 0xfe {
		u := make([]uint16, (len(b)-2)/2)
		for i := range u {
			u[i] = binary.LittleEndian.Uint16(b[2+2*i:])
		}
		text = string(utf16.Decode(u))
	} else if bytes.HasPrefix(b, []byte(regHead)) || bytes.HasPrefix(b, []byte(regHead4)) {
		text = plainText(b)
	}
	if strings.HasPrefix(text, regHead) || strings.HasPrefix(text, regHead4) {
		return text
	}
	return ""
}

// plainText reads what is not UTF-8 as Latin 1, which is close to what Windows
// uses in most of Europe.
func plainText(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

// readRegistry reads the sessions in a file from the registry editor.
func readRegistry(text, name string) (*Plan, error) {
	var list []*saved
	var at *saved
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			at = nil
			path := strings.TrimSuffix(line[1:], "]")
			i := strings.LastIndex(path, `\`)
			if i < 0 || strings.HasPrefix(path, "-") || !strings.HasSuffix(strings.ToLower(path[:i]), `\sessions`) {
				continue
			}
			if len(list) >= maxSessions {
				return nil, sshconfig.ErrTooLarge
			}
			at = &saved{unescape(path[i+1:]), strings.ToLower(path[:i]), map[string]string{}}
			list = append(list, at)
			continue
		}
		if at == nil || !strings.HasPrefix(line, `"`) {
			continue
		}
		key, rest, ok := quoted(line)
		if !ok || !strings.HasPrefix(rest, "=") {
			continue
		}
		if rest = rest[1:]; strings.HasPrefix(rest, `"`) {
			if v, _, ok := quoted(rest); ok {
				at.set(key, v)
			}
		} else if h, ok := strings.CutPrefix(rest, "dword:"); ok {
			if n, err := strconv.ParseUint(h, 16, 32); err == nil {
				at.set(key, strconv.FormatUint(n, 10))
			}
		}
	}
	return puttyPlan(list, name)
}

// quoted reads a text in quotes and returns what follows it.
func quoted(s string) (text, rest string, ok bool) {
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '"':
			return b.String(), s[i+1:], true
		case '\\':
			if i++; i < len(s) {
				b.WriteByte(s[i])
			}
		default:
			b.WriteByte(s[i])
		}
	}
	return "", "", false
}

// unescape reads the names of PuTTY, where %20 is a space.
func unescape(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		return plainText([]byte(u))
	}
	return s
}

// puttyFolder reads the files that PuTTY has outside Windows.
func puttyFolder(dir string) ([]*saved, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	if len(files) > maxSessions {
		return nil, sshconfig.ErrTooLarge
	}
	var list []*saved
	for _, f := range files {
		if !f.Type().IsRegular() {
			continue
		}
		s, err := puttyFile(filepath.Join(dir, f.Name()), unescape(f.Name()))
		if err != nil {
			return nil, err
		}
		list = append(list, s)
	}
	return list, nil
}

func puttyFile(path, name string) (*saved, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return nil, err
	}
	s := &saved{name, "", map[string]string{}}
	for line := range strings.Lines(plainText(b)) {
		if k, v, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "="); ok {
			s.set(k, v)
		}
	}
	return s, nil
}

var errNoPuTTY = errors.New("PuTTY has no saved sessions for you on this computer")

// ReadPuTTY reads the sessions that PuTTY has saved for the user. Nothing is
// changed.
func ReadPuTTY() (*Plan, error) {
	list, err := puttySessions()
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errNoPuTTY
	}
	p, err := puttyPlan(list, "PuTTY")
	if err != nil {
		return nil, err
	}
	return p, p.finish()
}

func puttyPlan(list []*saved, name string) (*Plan, error) {
	p := newPlan("putty", name)
	byName := map[string]string{}
	kept := list[:0:0]
	for _, s := range list {
		if s.name == "Default Settings" {
			continue
		}
		id := fmt.Sprint("s", len(kept))
		byName[s.from+"\x00"+s.name] = id
		// Windows does not tell large letters from small ones. Two that only
		// differ in that are not guessed between.
		if low := s.from + "\x01" + strings.ToLower(s.name); byName[low] == "" {
			byName[low] = id
		} else {
			byName[low] = "?"
		}
		kept = append(kept, s)
	}
	folders, jumps := newTree(p), map[string]string{}
	for i, s := range kept {
		x := &sessions.Session{ID: fmt.Sprint("s", i), Name: s.name, Host: strings.TrimSpace(s.text["hostname"])}
		set := &x.Settings
		for key, label := range puttySecrets {
			if s.text[key] != "" {
				p.left(NoSecret, x.Name, label)
			}
		}
		if n := s.number("portnumber"); n != 0 {
			set.Port = &n
		}
		if u := s.text["username"]; u != "" {
			set.Username = &u
		}
		if s.text["protocol"] != "serial" {
			if i := strings.LastIndex(x.Host, "@"); i >= 0 {
				u := x.Host[:i]
				if x.Host = x.Host[i+1:]; u != "" {
					set.Username = &u
				}
			}
			// PuTTY does not use a port that is written after the name.
			if strings.Count(x.Host, ":") == 1 {
				x.Host, _, _ = strings.Cut(x.Host, ":")
			}
		}
		switch kind := s.text["protocol"]; kind {
		case "ssh", "":
			x.Protocol = sessions.ProtocolSSH
			p.puttyKey(x.ID, x.Name, s.text["publickeyfile"])
			if s.number("agentfwd") != 0 {
				on := true
				set.AgentForwarding = &on
			}
			set.RemoteCommand = s.text["remotecommand"]
			if v := s.text["portforwardings"]; v != "" {
				set.Forwards = strings.Split(v, ",")
			}
			if s.number("x11forward") != 0 {
				p.left(NoOption, x.Name, "X11")
			}
		case "telnet":
			x.Protocol = sessions.ProtocolTelnet
		case "raw":
			x.Protocol = sessions.ProtocolTCP
		case "serial":
			x.Protocol, x.Host, set.Port, set.Username = sessions.ProtocolSerial, serialLine(s.text["serialline"]), nil, nil
			set.Serial = &connection.Serial{Baud: s.number("serialspeed"), DataBits: s.number("serialdatabits"),
				Parity:   map[int]string{1: "odd", 2: "even", 3: "mark", 4: "space"}[s.number("serialparity")],
				StopBits: map[int]string{3: "1.5", 4: "2"}[s.number("serialstophalfbits")],
				Flow:     map[int]string{1: connection.FlowSoftware, 2: connection.FlowHardware}[s.number("serialflowcontrol")]}
			if s.number("serialflowcontrol") == 3 {
				p.left(NoOption, x.Name, "DSR/DTR")
			}
		default:
			p.left(NoRow, x.Name, kind)
			continue
		}
		if x.Host == "" {
			p.left(NoRow, x.Name, "")
			continue
		}
		if v := s.text["linecodepage"]; v != "" {
			if c, ok := puttyCharset(v); !ok {
				p.left(NoOption, x.Name, v)
			} else if c != "" {
				set.Charset = &c
			}
		}
		if v := s.text["terminaltype"]; v != "" && v != "xterm" {
			set.TermType = &v
		}
		if n := s.number("pinginterval")*60 + s.number("pingintervalsecs"); n > 0 {
			n = min(n, 3600)
			set.KeepaliveSec = &n
		}
		if x.Protocol != sessions.ProtocolSerial {
			p.puttyProxy(x, s, byName, jumps)
		}
		x.FolderID = folders(strings.ReplaceAll(s.text["folder"], `\`, "/"))
		p.Sessions = append(p.Sessions, x)
	}
	return p, nil
}

// serialLine writes a port of Windows as GeekTerm does.
func serialLine(s string) string {
	s = strings.TrimPrefix(strings.TrimSpace(s), `\\.\`)
	if up := strings.ToUpper(s); strings.HasPrefix(up, "COM") {
		return up
	}
	return s
}

// proxyMethod is 0 for none, and -1 for one that is not known.
func (s *saved) proxyMethod() int {
	v, is := s.text["proxymethod"]
	if n, err := strconv.Atoi(v); err == nil && n >= 0 {
		return n
	} else if is && v != "-1" {
		return -1
	}
	// Sessions from old versions.
	switch v := s.text["proxytype"]; v {
	case "", "0":
		return 0
	case "1":
		return 3
	case "2":
		if s.text["proxysocksversion"] == "4" {
			return 1
		}
		return 2
	case "4":
		return 5
	}
	return -1
}

func (p *Plan) puttyKey(id, name, key string) {
	if key == "" {
		return
	}
	// The path belongs to the computer that the file came from.
	if sshconfig.Network(key) || !filepath.IsAbs(key) {
		p.left(NoKey, name, key)
	} else if st, err := os.Stat(key); err != nil || !st.Mode().IsRegular() {
		p.left(NoKey, name, key)
	} else {
		p.logins[id] = login{key: filepath.Clean(key)}
	}
}

func (p *Plan) puttyProxy(x *sessions.Session, s *saved, byName, jumps map[string]string) {
	method, host, port := s.proxyMethod(), strings.TrimSpace(s.text["proxyhost"]), s.number("proxyport")
	scheme := map[int]string{1: "socks4", 2: "socks5", 3: "http"}[method]
	switch {
	case method == 0:
		return
	case method == 5 && strings.TrimSpace(s.text["proxytelnetcommand"]) != "": // a program on this computer
		x.Settings.ProxyCommand = s.text["proxytelnetcommand"]
		return
	case scheme != "" && host != "":
		at := scheme + "://" + net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port))
		if _, err := connection.ParseProxy(at); err == nil {
			x.Settings.Proxy = &at
			if s.text["proxyusername"] != "" {
				p.left(NoOption, x.Name, "ProxyUsername")
			}
			return
		}
	case method == 6 && host != "": // through an SSH server, or a saved session
		id := byName[s.from+"\x00"+host]
		if id == "" {
			id = byName[s.from+"\x01"+strings.ToLower(host)]
		}
		if id != "" {
			if s.text["proxyusername"] != "" {
				p.left(NoOption, x.Name, "ProxyUsername")
			}
		} else {
			user := s.text["proxyusername"]
			if i := strings.LastIndex(host, "@"); i >= 0 {
				user, host = host[:i], host[i+1:]
			}
			key := fmt.Sprint(user, "@", host, ":", port)
			if id = jumps[key]; id == "" {
				id = fmt.Sprint("j", len(jumps))
				jumps[key] = id
				j := &sessions.Session{ID: id, Name: host, Host: host, Protocol: sessions.ProtocolSSH}
				if port != 0 {
					j.Settings.Port = &port
				}
				if user != "" {
					j.Settings.Username = &user
				}
				p.Sessions = append(p.Sessions, j)
			}
		}
		if id == x.ID {
			break
		}
		x.Settings.JumpHostID = &id
		return
	}
	// The user chose a way around. A jump host that is missing keeps it from
	// connecting directly: such sessions are left out.
	gone := "?"
	x.Settings.JumpHostID = &gone
}

var (
	puttyISO  = regexp.MustCompile(`^iso[ -]8859-(\d+)`)
	puttyPage = regexp.MustCompile(`^(win|cp)(\d+)`)
)

// puttyCharset finds the character set in a name such as "ISO-8859-1:1998
// (Latin-1, West Europe)", "Win1252 (Western)" or "CP437".
func puttyCharset(name string) (string, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.HasPrefix(name, "utf-8"):
		return "", true
	case strings.HasPrefix(name, "koi8-"):
		name, _, _ = strings.Cut(name, " ")
	default:
		if m := puttyISO.FindStringSubmatch(name); m != nil {
			name = "iso-8859-" + m[1]
		} else if m := puttyPage.FindStringSubmatch(name); m != nil {
			name = map[string]string{"win": "windows-", "cp": "cp"}[m[1]] + m[2]
		}
	}
	return name, charset.Known(name)
}

// prune takes out folders whose sessions did not come along. PuTTY has no
// folders of its own, and in KiTTY they are only a name in the session.
func (p *Plan) prune() {
	up, keep := map[string]string{}, map[string]bool{"": true}
	for _, f := range p.Folders {
		up[f.ID] = f.ParentID
	}
	for _, s := range p.Sessions {
		for at := s.FolderID; !keep[at]; at = up[at] {
			keep[at] = true
		}
	}
	p.Folders = slices.DeleteFunc(p.Folders, func(f sessions.Folder) bool { return !keep[f.ID] })
}

// newTree returns a function that finds or makes the folder of a path.
func newTree(p *Plan) func(path string) string {
	folders := map[string]string{}
	return func(path string) string {
		parent, at := "", ""
		for i, n := range strings.Split(path, "/") {
			if n = strings.TrimSpace(n); n == "" || i >= maxDepth {
				continue
			}
			at += "/" + n
			if folders[at] == "" {
				folders[at] = fmt.Sprint("f", len(folders))
				p.Folders = append(p.Folders, sessions.Folder{ID: folders[at], ParentID: parent, Name: n})
			}
			parent = folders[at]
		}
		return parent
	}
}

// sorted puts the sessions in the order of their names.
func sorted(list []*saved) []*saved {
	slices.SortFunc(list, func(a, b *saved) int { return strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)) })
	return list
}
