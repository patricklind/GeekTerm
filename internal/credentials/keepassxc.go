package credentials

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"unicode"
)

// KeePassXC opens a database file with KeePassXC's own `keepassxc-cli`. The
// database password goes to its standard input, and is kept in memory for a
// while, as the program needs it each time.
type KeePassXC struct {
	Path  string // override for tests; empty means search
	mu    sync.Mutex
	boxes map[string]*box
}

func NewKeePassXC(path string) *KeePassXC { return &KeePassXC{Path: path, boxes: map[string]*box{}} }

const keepass = "KeePassXC"

func (*KeePassXC) Scheme() string { return "keepassxc" }

func (k *KeePassXC) Lock() {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, b := range k.boxes {
		b.lock()
	}
}

// kdbx is a reference such as
// keepassxc:///home/me/net.kdbx?entry=/Switches/core&field=Password
type kdbx struct{ db, key, entry, field string }

var driveLetter = regexp.MustCompile(`^/[A-Za-z]:/`)

func parseKDBX(ref string) (x kdbx, err error) {
	bad := errors.New("expected keepassxc:///file.kdbx?entry=/Group/Entry&field=Password")
	u, err := url.Parse(ref)
	if err != nil || u.Host != "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return x, bad
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return x, bad
	}
	x = kdbx{localPath(u.Path), q.Get("key"), q.Get("entry"), q.Get("field")}
	if !filepath.IsAbs(x.db) || x.key != "" && !filepath.IsAbs(x.key) || strings.ContainsFunc(x.db+x.key+x.entry+x.field, unicode.IsControl) {
		return x, bad
	}
	// The slash also keeps the program from reading an entry as an option.
	if (x.entry != "" || x.field != "") && (!strings.HasPrefix(x.entry, "/") || len(x.entry) < 2 || x.field == "") {
		return x, bad
	}
	return x, nil
}

func localPath(p string) string {
	if driveLetter.MatchString(p) {
		p = p[1:]
	}
	return filepath.FromSlash(p)
}

func (x kdbx) String() string {
	p := filepath.ToSlash(x.db)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	q := url.Values{}
	for k, v := range map[string]string{"key": x.key, "entry": x.entry, "field": x.field} {
		if v != "" {
			q.Set(k, v)
		}
	}
	u := url.URL{Scheme: "keepassxc", Path: p, RawQuery: strings.ReplaceAll(q.Encode(), "%2F", "/")}
	return u.String()
}

func (*KeePassXC) Validate(ref string) error {
	x, err := parseKDBX(ref)
	if err == nil && x.entry == "" {
		err = errors.New("expected keepassxc:///file.kdbx?entry=/Group/Entry&field=Password")
	}
	return err
}

func (k *KeePassXC) Binary() (string, error) {
	if k.Path != "" {
		return k.Path, nil
	}
	var places []string
	switch runtime.GOOS {
	case "darwin":
		home, _ := os.UserHomeDir()
		const in = "Applications/KeePassXC.app/Contents/MacOS/keepassxc-cli"
		places = []string{"/" + in, filepath.Join(home, in)}
	case "windows":
		places = []string{filepath.Join(os.Getenv("ProgramFiles"), "KeePassXC", "keepassxc-cli.exe")}
	}
	return find("KeePassXC (keepassxc-cli) is not installed", "keepassxc-cli", places...)
}

