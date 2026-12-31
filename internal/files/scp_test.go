package files

import (
	"bufio"
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/testssh"
	"golang.org/x/crypto/ssh"
)

// flash is a switch that has SCP and no SFTP.
type flash struct {
	mu    sync.Mutex
	files map[string][]byte
	ran   []string
	full  bool
	hang  bool
}

func (f *flash) run(cmd string, c ssh.Channel) uint32 {
	f.mu.Lock()
	f.ran = append(f.ran, cmd)
	f.mu.Unlock()
	r := bufio.NewReader(c)
	mode, name, _ := strings.Cut(strings.TrimPrefix(cmd, "scp "), " ")
	switch mode {
	case "-f":
		r.ReadByte()
		f.mu.Lock()
		b, ok := f.files[name]
		f.mu.Unlock()
		if !ok {
			fmt.Fprintf(c, "\x01scp: %s: No such \x1b[2Jfile\n", name)
			return 1
		}
		fmt.Fprintf(c, "C0644 %d ../../evil\n", len(b))
		r.ReadByte()
		if f.hang {
			c.Write(b[:len(b)/2])
			time.Sleep(time.Second)
			return 1
		}
		c.Write(b)
		c.Write([]byte{0})
		r.ReadByte()
	case "-t":
		c.Write([]byte{0})
		head, _ := r.ReadString('\n')
		var perm, size int
		var called string
		fmt.Sscanf(head, "C%o %d %s", &perm, &size, &called)
		c.Write([]byte{0})
		b := make([]byte, size)
		io.ReadFull(r, b)
		r.ReadByte()
		if f.full {
			fmt.Fprint(c, "\x01no space left on flash\n")
			return 1
		}
		f.mu.Lock()
		f.files[name] = b
		f.mu.Unlock()
		c.Write([]byte{0})
	}
	return 0
}

func noSFTP(t *testing.T, run func(string, ssh.Channel) uint32) *bench {
	b := start2(t, testssh.Options{Silent: true, Exec: run})
	b.Limit = 5 * time.Second
	return b
}

func TestSCP(t *testing.T) {
	big := make([]byte, 2<<20+5)
	rand.Read(big)
	f := &flash{files: map[string][]byte{"flash:/img/ios.bin": big, "nvram:empty": {}}}
	b := noSFTP(t, f.run)
	write(t, []byte("mine"), b.near, "ios.bin")
	if err := b.GetSCP("t", []string{"flash:/img/ios.bin"}, b.near); err != nil {
		t.Fatal(err)
	}
	if x := b.last(t); x.State != "done" || x.Total != int64(len(big)) || x.Done != x.Total || x.Files != 1 {
		t.Errorf("%+v", x)
	}
	if read(t, b.near, "ios.bin") != "mine" || read(t, b.near, "ios (2).bin") != string(big) {
		t.Error("content")
	}
	private(t, b.near, "ios (2).bin")
	b.Clear("t")
	b.GetSCP("t", []string{"nvram:empty"}, b.near)
	if x := b.last(t); x.State != "done" || read(t, b.near, "empty") != "" {
		t.Errorf("%+v", x)
	}
	b.Clear("t")
	b.GetSCP("t", []string{"flash:gone"}, b.near)
	if x := b.last(t); x.State != "failed" || !strings.Contains(x.Error, "No such") || strings.Contains(x.Error, "\x1b") {
		t.Errorf("%+v", x)
	}
	if n := names(b.near); !slices.Equal(n, []string{"empty", "ios (2).bin", "ios.bin"}) {
		t.Error(n)
	}

	up := write(t, big, b.near, "new.bin")
	b.Clear("t")
	if err := b.PutSCP("t", "flash:", b.Pick([]string{up})); err != nil {
		t.Fatal(err)
	}
	if x := b.last(t); x.State != "done" || x.Done != x.Total || string(f.files["flash:new.bin"]) != string(big) {
		t.Errorf("%+v", x)
	}
	f.full = true
	b.Clear("t")
	b.PutSCP("t", "flash:x", b.Pick([]string{up}))
	if x := b.last(t); x.State != "failed" || !strings.Contains(x.Error, "no space") || !strings.Contains(x.Error, "incomplete") {
		t.Errorf("%+v", x)
	}
	n := len(f.ran)
	for _, p := range []string{"", "-S/bin/sh", "a\nb", "flash:", "dir/", ".."} {
		if b.GetSCP("t", []string{p}, b.near) == nil {
			t.Errorf("%q was accepted", p)
		}
	}
	if b.PutSCP("t", "x", b.Pick([]string{up, up})) == nil || b.PutSCP("t", "x", "invented") == nil {
		t.Error("a wrong choice was accepted")
	}
	if len(f.ran) != n {
		t.Error(f.ran[n:])
	}
}

