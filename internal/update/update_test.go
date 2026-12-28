package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

func keyed(t *testing.T) ed25519.PrivateKey {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	old, base := Key, Base
	Key = base64.StdEncoding.EncodeToString(pub)
	t.Cleanup(func() { Key, Base = old, base })
	return key
}

func describe(name string, b []byte) File {
	d := sha512.Sum512(b)
	return File{OS: "darwin", Name: name, Size: int64(len(b)), SHA512: hex.EncodeToString(d[:])}
}

func TestSealed(t *testing.T) {
	key := keyed(t)
	pub, _ := public()
	b, err := Seal(Feed{Version: "1.2.3", Files: []File{describe("a.zip", []byte("x"))}}, key)
	if err != nil {
		t.Fatal(err)
	}
	if f, err := Open(b, pub); err != nil || f.Version != "1.2.3" || f.file("darwin", "arm64") == nil || f.file("windows", "arm64") != nil {
		t.Error(f, err)
	}
	var e envelope
	json.Unmarshal(b, &e)
	e.Feed = bytes.Replace(e.Feed, []byte("1.2.3"), []byte("9.9.9"), 1)
	changed, _ := json.Marshal(e)
	_, other, _ := ed25519.GenerateKey(nil)
	foreign, _ := Seal(Feed{Version: "1.2.3"}, other)
	bare, _ := json.Marshal(envelope{Feed: []byte(`{"version":"1.2.3"}`), Signature: ed25519.Sign(key, []byte(`{"version":"1.2.3"}`))})
	for name, b := range map[string][]byte{"changed": changed, "another key": foreign, "signed for something else": bare, "nothing": nil, "no signature": []byte(`{"feed":"e30="}`), "text": []byte("<html>")} {
		if f, err := Open(b, pub); err == nil {
			t.Error(name, f)
		}
	}
	if _, err := Open(b, nil); err == nil {
		t.Error("without a key")
	}
	for _, f := range []Feed{{Version: "1.2"}, {Version: "v1.2.3"}, {Version: "1.2.3/../x"}, {Version: "1.2.3", Files: []File{describe("../a", []byte("x"))}}, {Version: "1.2.3", Files: []File{{Name: "a", Size: 1, SHA512: "00"}}}} {
		if _, err := Seal(f, key); err == nil {
			t.Errorf("%+v", f)
		}
	}
}

func TestNewer(t *testing.T) {
	for _, x := range []struct {
		a, b string
		want bool
	}{{"0.3.0", "0.2.0", true}, {"0.10.0", "0.9.9", true}, {"1.0.0", "0.99.99", true}, {"0.2.0", "0.2.0", false}, {"0.1.9", "0.2.0", false}, {"0.2.0", "0.2.0-test", true}, {"x", "0.2.0", false}, {"0.3.0", "", false}} {
		if Newer(x.a, x.b) != x.want {
			t.Error(x)
		}
	}
}

