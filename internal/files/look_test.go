package files

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/testssh"
)

func TestLook(t *testing.T) {
	b, ctx := start2(t, testssh.Options{}), context.Background()
	for i, n := range []string{"b.log", "A.log", "c.txt"} {
		at := time.Unix(int64(1_700_000_000+i*1000), 0)
		if err := os.Chtimes(write(t, make([]byte, []int{5, 9, 7}[i]), b.far, n), at, at); err != nil {
			t.Fatal(err)
		}
	}
	os.Mkdir(filepath.Join(b.far, "zlog"), 0o755)
	for _, x := range []struct {
		look Look
		want []string
	}{
		{Look{}, []string{"zlog", "A.log", "b.log", "c.txt"}},
		{Look{Order: "new"}, []string{"zlog", "c.txt", "A.log", "b.log"}},
		{Look{Order: "large"}, []string{"zlog", "A.log", "c.txt", "b.log"}},
		{Look{Order: "new", Find: "LOG"}, []string{"zlog", "A.log", "b.log"}},
		{Look{Find: "nothing"}, nil},
	} {
		l, err := b.ListBy(ctx, "t", "", x.look)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range l.Entries {
			got = append(got, e.Name)
		}
		if !slices.Equal(got, x.want) || l.Total != len(x.want) {
			t.Errorf("%+v: %v of %d", x.look, got, l.Total)
		}
	}
}

// The newest of very many files is among those shown, and any can be found.
func TestLookBeforeTheCut(t *testing.T) {
	b, ctx := start2(t, testssh.Options{}), context.Background()
	for i := range maxEntries + 1 {
		if err := os.WriteFile(filepath.Join(b.far, fmt.Sprintf("f%05d", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	last, soon := fmt.Sprintf("f%05d", maxEntries), time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(b.far, last), soon, soon); err != nil {
		t.Fatal(err)
	}
	has := func(look Look) (bool, *Listing) {
		l, err := b.ListBy(ctx, "t", "", look)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(l.Entries, func(e Entry) bool { return e.Name == last }), l
	}
	if ok, l := has(Look{}); ok || len(l.Entries) != maxEntries || l.Total != maxEntries+1 {
		t.Error(ok, len(l.Entries), l.Total)
	}
	if ok, l := has(Look{Order: "new"}); !ok || l.Entries[0].Name != last {
		t.Error("the newest is not first")
	}
	if ok, l := has(Look{Find: last}); !ok || l.Total != 1 {
		t.Error("not found")
	}
}

func TestUploadNew(t *testing.T) {
	b, ctx := start2(t, testssh.Options{}), context.Background()
	write(t, []byte("theirs"), b.far, "old")
	write(t, []byte("theirs"), b.far, "tree", "in")
	from := []string{write(t, []byte("mine"), b.near, "old"), write(t, []byte("mine"), b.near, "new")}
	write(t, []byte("mine"), b.near, "tree", "in")
	write(t, []byte("mine"), b.near, "tree", "deep", "more")
	files := from
	from = append(slices.Clone(from), filepath.Join(b.near, "tree"))
	id := b.Pick(from)
	if err := b.UploadNew(ctx, "t", b.dir, id); err != nil {
		t.Fatal(err)
	}
	if x := b.last(t); x.State != "done" || x.Files != 2 || x.Done != x.Total {
		t.Errorf("%+v", x)
	}
	if read(t, b.far, "old") != "theirs" || read(t, b.far, "tree", "in") != "theirs" || read(t, b.far, "new") != "mine" || read(t, b.far, "tree", "deep", "more") != "mine" {
		t.Error("not only the new one was sent")
	}
	if b.UploadNew(ctx, "t", b.dir, id) == nil {
		t.Error("a choice was used twice")
	}
	if err := b.UploadNew(ctx, "t", b.dir, b.Pick(files)); err == nil || err.Error() != "all of them are on the server already" {
		t.Error(err)
	}
	if n := len(b.Transfers("t")); n != 1 {
		t.Error(n, "transfers")
	}
}

// Only a download that is done names a folder, and only until it is cleared.
func TestFolderOfATransfer(t *testing.T) {
	b := start2(t, testssh.Options{})
	write(t, []byte("x"), b.far, "f")
	if err := b.Download("t", b.dir, []string{"f"}, b.near); err != nil {
		t.Fatal(err)
	}
	down := b.last(t)
	if dir, err := b.Folder(down.ID); err != nil || dir != b.near {
		t.Error(dir, err)
	}
	if err := b.Upload("t", b.dir, b.Pick([]string{write(t, nil, b.near, "g")}), false); err != nil {
		t.Fatal(err)
	}
	up := b.last(t)
	b.Clear("t")
	for _, id := range []string{down.ID, up.ID, "", b.near} {
		if dir, err := b.Folder(id); err == nil {
			t.Errorf("%q names %q", id, dir)
		}
	}
}
