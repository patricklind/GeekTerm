package credentials

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/geekterm/geekterm/internal/database"
	"github.com/zalando/go-keyring"
)

// fakeOP stands in for the official CLI. It checks argument shape only; it is
// not evidence that a real 1Password account works.
func fakeOP(t *testing.T) OnePassword {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture")
	}
	p := filepath.Join(t.TempDir(), "op")
	script := `#!/bin/sh
case "$*" in
"read --no-newline op://Net/Cisco/password") printf 'hunter2';;
"read --no-newline op://Net/Cisco/empty") ;;
"vault list --format json") echo '[{"id":"vaultvault01","name":"Network"}]';;
"item get itemitem0001 --vault vaultvault01 --format json") echo '{"fields":[{"id":"username","label":"username","purpose":"USERNAME","type":"STRING","value":"admin"},{"id":"password","label":"password","purpose":"PASSWORD","type":"CONCEALED","value":"hunter2"},{"id":"TOTP_1","label":"code","type":"OTP","value":"otpauth://x","totp":"123456"}]}';;
"read --no-newline op://No/Account/password") echo "[ERROR] 2026/12/26 No accounts configured for use with 1Password CLI." >&2; exit 1;;
*) echo "[ERROR] authorization denied" >&2; exit 1;;
esac`
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return OnePassword{Path: p}
}

func TestOnePassword(t *testing.T) {
	ctx, op := context.Background(), fakeOP(t)
	reg := NewRegistry(op, Keychain{})
	s, err := reg.Resolve(ctx, "op://Net/Cisco/password")
	if err != nil || s.Reveal() != "hunter2" {
		t.Fatal(s, err)
	}
	if _, err := reg.Resolve(ctx, "op://Net/Cisco/empty"); err == nil {
		t.Fatal("empty value accepted")
	}
	if _, err := reg.Resolve(ctx, "op://Net/Other/password"); err == nil || !strings.Contains(err.Error(), "authorization denied") {
		t.Fatal(err)
	}
	if _, err := reg.Resolve(ctx, "op://No/Account/password"); err != ErrOPNotConnected {
		t.Fatal(err)
	}
	f, err := op.Fields(ctx, "vaultvault01", "itemitem0001")
	if err != nil || len(f) != 3 || f[2].Ref != "op://vaultvault01/itemitem0001/TOTP_1?attribute=otp" {
		t.Fatal(f, err)
	}
	b, _ := json.Marshal(f)
	for _, leak := range []string{"hunter2", "123456", "otpauth", "admin"} {
		if strings.Contains(string(b), leak) {
			t.Fatalf("field listing leaks %q", leak)
		}
	}
	if _, err := op.Items(ctx, "--help"); err == nil {
		t.Fatal("flag injection accepted")
	}
}

func TestSecretNeverFormats(t *testing.T) {
	s := NewSecret([]byte("hunter2"))
	for _, f := range []string{"%v", "%+v", "%#v", "%s"} {
		if strings.Contains(fmt.Sprintf(f, s), "hunter2") {
			t.Fatal(f)
		}
	}
	if b, err := json.Marshal(map[string]any{"x": s}); err == nil {
		t.Fatalf("encoded: %s", b)
	}
	b := s.Bytes()
	s.Wipe()
	if string(b) == "hunter2" {
		t.Fatal("not wiped")
	}
}

func TestProfiles(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	st := NewStore(db, NewRegistry(OnePassword{}, Keychain{}))
	err = st.Save(ctx, &Profile{Name: "x", PasswordRef: "MyRealPassword!"})
	if err == nil || strings.Contains(err.Error(), "MyRealPassword!") {
		t.Fatalf("plain password must be rejected without echo: %v", err)
	}
	ref, err := Keychain{}.Store("s3cret")
	if err != nil {
		t.Fatal(err)
	}
	p := &Profile{Name: "x", PasswordRef: ref}
	if err := st.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	var raw string
	db.QueryRow("SELECT data FROM credential_profiles").Scan(&raw)
	if strings.Contains(raw, "s3cret") {
		t.Fatal("secret stored in database")
	}
	if err := st.Delete(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := (Keychain{}).Resolve(ctx, ref); err == nil {
		t.Fatal("orphaned keychain entry")
	}
}

func TestTooLongForTheKeychain(t *testing.T) {
	keyring.MockInitWithError(keyring.ErrSetDataTooBig)
	defer keyring.MockInit()
	if _, err := (Keychain{}).Store("x"); err == nil || !strings.Contains(err.Error(), "too long") || strings.Contains(err.Error(), "Set") {
		t.Error(err)
	}
	if !tooLongForKeychain("windows", 2561) || tooLongForKeychain("windows", 2560) {
		t.Error("Windows keychain limit is not enforced at 2,560 bytes")
	}
	if tooLongForKeychain("windows", len(strings.Repeat("ø", 1280))) || !tooLongForKeychain("windows", len(strings.Repeat("ø", 1281))) {
		t.Error("Windows keychain limit is not measured in UTF-8 bytes")
	}
	if tooLongForKeychain("darwin", 2561) || tooLongForKeychain("linux", 2561) {
		t.Error("Windows keychain limit was applied to another operating system")
	}
}
