package nettools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Owner is what there is to know about who an address, an AS number or a MAC
// address belongs to.
type Owner struct {
	Kind string `json:"kind"` // address, as or mac
	Text string `json:"text"` // what was asked for, written the usual way
	// Asked is the name that was written, when Text is the address it has.
	Asked string `json:"asked"`
	// Use tells why nobody was asked: private and the like. "" is a public one.
	Use string `json:"use"`

	// From the registry.
	Range    string   `json:"range"`
	Name     string   `json:"name"`
	Holder   string   `json:"holder"`
	Country  string   `json:"country"`
	Abuse    []string `json:"abuse"`
	Changed  string   `json:"changed"` // a day
	Registry string   `json:"registry"`

	Mac *Mac `json:"mac"` // also of an IPv6 address that is made from one
}

// Registries asks the internet registries with RDAP. Only what the user has
// asked about is sent, and only to the registry that has it. IANA tells which
// one that is, and is not told what it is for.
type Registries struct {
	client  *http.Client
	resolve func(ctx context.Context, name, family string) (netip.Addr, error) // nil is DNS
	iana    string

	mu    sync.Mutex
	lists map[string]registryList
}

type registryList struct {
	at       time.Time
	services []service
}

type service struct {
	keys []string
	url  string
}

const (
	listsLast = 24 * time.Hour
	mostRDAP  = 4 << 20
	mostText  = 200
)

var errOwner = errors.New("write an address, a name, an AS number or a MAC address, such as 192.0.2.1, example.com, AS64500 or 00:00:5e:00:53:01")

func NewRegistries() *Registries {
	return &Registries{client: httpsClient(), iana: "https://data.iana.org/rdap/", lists: map[string]registryList{}}
}

func httpsClient() *http.Client {
	return &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 5 {
			return errors.New("the registry sent us to an address that is not safe")
		}
		return nil
	}}
}

// hostName has a dot, and does not end in a number as an address does.
// likeMAC is a MAC address with a digit too few, which is not for DNS.
var likeMAC = regexp.MustCompile(`(?i)^(([\da-f]{1,2}\.){4,}[\da-f]{1,2}|[\da-f]{4}\.[\da-f]{4}\.([\da-f]|[\da-f]{3})|([\da-f]+\.)+[\da-f])$`)

var hostName = regexp.MustCompile(`^([\p{L}\p{N}_-]+\.)+[\p{L}][\p{L}\p{N}-]*\.?$`)

// named finds the address of a name, and then who has that.
func (r *Registries) named(ctx context.Context, name string, makers *Makers) (*Owner, error) {
	find := r.resolve
	if find == nil {
		find = Resolve
	}
	a, err := find(ctx, name, "")
	if err != nil {
		return nil, err
	}
	o, err := r.Owner(ctx, a.WithZone("").String(), makers)
	if o != nil {
		o.Asked = name
	}
	return o, err
}

// Owner reads what the user has written, and asks the registry if it is public.
// A name is asked for in DNS first.
func (r *Registries) Owner(ctx context.Context, text string, makers *Makers) (*Owner, error) {
	text = strings.TrimSpace(text)
	if m, ok := parseMAC(text); ok {
		m.Maker, m.Block = makers.find(m.hex)
		return &Owner{Kind: "mac", Text: m.Colons, Mac: m, Abuse: []string{}}, nil
	}
	if n, ok := parseAS(text); ok {
		o := &Owner{Kind: "as", Text: "AS" + strconv.FormatUint(uint64(n), 10), Use: useAS(n), Abuse: []string{}}
		if o.Use != "public" {
			return o, nil
		}
		o.Use = ""
		return o, r.ask(ctx, o, "asn", "autnum/"+strconv.FormatUint(uint64(n), 10), func(key string) int { return inRange(key, n) })
	}
	if len(text) <= 253 && hostName.MatchString(text) && !likeMAC.MatchString(text) {
		return r.named(ctx, text, makers)
	}
	p, err := parse(strings.Trim(text, "[]"))
	if err != nil {
		return nil, errOwner
	}
	p = p.Masked()
	o := &Owner{Kind: "address", Text: p.String(), Use: use(p), Abuse: []string{}}
	path := "ip/" + p.String()
	if p.IsSingleIP() {
		o.Text, path = p.Addr().String(), "ip/"+p.Addr().String()
		if m := macIn(p.Addr()); m != nil {
			m.Maker, m.Block = makers.find(m.hex)
			o.Mac = m
		}
	}
	if o.Use != "public" {
		return o, nil
	}
	o.Use = ""
	list := "ipv4"
	if p.Addr().Is6() {
		list = "ipv6"
	}
	return o, r.ask(ctx, o, list, path, func(key string) int {
		if k, err := netip.ParsePrefix(key); err == nil && k.Bits() <= p.Bits() && k.Contains(p.Addr()) {
			return k.Bits() + 1
		}
		return 0
	})
}

