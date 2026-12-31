package keys

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// A folder that everybody may read must not pass that on to a private key.
func TestPrivateKeyRights(t *testing.T) {
	dir := t.TempDir()
	sd, err := windows.SecurityDescriptorFromString("D:(A;OICI;FA;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
	k, err := Generate("ed25519")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "id")
	if err := Save(path, k, "test", nil); err != nil {
		t.Fatal(err)
	}
	got, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if s := got.String(); !strings.HasPrefix(s, "D:P") || strings.Contains(s, ";WD)") || strings.Contains(s, ";BU)") {
		t.Errorf("others may read the key: %s", s)
	}
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), "PRIVATE KEY") {
		t.Errorf("the user cannot read the key: %v", err)
	}
	if err := Save(path, k, "test", nil); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("a key was replaced: %v", err)
	}
}
