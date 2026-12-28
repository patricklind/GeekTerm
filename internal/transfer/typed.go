package transfer

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/geekterm/geekterm/internal/sshconfig"
)

// A kind of configuration where each value has a type. It is either one XML
// file with the sessions as nested keys, or a folder with an .ini file for
// each session, with lines such as S:"Hostname"=10.0.0.1 and D:"Port"=00000017.

// typedFields are the only ones that are kept while reading.
var typedFields = map[string]bool{
	"hostname": true, "username": true, "protocol name": true, "[ssh2] port": true, "port": true, "description": true, "emulation": true,
	"firewall name": true, "identity filename v2": true, "use global public key": true, "output transformer name": true,
	"port forward table v2": true, "enable agent forwarding": true, "use login script": true, "use script file": true,
	"com port": true, "baud rate": true, "data bits": true, "parity": true, "stop bits": true, "xon flow": true, "cts flow": true, "dsr flow": true,
}

// typedSecrets are reported by name when they hold something, never by value.
var typedSecrets = map[string]string{"password": "Password", "password v2": "Password V2", "monitor password": "Monitor Password", "monitor password v2": "Monitor Password V2"}

const maxValue = 8 << 10 // as much as a description may be

func typedSet(s *saved, key, value string) {
	key = strings.ToLower(key)
	if typedSecrets[key] != "" && value != "" {
		value = "*"
	} else if !typedFields[key] {
		return
	}
	if len(value) > maxValue {
		value = value[:maxValue]
	}
	s.text[key] = strings.ToValidUTF8(value, "")
}

// typedSession tells whether the values are those of a session.
func typedSession(s *saved) bool {
	_, host := s.text["hostname"]
	_, kind := s.text["protocol name"]
	return host || kind
}

// decoded turns a file with a byte order mark into UTF-8.
func decoded(b []byte) string {
	if len(b) > 2 && (b[0] == 0xff && b[1] == 0xfe || b[0] == 0xfe && b[1] == 0xff) {
		var order binary.ByteOrder = binary.LittleEndian
		if b[0] == 0xfe {
			order = binary.BigEndian
		}
		u := make([]uint16, (len(b)-2)/2)
		for i := range u {
			u[i] = order.Uint16(b[2+2*i:])
		}
		return string(utf16.Decode(u))
	}
	return plainText(bytes.TrimPrefix(b, []byte("\ufeff")))
}

// xmlText is the file as text when it is XML, or "".
func xmlText(b []byte) string {
	if len(b) == 0 || !bytes.ContainsRune([]byte{'<', 0xff, 0xfe, ' ', '\t', '\r', '\n'}, rune(b[0])) && b[0] != 0xff && b[0] != 0xfe {
		return ""
	}
	if text := strings.TrimSpace(decoded(b)); strings.HasPrefix(text, "<") {
		return text
	}
	return ""
}

func readXML(text, name string) (*Plan, error) {
	d := xml.NewDecoder(strings.NewReader(text))
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil } // it is UTF-8 already
	type key struct {
		s     *saved
		field string // of a value that has several lines
	}
	bad := errors.New("the file is damaged, or not one with sessions")
	var stack []key // from the key Sessions and down
	var list []*saved
	depth := 0 // of all elements
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, bad
		}
		switch e := tok.(type) {
		case xml.StartElement:
			if depth++; depth > maxDepth+8 {
				return nil, bad
			}
			at := ""
			for _, a := range e.Attr {
				if a.Name.Local == "name" {
					at = a.Value
				}
			}
			switch {
			case e.Name.Local == "key" && len(stack) == 0:
				if at == "Sessions" {
					stack = append(stack, key{s: &saved{text: map[string]string{}}})
				}
			case len(stack) == 0:
			case e.Name.Local == "key":
				up := stack[len(stack)-1].s
				from := up.from
				if len(stack) > 1 {
					from += up.name + "/"
				}
				stack = append(stack, key{s: &saved{name: strings.ReplaceAll(at, "/", "-"), from: from, text: map[string]string{}}})
			case e.Name.Local == "array":
				stack[len(stack)-1].field = at
			default:
				var value string
				if err := d.DecodeElement(&value, &e); err != nil {
					return nil, bad
				}
				depth--
				k := &stack[len(stack)-1]
				if k.field != "" { // a line of an array has no name of its own
					at = k.field
					if old := k.s.text[strings.ToLower(at)]; len(old) >= maxValue-4 {
						continue // full; adding to it again and again would take long
					} else if old != "" {
						value = old + "\n" + value
					}
				}
				typedSet(k.s, at, value)
			}
		case xml.EndElement:
			depth--
			if len(stack) == 0 {
				continue
			}
			if e.Name.Local == "array" {
				stack[len(stack)-1].field = ""
			} else if e.Name.Local == "key" {
				s := stack[len(stack)-1].s
				if stack = stack[:len(stack)-1]; len(stack) > 0 && typedSession(s) {
					if list = append(list, s); len(list) > maxSessions {
						return nil, sshconfig.ErrTooLarge
					}
				}
			}
		}
	}
	return typedPlan(list, name)
}