func parseAS(s string) (uint32, bool) {
	d := s
	if len(s) > 2 && strings.EqualFold(s[:2], "as") {
		d = strings.TrimSpace(s[2:])
	}
	if high, low, dotted := strings.Cut(d, "."); dotted { // 1.10, as some equipment writes them
		a, err1 := strconv.ParseUint(high, 10, 16)
		b, err2 := strconv.ParseUint(low, 10, 16)
		return uint32(a<<16 | b), err1 == nil && err2 == nil
	}
	n, err := strconv.ParseUint(d, 10, 32)
	return uint32(n), err == nil
}

func useAS(n uint32) string {
	switch {
	case n >= 64512 && n <= 65534 || n >= 4200000000 && n <= 4294967294:
		return "private"
	case n == 0 || n == 23456 || n == 65535 || n == 4294967295 || n >= 64496 && n <= 64511 || n >= 65536 && n <= 65551:
		return "special"
	}
	return "public"
}

func inRange(key string, n uint32) int {
	from, to, ok := strings.Cut(key, "-")
	if !ok {
		to = from
	}
	a, err1 := strconv.ParseUint(from, 10, 32)
	b, err2 := strconv.ParseUint(to, 10, 32)
	if err1 != nil || err2 != nil || uint64(n) < a || uint64(n) > b {
		return 0
	}
	return 1
}

