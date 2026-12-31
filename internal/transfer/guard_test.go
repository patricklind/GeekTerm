package transfer

import "testing"

func TestGuard(t *testing.T) {
	for in, want := range map[string]string{
		"":                "",
		"core, Aarhus":    "core, Aarhus",
		"=1+1":            "'=1+1",
		"'=1":             "''=1",
		"x;=cmd":          "x;'=cmd",
		"x,@a\t+b":        "x,'@a\t'+b",
		"a;b;' =c":        "a;b;'' =c",
		"æ;＝1":            "æ;'＝1",
		"it's 'fine'; ok": "it's 'fine'; ok",
	} {
		if got := guard(in); got != want {
			t.Errorf("%q became %q", in, got)
		}
		if got := unguard(guard(in)); got != in {
			t.Errorf("%q came back as %q", in, got)
		}
	}
}

func FuzzGuard(f *testing.F) {
	f.Add("a;'=b\t\t=c,,'")
	f.Fuzz(func(t *testing.T, in string) {
		if got := unguard(guard(in)); got != in {
			t.Errorf("%q came back as %q", in, got)
		}
	})
}