// readTyped reads one .ini file.
func readTyped(b []byte, name, from string) *saved {
	s := &saved{name: name, from: from, text: map[string]string{}}
	field, lines := "", []string{}
	end := func() {
		if field != "" {
			typedSet(s, field, strings.Join(lines, "\n"))
		}
		field, lines = "", nil
	}
	for line := range strings.Lines(decoded(b)) {
		line = strings.TrimRight(line, "\r\n")
		if field != "" && strings.HasPrefix(line, " ") { // goes on
			lines = append(lines, line[1:])
			continue
		}
		end()
		if len(line) < 4 || line[1] != ':' || line[2] != '"' {
			continue
		}
		key, value, ok := strings.Cut(line[3:], `"=`)
		if !ok {
			continue
		}
		switch line[0] {
		case 'S':
			typedSet(s, key, value)
		case 'D':
			if n, err := strconv.ParseUint(strings.TrimSpace(value), 16, 32); err == nil {
				typedSet(s, key, strconv.FormatUint(n, 10))
			}
		case 'Z': // the number of lines, and then the lines
			field = key
		}
	}
	end()
	return s
}

// ReadFolder reads the sessions in a folder with an .ini file for each, and in
// the folders in it. Nothing is changed.
func ReadFolder(dir string) (*Plan, error) {
	// The folder above, with the rest of the configuration, will do as well.
	if i, err := os.Lstat(filepath.Join(dir, "Sessions")); err == nil && i.IsDir() {
		dir = filepath.Join(dir, "Sessions")
	}
	var list []*saved
	seen, size := 0, int64(0)
	err := filepath.WalkDir(dir, func(at string, e fs.DirEntry, err error) error {
		if err != nil {
			if at == dir {
				return err
			}
			return fs.SkipDir // such as one that may not be read
		}
		if seen++; seen > 2*maxSessions || size > 4*maxFile {
			return sshconfig.ErrTooLarge
		}
		rel, _ := filepath.Rel(dir, at)
		rel = filepath.ToSlash(rel)
		if e.IsDir() {
			if strings.Count(rel, "/") >= maxDepth {
				return fs.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(rel)
		if !e.Type().IsRegular() || !strings.EqualFold(ext, ".ini") {
			return nil
		}
		b, err := head(at, 1<<20)
		if err != nil {
			return err
		}
		size += int64(len(b))
		i := strings.LastIndex(rel, "/") + 1
		if s := readTyped(b, strings.TrimSuffix(rel[i:], ext), rel[:i]); typedSession(s) {
			list = append(list, s)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errors.New("no sessions were found in the folder")
	}
	name := filepath.Base(dir)
	p, err := typedPlan(list, name)
	if err != nil {
		return nil, err
	}
	return p, p.finish()
}

func head(path string, most int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, most))
}

func typedPlan(list []*saved, name string) (*Plan, error) {
	p := newPlan("typed", name)
	// Not a session, but what new ones begin with.
	list = slices.DeleteFunc(list, func(s *saved) bool { return s.from == "" && s.name == "Default" })
	byPath := map[string]string{}
	for i, s := range list {
		byPath[strings.ToLower(s.from+s.name)] = fmt.Sprint("s", i)
	}
	folders := newTree(p)
	for i, s := range list {
		x := &sessions.Session{ID: fmt.Sprint("s", i), Name: s.name, Host: strings.TrimSpace(s.text["hostname"]), Description: strings.TrimSpace(s.text["description"])}
		set := &x.Settings
		for key, label := range typedSecrets {
			if s.text[key] != "" {
				p.left(NoSecret, x.Name, label)
			}
		}
		if u := strings.TrimSpace(s.text["username"]); u != "" {
			set.Username = &u
		}
		port := "port"
		switch kind := s.text["protocol name"]; strings.ToLower(kind) {
		case "ssh2", "":
			x.Protocol, port = sessions.ProtocolSSH, "[ssh2] port"
			if s.number("use global public key") == 0 {
				key, _, _ := strings.Cut(s.text["identity filename v2"], "::")
				p.puttyKey(x.ID, x.Name, strings.TrimSuffix(key, ".pub"))
			}
			if s.number("enable agent forwarding") == 1 {
				on := true
				set.AgentForwarding = &on
			}
			if s.text["port forward table v2"] != "" {
				p.left(NoForwards, x.Name, "")
			}
		case "telnet":
			x.Protocol = sessions.ProtocolTelnet
		case "telnet/ssl", "telnet/tls":
			x.Protocol = sessions.ProtocolTelnetTLS
		case "raw":
			x.Protocol = sessions.ProtocolTCP
		case "serial":
			x.Protocol, x.Host, port, set.Username = sessions.ProtocolSerial, serialLine(s.text["com port"]), "", nil
			set.Serial = &connection.Serial{Baud: s.number("baud rate"), DataBits: s.number("data bits"),
				Parity:   map[int]string{1: "odd", 2: "even", 3: "mark", 4: "space"}[s.number("parity")],
				StopBits: map[int]string{1: "1.5", 2: "2"}[s.number("stop bits")]}
			if s.number("cts flow") != 0 {
				set.Serial.Flow = connection.FlowHardware
			} else if s.number("xon flow") != 0 {
				set.Serial.Flow = connection.FlowSoftware
			}
			if s.number("dsr flow") != 0 {
				p.left(NoOption, x.Name, "DSR/DTR")
			}
		case "local shell":
			x.Protocol, x.Host, port, set.Username = sessions.ProtocolLocal, "", "", nil
		default:
			p.left(NoRow, x.Name, kind)
			continue
		}
		if x.Host == "" && x.Protocol != sessions.ProtocolLocal {
			p.left(NoRow, x.Name, "")
			continue
		}
		if n := s.number(port); port != "" && n != 0 {
			set.Port = &n
		}
		if s.number("use login script") != 0 || s.number("use script file") != 0 {
			p.left(NoSteps, x.Name, "")
		}
		switch v := strings.ToLower(s.text["emulation"]); v {
		case "", "xterm":
		case "vt100", "vt102", "vt220", "linux":
			set.TermType = &v
		default:
			p.left(NoOption, x.Name, s.text["emulation"])
		}
		if v := s.text["output transformer name"]; v != "" && v != "Default" {
			if c, ok := puttyCharset(v); !ok {
				p.left(NoOption, x.Name, v)
			} else if c != "" {
				set.Charset = &c
			}
		}
		if way := s.text["firewall name"]; port != "" && way != "" && way != "None" {
			host, jump := strings.CutPrefix(way, "Session:")
			id := byPath[strings.ToLower(strings.Trim(strings.ReplaceAll(host, `\`, "/"), "/"))]
			if !jump {
				// Its address is not here. The session must not go around it.
				p.left(NoFirewall, x.Name, way)
				continue
			} else if id == "" || id == x.ID {
				id = "?" // left out, like all whose jump host is missing
			}
			set.JumpHostID = &id
		}
		x.FolderID = folders(s.from)
		p.Sessions = append(p.Sessions, x)
	}
	return p, nil
}
