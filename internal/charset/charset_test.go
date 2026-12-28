package charset

import (
	"bytes"
	"testing"
)

func TestBothWays(t *testing.T) {
	for _, x := range []struct{ set, text, wire string }{
		{"iso-8859-1", "blåbærgrød ÆØÅ", "bl\xe5b\xe6rgr\xf8d \xc6\xd8\xc5"},
		{"iso-8859-15", "10 €", "10 \xa4"},
		{"windows-1252", "10 €", "10 \x80"},
		{"cp850", "Rødgrød", "R\x9bdgr\x9bd"},
		{"cp865", "Rødgrød", "R\x9bdgr\x9bd"},
		{"cp437", "┌─┐å", "\xda\xc4\xbf\x86"},
		{"koi8-r", "Привет", "\xf0\xd2\xc9\xd7\xc5\xd4"},
		{"shift-jis", "日本", "\x93\xfa\x96\x7b"},
		{"gb18030", "中文", "\xd6\xd0\xce\xc4"},
		{"big5", "中文", "\xa4\xa4\xa4\xe5"},
		{"euc-kr", "한국", "\xc7\xd1\xb1\xb9"},
	} {
		c := New(x.set)
		if b := c.Encode([]byte(x.text)); string(b) != x.wire {
			t.Errorf("%s: sent %q", x.set, b)
		}
		var got []byte
		for i := range len(x.wire) { // as slowly as it can come
			got = append(got, c.Decode([]byte{x.wire[i]})...)
		}
		if string(got) != x.text {
			t.Errorf("%s: shown %q", x.set, got)
		}
		if b := c.Decode([]byte(x.wire)); string(b) != x.text {
			t.Errorf("%s: shown %q at once", x.set, b)
		}
	}
}

func TestEscapesAndUnknown(t *testing.T) {
	plain := make([]byte, 128)
	for i := range plain {
		plain[i] = byte(i)
	}
	for _, n := range Names() {
		if c := New(n); !bytes.Equal(c.Decode(plain), plain) || !bytes.Equal(c.Encode(plain), plain) {
			t.Error(n, "changes ASCII")
		}
	}
	c := New("iso-8859-1")
	if b := c.Encode([]byte("a日b\xff\xfe")); string(b) != "a?b\xff\xfe" {
		t.Errorf("%q", b)
	}
	if b := New("big5").Decode(bytes.Repeat([]byte{0xff}, 10_000)); !bytes.Contains(b, []byte("\uFFFD")) {
		t.Error("nothing for what cannot be read")
	}
	var none *Codec
	if string(none.Decode([]byte("æ"))) != "æ" || string(none.Encode([]byte("æ"))) != "æ" || New("") != nil || !Known("") || Known("x") {
		t.Error("UTF-8")
	}
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte("\x93\xfa\x96\x1b[0m"), 2)
	f.Fuzz(func(t *testing.T, b []byte, cut int) {
		cut = min(max(cut, 0), len(b))
		for _, n := range Names() {
			whole, parts := New(n), New(n)
			a := whole.Decode(b)
			if p := append(parts.Decode(b[:cut]), parts.Decode(b[cut:])...); !bytes.Equal(a, p) {
				t.Fatalf("%s: %q or %q", n, a, p)
			}
		}
	})
}