// services gives one of IANA's lists of who has what.
func (r *Registries) services(ctx context.Context, name string) ([]service, error) {
	r.mu.Lock()
	l := r.lists[name]
	r.mu.Unlock()
	if l.services != nil && time.Since(l.at) < listsLast {
		return l.services, nil
	}
	var x struct {
		Services [][][]string `json:"services"`
	}
	if err := r.get(ctx, r.iana+name+".json", &x); err != nil {
		return nil, err
	}
	out := []service{}
	for _, s := range x.Services {
		if len(s) != 2 {
			continue
		}
		for _, u := range s[1] {
			if strings.HasPrefix(u, "https://") {
				out = append(out, service{s[0], strings.TrimSuffix(u, "/") + "/"})
				break
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("the registry gave an answer that GeekTerm does not understand")
	}
	r.mu.Lock()
	r.lists[name] = registryList{time.Now(), out}
	r.mu.Unlock()
	return out, nil
}

var errNobody = errors.New("no registry has it")

func (r *Registries) ask(ctx context.Context, o *Owner, list, path string, fits func(key string) int) error {
	services, err := r.services(ctx, list)
	if err != nil {
		return err
	}
	best, base := 0, ""
	for _, s := range services {
		for _, k := range s.keys {
			if n := fits(k); n > best {
				best, base = n, s.url
			}
		}
	}
	if base == "" {
		return errNobody
	}
	var x rdap
	if err := r.get(ctx, base+path, &x); err != nil {
		return err
	}
	x.into(o)
	return nil
}

func (r *Registries) get(ctx context.Context, address string, into any) error {
	b, err := fetch(ctx, r.client, address, mostRDAP)
	if err != nil {
		return err
	}
	if json.Unmarshal(b, into) != nil {
		return errors.New("the registry gave an answer that GeekTerm does not understand")
	}
	return nil
}

func fetch(ctx context.Context, c *http.Client, address string, most int64) ([]byte, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	q.Header.Set("Accept", "application/rdap+json, application/json, */*;q=0.5")
	q.Header.Set("User-Agent", "GeekTerm")
	a, err := c.Do(q)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%s did not answer", q.URL.Host)
	}
	defer a.Body.Close()
	switch {
	case a.StatusCode == http.StatusNotFound:
		return nil, errNobody
	case a.StatusCode == http.StatusTooManyRequests:
		return nil, fmt.Errorf("%s has been asked too often; try again later", a.Request.URL.Host)
	case a.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%s answered with error %d", a.Request.URL.Host, a.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(a.Body, most+1))
	if err != nil {
		return nil, fmt.Errorf("%s did not answer", a.Request.URL.Host)
	}
	if int64(len(b)) > most {
		return nil, errors.New("the answer is too long")
	}
	return b, nil
}

// rdap is the part of an answer that is used (RFC 9083).
type rdap struct {
	Handle  string   `json:"handle"`
	Start   string   `json:"startAddress"`
	End     string   `json:"endAddress"`
	StartAS uint32   `json:"startAutnum"`
	EndAS   uint32   `json:"endAutnum"`
	Name    string   `json:"name"`
	Country string   `json:"country"`
	Port43  string   `json:"port43"`
	Has     []entity `json:"entities"`
	Remarks []struct {
		Description []string `json:"description"`
	} `json:"remarks"`
	Events []struct {
		Action string `json:"eventAction"`
		Date   string `json:"eventDate"`
	} `json:"events"`
	CIDRs []struct {
		V4     string `json:"v4prefix"`
		V6     string `json:"v6prefix"`
		Length int    `json:"length"`
	} `json:"cidr0_cidrs"`
}

type entity struct {
	Roles []string          `json:"roles"`
	Card  []json.RawMessage `json:"vcardArray"`
	Has   []entity          `json:"entities"`
}

// field finds a text of the vCard, which is a list of [name, {}, type, value].
func (e entity) field(name string) string {
	if len(e.Card) < 2 {
		return ""
	}
	var all [][]any
	if json.Unmarshal(e.Card[1], &all) != nil {
		return ""
	}
	for _, f := range all {
		if len(f) > 3 && f[0] == name {
			if s, ok := f[3].(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

func (e entity) is(role string) bool {
	for _, r := range e.Roles {
		if r == role {
			return true
		}
	}
	return false
}

func (x rdap) into(o *Owner) {
	o.Name, o.Country, o.Registry = printable(x.Name), printable(x.Country), printable(x.Port43)
	switch {
	case len(x.CIDRs) > 0:
		l := []string{}
		for _, c := range x.CIDRs {
			l = append(l, c.V4+c.V6+"/"+strconv.Itoa(c.Length))
			if len(l) == 8 {
				break
			}
		}
		o.Range = printable(strings.Join(l, ", "))
	case x.Start != "":
		o.Range = printable(x.Start + " – " + x.End)
	case x.EndAS > x.StartAS:
		o.Range = fmt.Sprintf("AS%d – AS%d", x.StartAS, x.EndAS)
	}
	// Some registries also call the group that may change the record a holder.
	for _, e := range x.Has {
		if n := e.field("fn"); e.is("registrant") && n != "" && (o.Holder == "" || e.field("kind") == "org") {
			o.Holder = printable(n)
			if e.field("kind") == "org" {
				break
			}
		}
	}
	if o.Holder == "" && len(x.Remarks) > 0 && len(x.Remarks[0].Description) > 0 {
		o.Holder = printable(x.Remarks[0].Description[0])
	}
	var look func(l []entity, deep int)
	look = func(l []entity, deep int) {
		for _, e := range l {
			if m := printable(e.field("email")); e.is("abuse") && m != "" && len(o.Abuse) < 3 && !has(o.Abuse, m) {
				o.Abuse = append(o.Abuse, m)
			}
			if deep < 3 {
				look(e.Has, deep+1)
			}
		}
	}
	look(x.Has, 0)
	for _, e := range x.Events {
		if t, err := time.Parse(time.RFC3339, e.Date); err == nil && e.Action == "last changed" {
			o.Changed = t.Format(time.DateOnly)
		}
	}
}

func has(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// printable takes away what could make a text look like something else.
func printable(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	if s = strings.Join(strings.Fields(s), " "); utf8.RuneCountInString(s) > mostText {
		s = string([]rune(s)[:mostText]) + "…"
	}
	return s
}
