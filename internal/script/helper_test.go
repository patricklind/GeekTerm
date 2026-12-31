package script

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if Helper(os.Args[1:]) {
		return
	}
	os.Exit(m.Run())
}

func away(ctx context.Context, src string, out map[string]string) (*fake, string, map[string]string, error) {
	f, printed, files := &fake{ctx: ctx, out: out}, "", map[string]string{}
	err := outside(f, order{Name: "sw1", Host: "10.0.0.1", Source: src}, func(s string) { printed += s + "\n" },
		func(n, t string) (string, error) { files[n] = t; return "/x/" + n, nil })
	return f, printed, files, err
}

func TestInItsOwnProcess(t *testing.T) {
	t.Setenv("GEEKTERM_TEST_PRIVATE", "x")
	f, printed, files, err := away(context.Background(), `
send("enable\n")
if wait("assword", timeout=5):
    send_password()
if wait(["never", "nor this"], timeout=0) == None:
    print("late", session.name, session.host)
for port, state in find(r"^(\S+) +(up|down)$", run("show ip int brief")):
    print(port, state)
save("æ.txt", "a\r\n\x01b")
`, map[string]string{"show ip int brief": "Gi1 up\nGi2   down"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.sent, "|") != "enable\n|<password>" || printed != "late sw1 10.0.0.1\nGi1 up\nGi2 down\nSaved /x/æ.txt\n" || files["æ.txt"] != "a\r\n\x01b" {
		t.Errorf("%q %q %q", f.sent, printed, files)
	}
	for src, want := range map[string]string{
		"\nrun('gone')":                      "line 2: the prompt did not come back",
		"while True:\n    print('x' * 1000)": "printed too much",
		"while True:\n    pass":              "too many steps",
	} {
		if _, _, _, err := away(context.Background(), src, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", src, err)
		}
	}
}

// Whatever a script makes, only its own process ends.
func TestTooMuchMemory(t *testing.T) {
	for _, src := range []string{
		// Kept for a while: one that is gone again before the guard looks does no harm.
		"x = 'x' * 1000000000\nsleep(1)\nprint(len(x))",
		"x = 'x' * 1000000\nwhile True:\n    x += x",
		"l = []\nwhile True:\n    l.append('x' * 10000000 + str(len(l)))",
		"l = [0]\nwhile True:\n    l += l",
	} {
		begun := time.Now()
		if _, _, _, err := away(context.Background(), src, nil); !errors.Is(err, errMemory) {
			t.Errorf("%q: %v", src, err)
		}
		t.Log(time.Since(begun), src)
	}
}

// A stop ends a script that never waits for anything.
func TestStopEndsTheProcess(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	time.AfterFunc(300*time.Millisecond, func() { cancel(errStopped) })
	begun := time.Now()
	_, _, _, err := away(ctx, "sleep(3600)", nil)
	if !errors.Is(err, errStopped) || time.Since(begun) > 10*time.Second {
		t.Errorf("%v after %v", err, time.Since(begun))
	}
}

// GeekTerm itself does not take more than it can hold from a script.
func TestLongCalls(t *testing.T) {
	for src, want := range map[string]string{
		"send('x' * 100000000)": "the text is too long",
		"run('x' * 100000000)":  "the text is too long",
		"wait(['(a{1000}b){%d}' % i for i in range(1, 900)], regex=True)": "",
		"wait('x' * 1000000, timeout=0)":                                  "too much to look for",
	} {
		_, _, _, err := away(context.Background(), src, nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.40s: %v", src, err)
		}
	}
	if _, _, _, err := away(context.Background(), "fail('x' * 100000000)", nil); err == nil || len(err.Error()) > maxText {
		t.Error("the reason is too long")
	}
	_, _, files, err := away(context.Background(), "save('a', '\\001' * 16000000)", nil)
	if err != nil || len(files["a"]) != 16000000 {
		t.Error("a large file is not saved", len(files["a"]), err)
	}
}

// What a script asked for before it was stopped is not done afterwards.
func TestNothingIsSavedAfterStop(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	saved := false
	err := outside(&fake{ctx: ctx}, order{Source: "print('x')\nsave('a', 'b')"}, func(string) {
		time.Sleep(200 * time.Millisecond) // the next request is on its way
		cancel(errStopped)
	}, func(string, string) (string, error) { saved = true; return "", nil })
	if !errors.Is(err, errStopped) || saved {
		t.Error(err, saved)
	}
}
