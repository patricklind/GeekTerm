package transfer

import (
	"bytes"
	"context"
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

// A spreadsheet takes a cell that begins with one of these for a formula, which
// can start a program or send the table away.
const formula = "=+-@\t\r\n＝＋－＠"

// risky looks past what guard writes, so that unguard takes away only that.
func risky(v string) bool {
	v = strings.TrimLeft(v, "' ")
	return v != "" && strings.ContainsRune(formula, []rune(v)[0])
}

// parts calls f where a cell begins: at the start of v, and after each sign that
// is between cells in a spreadsheet that takes another one than the table has.
func parts(v string, f func(rest string)) {
	for i := range v {
		if i == 0 || strings.IndexByte(",;\t", v[i-1]) >= 0 {
			f(v[i:])
		}
	}
}

// guard makes such a cell text, and unguard is the way back.
func guard(v string) string {
	var out strings.Builder
	done := 0
	parts(v, func(rest string) {
		if risky(rest) {
			i := len(v) - len(rest)
			out.WriteString(v[done:i] + "'")
			done = i
		}
	})
	return out.String() + v[done:]
}

func unguard(v string) string {
	var out strings.Builder
	done := 0
	parts(v, func(rest string) {
		if strings.HasPrefix(rest, "'") && risky(rest) {
			i := len(v) - len(rest)
			out.WriteString(v[done:i])
			done = i + 1
		}
	})
	return out.String() + v[done:]
}

var tableHead = []string{"name", "host", "protocol", "port", "username", "folder", "description", "tags"}

// Table writes sessions for a spreadsheet, with what readCSV understands. The
// user name and the port may be those of a folder. Fields of one's own follow,
// but not those that readCSV would take for something else, or for a password.
func Table(ctx context.Context, st *sessions.Store, folderID string, comma rune) ([]byte, int, error) {
	folders, all, err := below(ctx, st, folderID)
	if err != nil {
		return nil, 0, err
	}
	byID := map[string]*sessions.Folder{}
	for i := range folders {
		byID[folders[i].ID] = &folders[i]
	}
	var own []string
	for _, s := range all {
		for k := range s.Meta {
			if k != sessions.InventoryField && strings.TrimSpace(k) != "" && columns[strings.ToLower(strings.TrimSpace(k))] == "" && !secretColumn.MatchString(k) && !slices.Contains(own, k) {
				own = append(own, k)
			}
		}
	}
	slices.Sort(own)
	var out bytes.Buffer
	out.WriteString("\ufeff") // or a spreadsheet takes the letters for others
	w := csv.NewWriter(&out)
	w.Comma, w.UseCRLF = comma, true
	write := func(row []string) error {
		for i := range row {
			row[i] = guard(row[i])
		}
		return w.Write(row)
	}
	if err := write(append(slices.Clone(tableHead), own...)); err != nil {
		return nil, 0, err
	}
	for _, s := range all {
		user, port, path := s.Settings.Username, s.Settings.Port, []string{}
		f := byID[s.FolderID]
		for n := 0; f != nil && n < maxDepth; n++ {
			if user == nil {
				user = f.Settings.Username
			}
			if port == nil {
				port = f.Settings.Port
			}
			path = append(path, strings.ReplaceAll(f.Name, "/", "-")) // that is between folders
			f = byID[f.ParentID]
		}
		slices.Reverse(path)
		row := []string{s.Name, s.Host, s.Protocol, "", "", strings.Join(path, "/"), s.Description, strings.Join(s.Tags, " ")}
		if port != nil {
			row[3] = strconv.Itoa(*port)
		}
		if user != nil {
			row[4] = *user
		}
		for _, k := range own {
			row = append(row, s.Meta[k])
		}
		if err := write(row); err != nil {
			return nil, 0, err
		}
	}
	w.Flush()
	return out.Bytes(), len(all), w.Error()
}

// isTable tells whether text without a name that says so is a table: its first
// line names at least two columns, and one of them is the host.
func isTable(b []byte) bool {
	text, _, err := tableText(b)
	if err != nil {
		return false
	}
	first, _, _ := strings.Cut(string(text), "\n")
	cells := strings.FieldsFunc(first, func(r rune) bool { return r == ',' || r == ';' || r == '\t' })
	return len(cells) > 1 && slices.ContainsFunc(cells, func(c string) bool {
		return columns[strings.ToLower(strings.Trim(c, " \"\r\ufeff"))] == "host"
	})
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
		head[i] = unguard(strings.TrimSpace(head[i]))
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
			if v = unguard(strings.TrimSpace(v)); v == "" || i >= len(head) || head[i] == "" {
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
