package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

func filesIn(dir string) int {
	return len(must(filepath.Glob(filepath.Join(dir, cloud.Name, "*.gtsync"))))
}

// The first merge comes later than the start. The former file goes then, also
// after a new start of the program, and turning it off and on leaves no more.
func TestSyncForgetsItsFormerFileLater(t *testing.T) {
	ctx := context.Background()
	r, b, x, whole, dir := restored(t)
	p := fileOf(dir, r)
	unread(t, p, "placeholder")
	for range 3 {
		must(0, r.syn.Stop(ctx, false))
		must(0, r.syn.Start(ctx, dir, syncPass, true))
	}
	if n := filesIn(dir); n != 1 { // that of b
		t.Error("files were written while it waited:", n)
	}
	if !there(placeholder(p)) {
		t.Fatal("removed without having been read")
	}
	r.Close()
	c := must(NewCore(ctx, r.Dir))
	t.Cleanup(func() { c.Close() })
	r = &machine{c, t, NewSessionService(c), NewSystemService(c), NewSyncService(c)}
	arrives(p, whole)
	rounds(2, r, b)
	if r.get(x.ID) == nil || b.get(x.ID) == nil {
		t.Error("what was only in the file is gone")
	}
	if there(p) || filesIn(dir) != 2 {
		t.Error("the former file is still there", filesIn(dir))
	}
	if o, q := r.syn.State().Others, b.syn.State().Others; len(o) != 1 || len(q) != 1 {
		t.Error("it is listed as another computer", o, q)
	}
	if v := must(r.DB.Setting(ctx, syncKey)); len(r.Sync.conf.Former) != 0 || string(pack(r.Sync.conf)) != v {
		t.Error("the former name is not forgotten", v)
	}
}

// The data of a was copied to c while a takes part. Its file is not c's to remove.
func TestSyncLeavesTheLiveFileOfTheOneItWasCopiedFrom(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	a.add(sessions.Session{Name: "old", Host: "h"})
	a.start(dir, false)
	b.start(dir, true)
	a.sync()
	d := t.TempDir()
	must(0, a.DB.Backup(ctx, filepath.Join(d, dbName)))
	k := must(NewCore(ctx, d))
	t.Cleanup(func() { k.Close() })
	c := &machine{k, t, NewSessionService(k), NewSystemService(k), NewSyncService(k)}
	must(0, c.syn.Now(ctx))
	must(0, c.syn.Stop(ctx, false))
	time.Sleep(3 * time.Millisecond)
	a.sync() // c said that a left: a says that it did not
	p := fileOf(dir, a)
	a.Sync.one.Lock()
	f := a.Sync.folder
	a.Sync.one.Unlock()
	for _, x := range must2(f.Read(ctx)) {
		if x.Device == a.Sync.conf.Device && x.Left {
			t.Error("a takes part, and its file says that it left")
		}
	}
	// c has to wait for b first.
	of := fileOf(dir, b)
	whole := must(os.ReadFile(of))
	unread(t, of, "placeholder")
	must(0, c.syn.Start(ctx, dir, syncPass, true))
	x := a.add(sessions.Session{Name: "s", Host: "h"})
	_ = a.syn.Now(ctx)
	arrives(of, whole)
	live := must(os.ReadFile(p))
	c.sync()
	if !there(p) || string(must(os.ReadFile(p))) != string(live) {
		t.Error("the file of a was removed")
	}
	if c.get(x.ID) == nil || len(c.syn.State().Others) != 2 {
		t.Error(c.get(x.ID), c.syn.State().Others)
	}
}

func must2(l []*cloud.File, _ bool, err error) []*cloud.File { return must(l, err) }

// What tells its own former file from one that somebody writes.
func TestSyncFormerFiles(t *testing.T) {
	host, _ := os.Hostname()
	for _, x := range []struct {
		file cloud.File
		off  int64
		mine bool
	}{
		{cloud.File{Left: true, At: 5}, 5, true},
		{cloud.File{Left: true, At: 5}, 0, true}, // turned off by an older version
		{cloud.File{Left: true, At: 6}, 5, false},
		{cloud.File{Name: host, At: 5}, 5, true},
		{cloud.File{Name: host, At: 6}, 5, false},
		{cloud.File{Name: host, At: 5}, 0, false},
		{cloud.File{Name: host + "x", At: 5}, 5, false},
	} {
		if got := (syncFormer{Off: x.off}).wrote(&x.file); got != x.mine {
			t.Errorf("%+v %d: %v", x.file, x.off, got)
		}
	}
	// Older versions read the setting too.
	var c syncConfig
	must(0, json.Unmarshal(pack(syncConfig{ID: "i", Former: []syncFormer{{"d", 1}}}), &c))
	if len(c.Former) != 1 || c.Former[0].Device != "d" {
		t.Error(c)
	}
}

// A copy of the file that says this computer left, from a clock that is ahead,
// is its newest file until it has written a newer one.
func TestSyncWritesOnceBesideACopyFromTheFuture(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a := newMachine(t)
	a.add(sessions.Session{Name: "s", Host: "h"})
	a.start(dir, false)
	p := fileOf(dir, a)
	own := must(os.ReadFile(p))
	a.Sync.one.Lock()
	f := a.Sync.folder
	must(0, f.Write(ctx, &cloud.File{Device: a.Sync.conf.Device, Name: "c", At: time.Now().Add(time.Hour).UnixMilli(), Left: true}))
	a.Sync.one.Unlock()
	must(0, os.Rename(p, strings.TrimSuffix(p, ".gtsync")+" 2.gtsync"))
	must(0, os.WriteFile(p, own, 0o600))
	a.sync()
	before := must(os.ReadFile(p))
	if string(before) == string(own) {
		t.Fatal("it did not say that it takes part")
	}
	for range 3 {
		a.sync()
	}
	if string(must(os.ReadFile(p))) != string(before) {
		t.Error("it writes its file at every look")
	}
}

// The time of a clock that was ahead does not stay when it is set right.
func TestSyncForgetsAClockThatWasAhead(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	a.add(sessions.Session{Name: "s", Host: "h"})
	a.start(dir, false)
	b.start(dir, true)
	a.sync()
	a.Sync.one.Lock()
	var own *cloud.File
	for _, x := range must2(a.Sync.folder.Read(ctx)) {
		if x.Device == a.Sync.conf.Device {
			own = x
		}
	}
	ahead := *own
	ahead.At = time.Now().Add(24 * time.Hour).UnixMilli()
	must(0, a.Sync.folder.Write(ctx, &ahead))
	a.Sync.one.Unlock()
	a.add(sessions.Session{Name: "later", Host: "h"})
	a.sync()
	b.sync()
	if l := b.syn.State().Others; len(l) != 1 || l[0].At > time.Now().Add(time.Minute).UnixMilli() {
		t.Error("the clock still seems to be ahead", l)
	}
}