func TestSource(t *testing.T) {
	key, program := keyed(t), bytes.Repeat([]byte("program "), 40_000)
	sealed, err := Seal(Feed{Version: "0.3.0", Notes: "New", Files: []File{describe("p.zip", program)}}, key)
	if err != nil {
		t.Fatal(err)
	}
	served, status, agent, query := sealed, 200, "", ""
	mux := http.NewServeMux()
	mux.HandleFunc("/latest/download/update.json", func(w http.ResponseWriter, r *http.Request) {
		agent, query = r.UserAgent(), r.URL.RawQuery
		w.WriteHeader(status)
		w.Write(served)
	})
	file := program
	mux.HandleFunc("/download/v0.3.0/p.zip", func(w http.ResponseWriter, r *http.Request) { w.Write(file) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	Base = srv.URL
	last := 0
	s, ctx := &Source{Progress: func(p int) { last = p }}, context.Background()
	mac := updater.CheckRequest{CurrentVersion: "0.2.0", Platform: "darwin", Arch: "arm64"}
	r, err := s.Check(ctx, mac)
	if err != nil || r == nil || r.Version != "0.3.0" || r.Notes != "New" || r.Artifact.Size != int64(len(program)) {
		t.Fatal(r, err)
	}
	if agent != "GeekTerm" || query != "" {
		t.Error("it says more than it needs to", agent, query)
	}
	var out bytes.Buffer
	if err := s.Download(ctx, r, &out, func(int64, int64) {}); err != nil || !bytes.Equal(out.Bytes(), program) || last != 100 {
		t.Error(err, out.Len(), last)
	}
	for _, f := range [][]byte{program[:100], append(bytes.Clone(program), 'x')} {
		file = f
		if s.Download(ctx, r, &out, func(int64, int64) {}) == nil {
			t.Error("another length")
		}
	}
	if r, err := s.Check(ctx, updater.CheckRequest{CurrentVersion: "0.3.0", Platform: "darwin"}); r != nil || err != nil {
		t.Error("the same version", r, err)
	}
	if r, err := s.Check(ctx, updater.CheckRequest{CurrentVersion: "0.2.0", Platform: "linux"}); err != nil || r == nil || r.Artifact.Filename != "" {
		t.Error("another system", r, err)
	} else if s.Download(ctx, r, &out, nil) == nil {
		t.Error("nothing to fetch")
	}
	served = bytes.Replace(sealed, []byte(`"signature":"`), []byte(`"signature":"AAAA`), 1)
	if r, err := s.Check(ctx, mac); err == nil || s.Err() == nil {
		t.Error("a false signature", r)
	}
	served = bytes.Repeat([]byte("x"), maxFeed+10)
	if _, err := s.Check(ctx, mac); err == nil {
		t.Error("too long")
	}
	served, status = nil, 404
	if r, err := s.Check(ctx, mac); r != nil || err == nil {
		t.Error("nobody knows if it is the newest", r)
	}
	status = 500
	if _, err := s.Check(ctx, mac); err == nil {
		t.Error("a fault of the server")
	}
	srv.Close()
	if _, err := s.Check(ctx, mac); err == nil || strings.Contains(err.Error(), "/latest/") {
		t.Error(err)
	}
	Key = ""
	if _, err := s.Check(ctx, mac); err == nil || Enabled() {
		t.Error("without a key")
	}
}

// A secure address may not lead to one that is not.
func TestRedirect(t *testing.T) {
	keyed(t)
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("it went there") }))
	defer plain.Close()
	secure := httptest.NewTLSServer(http.RedirectHandler(plain.URL, http.StatusFound))
	defer secure.Close()
	Base = secure.URL
	s := &Source{}
	s.get(t.Context(), secure.URL) // makes the client; the certificate is refused
	s.client.Transport = secure.Client().Transport
	if _, err := s.get(t.Context(), secure.URL); err == nil || !strings.Contains(err.Error(), "not secure") {
		t.Error(err)
	}
}

func TestPlace(t *testing.T) {
	dir := t.TempDir()
	mac := filepath.ToSlash(dir) + "/GeekTerm.app/Contents/MacOS/GeekTerm"
	if err := os.MkdirAll(filepath.Dir(mac), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := place("darwin", mac); err != nil {
		t.Error(err)
	}
	if err := place("windows", filepath.Join(dir, "GeekTerm.exe")); err != nil {
		t.Error(err)
	}
	if l, _ := os.ReadDir(dir); len(l) != 1 {
		t.Error("something was left", l)
	}
	if runtime.GOOS != "windows" && os.Getuid() != 0 {
		app := filepath.Join(dir, "GeekTerm.app")
		os.Chmod(app, 0o555)
		if place("darwin", mac) == nil {
			t.Error("it belongs to somebody else")
		}
		os.Chmod(app, 0o755)
	}
	for _, x := range [][2]string{{"darwin", dir + "/GeekTerm"}, {"darwin", "/private/var/AppTranslocation/X/d/GeekTerm.app/Contents/MacOS/GeekTerm"}, {"linux", dir + "/geekterm"}, {"windows", filepath.Join(dir, "missing", "GeekTerm.exe")}} {
		if place(x[0], x[1]) == nil {
			t.Error(x)
		}
	}
}

func TestSweepOld(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"GeekTerm.exe", "GeekTerm.exe.old.1798477456867507900", "GeekTerm.exe.old.", "GeekTerm.exe.old.1.txt", "Other.exe.old.12", "GeekTerm.exe.bak"} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "GeekTerm.exe.old.5"), 0o700); err != nil {
		t.Fatal(err)
	}
	sweepOld(filepath.Join(dir, "GeekTerm.exe"))
	list, _ := os.ReadDir(dir)
	if len(list) != 6 {
		t.Fatal(list)
	}
	if _, err := os.Stat(filepath.Join(dir, "GeekTerm.exe.old.1798477456867507900")); err == nil {
		t.Fatal("the old program is still there")
	}
}

func TestSweep(t *testing.T) {
	dir, old := t.TempDir(), time.Now().Add(-48*time.Hour)
	for _, n := range []string{"wails-update-12", "wails-update-34", "wails-update-notes", "GeekTerm.app"} {
		p := filepath.Join(dir, n)
		os.MkdirAll(filepath.Join(p, "x"), 0o755)
		if n != "wails-update-34" {
			os.Chtimes(p, old, old)
		}
	}
	sweep(dir, 24*time.Hour)
	if l, _ := os.ReadDir(dir); len(l) != 3 || l[1].Name() != "wails-update-34" {
		t.Error(l)
	}
}
