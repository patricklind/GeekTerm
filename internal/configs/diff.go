package configs

import (
	"regexp"
	"slices"
	"strings"
)

// Row is one line of a comparison. Op is " ", "-", "+", or "@" for the section
// that the lines below it belong to. A and B are line numbers, or 0.
type Row struct {
	Op   string `json:"op"`
	A    int    `json:"a"`
	B    int    `json:"b"`
	Text string `json:"text"`
}

// Difference is what separates two configurations.
type Difference struct {
	Rows    []Row `json:"rows"`
	Added   int   `json:"added"`
	Removed int   `json:"removed"`
	Cut     bool  `json:"cut"` // there is more than is shown
}

const (
	around  = 3
	maxRows = 5000
)

func split(s string) []string {
	if s = strings.TrimRight(s, "\n"); s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// FortiOS writes the same password or key in a new way each time it is shown,
// and who asked for it.
var (
	encoded  = regexp.MustCompile(`\bENC \S+|^(#config-version=.*):user=\S+`)
	keyStart = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)
	keyEnd   = regexp.MustCompile(`-----END [A-Z ]*PRIVATE KEY-----`)
)

// alike stands for a line that says nothing about a change.
const alike = "\x00"

// keys are what the lines are compared by: what changes by itself is alike.
func keys(lines []string, id string) []string {
	k, out := kind(id), make([]string, len(lines))
	secret := false
	for i, l := range lines {
		l = strings.TrimRight(l, " \t\r")
		if k != nil && k.noise != nil && k.noise.MatchString(l) {
			l = alike
		} else if id == "fortios" {
			secret = secret || keyStart.MatchString(l)
			if end := keyEnd.MatchString(l); secret {
				l, secret = alike, !end
			} else {
				l = encoded.ReplaceAllString(l, "ENC$1")
			}
		}
		out[i] = l
	}
	return out
}

func same(a, b, kind string) bool {
	left := func(s string) []string {
		return slices.DeleteFunc(keys(split(s), kind), func(l string) bool { return l == alike })
	}
	return slices.Equal(left(a), left(b))
}

// Compare finds the lines that differ, with a few around them.
func Compare(a, b, kindA, kindB string) Difference {
	x, y := split(a), split(b)
	var pairs [][2]int
	kx, ky := keys(x, kindA), keys(y, kindB)
	match(kx, ky, 0, 0, &pairs)
	pairs = append(pairs, [2]int{len(x), len(y)})
	d := Difference{Rows: []Row{}}
	var all []Row
	i, j := 0, 0
	for _, p := range pairs {
		for ; i < p[0]; i++ {
			if kx[i] != alike {
				all = append(all, Row{"-", i + 1, 0, x[i]})
				d.Removed++
			}
		}
		for ; j < p[1]; j++ {
			if ky[j] != alike {
				all = append(all, Row{"+", 0, j + 1, y[j]})
				d.Added++
			}
		}
		if i < len(x) {
			all = append(all, Row{" ", i + 1, j + 1, y[j]})
			i, j = i+1, j+1
		}
	}
	near := make([]bool, len(all))
	for n, r := range all {
		if r.Op != " " {
			for m := max(0, n-around); m <= min(len(all)-1, n+around); m++ {
				near[m] = true
			}
		}
	}
	for n, r := range all {
		if !near[n] {
			continue
		}
		if len(d.Rows) >= maxRows {
			d.Cut = true
			break
		}
		if n > 0 && !near[n-1] {
			d.Rows = append(d.Rows, Row{Op: "@", Text: section(all[:n], r.Text)})
		}
		d.Rows = append(d.Rows, r)
	}
	return d
}

func indent(s string) int { return len(s) - len(strings.TrimLeft(s, " \t")) }

// section finds the lines that the next one stands under, such as its interface.
func section(before []Row, next string) string {
	at, out := indent(next), ""
	for i := len(before) - 1; i >= 0 && at > 0; i-- {
		t := before[i].Text
		if s := strings.TrimSpace(t); s != "" && s != "!" && s != "#" && before[i].Op != "-" && indent(t) < at {
			at = indent(t)
			if out == "" {
				out = s
			} else {
				out = s + " › " + out
			}
		}
	}
	return out
}

// match finds lines that a and b have in common, in order. Lines that are there
// only once on each side hold it together, so a moved block does not tear up
// the rest.
func match(a, b []string, i, j int, out *[][2]int) {
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		*out = append(*out, [2]int{i, j})
		a, b, i, j = a[1:], b[1:], i+1, j+1
	}
	end := 0
	for len(a) > end && len(b) > end && a[len(a)-1-end] == b[len(b)-1-end] {
		end++
	}
	ei, ej := i+len(a)-end, j+len(b)-end
	a, b = a[:len(a)-end], b[:len(b)-end]
	if len(a) > 0 && len(b) > 0 {
		if at := anchors(a, b); len(at) > 0 {
			x, y := 0, 0
			for _, p := range at {
				match(a[x:p[0]], b[y:p[1]], i+x, j+y, out)
				*out = append(*out, [2]int{i + p[0], j + p[1]})
				x, y = p[0]+1, p[1]+1
			}
			match(a[x:], b[y:], i+x, j+y, out)
		} else if len(a)*len(b) <= 4_000_000 {
			longest(a, b, i, j, out)
		}
	}
	for n := range end {
		*out = append(*out, [2]int{ei + n, ej + n})
	}
}

// anchors are the lines that are there once in both, in the longest order that
// both agree on.
func anchors(a, b []string) [][2]int {
	type seen struct{ a, b, at, in int }
	m := map[string]*seen{}
	for i, l := range a {
		if m[l] == nil {
			m[l] = &seen{}
		}
		m[l].a++
		m[l].at = i
	}
	for j, l := range b {
		if s := m[l]; s != nil {
			s.b++
			s.in = j
		}
	}
	var list [][2]int
	for i, l := range a {
		if s := m[l]; s.a == 1 && s.b == 1 {
			list = append(list, [2]int{i, s.in})
		}
	}
	// The longest rising row, by piles.
	var piles []int
	back := make([]int, len(list))
	for n, p := range list {
		lo, hi := 0, len(piles)
		for lo < hi {
			if mid := (lo + hi) / 2; list[piles[mid]][1] < p[1] {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		back[n] = -1
		if lo > 0 {
			back[n] = piles[lo-1]
		}
		if lo == len(piles) {
			piles = append(piles, n)
		} else {
			piles[lo] = n
		}
	}
	out := make([][2]int, len(piles))
	if len(piles) > 0 {
		for n, k := len(piles)-1, piles[len(piles)-1]; n >= 0; n, k = n-1, back[k] {
			out[n] = list[k]
		}
	}
	return out
}

func longest(a, b []string, i, j int, out *[][2]int) {
	w := len(b) + 1
	n := make([]int32, (len(a)+1)*w)
	for x := len(a) - 1; x >= 0; x-- {
		for y := len(b) - 1; y >= 0; y-- {
			if a[x] == b[y] {
				n[x*w+y] = n[(x+1)*w+y+1] + 1
			} else {
				n[x*w+y] = max(n[(x+1)*w+y], n[x*w+y+1])
			}
		}
	}
	for x, y := 0, 0; x < len(a) && y < len(b); {
		switch {
		case a[x] == b[y]:
			*out = append(*out, [2]int{i + x, j + y})
			x, y = x+1, y+1
		case n[(x+1)*w+y] >= n[x*w+y+1]:
			x++
		default:
			y++
		}
	}
}
