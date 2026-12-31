package credentials

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// These scripts stand in for the real programs, as their documentation
// describes them. They are no evidence that a real account works.
func script(t *testing.T, name, body string) (path, dir string) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture")
	}
	dir = t.TempDir()
	path = filepath.Join(dir, name)
	// Everything the program is started with goes to a file, to look for leaks.
	if err := os.WriteFile(path, []byte("#!/bin/sh\nD="+dir+"\necho \"$*\" >> $D/args\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, dir
}

const (
	itemID = "11111111-2222-3333-4444-555555555555"
	fakeBW = `
if [ -f $D/out ]; then S=unauthenticated; else S=locked; fi
[ "$BW_NOINTERACTION" = true ] || exit 9
if [ "$1" = status ]; then echo "{\"status\":\"$S\"}"; exit 0; fi
[ $S = locked ] || { echo "You are not logged in." >&2; exit 1; }
if [ "$1" = unlock ]; then
  [ "$GEEKTERM_BW" = "master 1" ] || { echo "Invalid master password." >&2; exit 1; }
  sleep 0.1; echo x >> $D/unlocks; wc -l < $D/unlocks | tr -d ' ' > $D/key; cat $D/key; exit 0
fi
[ -n "$BW_SESSION" ] && [ "$BW_SESSION" = "$(cat $D/key)" ] || { echo "Vault is locked." >&2; exit 1; }
case "$*" in
"get password ` + itemID + `") printf 'hunter2 \n';;
"get totp ` + itemID + `") echo 123456;;
"get item ` + itemID + `") echo '{"login":{"username":"admin","password":"hunter2","totp":null},"fields":[{"name":"enable/secret","value":"cisco","type":1},{"name":"none","value":null,"type":0}]}';;
"list items"*) echo '[{"id":"` + itemID + `","name":"core","type":1,"login":{"username":"admin","password":"hunter2"}},{"id":"--help","name":"bad"}]';;
*) echo "Not found." >&2; exit 1;;
esac`
)

type asks struct {
	n       atomic.Int32
	answers []string
	seen    []Unlock
	mu      sync.Mutex
}

func (a *asks) ctx() context.Context {
	return WithAsk(context.Background(), func(_ context.Context, u Unlock) (*Secret, error) {
		i := int(a.n.Add(1)) - 1
		a.mu.Lock()
		a.seen = append(a.seen, u)
		a.mu.Unlock()
		if i >= len(a.answers) {
			return nil, ErrCancelled
		}
		return NewSecret([]byte(a.answers[i])), nil
	})
}

func TestBitwarden(t *testing.T) {
	path, dir := script(t, "bw", fakeBW)
	b := NewBitwarden(path)
	reg := NewRegistry(b)
	ref := "bw://" + itemID + "/password"
	if _, err := reg.Resolve(context.Background(), ref); err != ErrLocked {
		t.Fatal(err)
	}
	a := &asks{answers: []string{"wrong", "master 1"}}
	s, err := reg.Resolve(a.ctx(), ref)
	if err != nil || s.Reveal() != "hunter2 " {
		t.Fatal(err)
	}
	if a.n.Load() != 2 || a.seen[0] != (Unlock{Name: "Bitwarden"}) || !strings.Contains(a.seen[1].Detail, "Invalid master password") {
		t.Error(a.seen)
	}
	for ref, want := range map[string]string{"totp": "123456", "field/enable%2Fsecret": "cisco"} {
		if s, err := reg.Resolve(a.ctx(), "bw://"+itemID+"/"+ref); err != nil || s.Reveal() != want {
			t.Error(ref, err)
		}
	}
	for _, ref := range []string{"field/none", "field/other", "username"} {
		if _, err := reg.Resolve(a.ctx(), "bw://"+itemID+"/"+ref); err == nil {
			t.Error(ref, "resolved")
		}
	}
	if a.n.Load() != 2 {
		t.Error("asked again while open")
	}
	// Unlocked again by another program: the key is no longer good.
	os.WriteFile(filepath.Join(dir, "key"), []byte("other"), 0o600)
	a = &asks{answers: []string{"master 1"}}
	if s, err := reg.Resolve(a.ctx(), ref); err != nil || s.Reveal() != "hunter2 " || a.n.Load() != 1 {
		t.Error(err, a.n.Load())
	}
	list, err := b.Search(context.Background(), "", "core")
	if err != nil || len(list) != 1 || list[0] != (OPEntry{itemID, "core", "admin"}) {
		t.Error(list, err)
	}
	f, err := b.Fields(context.Background(), "", itemID)
	if err != nil || len(f) != 3 || f[2].Ref != "bw://"+itemID+"/field/enable%2Fsecret" || reg.Validate(f[2].Ref) != nil {
		t.Error(f, err)
	}
	j, _ := json.Marshal([]any{f, list})
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	for _, leak := range []string{"hunter2", "cisco", "123456", "master"} {
		if strings.Contains(string(j)+string(args), leak) {
			t.Errorf("%q leaked", leak)
		}
	}
	for _, q := range []string{"--help", "a&calc", "a\"b", "%PATH%"} {
		if _, err := b.Search(context.Background(), "", q); err == nil {
			t.Errorf("%q was passed on", q)
		}
	}
	reg.Lock()
	if _, err := reg.Resolve(context.Background(), ref); err != ErrLocked {
		t.Error("not locked", err)
	}
	if _, err := reg.Resolve((&asks{}).ctx(), ref); err != ErrCancelled {
		t.Error(err)
	}
	if err := reg.Unlock(context.Background(), "bw", "", NewSecret([]byte("no"))); err == nil || !strings.Contains(err.Error(), "Invalid master password") {
		t.Error(err)
	}
	if err := reg.Unlock(context.Background(), "bw", "", NewSecret([]byte("master 1"))); err != nil {
		t.Error(err)
	}
	reg.Lock()
	os.WriteFile(filepath.Join(dir, "out"), nil, 0o600)
	a = &asks{answers: []string{"master 1"}}
	if _, err := reg.Resolve(a.ctx(), ref); err != ErrBWLogin || a.n.Load() != 0 {
		t.Error("the password was asked for before the login was checked", err)
	}
	for _, bad := range []string{"bw://", "bw://x/password", "bw://" + itemID, "bw://" + itemID + "/notes", "bw://" + itemID + "/password/x", "bw://" + itemID + "/field/", "bw://{" + itemID + "}/password"} {
		if reg.Validate(bad) == nil {
			t.Error(bad, "is valid")
		}
	}
}

// Many terminals that start at once ask in each their own window. One answer
// must do for all, and take the other questions away.
func TestOneAnswerOpensForAll(t *testing.T) {
	path, dir := script(t, "bw", fakeBW)
	reg := NewRegistry(NewBitwarden(path))
	const n = 6
	var asked, withdrawn atomic.Int32
	ctx := WithAsk(context.Background(), func(ctx context.Context, _ Unlock) (*Secret, error) {
		if asked.Add(1) == n { // the last one is the one in sight
			return NewSecret([]byte("master 1")), nil
		}
		<-ctx.Done()
		withdrawn.Add(1)
		return nil, ctx.Err()
	})
	var all sync.WaitGroup
	for range n {
		all.Go(func() {
			if s, err := reg.Resolve(ctx, "bw://"+itemID+"/password"); err != nil || s.Reveal() != "hunter2 " {
				t.Error(err)
			}
		})
	}
	all.Wait()
	b, _ := os.ReadFile(filepath.Join(dir, "unlocks"))
	if withdrawn.Load() != n-1 || string(b) != "x\n" {
		t.Error(withdrawn.Load(), string(b))
	}
}

func TestLocksByItself(t *testing.T) {
	b := newBox()
	b.keep = 400 * time.Millisecond // a busy computer oversleeps
	b.set([]byte("key"), b.locks)
	kept := b.key
	for range 4 {
		time.Sleep(150 * time.Millisecond)
		if b.get() == nil {
			t.Fatal("locked while in use")
		}
	}
	locked := func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.key == nil
	}
	for end := time.Now().Add(10 * time.Second); !locked() && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.key != nil || string(kept) != "\x00\x00\x00" {
		t.Error("still in memory")
	}
}