func (k *KeePassXC) run(ctx context.Context, x kdbx, cmd string, args ...string) ([]byte, error) {
	bin, err := k.Binary()
	if err != nil {
		return nil, err
	}
	for _, p := range []string{x.db, x.key} { // before the password is asked for
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err != nil {
			return nil, errors.New(keepass + ": " + filepath.Base(p) + " cannot be found")
		}
	}
	exec := func(ctx context.Context, pw []byte, cmd string, args ...string) ([]byte, error) {
		all := []string{cmd}
		if x.key != "" {
			all = append(all, "--key-file", x.key)
			if len(pw) == 0 {
				all = append(all, "--no-password")
			}
		}
		in := append(append(make([]byte, 0, len(pw)+1), pw...), '\n')
		defer clear(in)
		out, err := program{name: keepass, bin: bin, in: in}.run(ctx, append(append(all, x.db), args...)...)
		var f *failed
		if errors.As(err, &f) {
			// The question comes first, on a line with the name of the file.
			if first, rest, _ := strings.Cut(f.text, "\n"); strings.Contains(first, x.db) && rest != "" {
				f.text = strings.TrimSpace(rest)
			}
		}
		return out, err
	}
	k.mu.Lock()
	id := x.db + "\x00" + x.key
	b := k.boxes[id]
	if b == nil {
		b = newBox()
		k.boxes[id] = b
	}
	k.mu.Unlock()
	pw, err := b.open(ctx, Unlock{Name: keepass + ": " + filepath.Base(x.db)}, func(ctx context.Context, pw *Secret) ([]byte, error) {
		out, err := exec(ctx, pw.Bytes(), "ls")
		clear(out)
		return append([]byte{}, pw.Bytes()...), err
	})
	if err != nil {
		return nil, err
	}
	defer clear(pw)
	return exec(ctx, pw, cmd, args...)
}

func (k *KeePassXC) Resolve(ctx context.Context, ref string) (*Secret, error) {
	x, err := parseKDBX(ref)
	if err != nil {
		return nil, err
	}
	what := []string{"--show-protected", "--attributes=" + x.field}
	if strings.EqualFold(x.field, "totp") {
		what = []string{"--totp"}
	}
	// The options go after the file here, which the program allows.
	out, err := k.run(ctx, x, "show", append([]string{x.entry}, what...)...)
	if err != nil {
		return nil, err
	}
	return value(keepass, line(out))
}

// Search lists the entries whose path has all the words. place is a reference
// without an entry.
func (k *KeePassXC) Search(ctx context.Context, place, q string) ([]OPEntry, error) {
	x, err := parseKDBX(place)
	if err != nil {
		return nil, err
	}
	out, err := k.run(ctx, x, "ls", "--recursive", "--flatten")
	if err != nil {
		return nil, err
	}
	list, words := []OPEntry{}, strings.Fields(strings.ToLower(q))
next:
	for _, p := range strings.Split(string(out), "\n") {
		p = strings.TrimSuffix(p, "\r")
		group, name := "", p
		if i := strings.LastIndex(p, "/"); i >= 0 {
			group, name = p[:i], p[i+1:]
		}
		// A group ends with a slash, and an empty one has a line that says so.
		if name == "" || strings.HasPrefix(name, "[") && strings.HasSuffix(name, "]") || strings.HasPrefix(p, "Recycle Bin/") {
			continue
		}
		for _, w := range words {
			if !strings.Contains(strings.ToLower(p), w) {
				continue next
			}
		}
		if list = append(list, OPEntry{ID: "/" + p, Label: name, Info: group}); len(list) == maxFound {
			break
		}
	}
	return list, nil
}

// Fields offers the standard ones. Others can be written in the reference.
func (k *KeePassXC) Fields(_ context.Context, place, id string) ([]OPField, error) {
	x, err := parseKDBX(place)
	if err != nil {
		return nil, err
	}
	list := []OPField{}
	for _, f := range [][2]string{{"username", "UserName"}, {"password", "Password"}, {"one-time code", "TOTP"}} {
		x.entry, x.field = id, f[1]
		if _, err := parseKDBX(x.String()); err != nil {
			return nil, err
		}
		list = append(list, OPField{Label: f[0], Ref: x.String()})
	}
	return list, nil
}

// Database is the file in a reference.
func (*KeePassXC) Database(place string) (string, error) {
	x, err := parseKDBX(place)
	return x.db, err
}

// Place makes the start of a reference from files that the user picked.
func (*KeePassXC) Place(db, key string) (string, error) {
	p := kdbx{db: db, key: key}.String()
	_, err := parseKDBX(p)
	return p, err
}
