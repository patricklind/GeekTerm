package cloud

import (
	"bytes"
	"encoding/json"
	"math"
)

// Record is one thing that is kept alike: a session, a folder, a setting.
type Record struct {
	Key   string          `json:"k"`
	Value json.RawMessage `json:"v,omitempty"`
	At    int64           `json:"t"`           // milliseconds; only to tell which is newest
	By    string          `json:"d"`           // the computer that changed it
	Gone  bool            `json:"g,omitempty"` // deleted
}

// latest leaves room for a change after it, also when a clock is far ahead.
const latest = math.MaxInt64 / 2

func (r Record) valid() bool {
	return r.Key != "" && r.By != "" && r.At > 0 && r.At < latest && (r.Gone || json.Valid(r.Value))
}

// newer gives the same answer on all computers.
func (r Record) newer(o Record) bool {
	if r.At != o.At {
		return r.At > o.At
	}
	return r.By > o.By
}

// Entry is a record as this computer knows it.
type Entry struct {
	Record
	// Seen is what this computer had after the last time. Something else means
	// that the user has changed it; nil means that it is not here.
	Seen json.RawMessage
}

// Merge brings what is known up to date with what this computer has and with
// what the others say. It returns what has to be changed on this computer.
//
// The first time, nothing tells which is newest. What the others have is then
// kept, and join may put the two together. Nothing here is deleted.
func Merge(known map[string]Entry, local map[string]json.RawMessage, others []Record, me string, now int64, join func(key string, mine, theirs json.RawMessage) json.RawMessage) []Record {
	newest := map[string]Record{}
	for _, r := range others {
		if old, ok := newest[r.Key]; r.valid() && (!ok || r.newer(old)) {
			newest[r.Key] = r
		}
	}
	first := len(known) == 0
	stamp := func(key string) Record {
		return Record{Key: key, By: me, At: max(now, known[key].At+1, newest[key].At*b2i(first)+1)}
	}
	for k, v := range local {
		e, ok := known[k]
		if ok && bytes.Equal(e.Seen, v) {
			continue
		}
		if r, there := newest[k]; first && there && !r.Gone {
			both := join(k, v, r.Value)
			if both == nil || bytes.Equal(both, r.Value) {
				continue // theirs is taken below
			}
			r := stamp(k)
			r.Value = both
			newest[k] = r
			continue
		}
		r := stamp(k)
		r.Value = v
		known[k] = Entry{r, v}
	}
	for k, e := range known {
		if _, here := local[k]; !here && e.Seen != nil {
			r := stamp(k)
			r.Gone = true
			known[k] = Entry{Record: r}
		}
	}
	var todo []Record
	for k, r := range newest {
		e, ok := known[k]
		if ok && !r.newer(e.Record) {
			continue
		}
		known[k] = Entry{r, e.Seen}
		if r.Gone && local[k] == nil || !r.Gone && bytes.Equal(r.Value, local[k]) {
			continue
		}
		todo = append(todo, r)
	}
	return todo
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
