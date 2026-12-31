package script

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/terminal"
)

type fake struct {
	ctx  context.Context
	sent []string
	out  map[string]string
}

func (f *fake) Context() context.Context         { return f.ctx }
func (f *fake) Send(s string) error              { f.sent = append(f.sent, s); return nil }
func (f *fake) SendPassword(time.Duration) error { f.sent = append(f.sent, "<password>"); return nil }
func (f *fake) Run(c string, _ time.Duration) (string, error) {
	if o, ok := f.out[c]; ok {
		return o, nil
	}
	return "", errors.New("the prompt did not come back")
}
func (f *fake) Wait(w []*regexp.Regexp, _ time.Duration) (string, int, error) {
	for _, s := range []string{"Password: ", "\nProceed? [confirm]", "\nsw1#"} {
		if w[0].MatchString(s) {
			return s, 0, nil
		}
	}
	return "", 0, terminal.ErrLate
}

func start(ctx context.Context, src string, out map[string]string) (*fake, string, map[string]string, error) {
	f, printed, files := &fake{ctx: ctx, out: out}, "", map[string]string{}
	j := &job{term: f, name: "sw1", host: "10.0.0.1", now: func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) },
		print: func(s string) { printed += s + "\n" }, save: func(n, t string) (string, error) { files[n] = t; return "/x/" + n, nil }}
	err := j.exec(src)
	return f, printed, files, err
}

func TestScript(t *testing.T) {
	f, printed, files, err := start(context.Background(), `
send("enable\n")
if wait("assword", timeout=5):
    send_password()
if wait(["never", "nor this"], timeout=0) == None:
    print("late")
for port, state in find(r"^(\S+) +(up|down)$", run("show ip int brief")):
    if state == "down":
        print(session.name, port)
n = 0
while n < 3:
    n += 1
save(session.name + "_" + now() + ".txt", "hostname " + session.name)
sleep(0)
`, map[string]string{"show ip int brief": "Gi1 up\nGi2   down"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.sent, "|") != "enable\n|<password>" {
		t.Errorf("%q", f.sent)
	}
	if printed != "late\nsw1 Gi2\nSaved /x/sw1_2026-01-02_030405.txt\n" {
		t.Errorf("%q", printed)
	}
	if files["sw1_2026-01-02_030405.txt"] != "hostname sw1" {
		t.Error(files)
	}
}

func TestMistakes(t *testing.T) {
	for src, want := range map[string]string{
		"x = 1\nif x\n":                  "line 3:",
		"nope()":                         "line 1: undefined: nope",
		"import os":                      "line 1:",
		strings.Repeat("#", MaxSource+1): "too long",
	} {
		if err := Check(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.20q: %v", src, err)
		}
	}
	for src, want := range map[string]string{
		"\ndef f():\n    run('gone')\nf()":   "line 3: the prompt did not come back",
		"load('x.star', 'y')":                "line 1:",
		"open('/etc/passwd')":                "undefined: open",
		"sleep(-1)":                          "not valid",
		"sleep(float('nan'))":                "not valid",
		"wait('')":                           "needs a text",
		"wait([])":                           "needs a text",
		"wait('(', regex=True)":              "line 1:",
		"save(' ', 'x')":                     "needs a name",
		"while True:\n    print('x' * 1000)": "too much",
	} {
		if _, _, _, err := start(context.Background(), src, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", src, err)
		}
	}
}

func TestRecursiveFunctionsAreRejected(t *testing.T) {
	if _, _, _, err := start(context.Background(), "def repeat():\n    repeat()\nrepeat()\n", nil); err == nil || !strings.Contains(err.Error(), "called recursively") {
		t.Fatalf("recursive function was not refused at runtime: %v", err)
	}
}

func TestFindBoundsResults(t *testing.T) {
	for src, want := range map[string]string{
		`find("x", "x" * 10001)`:                    "find() found too many matches",
		`find("((((((((((x))))))))))", "x" * 9091)`: "find() found too many matches",
	} {
		if _, _, _, err := start(context.Background(), src, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", src, err)
		}
	}
	if _, _, _, err := start(context.Background(), `matches = find("((((((((((x))))))))))", "x" * 9090)`, nil); err != nil {
		t.Fatalf("result at the capture-value limit was rejected: %v", err)
	}
}

// What a recording looks like must be a script that can run.
func TestRecordedScript(t *testing.T) {
	if err := Check("send(\"copy run start\\n\")\nif wait(\"Name [x]?\") == None:\n    fail(\"no question: Name [x]?\")\nsend(\"\\x03\")\n# end\n"); err != nil {
		t.Error(err)
	}
}

func TestStop(t *testing.T) {
	for _, src := range []string{"while True:\n    sleep(0.001)", "sleep(60)"} {
		ctx, cancel := context.WithCancelCause(context.Background())
		time.AfterFunc(50*time.Millisecond, func() { cancel(errStopped) })
		from := time.Now()
		if _, _, _, err := start(ctx, src, nil); !errors.Is(err, errStopped) || time.Since(from) > 5*time.Second {
			t.Error(src, err, time.Since(from))
		}
	}
}

// A value that grows by a level at each turn of a loop, as when results are
// gathered in the wrong way, must end the script and not the program.
func TestDeepValue(t *testing.T) {
	for _, use := range []string{"{t: 1}", "str(t)", "'%r' % (t,)"} {
		src := "def f():\n    t = 1\n    for i in range(100000000):\n        t = (t, i)\n        if i == 990000:\n            " + use + "\nf()\n"
		if _, _, _, err := start(context.Background(), src, nil); err == nil || !strings.Contains(err.Error(), "too many steps") {
			t.Error(use, err)
		}
	}
}
