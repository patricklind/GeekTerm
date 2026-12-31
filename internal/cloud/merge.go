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

// ahead is how far in the future a time may be before the clock it comes from,
// or the one here, must be wrong.
const ahead = 10 * 60 * 1000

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
// When this computer begins to take part, or does so again, nothing tells
// when something here was changed. What others have changed since is then kept,
// and join may put the two together. Some of what they have may still be on its
// way, so what is made then counts as hardly newer than what is known, and what
// nobody has sent yet as very old. Nothing here is deleted because
// it is not there.
func Merge(known map[string]Entry, local map[string]json.RawMessage, others []Record, me string, now int64, begins bool, join func(key string, mine, theirs json.RawMessage) json.RawMessage) []Record {
	newest := map[string]Record{}
	for _, r := range others {
		if old, ok := newest[r.Key]; r.valid() && (!ok || r.newer(old)) {
			newest[r.Key] = r
		}
	}
	stamp := func(key string) Record {
		at := now
		if begins {
			at = newest[key].At + 1
		}
		return Record{Key: key, By: me, At: max(at, known[key].At+1)}
	}
	// theirs is what somebody else has changed since this computer took part.
	theirs := func(key string) (Record, bool) {
		r, there := newest[key]
		e, ok := known[key]
		return r, begins && there && (!ok || r.newer(e.Record))
	}
	for k, v := range local {
		e, ok := known[k]
		if ok && bytes.Equal(e.Seen, v) {
			continue
		}
		if r, there := theirs(k); there && !r.Gone {
			both := join(k, v, r.Value)
			if both == nil || bytes.Equal(both, r.Value) {
				continue // theirs is taken below
			}
			r = Record{Key: k, By: me, At: r.At + 1, Value: both}
			newest[k] = r
			continue
		}
		r := stamp(k)
		// A time that cannot be right does not decide over what was changed here
		// and is not sent yet. This only keeps something: a deletion here does
		// not count for more than it did.
		if o, there := newest[k]; there && !begins && o.At > now+ahead && o.newer(r) {
			r.At = o.At + 1
		}
		r.Value = v
		known[k] = Entry{r, v}
	}
	for k, e := range known {
		if _, here := local[k]; !here && e.Seen != nil {
			if _, there := theirs(k); there {
				continue // it was changed there, and comes back
			}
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

// Own is what a computer had for itself when it began to take part.
type Own struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
	At    int64           `json:"at"` // when it began
}

// PutBack is for lists that are kept alike as a whole. When a computer begins
// before all files are there, a list that comes later can be newer than the one
// it has made, and yet be from before it began. Whoever made it cannot have
// known what this computer had, which is then put together with it. todo is what
// Merge returned. What is left of own is for the next time: a list that was
// changed after this computer began decides by itself.
func PutBack(known map[string]Entry, todo []Record, own []Own, me string, join func(key string, mine, theirs json.RawMessage) json.RawMessage) (left []Own) {
	for i, r := range todo {
		at := r
		for _, o := range own {
			if o.Key != r.Key || r.Gone || r.By == me || r.At >= o.At {
				continue
			}
			if both := join(r.Key, o.Value, at.Value); both != nil && !bytes.Equal(both, at.Value) {
				at = Record{Key: r.Key, By: me, At: r.At + 1, Value: both}
			}
		}
		if at.By != r.By {
			known[r.Key] = Entry{at, known[r.Key].Seen}
			todo[i] = at
		}
	}
	for _, o := range own {
		if known[o.Key].At < o.At {
			left = append(left, o)
		}
	}
	return left
}
