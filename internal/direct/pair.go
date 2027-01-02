package direct

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/geekterm/geekterm/internal/cloud"
	"golang.org/x/crypto/argon2"
)

// How two computers meet: one shows a code, which is typed on the other. Both
// then prove, over TLS, that they know it. The proof is tied to that very
// connection and to both keys, so that somebody in between cannot pass it on.
// The code has 60 bits, is used once, and lives for ten minutes: whoever gets a
// proof by pretending to be the other computer has no time to find it.

const (
	letters   = "0123456789ABCDEFGHJKMNPQRSTVWXYZ" // none that look like another
	codeSize  = 12
	codeLife  = 10 * time.Minute
	codeTries = 5
)

var (
	ErrCode     = errors.New("the code is not right; look at it again on the other computer")
	ErrNoCode   = errors.New("the other computer does not show a code; choose “Show a code” on it, and try again")
	ErrTries    = errors.New("somebody typed a wrong code too many times; show a new one")
	ErrNotThere = errors.New("the other computer does not answer. Is GeekTerm open and showing the code there? A firewall may also stop it: then show the code on this computer and type it on the other one")
	errBoth     = errors.New("both computers are synchronised with others already. Turn the synchronisation off on the one you want to move, and connect again. Its data stays on it")
	errAlready  = errors.New("these two computers are synchronised with each other already")
)

// Meeting is what the program does when two computers have met.
type Meeting struct {
	// Group gives the synchronisation of this computer, and nil for none.
	Group func() *cloud.Folder
	// Begin starts one here.
	Begin func(context.Context) (*cloud.Folder, error)
	// Join takes part in the one of the other.
	Join func(ctx context.Context, id, line string, back bool, key []byte) (*cloud.Folder, error)
	// Done is called at the end. name is the other computer.
	Done func(name string, joined bool, err error)
}

type offer struct {
	salt  []byte
	key   []byte
	until time.Time
	meet  Meeting
	tries atomic.Int32
	used  atomic.Bool
	id    string // for those that look; it says nothing else
}

func stretch(code string, salt []byte) []byte {
	return argon2.IDKey([]byte(code), salt, 3, 64<<10, 4, 32)
}

// Tidy makes a code that was typed look like the one that was shown.
func Tidy(code string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case 'O':
			return '0'
		case 'I', 'L':
			return '1'
		}
		if !strings.ContainsRune(letters, r) {
			return -1
		}
		return r
	}, strings.ToUpper(code))
}

// Offer shows a code that lets one computer in. An earlier one is worth nothing
// after it. It ends with ctx too.
func (n *Node) Offer(ctx context.Context, meet Meeting) (code string, until time.Time) {
	b := make([]byte, codeSize)
	rand.Read(b)
	for i := range b {
		b[i] = letters[b[i]%32] // 256 is a multiple of 32, so all are as likely
	}
	o := &offer{salt: make([]byte, 16), until: time.Now().Add(codeLife), meet: meet}
	rand.Read(o.salt)
	o.key = stretch(string(b), o.salt)
	o.id = rand.Text()[:10]
	n.mu.Lock()
	n.offer = o
	n.mu.Unlock()
	context.AfterFunc(ctx, func() { n.withdraw(o) })
	return string(b[:4]) + "-" + string(b[4:8]) + "-" + string(b[8:]), o.until
}

// withdraw makes a code worthless. nil is for whichever there is.
func (n *Node) withdraw(o *offer) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if o == nil || n.offer == o {
		n.offer = nil
	}
}

func (n *Node) Withdraw() { n.withdraw(nil) }

func (n *Node) offering() *offer {
	n.mu.Lock()
	defer n.mu.Unlock()
	if o := n.offer; o != nil && time.Now().Before(o.until) {
		return o
	}
	return nil
}

type greeting struct {
	Name  string `json:"name"`
	Group string `json:"group,omitempty"`
	Knows bool   `json:"knows,omitempty"` // the other one takes part
}

type invitation struct {
	ID   string `json:"id"`
	Line string `json:"line,omitempty"` // see cloud.Folder
	Back bool   `json:"back,omitempty"`
	Key  []byte `json:"key"`
}

func proof(key []byte, s tls.ConnectionState, role string, client, server []byte) ([]byte, error) {
	this, err := s.ExportKeyingMaterial("EXPORTER-geekterm-pair", nil, 32)
	if err != nil {
		return nil, err
	}
	m := hmac.New(sha256.New, key)
	m.Write(slices.Concat([]byte("geekterm pair "+role+"\n"), this, client, server))
	return m.Sum(nil), nil
}

