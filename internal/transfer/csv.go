package transfer

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/geekterm/geekterm/internal/sessions"
)

var columns = map[string]string{
	"name": "name", "navn": "name", "session": "name",
	"host": "host", "hostname": "host", "address": "host", "ip": "host", "ip address": "host", "vært": "host", "adresse": "host",
	"protocol": "protocol", "protokol": "protocol", "port": "port",
	"username": "username", "user": "username", "user name": "username", "brugernavn": "username",
	"folder": "folder", "group": "folder", "mappe": "folder", "gruppe": "folder",
	"description": "description", "notes": "description", "beskrivelse": "description", "tags": "tags",
}

// Inventories often hold passwords. They must not end up in the database.
var secretColumn = regexp.MustCompile(`(?i)pass|pwd|secret|token|kode|adgang|enable|key|community|credential|\b(pin|pw|psk)\b`)

// What Windows-1252 has where Latin 1 has control characters. A space is a byte
// that it does not have.
var windows1252 = []rune("€ ‚ƒ„…†‡ˆ‰Š‹Œ Ž  ‘’“”•–—˜™š›œ žŸ")

// tableText is the table as UTF-8. guessed says that nothing in the file tells
// what it is written in, so that a person must look at it.
func tableText(b []byte) (text []byte, guessed bool, err error) {
	if bytes.HasPrefix(b, []byte{0xff, 0xfe}) || bytes.HasPrefix(b, []byte{0xfe, 0xff}) {
		return []byte(decoded(b)), false, nil
	}
	unknown := errors.New("the letters in the table cannot be read. Save it as “CSV UTF-8” and choose it again")
	if bytes.IndexByte(b, 0) >= 0 {
		return nil, false, unknown
	}
	if utf8.Valid(b) {
		return b, false, nil
	}
	good, wrong := 0, 0
	for rest := b; len(rest) > 0; {
		r, n := utf8.DecodeRune(rest)
		if n > 1 {
			good++
		} else if r == utf8.RuneError {
			wrong++
		}
		rest = rest[n:]
	}
	if good > wrong { // a few bytes are damaged, or two files were put together
		return nil, false, errors.New("the table is mostly UTF-8, but not all of it. Save it as “CSV UTF-8” and choose it again")
	}
	for _, c := range b {
		r := rune(c)
		if c >= 0x80 && c < 0xa0 {
			if r = windows1252[c-0x80]; r == ' ' {
				return nil, false, unknown
			}
		}
		text = utf8.AppendRune(text, r)
	}
	return text, true, nil
}

// readCSV reads a table with a header. Columns it does not know become the
// session's own fields.
func readCSV(b []byte, name string) (*Plan, error) {
	b, guessed, err := tableText(b)
	if err != nil {
		return nil, err
	}
	r := csv.NewReader(bytes.NewReader(b))
	first, _, _ := bytes.Cut(b, []byte("\n"))
	for _, c := range ";\t" { // spreadsheets use ; where , is the decimal sign
		if bytes.Count(first, []byte(string(c))) > bytes.Count(first, []byte(string(r.Comma))) {
			r.Comma = c
		}
	}
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err != nil {
		return nil, errors.New("the table is empty")
	}
	p := newPlan("csv", name)
	defer func() {
		if guessed && !slices.ContainsFunc(p.Left, func(l *Left) bool { return l.What == HasCharset }) {
			p.left(HasCharset, name, "") // only in the names of columns, or in what is not shown
		}
	}()
	used := map[string]bool{}
	named, address := false, false
	for i := range head {
		head[i] = strings.TrimSpace(head[i])
		switch h := strings.ToLower(head[i]); {
		case columns[h] == "name":
			named = true
		case columns[h] == "host" && h != "hostname" && h != "vært":
			address = true
		}
	}
	for i, h := range head {
		known := columns[strings.ToLower(h)]
		// Next to an address, the host name is what the device is called.
		if l := strings.ToLower(h); address && (l == "hostname" || l == "vært") {
			if known = ""; !named {
				known, named = "name", true
			}
		}
		switch {
		case known != "" && !used[known]:
			head[i], used[known] = "="+known, true
		case h == "":
			head[i] = ""
		case secretColumn.MatchString(h):
			p.left(NoSecret, h, "")
			head[i] = ""
		default:
			p.Columns = append(p.Columns, h)
		}
	}
	if !used["host"] {
		return nil, errors.New("the first line must name the columns, and one of them must be host")
	}
	folder := newTree(p)
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			return p, nil
		}
		if err != nil {
			return nil, err
		}
		line, _ := r.FieldPos(0)
		s := &sessions.Session{ID: fmt.Sprint("s", line), Protocol: sessions.ProtocolSSH, Meta: map[string]string{}}
		bad, group := "", ""
		var letters []string // to be looked at
		for i, v := range row {
			if v = strings.TrimSpace(v); v == "" || i >= len(head) || head[i] == "" {
				continue
			}
			// Not from notes and the like, where a password can stand.
			shows := head[i] == "=name" || head[i] == "=folder" || head[i] == "=host"
			if guessed && shows && strings.ContainsFunc(v, func(r rune) bool { return r >= utf8.RuneSelf }) {
				letters = append(letters, v)
			}
			switch head[i] {
			case "=name":
				s.Name = v
			case "=host":
				s.Host = v
			case "=protocol":
				s.Protocol = strings.ToLower(v)
			case "=port":
				n, err := strconv.Atoi(v)
				if err != nil {
					bad = "port must be between 1 and 65535"
				}
				s.Settings.Port = &n
			case "=username":
				s.Settings.Username = &v
			case "=folder":
				group = v
			case "=description":
				s.Description = v
			case "=tags":
				s.Tags = strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ';' || r == ' ' })
			default:
				s.Meta[head[i]] = v
			}
		}
		if len(letters) > 0 {
			p.left(HasCharset, strings.Join(letters, " · "), "")
		}
		if s.Protocol == "ssh2" {
			s.Protocol = sessions.ProtocolSSH
		}
		if bad == "" {
			if err := s.Check(); err != nil {
				bad = err.Error()
			}
		}
		if bad != "" {
			p.left(NoRow, fmt.Sprint(line), bad)
			continue
		}
		s.FolderID = folder(group)
		p.Sessions = append(p.Sessions, s)
	}
}
