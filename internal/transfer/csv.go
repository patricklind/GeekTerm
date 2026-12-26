package transfer

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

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

// readCSV reads a table with a header. Columns it does not know become the
// session's own fields.
func readCSV(b []byte, name string) (*Plan, error) {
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
	folders := map[string]string{}
	folder := func(path string) string {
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
		for i, v := range row {
			if v = strings.TrimSpace(v); v == "" || i >= len(head) || head[i] == "" {
				continue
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
