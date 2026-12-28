package nettools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Mac is a MAC address, or the first half or more of one.
type Mac struct {
	Colons  string `json:"colons"`
	Dots    string `json:"dots"` // as Cisco writes them
	Hyphens string `json:"hyphens"`
	Link    string `json:"link"`  // the IPv6 address that is made from it
	Group   bool   `json:"group"` // multicast
	Local   bool   `json:"local"` // chosen by software, so nobody has made it
	// Known is a kind that a standard or a maker has set aside, with its number.
	Known  string `json:"known"`
	Number int    `json:"number"` // -1 is none
	Maker  string `json:"maker"`
	Block  string `json:"block"`

	hex string
}

// known are the addresses that several routers share, and others that tell
// something by themselves. What
// follows is the number of the group.
var known = []struct{ prefix, name string }{
	{"ffffffffffff", "Broadcast"},
	{"00005e0001", "VRRP (IPv4)"},
	{"00005e0002", "VRRP (IPv6)"},
	{"00000c07ac", "HSRP"},
	{"00000c9ff", "HSRP version 2"},
	{"000573a0", "HSRP version 2 (IPv6)"},
	{"0007b400", "GLBP"},
	{"01000ccccccc", "CDP, VTP, UDLD"},
	{"01000ccccccd", "PVST+"},
	{"0180c2000000", "Spanning tree"},
	{"0180c2000002", "LACP"},
	{"0180c2000003", "802.1X"},
	{"0180c200000e", "LLDP"},
	{"01005e", "IPv4 multicast"},
	{"3333", "IPv6 multicast"},
}

func parseMAC(s string) (*Mac, bool) {
	marked := strings.ContainsAny(s, ":-.")
	h := strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "").Replace(s))
	if len(h) < 6 || len(h) > 12 || strings.Contains(s, "::") {
		return nil, false
	}
	letters := strings.ContainsAny(h, "abcdef")
	for _, c := range h {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return nil, false
		}
	}
	// 1.2.3.4 is an address, 65010 an AS number, and 0.10.1 nothing at all.
	switch {
	case marked && !grouped(s), !marked && !letters && len(h) != 12:
		return nil, false
	}
	first, _ := strconv.ParseUint(h[:2], 16, 8)
	m := &Mac{Colons: split(h, 2, ":"), Dots: split(h, 4, "."), Hyphens: strings.ToUpper(split(h, 2, "-")), Group: first&1 != 0, Local: first&2 != 0, Number: -1, hex: h}
	for _, k := range known {
		if rest, ok := strings.CutPrefix(h, k.prefix); ok && len(h) == 12 {
			m.Known = k.name
			if n, err := strconv.ParseUint(rest, 16, 16); err == nil && !m.Group && k.name != "GLBP" {
				m.Number = int(n)
			}
			break
		}
	}
	if len(h) == 12 && !m.Group {
		b, _ := hex.DecodeString(h)
		m.Link = netip.AddrFrom16([16]byte{0: 0xfe, 1: 0x80, 8: b[0] ^ 2, 9: b[1], 10: b[2], 11: 0xff, 12: 0xfe, 13: b[3], 14: b[4], 15: b[5]}).String()
	}
	return m, true
}

// grouped tells whether the digits stand in groups of two or four, as in
// 00:11:22, 0011.2233.4455 and 001122-334455.
func grouped(s string) bool {
	sep := s[strings.IndexAny(s, ":-.")]
	parts := strings.Split(s, string(sep))
	size := len(parts[0])
	if size != 2 && size != 4 && size != 6 || sep == '.' && size != 4 {
		return false
	}
	for i, p := range parts {
		if len(p) != size && (i < len(parts)-1 || len(p) == 0 || len(p) > size) {
			return false
		}
	}
	return true
}

func split(h string, n int, sep string) string {
	var out []string
	for ; len(h) > n; h = h[n:] {
		out = append(out, h[:n])
	}
	return strings.Join(append(out, h), sep)
}

