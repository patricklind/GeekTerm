package update

import (
	"os"
	"testing"
)

// Run by packaging/windows/everybody.ps1 when GeekTerm is installed.
func TestKind(t *testing.T) {
	exe := os.Getenv("GEEKTERM_INSTALLED")
	if exe == "" {
		if k := Kind(); k != "" {
			t.Error("a test is not installed", k)
		}
		t.Skip("nothing is installed")
	}
	if got, want := kind(exe), os.Getenv("GEEKTERM_KIND"); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