// show is the end that shows the code. proven is called when the other one has
// shown that it knows it.
func (n *Node) show(c *tls.Conn, proven func()) {
	o := n.offering()
	if o == nil {
		return
	}
	s := c.ConnectionState()
	client, server := keyOf(s), n.Me().Key
	if sendNote(c, o.salt) != nil {
		return
	}
	got, err := receive(c, 32)
	if err != nil {
		return
	}
	// Counted before it is looked at, so that many at once do not get more.
	if o.tries.Add(1) > codeTries {
		return
	}
	want, err := proof(o.key, s, "typed", client, server)
	if err != nil || !hmac.Equal(got, want) {
		if o.tries.Load() >= codeTries && o.used.CompareAndSwap(false, true) {
			n.withdraw(o)
			o.meet.Done("", false, ErrTries)
		}
		_ = send(c, nil)
		return
	}
	if o != n.offering() || !o.used.CompareAndSwap(false, true) {
		return
	}
	n.withdraw(o)
	proven()
	mine, err := proof(o.key, s, "shown", client, server)
	if err != nil || send(c, mine) != nil {
		o.meet.Done("", false, ErrNotThere)
		return
	}
	n.meet(n.ctx, c, o.meet, true)
}

// Pair types a code that another computer shows. Address must have read addr.
func (n *Node) Pair(ctx context.Context, addr, code string, m Meeting) error {
	if !n.enter() {
		return ErrNotThere
	}
	defer n.wg.Done()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	defer context.AfterFunc(n.ctx, stop)()
	code = Tidy(code)
	if len(code) != codeSize {
		return ErrCode
	}
	c, _, err := n.connect(ctx, []string{addr}, protoPair, "")
	if err != nil {
		return ErrNotThere
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	var salt []byte
	if err := receiveNote(c, &salt); refused(err) || errors.Is(err, io.EOF) {
		return ErrNoCode
	} else if err != nil {
		return ErrNotThere
	}
	if len(salt) != 16 {
		return ErrNoCode
	}
	key := stretch(code, salt)
	s := c.ConnectionState()
	client, server := n.Me().Key, keyOf(s)
	mine, err := proof(key, s, "typed", client, server)
	if err != nil {
		return err
	}
	if err := send(c, mine); err != nil {
		return ErrNotThere
	}
	got, err := receive(c, 32)
	if err != nil {
		return ErrNoCode
	}
	want, err := proof(key, s, "shown", client, server)
	if err != nil || !hmac.Equal(got, want) {
		return ErrCode
	}
	return n.meet(ctx, c, m, false)
}

// meet goes on when both know who the other is.
func (n *Node) meet(ctx context.Context, c *tls.Conn, m Meeting, shows bool) error {
	device := cloud.Device(keyOf(c.ConnectionState()))
	name, joined, err := n.agree(ctx, c, m, shows, device)
	m.Done(name, joined, err)
	return err
}

func (n *Node) agree(ctx context.Context, c *tls.Conn, m Meeting, shows bool, device string) (name string, joined bool, err error) {
	mine := greeting{Name: Hostname()}
	f := m.Group()
	if f != nil {
		mine.Group, mine.Knows = f.ID, n.Others()[device] != nil
	}
	sent := make(chan error, 1)
	go func() { sent <- sendNote(c, mine) }()
	var theirs greeting
	if err := errors.Join(receiveNote(c, &theirs), <-sent); err != nil {
		return "", false, ErrNotThere
	}
	name = plain(theirs.Name)
	same := mine.Group != "" && mine.Group == theirs.Group
	switch {
	case same && mine.Knows && theirs.Knows:
		return name, false, errAlready
	case !same && mine.Group != "" && theirs.Group != "":
		return name, false, errBoth
	}
	if same {
		// One of them has lost the other. They only get to know each other again.
	} else if invites := mine.Group != "" || theirs.Group == "" && shows; invites {
		if f == nil {
			if f, err = m.Begin(ctx); err != nil {
				return name, false, err
			}
		}
		if err := sendNote(c, invitation{f.ID, f.Line, f.Back, f.Key}); err != nil {
			return name, false, ErrNotThere
		}
	} else {
		var i invitation
		if err := receiveNote(c, &i); err != nil || len(i.Key) != 32 || i.ID == "" || len(i.ID) > 64 || len(i.Line) > 64 {
			return name, false, ErrNotThere
		}
		if f, err = m.Join(ctx, i.ID, i.Line, i.Back, i.Key); err != nil {
			return name, false, err
		}
		joined = true
	}
	if err := n.Change(func(b *Book) {
		if !slices.Contains(b.Paired, device) {
			b.Paired = append(b.Paired, device)
		}
	}); err != nil {
		return name, joined, err
	}
	n.Use(f)
	if _, err := n.exchange(c, f, device); err != nil {
		return name, joined, ErrNotThere
	}
	if n.Others()[device] == nil {
		return name, joined, ErrNotThere
	}
	n.met(device, "")
	return name, joined, nil
}