// macIn finds the MAC address that an IPv6 address was made from.
func macIn(a netip.Addr) *Mac {
	b := a.As16()
	if !a.Is6() || a.IsMulticast() || b[11] != 0xff || b[12] != 0xfe {
		return nil
	}
	m, _ := parseMAC(hex.EncodeToString([]byte{b[8] ^ 2, b[9], b[10], b[13], b[14], b[15]}))
	return m
}

// Makers is IEEE's list of who has made which addresses. It is fetched when the
// user asks for it, and kept in a file.
type Makers struct {
	path   string
	client *http.Client
	base   string

	mu   sync.Mutex
	list map[string]string // by 6, 7 or 9 hexadecimal digits
	at   time.Time
}

// MakersFile is the name of the file in the data folder.
const MakersFile = "mac-makers.txt"

// The three sizes of blocks that IEEE hands out.
var makerFiles = []struct {
	path string
	most int64
}{{"oui/oui.csv", 32 << 20}, {"oui28/mam.csv", 8 << 20}, {"oui36/oui36.csv", 8 << 20}}

func NewMakers(dir string) *Makers {
	c := httpsClient()
	c.Timeout = 5 * time.Minute
	return &Makers{path: filepath.Join(dir, MakersFile), client: c, base: "https://standards-oui.ieee.org/"}
}

// Fetched is when the list was fetched, or "" when it is not here.
func (m *Makers) Fetched() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.load(); m.list == nil {
		return ""
	}
	return m.at.Format(time.DateOnly)
}

// load reads the file once.
func (m *Makers) load() {
	if m.list != nil {
		return
	}
	st, err := os.Stat(m.path)
	if err != nil {
		return
	}
	b, err := os.ReadFile(m.path)
	if err != nil {
		return
	}
	l := map[string]string{}
	for s := bufio.NewScanner(bytes.NewReader(b)); s.Scan(); {
		if k, v, ok := strings.Cut(s.Text(), "\t"); ok {
			l[k] = v
		}
	}
	if len(l) > 0 {
		m.list, m.at = l, st.ModTime()
	}
}

// find looks in the smallest block first. The larger one is then only a
// registry that has divided it.
func (m *Makers) find(h string) (maker, block string) {
	if m == nil {
		return "", ""
	}
	if b, _ := strconv.ParseUint(h[:2], 16, 8); b&3 != 0 { // of a group, or chosen by software
		return "", ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.load()
	for _, n := range []int{9, 7, 6} {
		if len(h) >= n {
			if v := m.list[h[:n]]; v != "" {
				return v, split(h[:n], 2, ":")
			}
		}
	}
	return "", ""
}

// Fetch gets the list from IEEE, and keeps the old one if that goes wrong.
func (m *Makers) Fetch(ctx context.Context) error {
	l := map[string]string{}
	for _, f := range makerFiles {
		b, err := fetch(ctx, m.client, m.base+f.path, f.most)
		if err != nil {
			return err
		}
		r := csv.NewReader(bytes.NewReader(b))
		r.FieldsPerRecord, r.LazyQuotes = -1, true
		rows, err := r.ReadAll()
		if err != nil {
			return errors.New("the list from IEEE is damaged")
		}
		n := 0
		for _, row := range rows {
			if len(row) < 3 {
				continue
			}
			k, v := strings.ToLower(row[1]), printable(row[2])
			if _, err := strconv.ParseUint(k, 16, 64); err != nil || v == "" || len(k) != 6 && len(k) != 7 && len(k) != 9 {
				continue
			}
			if _, ok := l[k]; !ok { // a few are there twice
				l[k] = v
				n++
			}
		}
		if n == 0 {
			return errors.New("the list from IEEE is damaged")
		}
	}
	var out strings.Builder
	for k, v := range l {
		out.WriteString(k + "\t" + v + "\n")
	}
	tmp := m.path + ".new"
	if err := os.WriteFile(tmp, []byte(out.String()), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, m.path); err != nil {
		os.Remove(tmp)
		return err
	}
	m.mu.Lock()
	m.list, m.at = l, time.Now()
	m.mu.Unlock()
	return nil
}
