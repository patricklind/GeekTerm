package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geekterm/geekterm/internal/credentials"
	"github.com/geekterm/geekterm/internal/sessions"
	"github.com/zalando/go-keyring"
)

type fakeNetBox struct {
	list  []map[string]any
	token string
}

func (f *fakeNetBox) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.Header.Get("Authorization") != f.token {
		w.WriteHeader(403)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"count": len(f.list), "results": f.list})
}

func device(id int, name, address, site string) map[string]any {
	x := map[string]any{"id": id, "name": name, "site": map[string]any{"name": site}, "platform": map[string]any{"name": "Junos", "slug": "juniper-junos"}, "status": map[string]any{"value": "active"}}
	if address != "" {
		x["primary_ip"] = map[string]any{"address": address}
	}
	return x
}

func TestInventory(t *testing.T) {
	keyring.MockInit()
	ctx := context.Background()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	n := &fakeNetBox{token: "Token abc123", list: []map[string]any{device(1, "r1", "10.0.0.1/24", "CPH"), device(2, "r2", "10.0.0.2/24", "cph"), device(3, "r3", "", "AAR"), device(4, "r4", "10.0.0.4/32", "AAR"), device(5, "mine", "10.0.0.5/32", "")}}
	web := httptest.NewServer(n)
	defer web.Close()
	s := NewInventoryService(c)
	ref, err := NewCredentialService(c).StoreInKeychain("abc123")
	if err != nil {
		t.Fatal(err)
	}
	prof := &credentials.Profile{Name: "Net", Username: "admin"}
	if err := c.Profiles.Save(ctx, prof); err != nil {
		t.Fatal(err)
	}
	if err := c.Sessions.Save(ctx, &sessions.Session{Name: "mine", Protocol: "ssh", Host: "10.0.0.5"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(ctx, Inventory{Name: "x", URL: web.URL, TokenRef: "abc123"}, Inventory{}, false); err == nil {
		t.Fatal("a token was saved as text")
	}
	x, err := s.Save(ctx, Inventory{Name: "Net", URL: web.URL + "/", TokenRef: ref, Group: "site", CredentialID: prof.ID}, Inventory{}, false)
	if err != nil {
		t.Fatal(err)
	}

	get := func() *InventoryPreview {
		t.Helper()
		v, err := s.Fetch(ctx, x.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := get()
	if len(v.New) != 4 || len(v.Skipped) != 1 || v.Skipped[0].Name != "r3" || !v.New[3].Known || v.New[0].Known || v.Folder != "" {
		t.Fatalf("%+v", v)
	}
	if len(v.Logins) != 1 || v.Logins[0] != "Net" {
		t.Error("the user is not told which login is used:", v.Logins)
	}
	if all, _ := c.Sessions.All(ctx); len(all) != 1 {
		t.Fatal("something was made before the user agreed")
	}
	key := func(i int) string { return v.New[i].Key }
	for name, bad := range map[string]InventoryChoices{"nothing": {}, "unknown": {Add: []string{"x"}}, "twice": {Add: []string{key(0), key(0)}}, "no change": {Change: []string{"x"}}} {
		if _, err := s.Import(ctx, v.ID, bad); err == nil {
			t.Error(name)
		}
	}
	if _, err := s.Import(ctx, v.ID, InventoryChoices{Add: []string{key(0), key(1), key(2)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import(ctx, v.ID, InventoryChoices{Add: []string{key(0)}}); err == nil {
		t.Error("the same list was used twice")
	}
	folders, _ := c.Sessions.Folders(ctx)
	if len(folders) != 3 { // Net, CPH and AAR
		t.Fatalf("%+v", folders)
	}
	find := func(name string) *sessions.Session {
		all, _ := c.Sessions.All(ctx)
		for _, x := range all {
			if x.Name == name {
				return x
			}
		}
		t.Fatal(name, "is not there")
		return nil
	}
	r1 := find("r1")
	e, err := c.Sessions.Effective(ctx, r1)
	if err != nil || e.CredentialID != prof.ID || *r1.Settings.DeviceKind != "junos" || r1.Host != "10.0.0.1" || r1.Meta["site"] != "CPH" || r1.Protocol != "ssh" || r1.FolderID != find("r2").FolderID {
		t.Errorf("%+v %v", r1, err)
	}

	// The user makes it their own; NetBox changes too.
	r1.Description, r1.Favorite = "mine", true
	if err := c.Sessions.Save(ctx, r1); err != nil {
		t.Fatal(err)
	}
	n.list = []map[string]any{device(1, "r1-new", "10.0.9.1/24", "ODE"), device(4, "r4", "10.0.0.4/32", "AAR"), device(6, "r6", "10.0.0.6/32", "AAR"), device(5, "mine", "10.0.0.5/32", "")}
	v = get()
	if len(v.New) != 2 || len(v.Changed) != 1 || v.Same != 1 || len(v.Gone) != 1 || v.Gone[0].Name != "r2" || v.Folder != "Net" {
		t.Fatalf("%+v", v)
	}
	if ch := v.Changed[0]; ch.Session != r1.ID || ch.Host != "10.0.0.1" || ch.NewHost != "10.0.9.1" || ch.NewName != "r1-new" {
		t.Errorf("%+v", ch)
	}
	if _, err := s.Import(ctx, v.ID, InventoryChoices{Add: []string{key(0)}, Change: []string{r1.ID}}); err != nil {
		t.Fatal(err)
	}
	now := find("r1-new")
	if now.ID != r1.ID || now.Host != "10.0.9.1" || now.Description != "mine" || !now.Favorite || now.FolderID != r1.FolderID {
		t.Errorf("%+v", now)
	}
	find("r2") // is kept
	if f, _ := c.Sessions.Folders(ctx); len(f) != 3 || find("r6").FolderID != find("r4").FolderID {
		t.Error("another folder was made", f)
	}

	// A session that was changed after the list was fetched is not overwritten.
	n.list[0] = device(1, "r1-newer", "10.0.9.1/24", "ODE")
	v = get()
	now.Name = "other"
	if err := c.Sessions.Save(ctx, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import(ctx, v.ID, InventoryChoices{Change: []string{now.ID}}); err == nil || !strings.Contains(err.Error(), "changed since") {
		t.Error(err)
	}

	// One that has got a session since does not get another.
	v = get()
	if err := c.Sessions.Save(ctx, &sessions.Session{Name: "r5", Protocol: "ssh", Host: "h", Meta: map[string]string{linkField: key(0)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import(ctx, v.ID, InventoryChoices{Add: []string{key(0)}}); err == nil {
		t.Error("a device got two sessions")
	}

	// Locked, nothing is fetched.
	c.guard.locked = true
	if _, err := s.Fetch(ctx, x.ID, ""); err == nil {
		t.Error("it fetched while GeekTerm was locked")
	}
	c.guard.locked = false

	// The token leaves the keychain with the source, but not before.
	list, _ := s.List(ctx)
	if raw, _ := c.DB.Setting(ctx, inventoriesKey); strings.Contains(raw, "abc123") {
		t.Error("the token is in the database")
	}
	mine := list[0]
	mine.Pin = "SHA256:1"
	if _, err := s.Save(ctx, mine, list[0], false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(ctx, mine, list[0], false); err == nil {
		t.Error("a change in another window was lost")
	}
	moved := mine
	moved.URL = "https://other.example"
	if _, err := s.Save(ctx, moved, mine, false); err == nil {
		t.Error("the token follows to another server without a question")
	}
	if y, err := s.Save(ctx, moved, mine, true); err != nil || y.Pin != "" || y.FolderID == "" {
		t.Error(y, err)
	}
	if v, err := (credentials.Keychain{}).Resolve(ctx, ref); err != nil || v.Reveal() != "abc123" {
		t.Error(err)
	}
	if err := s.Delete(ctx, x.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := (credentials.Keychain{}).Resolve(ctx, ref); err == nil {
		t.Error("the token is still in the keychain")
	}
	find("r2")
}

// What a profile or the saved configurations use stays in the keychain.
func TestTokenThatIsUsedElsewhere(t *testing.T) {
	keyring.MockInit()
	ctx := t.Context()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s := NewInventoryService(c)
	store := func() string {
		ref, err := NewCredentialService(c).StoreInKeychain("abc123")
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	there := func(ref string) bool { _, err := (credentials.Keychain{}).Resolve(ctx, ref); return err == nil }
	source := func(ref string) *Inventory {
		x, err := s.Save(ctx, Inventory{Name: "N", URL: "https://a.example", TokenRef: ref}, Inventory{}, false)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	shared, key, free := store(), store(), store()
	p := &credentials.Profile{Name: "P", Username: "u", PasswordRef: shared}
	if err := c.Profiles.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := c.DB.SetSetting(ctx, "configKey", key); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{shared, key, free} {
		if err := s.Delete(ctx, source(ref).ID); err != nil {
			t.Fatal(err)
		}
	}
	if !there(shared) || !there(key) || there(free) {
		t.Error(there(shared), there(key), there(free))
	}
	x := source(shared) // and the other way round
	if err := c.Profiles.Delete(ctx, p.ID); err != nil || !there(shared) {
		t.Error("the profile took the token of the source along", err)
	}
	if err := s.Delete(ctx, x.ID); err != nil || there(shared) {
		t.Error("nothing uses it any more", err)
	}
}

func TestLockEndsFetching(t *testing.T) {
	keyring.MockInit()
	ctx := t.Context()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.guard.mu.Lock()
	c.guard.saved = &savedLock{}
	c.guard.mu.Unlock()
	var asked atomic.Int32
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) == 1 {
			c.LockApp()
		}
		json.NewEncoder(w).Encode(map[string]any{"count": 3, "results": []any{device(int(asked.Load()), "r", "10.0.0.1/24", "")}})
	}))
	defer web.Close()
	s := NewInventoryService(c)
	x, err := s.Save(ctx, Inventory{Name: "N", URL: web.URL}, Inventory{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Fetch(ctx, x.ID, ""); !errors.Is(err, errLocked) || asked.Load() != 1 {
		t.Error(err, asked.Load())
	}
	if len(c.guard.open) != 0 {
		t.Error("something is still open")
	}
}

// slowManager is a password manager that is locked until it is told a password.
type slowManager struct{ asked *int }

func (slowManager) Scheme() string        { return "slow" }
func (slowManager) Validate(string) error { return nil }
func (m slowManager) Resolve(ctx context.Context, _ string) (*credentials.Secret, error) {
	*m.asked++
	ask := credentials.AskerIn(ctx)
	pw, err := ask(ctx, credentials.Unlock{Name: "Slow"})
	if err != nil {
		return nil, err
	}
	defer pw.Wipe()
	if pw.Reveal() != "master" {
		return nil, errors.New("wrong master password")
	}
	return credentials.NewSecret([]byte("abc123\n")), nil
}

func TestInventoryUnlocks(t *testing.T) {
	keyring.MockInit()
	ctx := t.Context()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	n := 0
	c.Secrets = credentials.NewRegistry(slowManager{&n})
	web := httptest.NewServer(&fakeNetBox{token: "Token abc123", list: []map[string]any{device(1, "r1", "10.0.0.1/24", "")}})
	defer web.Close()
	s := NewInventoryService(c)
	x, err := s.Save(ctx, Inventory{Name: "N", URL: web.URL, TokenRef: "slow://x"}, Inventory{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := s.Fetch(ctx, x.ID, ""); err != nil || v.Unlock != "Slow" || len(v.New) != 0 {
		t.Fatal(v, err)
	}
	if v, err := s.Fetch(ctx, x.ID, "wrong"); err == nil || !strings.Contains(err.Error(), "wrong master") {
		t.Error(v, err)
	}
	if v, err := s.Fetch(ctx, x.ID, "master"); err != nil || len(v.New) != 1 || n != 3 {
		t.Error(v, err, n)
	}
}

// LibreNMS goes the same way, and keeps apart from NetBox.
func TestInventoryNMS(t *testing.T) {
	keyring.MockInit()
	ctx := t.Context()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	list := []map[string]any{{"device_id": 1, "hostname": "sw1.lan", "sysName": "sw1", "ip": "10.0.0.1", "os": "ios", "location": "CPH", "status": 1}, {"device_id": 2, "hostname": "fw.lan", "sysName": "fw", "ip": "10.0.0.2", "os": "fortigate", "location": "AAR", "status": 1}}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"status": "ok", "devices": list})
	}))
	defer web.Close()
	s := NewInventoryService(c)
	if _, err := s.Save(ctx, Inventory{Name: "x", Kind: "other", URL: web.URL}, Inventory{}, false); err == nil {
		t.Error("an unknown kind was saved")
	}
	x, err := s.Save(ctx, Inventory{Name: "LibreNMS", Kind: "librenms", URL: web.URL, Group: "site", ByName: true, Machines: true}, Inventory{}, false)
	if err != nil || x.Machines {
		t.Fatal(x, err)
	}
	y := *x
	y.Kind = ""
	if _, err := s.Save(ctx, y, *x, false); err == nil {
		t.Error("the kind was changed")
	}
	p, err := s.Fetch(ctx, x.ID, "")
	if err != nil || len(p.New) != 2 || p.New[0].Host != "sw1.lan" || p.New[0].Folder != "CPH" {
		t.Fatalf("%+v %v", p, err)
	}
	if n, err := s.Import(ctx, p.ID, InventoryChoices{Add: []string{p.New[0].Key, p.New[1].Key}}); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	list = list[1:]
	if p, err = s.Fetch(ctx, x.ID, ""); err != nil || p.Same != 1 || len(p.New) != 0 || len(p.Gone) != 1 || p.Gone[0].Name != "sw1" {
		t.Errorf("%+v %v", p, err)
	}
	// A NetBox at the address above it does not miss them.
	n, err := s.Save(ctx, Inventory{Name: "NetBox", URL: "http://" + strings.Split(web.URL, "/")[2]}, Inventory{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := s.Fetch(ctx, n.ID, ""); err == nil && len(p.Gone) > 0 {
		t.Error("NetBox misses sessions of LibreNMS", p.Gone)
	}
	all, _ := c.Sessions.All(ctx)
	for _, v := range all {
		if v.Name == "fw" && *v.Settings.DeviceKind != "fortios" {
			t.Error(*v.Settings.DeviceKind)
		}
	}
}
