package connection

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOfTheSystem(t *testing.T) {
	if !ofTheSystem(filepath.Join(os.Getenv("SystemRoot"), "System32")) {
		t.Error("the folder of Windows is not of the system")
	}
	if ofTheSystem(filepath.Join(t.TempDir(), "missing")) {
		t.Error("a file that is not there")
	}
}
