package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geekterm/geekterm/internal/cloud"
	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

const syncPass = "a long test password"

type machine struct {
	*Core
	t   *testing.T
	ss  *SessionService
	sys *SystemService
	syn *SyncService
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	c, err := NewCore(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return &machine{c, t, NewSessionService(c), NewSystemService(c), NewSyncService(c)}
}

func (m *machine) start(dir string, join bool) {
	m.t.Helper()
	if err := m.syn.Start(context.Background(), dir, syncPass, join); err != nil {
		m.t.Fatal(err)
	}
	if e := m.syn.State().Error; e != "" {
		m.t.Fatal(e)
	}
}

func (m *machine) sync() {
	m.t.Helper()
	time.Sleep(2 * time.Millisecond) // two changes at one time would not have an order
	if err := m.syn.Now(context.Background()); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) add(s sessions.Session) *sessions.Session {
	m.t.Helper()
	if s.Protocol == "" {
		s.Protocol = "ssh"
	}
	x, err := m.ss.Save(context.Background(), s)
	if err != nil {
		m.t.Fatal(err)
	}
	return x
}

func (m *machine) get(id string) *sessions.Session {
	m.t.Helper()
	x, err := m.ss.Get(context.Background(), id)
	if errors.Is(err, sessions.ErrNotFound) {
		return nil
	}
	if err != nil {
		m.t.Fatal(err)
	}
	return x
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestSyncTwoComputers(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	f := must(a.ss.SaveFolder(ctx, sessions.Folder{Name: "Core"}))
	x := a.add(sessions.Session{Name: "sw1", Host: "sw1.example", FolderID: f.ID, Description: "MARKER"})
	mine := b.add(sessions.Session{Name: "only b", Host: "b.example"})
	if err := a.sys.SaveCommands(ctx, []Command{{Name: "one", Text: "show version"}}); err != nil {
		t.Fatal(err)
	}
	if err := b.sys.SaveCommands(ctx, []Command{{Name: "two", Text: "show clock"}}); err != nil {
		t.Fatal(err)
	}
	must(0, a.sys.SaveScratchpad(ctx, "note a"))
	must(0, b.sys.SaveScratchpad(ctx, "note b"))

	if there, err := b.syn.Look(ctx, dir); there || err != nil {
		t.Fatal(there, err)
	}
	a.start(dir, false)
	if there, _ := b.syn.Look(ctx, dir); !there {
		t.Fatal("not found")
	}
	if err := b.syn.Start(ctx, dir, "another password", true); err == nil {
		t.Fatal("joined with a wrong password")
	}
	b.start(dir, true)
	a.sync()

	// Both have everything, and what each had before is put together.
	for _, m := range []*machine{a, b} {
		if s := m.get(x.ID); s == nil || s.FolderID != f.ID || m.get(mine.ID) == nil {
			t.Fatal("not alike")
		}
		if l := must(m.sys.Commands(ctx)); len(l) != 2 {
			t.Fatal(l)
		}
		if p := must(m.sys.Scratchpad(ctx)); p != "note a\n\nnote b" {
			t.Fatal(p)
		}
		if l := m.ss.Search("sw1"); len(l) != 1 {
			t.Fatal("not in the search")
		}
	}
	if o := a.syn.State().Others; len(o) != 1 {
		t.Fatal(o)
	}

	// Nothing in the folder can be read, and it settles.
	stamp := func() (s string) {
		l, _ := os.ReadDir(filepath.Join(dir, cloud.Name))
		for _, e := range l {
			b, _ := os.ReadFile(filepath.Join(dir, cloud.Name, e.Name()))
			if bytes.Contains(b, []byte("MARKER")) || bytes.Contains(b, []byte("sw1")) {
				t.Fatal("readable")
			}
			i, _ := e.Info()
			s += e.Name() + i.ModTime().String()
		}
		return
	}
	b.sync()
	before := stamp()
	for range 3 {
		a.sync()
		b.sync()
	}
	if stamp() != before {
		t.Fatal("they go on writing")
	}

	// The last change wins; different things do not disturb each other.
	xa, xb := a.get(x.ID), b.get(x.ID)
	xa.Name = "from a"
	a.add(*xa)
	a.sync()
	time.Sleep(3 * time.Millisecond)
	xb.Name = "from b"
	b.add(*xb)
	b.sync()
	a.sync()
	if a.get(x.ID).Name != "from b" || b.get(x.ID).Name != "from b" {
		t.Fatal(a.get(x.ID).Name, b.get(x.ID).Name)
	}

	// Deleted in one place is deleted in the other. What another computer has
	// just put in a deleted folder is not lost.
	late := b.add(sessions.Session{Name: "late", Host: "late.example", FolderID: f.ID})
	b.sync() // a has not seen it
	if err := a.ss.DeleteFolder(ctx, f.ID); err != nil {
		t.Fatal(err)
	}
	a.sync()
	b.sync()
	a.sync()
	for _, m := range []*machine{a, b} {
		if m.get(x.ID) != nil {
			t.Fatal("not deleted")
		}
		if s := m.get(late.ID); s == nil || s.FolderID != "" {
			t.Fatal("lost", s)
		}
		if l := must(m.Sessions.Folders(ctx)); len(l) != 0 {
			t.Fatal(l)
		}
	}
}

func TestSyncKeepsWhatIsOnesOwn(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	home, _ := os.UserHomeDir()
	ref := must(credentials.Keychain{}.Store("secret a"))
	p := &credentials.Profile{Name: "login", Username: "u", PasswordRef: ref, KeyPath: filepath.Join(home, ".ssh", "id_x")}
	must(0, a.Profiles.Save(ctx, p))
	x := a.add(sessions.Session{Name: "old", Host: "h", Settings: sessions.Settings{LegacyAlgorithms: true, ProxyCommand: "nc %h %p", CredentialID: &p.ID}})
	tel := a.add(sessions.Session{Name: "tel", Protocol: "telnet", Host: "t", Settings: sessions.Settings{AllowPlaintext: true}})
	a.start(dir, false)
	b.start(dir, true)

	s := b.get(x.ID)
	if s.Settings.LegacyAlgorithms || s.Settings.ProxyCommand != "" || b.get(tel.ID).Settings.AllowPlaintext {
		t.Fatal("a permission came along", s.Settings)
	}
	q := must(b.Profiles.Get(ctx, p.ID))
	if q.PasswordRef != "" || q.KeyPath != "~/.ssh/id_x" {
		t.Fatal(q)
	}
	if m := b.syn.State().Missing; len(m) != 4 {
		t.Fatal(m)
	}
	if m := a.syn.State().Missing; len(m) != 0 {
		t.Fatal(m)
	}
	// b gives its own password and permission; neither disturbs the other.
	q.PasswordRef, q.Username = must(credentials.Keychain{}.Store("secret b")), "v"
	must(0, b.Profiles.Save(ctx, q))
	s.Settings.LegacyAlgorithms = true
	b.add(*s)
	b.sync()
	a.sync()
	b.sync()
	pa, pb := must(a.Profiles.Get(ctx, p.ID)), must(b.Profiles.Get(ctx, p.ID))
	if pa.PasswordRef != ref || pb.PasswordRef != q.PasswordRef || pa.Username != "v" {
		t.Fatal(pa, pb)
	}
	if v, err := (credentials.Keychain{}).Resolve(ctx, ref); err != nil || v.Reveal() != "secret a" {
		t.Fatal(err)
	}
	if g := a.get(x.ID).Settings; !g.LegacyAlgorithms || g.ProxyCommand == "" {
		t.Fatal("lost", g)
	}
	if m := b.syn.State().Missing; len(m) != 2 {
		t.Fatal(m)
	}
	// It was allowed for one host. When that changes elsewhere, it is not any more.
	s = b.get(x.ID)
	s.Host = "other.example"
	s.Settings.LegacyAlgorithms = false
	b.add(*s)
	b.sync()
	a.sync()
	if g := a.get(x.ID); g.Host != "other.example" || g.Settings.LegacyAlgorithms || g.Settings.ProxyCommand != "" {
		t.Fatal("allowed for another host", g.Settings)
	}
	// Preferences of one computer stay there.
	pr := must(a.sys.Preferences(ctx))
	pr.LogDir, pr.Scrollback = a.Dir, 777
	must(0, a.sys.SavePreferences(ctx, pr))
	a.sync()
	b.sync()
	if g := b.prefs.Load(); g.LogDir != "" || g.Scrollback != 777 {
		t.Fatal(g.LogDir, g.Scrollback)
	}
	// A password in a password manager is for everyone.
	pa.PasswordRef = "op://v/i/f"
	must(0, a.Profiles.Save(ctx, pa))
	a.sync()
	b.sync()
	if g := must(b.Profiles.Get(ctx, p.ID)); g.PasswordRef != "op://v/i/f" {
		t.Fatal(g)
	}
}

func TestSyncFoldersInEachOther(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	x, y := must(a.ss.SaveFolder(ctx, sessions.Folder{Name: "x"})), must(a.ss.SaveFolder(ctx, sessions.Folder{Name: "y"}))
	a.start(dir, false)
	b.start(dir, true)
	x.ParentID = y.ID
	must(a.ss.SaveFolder(ctx, *x))
	y.ParentID = x.ID
	must(b.ss.SaveFolder(ctx, *y))
	for range 3 {
		a.sync()
		b.sync()
	}
	fa, fb := must(a.Sessions.Folders(ctx)), must(b.Sessions.Folders(ctx))
	if len(fa) != 2 || string(pack(fa)) != string(pack(fb)) {
		t.Fatal(fa, fb)
	}
}

func TestSyncTrouble(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	x := a.add(sessions.Session{Name: "s", Host: "h"})
	a.start(dir, false)
	b.start(dir, true)
	at := filepath.Join(dir, cloud.Name)
	mine := filepath.Join(at, a.Sync.conf.Device+".gtsync")

	// Half a file from a, and rubbish: b goes on, and says so.
	whole := must(os.ReadFile(mine))
	os.WriteFile(mine, whole[:len(whole)/2], 0o600)
	os.WriteFile(filepath.Join(at, "x.gtsync"), []byte("rubbish"), 0o600)
	b.add(sessions.Session{Name: "more", Host: "h2"})
	if err := b.syn.Now(ctx); err == nil || b.syn.State().Error == "" {
		t.Fatal("silent")
	}
	if b.get(x.ID) == nil {
		t.Fatal("deleted something")
	}
	os.Remove(filepath.Join(at, "x.gtsync"))
	os.WriteFile(mine, whole, 0o600)
	// A copy that the cloud program made when it could not decide.
	os.WriteFile(filepath.Join(at, "copy (1).gtsync"), whole, 0o600)
	b.sync()
	a.sync()
	if b.syn.State().Error != "" || len(a.ss.Search("more")) != 1 {
		t.Fatal(b.syn.State())
	}

	// The cloud program is signed out: nothing is made, nothing is deleted.
	os.Rename(at, at+"-gone")
	if err := a.syn.Now(ctx); !errors.Is(err, cloud.ErrGone) {
		t.Fatal(err)
	}
	if _, err := os.Stat(at); err == nil || a.get(x.ID) == nil {
		t.Fatal("made or deleted")
	}
	os.Rename(at+"-gone", at)
	a.sync()

	// An old copy of the database is put back: what was made since comes again.
	old := filepath.Join(t.TempDir(), "old.db")
	must(0, a.DB.Backup(ctx, old))
	late := a.add(sessions.Session{Name: "late", Host: "h3"})
	a.sync()
	a.Close()
	d2 := t.TempDir()
	must(0, os.Rename(old, filepath.Join(d2, "geekterm.db")))
	c := must(NewCore(ctx, d2))
	defer c.Close()
	must(0, c.Sync.pass(ctx, true))
	if _, err := c.Sessions.Get(ctx, late.ID); err != nil {
		t.Fatal(err)
	}

	// The password is changed; those that take part go on, a new one needs it.
	must(0, b.syn.Password(ctx, "quite another password"))
	n := newMachine(t)
	if n.syn.Start(ctx, dir, syncPass, true) == nil {
		t.Fatal("the old password still works")
	}
	must(0, n.syn.Start(ctx, dir, "quite another password", true))
	if n.get(x.ID) == nil {
		t.Fatal("nothing came")
	}
	b.sync()

	// One leaves and keeps everything; the last one takes the files away.
	must(0, n.syn.Stop(ctx, false))
	if n.get(x.ID) == nil || n.syn.State().On {
		t.Fatal("not off")
	}
	must(0, b.syn.Stop(ctx, true))
	if _, err := os.Stat(at); err == nil {
		t.Fatal("files are left")
	}
	if err := c.Sync.pass(ctx, true); err == nil {
		t.Fatal("silent")
	}
	if b.get(x.ID) == nil {
		t.Fatal("deleted something")
	}
}

// What comes in is checked like what is typed.
func TestSyncKeepsTerminalSettingsWhenAnOlderClientSavesSession(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a := newMachine(t)
	var source sessions.Session
	if err := json.Unmarshal([]byte(`{"name":"router","protocol":"ssh","host":"router.example","settings":{"fontSize":19,"confirmPaste":false}}`), &source); err != nil {
		t.Fatal(err)
	}
	session := a.add(source)
	a.start(dir, false)

	older := sentSession{Session: sessions.Session{ID: session.ID, Name: session.Name, Protocol: session.Protocol, Host: session.Host}}
	record := cloud.Record{Key: "session/" + session.ID, Value: pack(older), At: time.Now().Add(time.Second).UnixMilli(), By: "older-client"}
	if err := a.Sync.folder.Write(ctx, &cloud.File{Device: "older-client", Name: "Older GeekTerm", Records: []cloud.Record{record}}); err != nil {
		t.Fatal(err)
	}
	a.sync()

	got := a.get(session.ID)
	if got == nil || got.Settings.FontSize == nil || *got.Settings.FontSize != 19 || got.Settings.ConfirmPaste == nil || *got.Settings.ConfirmPaste {
		t.Fatalf("older client erased terminal settings: %+v", got)
	}
	files, _, err := a.Sync.folder.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, file := range files {
		if file.Device == a.Sync.conf.Device {
			for _, current := range file.Records {
				if current.Key != record.Key || current.Gone {
					continue
				}
				var sent sentSession
				if err := json.Unmarshal(current.Value, &sent); err != nil {
					t.Fatal(err)
				}
				found = sent.TerminalSettingsVersion == terminalSettingsSyncVersion && sent.Settings.FontSize != nil && *sent.Settings.FontSize == 19
			}
		}
	}
	if !found {
		t.Fatal("preserved settings were not written back to the shared sync records")
	}
}

func TestSyncChecks(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a := newMachine(t)
	x := a.add(sessions.Session{Name: "s", Host: "h"})
	a.start(dir, false)
	// A late pass of the background would read the file first, and the one
	// below would then have nothing left to tell of.
	a.Sync.stop()
	<-a.Sync.done
	f := a.Sync.folder
	id := "11111111-1111-4111-8111-111111111111"
	rec := func(key string, v any) cloud.Record {
		return cloud.Record{Key: key, Value: pack(v), At: time.Now().UnixMilli() + 1000, By: "evil"}
	}
	good := sessions.Session{ID: id, Name: "ok", Protocol: "ssh", Host: "h", Settings: sessions.Settings{LegacyAlgorithms: true, ProxyCommand: "sh -c x"}, Meta: map[string]string{sessions.InventoryField: "1"}}
	list := []cloud.Record{
		rec("session/"+id, good),
		rec("session/"+x.ID, sessions.Session{ID: x.ID, Protocol: "ssh", Host: "-oProxyCommand=x"}),
		rec("session/22222222-2222-4222-8222-222222222222", good),
		rec("scripts/z", Script{ID: "z", Name: "bad", Source: "def ("}),
		rec("proxies/z", map[string]string{"id": "z", "address": "nonsense"}),
		rec("preferences", map[string]any{"lockMinutes": 1000, "LockMinutes": 1001, "logDir": "/tmp", "LOGDIR": "/tmp", "Off": []string{"files"}, "ConfirmPaste": false, "scrollback": 5}),
		rec("future/thing", map[string]int{"n": 1}),
		{Key: "session/" + id, At: 0, By: "evil", Gone: true},
		{Key: "commands", Value: json.RawMessage(`{"not":"a list"}`), At: time.Now().UnixMilli(), By: "evil"},
	}
	must(0, f.Write(ctx, &cloud.File{Device: "evil", Name: "evil", Records: list}))
	a.sync()
	got := a.get(id)
	if got == nil || got.Settings.LegacyAlgorithms || got.Settings.ProxyCommand != "" || got.Meta[sessions.InventoryField] != "" {
		t.Fatal(got)
	}
	if a.get(x.ID).Host != "h" {
		t.Fatal("accepted a bad host")
	}
	if p := a.prefs.Load(); p.LockMinutes >= 1000 || p.LogDir != "" || len(p.Off) != 0 || p.ConfirmPaste != defaults().ConfirmPaste || p.Scrollback != 5 {
		t.Fatal(p)
	}
	if s := a.syn.State().Skipped; len(s) != 5 {
		t.Fatal(strings.Join(s, "\n"))
	}
	// What this version does not know is passed on.
	fs, _, err := f.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, x := range fs {
		for _, r := range x.Records {
			found = found || x.Device != "evil" && r.Key == "future/thing" && !r.Gone
		}
	}
	if !found {
		t.Fatal("dropped")
	}
}

// A computer that has lost the key leaves and joins again, and is one still.
func TestSyncJoinsAgain(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	const pw = "a long test password"
	a, b := newMachine(t), newMachine(t)
	must(0, a.syn.Start(ctx, dir, pw, false))
	must(0, b.syn.Start(ctx, dir, pw, true))
	x := b.add(sessions.Session{Name: "made at b", Host: "h"})
	b.sync()
	must(0, credentials.Keychain{}.Delete(b.Sync.conf.Key))
	b.Sync.folder = nil // as after a new start
	if b.syn.Now(ctx) == nil {
		t.Fatal("no key")
	}
	must(0, b.syn.Stop(ctx, false))
	must(0, b.syn.Start(ctx, dir, pw, true))
	a.sync()
	if o := a.syn.State().Others; len(o) != 1 || a.get(x.ID) == nil {
		t.Fatal(o)
	}
	if o := b.syn.State().Others; len(o) != 1 {
		t.Fatal(o)
	}
}

// The cloud program can bring the file with the key before the data. Nothing
// here may then count as newer than what the first computer has.
func TestSyncJoinsBeforeTheDataIsThere(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	must(0, a.sys.SaveCommands(ctx, []Command{{Name: "one", Text: "show version"}, {Name: "two", Text: "show ip"}}))
	must(0, a.sys.SaveScratchpad(ctx, "notes of a"))
	must(0, b.sys.SaveCommands(ctx, []Command{{Name: "b", Text: "show clock"}}))
	must(0, b.sys.SaveScratchpad(ctx, "notes of b"))
	pr := must(a.sys.Preferences(ctx))
	pr.Scrollback = 777
	must(0, a.sys.SavePreferences(ctx, pr))
	a.start(dir, false)
	at := filepath.Join(dir, cloud.Name, a.Sync.conf.Device+".gtsync")
	must(0, os.Rename(at, at+"-late"))
	time.Sleep(3 * time.Millisecond)

	must(0, b.syn.Start(ctx, dir, syncPass, true))
	if s := b.syn.State(); !s.On || s.Error != cloud.ErrFetch.Error() {
		t.Fatal(s)
	}
	// It leaves, comes back and starts the program again, still without any data.
	must(0, b.syn.Stop(ctx, false))
	must(0, b.syn.Start(ctx, dir, syncPass, true))
	conf := syncConfig{}
	must(0, json.Unmarshal([]byte(must(b.DB.Setting(ctx, syncKey))), &conf))
	if !conf.Join || !errors.Is(b.syn.Now(ctx), cloud.ErrFetch) {
		t.Fatal("it does not wait", conf)
	}
	if l, _ := filepath.Glob(filepath.Join(dir, cloud.Name, "*.gtsync")); len(l) != 0 {
		t.Fatal("it wrote something", l)
	}

	must(0, os.Rename(at+"-late", at))
	b.sync()
	a.sync()
	for _, m := range []*machine{a, b} {
		if l := must(m.sys.Commands(ctx)); len(l) != 3 {
			t.Error(l)
		}
		if p := must(m.sys.Scratchpad(ctx)); p != "notes of a\n\nnotes of b" {
			t.Errorf("%q", p)
		}
		if n := m.prefs.Load().Scrollback; n != 777 {
			t.Error(n)
		}
	}
	must(0, json.Unmarshal([]byte(must(b.DB.Setting(ctx, syncKey))), &conf))
	if b.Sync.conf.Join {
		t.Error("it still waits")
	}
}

// What is changed and deleted while it is off is not undone.
func TestSyncOffAndOn(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	x := a.add(sessions.Session{Name: "changed", Host: "old.example"})
	y := a.add(sessions.Session{Name: "deleted", Host: "d.example"})
	z := a.add(sessions.Session{Name: "theirs", Host: "z.example"})
	a.start(dir, false)
	b.start(dir, true)
	for _, lost := range []bool{false, true} { // also when the key is gone
		if lost {
			must(0, credentials.Keychain{}.Delete(b.Sync.conf.Key))
			b.Sync.folder = nil
		}
		must(0, b.syn.Stop(ctx, false))
		e := b.get(x.ID)
		e.Host += ".new"
		b.add(*e)
		if !lost {
			must(0, b.ss.Delete(ctx, []string{y.ID}))
		}
		made := b.add(sessions.Session{Name: "made", Host: "m.example"})
		o := a.get(z.ID)
		o.Host += ".new"
		a.add(*o)
		a.sync()
		b.start(dir, true)
		a.sync()
		b.sync()
		for _, m := range []*machine{a, b} {
			if m.get(x.ID).Host != e.Host || m.get(y.ID) != nil || m.get(made.ID) == nil || m.get(z.ID).Host != o.Host {
				t.Fatal(lost, m == a, m.get(x.ID), m.get(y.ID), m.get(z.ID))
			}
			if o := m.syn.State().Others; len(o) != 1 {
				t.Fatal(o)
			}
		}
	}
	// In another folder it begins anew, and deletes nothing.
	must(0, b.syn.Stop(ctx, false))
	b.start(t.TempDir(), false)
	if b.get(x.ID) == nil || b.get(z.ID) == nil {
		t.Fatal("deleted something")
	}
	must(0, b.syn.Stop(ctx, true))
	var n int
	if b.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM sync_records").Scan(&n); n != 0 {
		t.Error("something is still known")
	}
}

func TestSyncSetAside(t *testing.T) {
	keyring.MockInit()
	ctx, dir := context.Background(), t.TempDir()
	a, b := newMachine(t), newMachine(t)
	a.start(dir, false)
	x := a.add(sessions.Session{Name: "of a", Host: "h"})
	a.sync()
	if _, err := a.syn.SetAside(ctx, dir); err == nil {
		t.Fatal("moved while this computer takes part")
	}
	y := b.add(sessions.Session{Name: "of b", Host: "h"})
	must(b.syn.SetAside(ctx, dir))
	must(0, b.syn.Start(ctx, dir, "another long password", false))
	if a.syn.Now(ctx) == nil || a.get(x.ID) == nil || b.get(y.ID) == nil {
		t.Fatal("the other computer did not stop, or something is gone")
	}
	// And a comes along again with the new password.
	must(0, a.syn.Stop(ctx, false))
	must(0, a.syn.Start(ctx, dir, "another long password", true))
	b.sync()
	if a.get(y.ID) == nil || b.get(x.ID) == nil {
		t.Fatal("not put together")
	}
}
