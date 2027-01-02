package cloud

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"testing"
)

// The data of a computer is put back from a copy of its disk. What it writes
// then is still newer than what the others have.
func TestNewerAfterRestore(t *testing.T) {
	ctx, key := context.Background(), bytes.Repeat([]byte{1}, 32)
	_, sign, _ := ed25519.GenerateKey(nil)
	pub := sign.Public().(ed25519.PublicKey)
	me := Device(pub)
	write := func(f *Folder, name string) []byte {
		if err := f.Write(ctx, &File{Device: me, Name: name, At: 1, Peer: &Peer{Key: pub}}); err != nil {
			t.Fatal(err)
		}
		b, err := f.Blob(me)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	yes := func(string) bool { return true }
	own, peer, back := Direct(t.TempDir(), "g", key, sign), Direct(t.TempDir(), "g", key, sign), Direct(t.TempDir(), "g", key, sign)
	first := write(own, "1")
	if taken, _, err := peer.Take(write(own, "2"), yes); !taken || err != nil {
		t.Fatal(taken, err)
	}
	if _, _, err := back.Take(first, yes); err != nil {
		t.Fatal(err)
	}
	if taken, _, err := peer.Take(write(back, "3"), yes); !taken || err != nil {
		t.Fatal(taken, err)
	}
}

// Something got a time that cannot be right before such times were refused.
func TestKnownBeyond(t *testing.T) {
	const now = 1798800000000
	known := func() map[string]Entry {
		r := Record{Key: "k", Value: json.RawMessage(`1`), At: now + 2*beyond, By: "x"}
		return map[string]Entry{"k": {r, r.Value}}
	}
	a, b := known(), known()
	Merge(a, map[string]json.RawMessage{"k": json.RawMessage(`2`)}, nil, "a", now, false, nil)
	todo := Merge(b, map[string]json.RawMessage{"k": json.RawMessage(`1`)}, []Record{a["k"].Record}, "b", now, false, nil)
	if len(todo) != 1 || string(todo[0].Value) != "2" {
		t.Fatal(todo)
	}
}