func TestSeveralSCP(t *testing.T) {
	f := &flash{files: map[string][]byte{"flash:a": []byte("one"), "flash:c": []byte("three")}}
	b := noSFTP(t, f.run)
	all := func(n int) []Transfer {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
			if l := b.Transfers("t"); len(l) == n && !slices.ContainsFunc(l, func(x Transfer) bool { return !ended(x.State) }) {
				return l
			}
		}
		t.Fatalf("%+v", b.Transfers("t"))
		return nil
	}
	// One that is not there does not stop the others.
	if err := b.GetSCP("t", []string{"flash:a", "flash:b", "flash:c"}, b.near); err != nil {
		t.Fatal(err)
	}
	if l := all(3); l[0].State != "done" || l[1].State != "failed" || l[2].State != "done" || read(t, b.near, "a") != "one" || read(t, b.near, "c") != "three" {
		t.Errorf("%+v", l)
	}
	if !slices.Equal(f.ran, []string{"scp -f flash:a", "scp -f flash:b", "scp -f flash:c"}) {
		t.Error(f.ran)
	}

	b.Clear("t")
	x, y := write(t, []byte("x"), b.near, "x.cfg"), write(t, []byte("y"), b.near, "y.cfg")
	os.Mkdir(filepath.Join(b.near, "other"), 0o755)
	twin := write(t, []byte("z"), b.near, "other", "x.cfg")
	if err := b.PutSCP("t", "flash:", b.Pick([]string{x, y})); err != nil {
		t.Fatal(err)
	}
	if all(2); string(f.files["flash:x.cfg"]) != "x" || string(f.files["flash:y.cfg"]) != "y" {
		t.Error(f.files)
	}

	// Nothing at all starts when something is wrong.
	n := len(f.ran)
	if err := b.PutSCP("t", "flash:x", b.Pick([]string{x, y})); err == nil || !strings.Contains(err.Error(), "ends with") {
		t.Error("two files for one name:", err)
	}
	if err := b.PutSCP("t", "flash:", b.Pick([]string{x, twin})); err == nil || !strings.Contains(err.Error(), "same name") {
		t.Error("one would replace the other:", err)
	}
	if b.GetSCP("t", []string{"flash:a", "dir/"}, b.near) == nil || b.GetSCP("t", nil, b.near) == nil || b.GetSCP("t", slices.Repeat([]string{"flash:a"}, mostSCP+1), b.near) == nil {
		t.Error("a wrong list was accepted")
	}
	if len(f.ran) != n || len(b.Transfers("t")) != 2 {
		t.Error(f.ran[n:])
	}
}

func TestSCPStops(t *testing.T) {
	f := &flash{files: map[string][]byte{"a": make([]byte, 1<<20)}, hang: true}
	b := noSFTP(t, f.run)
	b.Limit = 200 * time.Millisecond
	b.GetSCP("t", []string{"a"}, b.near)
	if x := b.last(t); x.State != "failed" || x.Error != errSilent.Error() {
		t.Errorf("%+v", x)
	}
	b.Limit = 5 * time.Second
	b.Clear("t")
	b.GetSCP("t", []string{"a"}, b.near)
	for b.Transfers("t")[0].Done == 0 {
		time.Sleep(time.Millisecond)
	}
	b.Cancel(b.Transfers("t")[0].ID)
	if x := b.last(t); x.State != "cancelled" {
		t.Errorf("%+v", x)
	}
	b.Clear("t")
	b.GetSCP("t", []string{"a"}, b.near) // the server ends in the middle
	if x := b.last(t); x.State != "failed" {
		t.Errorf("%+v", x)
	}
	if len(names(b.near)) != 0 {
		t.Error("left behind:", names(b.near))
	}
}

func TestQuotedPaths(t *testing.T) {
	for in, want := range map[string]string{"flash:/a-b_1.bin": "flash:/a-b_1.bin", "a b": "'a b'", "$(id)": "'$(id)'", "a;b": "'a;b'", "it's": `'it'\''s'`, "æ": "'æ'"} {
		if got := quoted(in); got != want {
			t.Errorf("%q: %s", in, got)
		}
	}
}

// The same against the real program, where there is one.
func TestRealSCP(t *testing.T) {
	program, err := exec.LookPath("scp")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("no scp")
	}
	dir := real(t, t.TempDir())
	b := noSFTP(t, func(cmd string, c ssh.Channel) uint32 {
		x := exec.Command("/bin/sh", "-c", strings.Replace(cmd, "scp", program, 1))
		x.Dir, x.Stdout, x.Stderr = dir, c, c.Stderr()
		in, _ := x.StdinPipe() // copied beside it, or Run would wait for the end of input
		go func() { io.Copy(in, c); in.Close() }()
		if x.Run() != nil {
			return 1
		}
		return 0
	})
	big := make([]byte, 3<<20+1)
	rand.Read(big)
	src := write(t, big, b.near, "big.bin")
	for _, to := range []string{"it's $(touch owned).bin", dir} { // a file, and a folder
		b.Clear("t")
		if err := b.PutSCP("t", to, b.Pick([]string{src})); err != nil {
			t.Fatal(err)
		}
		if x := b.last(t); x.State != "done" {
			t.Fatalf("%+v", x)
		}
	}
	if n := names(dir); !slices.Equal(n, []string{"big.bin", "it's $(touch owned).bin"}) {
		t.Error(n)
	}
	b.Clear("t")
	b.GetSCP("t", []string{"it's $(touch owned).bin"}, b.near)
	if x := b.last(t); x.State != "done" || read(t, b.near, "it's $(touch owned).bin") != string(big) {
		t.Errorf("%+v", x)
	}
	os.Mkdir(filepath.Join(dir, "folder"), 0o755)
	for _, from := range []string{"folder", "none"} {
		b.Clear("t")
		b.GetSCP("t", []string{from}, b.near)
		x := b.last(t)
		if x.State != "failed" || x.Error == "" {
			t.Errorf("%+v", x)
		}
		t.Log(x.Error)
	}
}