const fakeKP = `
C=$1; shift
read -r PW; echo "Enter password to unlock $DB: " >&2; echo >&2
[ "$PW" = "db pass æ" ] || case " $* " in *" --no-password "*) ;; *) echo "Error while reading the database: Invalid credentials were provided." >&2; exit 1;; esac
case "$C $*" in
*"/Net/core --show-protected --attributes=Password") echo 'hunter2';;
*"/Net/core --totp") echo 123456;;
ls*--flatten) printf 'Net/\nNet/core\nNet/Empty/\nNet/Empty/[empty]\nRecycle Bin/old\nroot entry\n';;
ls*) echo Net/;;
*) echo "Could not find entry with path x." >&2; exit 1;;
esac`

func TestKeePassXC(t *testing.T) {
	path, dir := script(t, "keepassxc-cli", fakeKP)
	db, key := filepath.Join(dir, "my net.kdbx"), filepath.Join(dir, "a&b.key")
	os.WriteFile(db, nil, 0o600)
	os.WriteFile(key, nil, 0o600)
	t.Setenv("DB", db)
	k := NewKeePassXC(path)
	reg := NewRegistry(k)
	place, err := k.Place(db, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.Search(context.Background(), place, ""); err != ErrLocked {
		t.Fatal(err)
	}
	if err := reg.Unlock(context.Background(), "keepassxc", place, NewSecret([]byte("no"))); err == nil || err.Error() != "KeePassXC: Error while reading the database: Invalid credentials were provided." {
		t.Error(err)
	}
	if err := reg.Unlock(context.Background(), "keepassxc", place, NewSecret([]byte("db pass æ"))); err != nil {
		t.Fatal(err)
	}
	list, err := k.Search(context.Background(), place, "")
	if err != nil || !slices.Equal(list, []OPEntry{{"/Net/core", "core", "Net"}, {"/root entry", "root entry", ""}}) {
		t.Error(list, err)
	}
	if list, _ := k.Search(context.Background(), place, "NET cor"); len(list) != 1 {
		t.Error(list)
	}
	f, err := k.Fields(context.Background(), place, "/Net/core")
	if err != nil || len(f) != 3 {
		t.Fatal(f, err)
	}
	if s, err := reg.Resolve(context.Background(), f[1].Ref); err != nil || s.Reveal() != "hunter2" {
		t.Error(f[1].Ref, err)
	}
	if s, err := reg.Resolve(context.Background(), f[2].Ref); err != nil || s.Reveal() != "123456" {
		t.Error(f[2].Ref, err)
	}
	if _, err := reg.Resolve(context.Background(), f[0].Ref); err == nil || !strings.Contains(err.Error(), "Could not find entry") {
		t.Error(err)
	}
	// Another key file is another lock, and an empty password means there is none.
	withKey, _ := k.Place(db, key)
	a := &asks{answers: []string{""}}
	if _, err := k.Search(a.ctx(), withKey, ""); err != nil || a.n.Load() != 1 || a.seen[0].Name != "KeePassXC: my net.kdbx" {
		t.Error(err, a.seen)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if strings.Contains(string(args), "db pass") || !strings.Contains(string(args), "--key-file "+key+" --no-password") {
		t.Error(string(args))
	}
	reg.Lock()
	os.Remove(db)
	a = &asks{answers: []string{"db pass æ"}}
	if _, err := reg.Resolve(a.ctx(), f[1].Ref); err == nil || a.n.Load() != 0 {
		t.Error("asked for a file that is gone", err)
	}
	for _, bad := range []string{place, "keepassxc://host/x?entry=/a&field=b", "keepassxc:///x?entry=-a&field=b", "keepassxc:///x?entry=/a", "keepassxc:///x?entry=/a%0a&field=b", "keepassxc:x", "keepassxc:///x?entry=/&field=b"} {
		if reg.Validate(bad) == nil {
			t.Error(bad, "is valid")
		}
	}
}

func TestKeePassXCPaths(t *testing.T) {
	x := kdbx{localPath("/C:/Users/me/a b.kdbx"), "", "/Net/æ & ?/x", "Password"}
	if got := x.String(); got != "keepassxc:///C:/Users/me/a%20b.kdbx?entry=/Net/%C3%A6+%26+%3F/x&field=Password" {
		t.Error(got)
	}
	if runtime.GOOS == "windows" {
		for _, db := range []string{`C:\Users\me\a b.kdbx`, `\\server\share\n.kdbx`} {
			y := kdbx{db: db, entry: "/a", field: "b"}
			if got, err := parseKDBX(y.String()); err != nil || got != y {
				t.Error(got, err)
			}
		}
	}
}

func TestVault(t *testing.T) {
	path, dir := script(t, "vault", `case "$*" in
"kv get -address=https://vault.lan:8200 -mount=secret -field=password -namespace=noc net/core") printf hunter2;;
*net/closed) printf 'Error making API request.\nCode: 403. Errors:\n\n* permission denied\n' >&2; exit 2;;
*) echo "No value found at secret/data/x" >&2; exit 2;;
esac`)
	v := NewRegistry(Vault{Path: path})
	if s, err := v.Resolve(context.Background(), "vault://vault.lan:8200/secret/net/core?namespace=noc#password"); err != nil || s.Reveal() != "hunter2" {
		t.Error(err)
	}
	if _, err := v.Resolve(context.Background(), "vault://vault.lan/secret/net/closed#password"); err != ErrVaultLogin {
		t.Error(err)
	}
	if _, err := v.Resolve(context.Background(), "vault://vault.lan/secret/x#password"); err == nil || !strings.Contains(err.Error(), "No value found") {
		t.Error(err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	n := len(args)
	for _, bad := range []string{"vault:///secret/x#f", "vault://u:p@h/secret/x#f", "vault://h/secret#f", "vault://h/secret/x", "vault://h/secret/-x#f", "vault://h/secret/x/#f", "vault://h,x/secret/x#f"} {
		if _, err := v.Resolve(context.Background(), bad); err == nil {
			t.Error(bad, "is valid")
		}
	}
	if args, _ = os.ReadFile(filepath.Join(dir, "args")); len(args) != n {
		t.Error("the program was started with a bad reference")
	}
}

func TestProgramThatHangs(t *testing.T) {
	path, _ := script(t, "vault", "exec sleep 20")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	from := time.Now()
	if _, err := (Vault{Path: path}).Resolve(ctx, "vault://h/secret/x#f"); !errors.Is(err, context.DeadlineExceeded) || time.Since(from) > 5*time.Second {
		t.Error(err, time.Since(from))
	}
}

// Locking counts also while a password manager is on its way to be opened.
func TestLockWhileOpening(t *testing.T) {
	b := newBox()
	ctx := WithAsk(context.Background(), func(context.Context, Unlock) (*Secret, error) { return NewSecret([]byte("pw")), nil })
	k, err := b.open(ctx, Unlock{}, func(context.Context, *Secret) ([]byte, error) {
		b.lock()
		return []byte("key"), nil
	})
	if !errors.Is(err, ErrLocked) || k != nil || b.get() != nil {
		t.Fatal(k, err, "it is open")
	}
	if k, err = b.open(ctx, Unlock{}, func(context.Context, *Secret) ([]byte, error) { return []byte("key"), nil }); err != nil || string(k) != "key" {
		t.Fatal(k, err)
	}
}
