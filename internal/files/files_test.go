package files

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/testssh"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type bench struct {
	key ssh.PublicKey // of the server
	*Manager
	far, near string // folders on this computer
	dir       string // far, as the server writes it
	client    *ssh.Client
	mu        sync.Mutex
	seen      []Transfer
}

func start2(t *testing.T, o testssh.Options) *bench {
	t.Helper()
	b := &bench{far: real(t, t.TempDir()), near: real(t, t.TempDir())}
	if b.dir = filepath.ToSlash(b.far); b.dir[0] != '/' {
		b.dir = "/" + b.dir // /C:/Users
	}
	if !o.Silent && !o.Stuck {
		o.Files = b.far
	}
	o.Config = func(c *ssh.ServerConfig) { c.NoClientAuth = true }
	srv := testssh.Start(t, o)
	c, err := ssh.Dial("tcp", srv.Addr, &ssh.ClientConfig{User: "u", HostKeyCallback: ssh.FixedHostKey(srv.Key.PublicKey())})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	b.client, b.key = c, srv.Key.PublicKey()
	b.Manager = &Manager{
		Client: func(id string) (*ssh.Client, error) {
			if id != "t" {
				return nil, errors.New("no such terminal")
			}
			return c, nil
		},
		Emit: func(x Transfer) { b.mu.Lock(); b.seen = append(b.seen, x); b.mu.Unlock() },
	}
	return b
}

func real(t *testing.T, p string) string {
	p, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func write(t *testing.T, b []byte, parts ...string) string {
	t.Helper()
	p := filepath.Join(parts...)
	if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, b, 0o644)); err != nil {
		t.Fatal(err)
	}
	return p
}

func read(t *testing.T, parts ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(parts...))
	if err != nil {
		t.Error(err)
	}
	return string(b)
}

func (b *bench) last(t *testing.T) Transfer {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if l := b.Transfers("t"); len(l) > 0 && ended(l[len(l)-1].State) {
			return l[len(l)-1]
		}
	}
	t.Fatalf("not finished: %+v", b.Transfers("t"))
	return Transfer{}
}

func names(dir string) (out []string) {
	l, _ := os.ReadDir(dir)
	for _, e := range l {
		out = append(out, e.Name())
	}
	return
}

func TestBrowse(t *testing.T) {
	b, ctx := start2(t, testssh.Options{}), context.Background()
	write(t, []byte("12345"), b.far, "b.txt")
	os.Mkdir(filepath.Join(b.far, "Zdir"), 0o755)
	os.Symlink("Zdir", filepath.Join(b.far, "link"))
	l, err := b.List(ctx, "t", "")
	if err != nil {
		t.Fatal(err)
	}
	if l.Path != b.dir || len(l.Entries) != 3 || l.Entries[0].Name != "Zdir" || l.Entries[1].Size != 5 || !l.Entries[2].Link || !l.Entries[2].Dir {
		t.Errorf("%+v", l)
	}
	if err := errors.Join(b.Mkdir(ctx, "t", l.Path, "new"), b.Rename(ctx, "t", l.Path, "b.txt", "c.txt"), b.Chmod(ctx, "t", l.Path, "c.txt", 0o600)); err != nil {
		t.Fatal(err)
	}
	if i, err := os.Stat(filepath.Join(b.far, "c.txt")); err != nil || runtime.GOOS != "windows" && i.Mode().Perm() != 0o600 {
		t.Error(i, err)
	}
	write(t, []byte("keep"), b.far, "d.txt")
	for what, err := range map[string]error{
		"rename over a file": b.Rename(ctx, "t", l.Path, "c.txt", "d.txt"),
		"rename out":         b.Rename(ctx, "t", l.Path, "c.txt", "../x"),
		"mkdir in use":       b.Mkdir(ctx, "t", l.Path, "new"),
		"delete parent":      b.Delete(ctx, "t", l.Path, []string{".."}),
		"delete nothing":     b.Delete(ctx, "t", l.Path, []string{""}),
		"wrong terminal":     b.Mkdir(ctx, "other", l.Path, "x"),
		"setuid":             b.Chmod(ctx, "t", l.Path, "c.txt", 0o4777),
	} {
		if err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
	if err := b.Mkdir(ctx, "t", l.Path, "new"); err == nil || err.Error() != "the name is in use" {
		t.Error(err)
	}
	if err := plain(&sftp.StatusError{Code: 4}); !strings.Contains(err.Error(), "does not say why") {
		t.Error(err)
	}
	if read(t, b.far, "d.txt") != "keep" {
		t.Error("replaced")
	}
	if _, err := b.List(ctx, "t", "/no/such"); err == nil || err.Error() != "the file or folder does not exist" {
		t.Error(err)
	}
}

func TestDeleteDoesNotFollowLinks(t *testing.T) {
	b := start2(t, testssh.Options{})
	outside := write(t, []byte("x"), t.TempDir(), "safe.txt")
	write(t, nil, b.far, "d", "sub", "f")
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(b.far, "d", "out")); err != nil {
		t.Skip(err)
	}
	if err := b.Delete(context.Background(), "t", b.dir, []string{"d"}); err != nil {
		t.Fatal(err)
	}
	if read(t, outside) != "x" || len(names(b.far)) != 0 {
		t.Error("wrong things were deleted", names(b.far))
	}
}

