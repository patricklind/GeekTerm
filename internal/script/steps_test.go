package script

import (
	"context"
	_ "embed"
	"strings"
	"testing"
)

// steps is what the window writes for a script that is made of steps.
// frontend/src/steps.test.ts holds that it is.
//
//go:embed testdata/steps.star
var steps string

func TestSteps(t *testing.T) {
	if err := Check(steps); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{"show version": "IOS 17", "configure terminal": "", "interface Gi1/0/1": "", ` description "Uplink" \ æ`: "", "end": "", "show clock": "12:00"}
	f, printed, files, err := start(context.Background(), steps, out)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.sent, "|"); got != "enable\n|<password>|copy run tftp:\n|10.0.0.9\n|\n|reload\n|n" {
		t.Errorf("sent %q", got)
	}
	saved := files["sw1_2026-01-02_030405.txt"]
	for _, s := range []string{"> show version\nIOS 17\n", "> interface Gi1/0/1\n", "> reload\n", "Proceed? [confirm]\n", `>  description "Uplink" \ æ`} {
		if !strings.Contains(saved, s) || !strings.Contains(printed, s) {
			t.Errorf("%q is not in what was saved %q or shown %q", s, saved, printed)
		}
	}

	// A change that is refused stops the rest, and nothing is saved.
	out["interface Gi1/0/1"] = "% Invalid input detected at '^' marker."
	f, _, files, err = start(context.Background(), steps, out)
	if err == nil || !strings.HasSuffix(err.Error(), "fail: refused: interface Gi1/0/1") || len(files) != 0 || len(f.sent) != 2 {
		t.Errorf("%v %v %v", err, files, f.sent)
	}
}
