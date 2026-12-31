package cloud

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"slices"
	"testing"
)

// Files come late, and computers are turned off and on under new names. In the
// end all have the same.
func TestMergeSettlesAfterComingBack(t *testing.T) {
	union := func(k string, a, b json.RawMessage) json.RawMessage {
		if k != "k0" {
			return nil
		}
		var x, y []int
		json.Unmarshal(a, &x)
		json.Unmarshal(b, &y)
		m := map[int]bool{}
		for _, v := range append(x, y...) {
			m[v] = true
		}
		out := []int{}
		for i := range 400 {
			if m[i] {
				out = append(out, i)
			}
		}
		r, _ := json.Marshal(out)
		return r
	}
	type box struct {
		known      map[string]Entry
		local      map[string]json.RawMessage
		id         string
		on, begins bool
	}
	bad := 0
	for seed := range int64(3000) {
		r := rand.New(rand.NewSource(seed))
		var bs [3]*box
		for i := range bs {
			bs[i] = &box{map[string]Entry{}, map[string]json.RawMessage{}, fmt.Sprint("d", i), i == 0, false}
		}
		files := map[string][]Record{}
		clock, n := int64(1000), 0
		pass := func(b *box, lag bool) {
			var all []Record
			seen := 0
			for id, f := range files {
				if lag && id != b.id && r.Intn(3) == 0 {
					continue
				}
				if id != b.id {
					seen++
				}
				all = append(all, f...)
			}
			if b.begins && seen == 0 {
				return
			}
			for _, x := range Merge(b.known, b.local, all, b.id, clock, b.begins, union) {
				if x.Gone {
					delete(b.local, x.Key)
				} else {
					b.local[x.Key] = x.Value
				}
			}
			b.begins = false
			var f []Record
			for k, e := range b.known {
				e.Seen = b.local[k]
				b.known[k] = e
				f = append(f, e.Record)
			}
			files[b.id] = f
		}
		pass(bs[0], false)
		for range 40 {
			clock += int64(r.Intn(3))
			i := r.Intn(3)
			b := bs[i]
			switch r.Intn(6) {
			case 0, 1:
				n++
				b.local[fmt.Sprint("k", r.Intn(3))] = json.RawMessage(fmt.Sprintf("[%d]", n))
			case 2:
				delete(b.local, fmt.Sprint("k", 1+r.Intn(2)))
			case 3:
				if b.on {
					b.on = false
				} else {
					n++
					b.on, b.begins, b.id = true, true, fmt.Sprintf("d%d-%d", r.Intn(9), n)
				}
			default:
				if b.on {
					pass(b, true)
				}
			}
		}
		for _, b := range bs {
			if !b.on {
				n++
				b.on, b.begins, b.id = true, true, fmt.Sprintf("e%d", n)
			}
		}
		for range 6 {
			for _, b := range bs {
				clock++
				pass(b, false)
			}
		}
		want, _ := json.Marshal(bs[0].local)
		for _, b := range bs {
			if got, _ := json.Marshal(b.local); string(got) != string(want) {
				bad++
				if bad < 4 {
					t.Error(seed, string(want), string(got))
				}
			}
		}
		// All have the same. What one of them takes out now is gone, whether it
		// takes part or comes back, in whatever order they look, and also when its
		// clock is wrong.
		var items []int
		json.Unmarshal(bs[0].local["k0"], &items)
		if len(items) == 0 {
			continue
		}
		b, gone := bs[r.Intn(3)], items[r.Intn(len(items))]
		b.local["k0"], _ = json.Marshal(slices.DeleteFunc(items, func(v int) bool { return v == gone }))
		delete(b.local, "k1")
		if r.Intn(2) == 0 {
			n++
			b.begins, b.id = true, fmt.Sprintf("f%d", n)
		}
		right := clock
		clock += int64([]int{-7_200_000, 0, 7_200_000}[r.Intn(3)])
		pass(b, false)
		clock = right
		for range 12 {
			clock++
			pass(bs[r.Intn(3)], true)
		}
		for range 3 {
			for _, x := range bs {
				clock++
				pass(x, false)
			}
		}
		for _, x := range bs {
			json.Unmarshal(x.local["k0"], &items)
			if slices.Contains(items, gone) || x.local["k1"] != nil {
				if bad++; bad < 4 {
					t.Error(seed, "deleted, and back:", gone, string(x.local["k0"]), string(x.local["k1"]))
				}
			}
		}
	}
}
