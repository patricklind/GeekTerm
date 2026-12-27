// Package charset turns what older equipment sends into UTF-8, and what is
// typed back into its own character set.
package charset

import (
	"slices"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/transform"
)

// All of these leave ASCII as it is, so escape sequences mean the same. That
// is why ISO 2022, which has escape sequences of its own, is not among them.
var sets = map[string]encoding.Encoding{
	"iso-8859-1": charmap.ISO8859_1, "iso-8859-2": charmap.ISO8859_2, "iso-8859-5": charmap.ISO8859_5, "iso-8859-7": charmap.ISO8859_7,
	"iso-8859-9": charmap.ISO8859_9, "iso-8859-15": charmap.ISO8859_15,
	"windows-1250": charmap.Windows1250, "windows-1251": charmap.Windows1251, "windows-1252": charmap.Windows1252,
	"windows-1253": charmap.Windows1253, "windows-1254": charmap.Windows1254,
	"cp437": charmap.CodePage437, "cp850": charmap.CodePage850, "cp852": charmap.CodePage852, "cp865": charmap.CodePage865, "cp866": charmap.CodePage866,
	"koi8-r": charmap.KOI8R, "koi8-u": charmap.KOI8U,
	"gb18030": simplifiedchinese.GB18030, "big5": traditionalchinese.Big5,
	"shift-jis": japanese.ShiftJIS, "euc-jp": japanese.EUCJP, "euc-kr": korean.EUCKR,
}

// Known tells whether a session can have the character set. "" is UTF-8.
func Known(name string) bool { return name == "" || sets[name] != nil }

// Names lists them, without UTF-8.
func Names() []string {
	var out []string
	for n := range sets {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// Codec is for one connection. A nil one is UTF-8, and changes nothing. Decode
// and Encode may be used at the same time, but each by one at a time.
type Codec struct {
	in   transform.Transformer
	out  transform.Transformer
	left []byte // the start of a character that has not come whole
}

func New(name string) *Codec {
	e := sets[name]
	if e == nil {
		return nil
	}
	return &Codec{in: e.NewDecoder().Transformer, out: e.NewEncoder().Transformer}
}

// Decode gives what b says in UTF-8. A character that b holds only the first
// part of comes with the next call.
func (c *Codec) Decode(b []byte) []byte {
	if c == nil {
		return b
	}
	src := append(c.left, b...)
	out := make([]byte, 0, 3*len(src)+utf8.UTFMax) // no character here grows more
	for len(src) > 0 {
		n, k, err := c.in.Transform(out[len(out):cap(out)], src, false)
		out, src = out[:len(out)+n], src[k:]
		if err == transform.ErrShortSrc {
			break
		}
		if err == transform.ErrShortDst {
			out = slices.Grow(out, cap(out)+utf8.UTFMax)
		} else if err != nil { // none of the decoders do this
			out, src = utf8.AppendRune(out, utf8.RuneError), src[1:]
		}
	}
	c.left = slices.Clone(src)
	return out
}

// Encode gives b as the other end reads it. A character it does not have
// becomes a question mark. What is not UTF-8 is a report from the mouse, and
// goes as it is.
func (c *Codec) Encode(b []byte) []byte {
	if c == nil || !slices.ContainsFunc(b, func(x byte) bool { return x >= utf8.RuneSelf }) {
		return b
	}
	out := make([]byte, 0, 2*len(b)) // never grows, as it can hold a password that must be wiped
	var one [8]byte
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		switch {
		case r < utf8.RuneSelf, r == utf8.RuneError && n == 1:
			out = append(out, b[0])
		default:
			c.out.Reset()
			if k, _, err := c.out.Transform(one[:], b[:n], true); err != nil {
				out = append(out, '?')
			} else {
				out = append(out, one[:k]...)
			}
		}
		b = b[n:]
	}
	clear(one[:])
	return out
}
