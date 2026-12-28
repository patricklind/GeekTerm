package credentials

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAgentPathInHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	other := filepath.Join(t.TempDir(), "a.sock")
	for in, want := range map[string]string{
		"~/.agents/a.sock": filepath.Join(home, ".agents", "a.sock"),
		other:              other,
		"~someone/a.sock":  "~someone/a.sock",
		"none":             "",
	} {
		if got := AgentPath(in); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
}