func TestDownload(t *testing.T) {
	b := start2(t, testssh.Options{})
	big := make([]byte, 3<<20+17)
	rand.Read(big)
	at := write(t, big, b.far, "big.bin")
	when := time.Unix(1700000000, 0)
	os.Chtimes(at, when, when)
	write(t, []byte("in"), b.far, "dir", "sub", "x.txt")
	write(t, nil, b.far, "dir", "empty")
	os.Symlink("..", filepath.Join(b.far, "dir", "loop"))
	write(t, []byte("mine"), b.near, "big.bin")
	if err := b.Download("t", b.dir, []string{"big.bin", "dir"}, b.near); err != nil {
		t.Fatal(err)
	}
	x := b.last(t)
	if x.State != "done" || x.Files != 3 || x.Done != x.Total || x.Total != int64(len(big)+2) || (runtime.GOOS != "windows" && x.Skipped != 1) {
		t.Errorf("%+v", x)
	}
	if read(t, b.near, "big.bin") != "mine" {
		t.Error("a local file was replaced")
	}
	if read(t, b.near, "big (2).bin") != string(big) || read(t, b.near, "dir", "sub", "x.txt") != "in" || read(t, b.near, "dir", "empty") != "" {
		t.Error("content")
	}
	if i, err := os.Stat(filepath.Join(b.near, "big (2).bin")); err != nil || !i.ModTime().Equal(when) {
		t.Error(i, err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.seen) < 3 {
		t.Error("no progress was told")
	}
	b.Clear("t")
	if len(b.Transfers("t")) != 0 {
		t.Error("not cleared")
	}
	if b.Download("t", b.dir, []string{"../etc"}, b.near) == nil {
		t.Error("a path was accepted as a name")
	}
}

func TestNamesFromTheServer(t *testing.T) {
	for in, want := range map[string]string{
		`..\..\evil.exe`: `.._.._evil.exe`, "a:b": "a_b", "nul.txt": "_nul.txt", "x. ": "x", "...": "_", "a\x1b[2Jb": "a_[2Jb", "\u202etxt.exe": "_txt.exe", "æ ø.cfg": "æ ø.cfg", ".profile": ".profile",
	} {
		if got := localName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if numbered(".profile", 2) != ".profile (2)" || numbered("a.tar.gz", 3) != "a.tar (3).gz" {
		t.Error("numbers")
	}
	if runtime.GOOS == "windows" {
		return
	}
	b := start2(t, testssh.Options{})
	write(t, []byte("1"), b.far, "d", `a:b`)
	write(t, []byte("2"), b.far, "d", `a?b`)
	b.Download("t", b.dir, []string{"d"}, b.near)
	if x := b.last(t); x.State != "done" || !slices.Equal(names(filepath.Join(b.near, "d")), []string{"a_b", "a_b (2)"}) {
		t.Error(x, names(filepath.Join(b.near, "d")))
	}
}

func TestUpload(t *testing.T) {
	b, ctx := start2(t, testssh.Options{}), context.Background()
	big := bytes.Repeat([]byte("0123456789abcdef"), 200_000)
	f := write(t, big, b.near, "big.bin")
	write(t, []byte("in"), b.near, "tree", "sub", "x")
	os.Symlink(f, filepath.Join(b.near, "tree", "ln"))
	write(t, []byte("old and longer than the new one"), b.far, "note")
	note := write(t, []byte("new"), b.near, "note")
	id := b.Pick([]string{f, filepath.Join(b.near, "tree"), note})
	p, err := b.Compare(ctx, "t", b.dir, id)
	if err != nil || len(p.Names) != 3 || !slices.Equal(p.InUse, []string{"note"}) {
		t.Fatalf("%+v %v", p, err)
	}
	b.Upload("t", b.dir, id, false)
	if x := b.last(t); x.State != "failed" || !strings.Contains(x.Error, "the name is in use") {
		t.Errorf("%+v", x)
	}
	if !strings.HasPrefix(read(t, b.far, "note"), "old") {
		t.Error("replaced without permission")
	}
	if b.Upload("t", b.dir, id, true) == nil {
		t.Error("a choice was used twice")
	}
	b.Upload("t", b.dir, b.Pick([]string{f, filepath.Join(b.near, "tree"), note}), true)
	if x := b.last(t); x.State != "done" || x.Files != 3 || x.Done != x.Total || (runtime.GOOS != "windows" && x.Skipped != 1) {
		t.Errorf("%+v", x)
	}
	if read(t, b.far, "big.bin") != string(big) || read(t, b.far, "tree", "sub", "x") != "in" || read(t, b.far, "note") != "new" {
		t.Error("content")
	}
}

func TestCancelLeavesNothing(t *testing.T) {
	b := start2(t, testssh.Options{})
	big := make([]byte, 64<<20)
	write(t, big, b.far, "down.bin")
	up := write(t, big, b.near, "up.bin")
	for _, isUp := range []bool{false, true} {
		if isUp {
			b.Upload("t", b.dir, b.Pick([]string{up}), false)
		} else {
			b.Download("t", b.dir, []string{"down.bin"}, b.near)
		}
		for {
			l := b.Transfers("t")
			if x := l[len(l)-1]; x.Done > 0 || ended(x.State) {
				b.Cancel(x.ID)
				break
			}
		}
		if x := b.last(t); x.State != "cancelled" {
			t.Errorf("%+v", x)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if a, z := names(b.near), names(b.far); len(a) != 1 || len(z) != 1 {
		t.Error("left behind:", a, z)
	}
	if l, err := b.List(context.Background(), "t", b.dir); err != nil || len(l.Entries) != 1 {
		t.Error("the channel is unusable after cancelling", err)
	}
}

func TestNoAnswerAndLostConnection(t *testing.T) {
	b := start2(t, testssh.Options{Silent: true})
	b.Limit = 200 * time.Millisecond
	if _, err := b.List(context.Background(), "t", ""); !errors.Is(err, errSilent) {
		t.Error(err)
	}
	// A server that stops answering later must not hold up the next transfer.
	b = start2(t, testssh.Options{Stuck: true})
	b.Limit = 200 * time.Millisecond
	b.Download("t", "/", []string{"f"}, b.near)
	if x := b.last(t); x.State != "failed" || !strings.Contains(x.Error, errSilent.Error()) {
		t.Errorf("%+v", x)
	}
	b.Limit = time.Minute
	b.Download("t", "/", []string{"f"}, b.near)
	for b.Transfers("t")[1].State == "waiting" {
		time.Sleep(time.Millisecond)
	}
	b.Cancel(b.Transfers("t")[1].ID)
	if x := b.last(t); x.State != "cancelled" {
		t.Errorf("%+v", x)
	}
	b = start2(t, testssh.Options{})
	write(t, make([]byte, 64<<20), b.far, "f")
	b.Download("t", b.dir, []string{"f"}, b.near)
	for b.Transfers("t")[0].Done == 0 && !ended(b.Transfers("t")[0].State) {
	}
	b.client.Close()
	if x := b.last(t); x.State != "failed" || x.Error == "" {
		t.Errorf("%+v", x)
	}
	if len(names(b.near)) != 0 {
		t.Error("half a file was left", names(b.near))
	}
	b.End("t")
	if len(b.Transfers("t")) != 0 {
		t.Error("kept")
	}
}

// The same work against OpenSSH's own server, where there is one.
func TestOpenSSH(t *testing.T) {
	const program = "/usr/libexec/sftp-server"
	if _, err := os.Stat(program); err != nil {
		t.Skip("no OpenSSH SFTP server")
	}
	b, ctx := start2(t, testssh.Options{Program: program}), context.Background()
	big := make([]byte, 5<<20+3)
	rand.Read(big)
	src := write(t, big, b.near, "big.bin")
	l, err := b.List(ctx, "t", "")
	if err != nil || l.Path != b.far {
		t.Fatal(l, err)
	}
	if err := errors.Join(b.Mkdir(ctx, "t", b.dir, "d"), b.Upload("t", b.dir+"/d", b.Pick([]string{src}), false)); err != nil {
		t.Fatal(err)
	}
	if x := b.last(t); x.State != "done" || read(t, b.far, "d", "big.bin") != string(big) {
		t.Errorf("%+v", x)
	}
	b.Clear("t")
	b.Download("t", b.dir, []string{"d"}, b.near)
	if x := b.last(t); x.State != "done" || read(t, b.near, "d", "big.bin") != string(big) {
		t.Errorf("%+v", x)
	}
	if err := errors.Join(b.Rename(ctx, "t", b.dir, "d", "e"), b.Chmod(ctx, "t", b.dir, "e", 0o700), b.Delete(ctx, "t", b.dir, []string{"e"})); err != nil {
		t.Error(err)
	}
	if _, err := b.List(ctx, "t", b.dir+"/e"); err == nil || err.Error() != "the file or folder does not exist" {
		t.Error(err)
	}
}

// A file that is replaced is whole at every moment, and stays what it was.
func TestReplaceWhole(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("rights and links of Unix")
	}
	o := testssh.Options{}
	if _, err := os.Stat("/usr/libexec/sftp-server"); err == nil {
		o.Program = "/usr/libexec/sftp-server"
	}
	b := start2(t, o)
	big := make([]byte, 64<<20)
	rand.Read(big)
	send := func(content []byte, name string) Transfer {
		b.Upload("t", b.dir, b.Pick([]string{write(t, content, b.near, name)}), true)
		return b.last(t)
	}
	old := write(t, []byte("old"), b.far, "f")
	os.Chmod(old, 0o640)
	write(t, []byte("target"), b.far, "real")
	os.Symlink("real", filepath.Join(b.far, "link"))
	os.Chmod(write(t, []byte("kept"), b.far, "locked"), 0o444)

	// Until the end others see the old one, and nobody reads the new one early.
	b.Upload("t", b.dir, b.Pick([]string{write(t, big, b.near, "f")}), true)
	seen := false
	for l := b.Transfers("t"); !ended(l[len(l)-1].State); l = b.Transfers("t") {
		if c, _ := os.ReadFile(old); len(c) != 3 && len(c) != len(big) {
			t.Fatalf("%d bytes were there", len(c))
		}
		for _, n := range names(b.far) {
			if i, err := os.Stat(filepath.Join(b.far, n)); err == nil && strings.HasPrefix(n, ".geekterm-") && i.Size() > 0 && i.Size() < int64(len(big)) {
				seen = true
				if i.Mode().Perm() != 0o600 {
					t.Fatal(i.Mode())
				}
			}
		}
	}
	if x := b.last(t); x.State != "done" || x.Done != x.Total || !seen || read(t, old) != string(big) {
		t.Errorf("%+v seen %v", x, seen)
	}
	if i, _ := os.Stat(old); i.Mode().Perm() != 0o640 {
		t.Error(i.Mode())
	}
	// Stopped in the middle, the old one is still there.
	n := len(b.Transfers("t"))
	b.Upload("t", b.dir, b.Pick([]string{write(t, make([]byte, 64<<20), b.near, "f")}), true)
	for {
		if l := b.Transfers("t"); len(l) > n && l[n].Done > 1<<20 {
			b.Cancel(l[n].ID)
			break
		}
	}
	if x := b.last(t); x.State != "cancelled" || read(t, old) != string(big) {
		t.Errorf("%+v", x)
	}
	// A link stays one, and what may not be written is not replaced.
	if x := send([]byte("through"), "link"); x.State != "done" || read(t, b.far, "real") != "through" {
		t.Errorf("%+v", x)
	}
	if i, _ := os.Lstat(filepath.Join(b.far, "link")); i.Mode()&os.ModeSymlink == 0 {
		t.Error("the link is gone")
	}
	if os.Getuid() != 0 {
		if x := send([]byte("no"), "locked"); x.State != "failed" || read(t, b.far, "locked") != "kept" {
			t.Errorf("%+v", x)
		}
	}
	// Where nothing new can be made, the file itself is written.
	shut := filepath.Dir(write(t, []byte("a"), b.far, "shut", "f"))
	os.Chmod(shut, 0o555)
	defer os.Chmod(shut, 0o755)
	b.Upload("t", b.dir+"/shut", b.Pick([]string{write(t, []byte("b"), b.near, "f")}), true)
	if x := b.last(t); x.State != "done" || read(t, shut, "f") != "b" {
		t.Errorf("%+v", x)
	}
	if n := names(b.far); len(n) != 5 {
		t.Error("left behind", n)
	}
}

func TestErrorsFromThisComputer(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("needs an ordinary user on a Unix system")
	}
	b := start2(t, testssh.Options{})
	write(t, []byte("x"), b.far, "f")
	os.Chmod(b.near, 0o500)
	b.Download("t", b.dir, []string{"f"}, b.near)
	if x := b.last(t); x.State != "failed" || strings.Contains(x.Error, "server") {
		t.Errorf("%+v", x)
	}
	if !errors.Is(fs.ErrPermission, fs.ErrPermission) || errors.Is(here(fs.ErrPermission), fs.ErrPermission) {
		t.Error("a local error looks like one from the server")
	}
}
