package tftp

import (
	"bytes"
	"math/rand"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The clients of others, in a container; see test/lab.
func TestLabClients(t *testing.T) {
	if os.Getenv("LAB_TFTP") == "" {
		t.Skip("runs in a container; run make lab")
	}
	nets, _ := Networks("127.0.0.0/8 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16")
	dir := t.TempDir()
	s, err := Start(Options{Addr: ":69", Dir: dir, Write: true, Allow: nets, Emit: func(Event) {}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	image := make([]byte, 3_000_000)
	rand.New(rand.NewSource(2)).Read(image)
	os.WriteFile(filepath.Join(dir, "fw.bin"), image, 0o600)
	addrs, _ := net.InterfaceAddrs()
	n := 0
	for _, a := range addrs {
		ip := a.(*net.IPNet).IP
		if ip.To4() == nil {
			continue
		}
		n++
		for _, cmd := range []string{
			"curl -s -o got tftp://IP/fw.bin", "curl -s --tftp-blksize 1428 -o got tftp://IP/fw.bin", "curl -s --tftp-no-options -o got tftp://IP/fw.bin",
			"atftp --option 'blksize 8192' -g -r fw.bin -l got IP", "atftp -g -r fw.bin -l got IP", "tftp -m binary IP -c get fw.bin got",
			"curl -s -T src tftp://IP/up.bin && cp DIR/up.bin got", "atftp -p -l src -r up.bin IP && cp DIR/up.bin got", "tftp -m binary IP -c put src up.bin && cp DIR/up.bin got",
		} {
			work := t.TempDir()
			os.WriteFile(filepath.Join(work, "src"), image, 0o600)
			os.Remove(filepath.Join(dir, "up.bin"))
			c := exec.Command("sh", "-c", strings.NewReplacer("IP", ip.String(), "DIR", dir).Replace(cmd))
			c.Dir = work
			out, err := c.CombinedOutput()
			if b, _ := os.ReadFile(filepath.Join(work, "got")); err != nil || !bytes.Equal(b, image) {
				t.Errorf("%s %s: %v %q, %d bytes", ip, cmd, err, out, len(b))
			}
		}
	}
	if n < 3 {
		t.Error("the container should have two addresses", n)
	}
}
