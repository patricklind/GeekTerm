package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/geekterm/geekterm/internal/sessions"
)

func TestParseArgs(t *testing.T) {
	for _, x := range []struct {
		args string // separated by |
		want []Target
	}{
		{"", nil},
		{"-psn_0_12345", nil},
		{"sw1", []Target{{"sw1", &Quick{Host: "sw1"}}}},
		{"admin@10.0.0.1:2222", []Target{{"admin@10.0.0.1:2222", &Quick{"10.0.0.1", 2222, "admin"}}}},
		{"ssh://a@b.example/", []Target{{"", &Quick{Host: "b.example", User: "a"}}}},
		{"[fe80::1%en0]:22", []Target{{"[fe80::1%en0]:22", &Quick{Host: "fe80::1%en0", Port: 22}}}},
		{"2001:db8::1", []Target{{"2001:db8::1", &Quick{Host: "2001:db8::1"}}}},
		{"Core switch", []Target{{"Core switch", nil}}},
		{"-s|sw1|--session=Site/sw2|--|-odd", []Target{{"sw1", nil}, {"Site/sw2", nil}, {"-odd", nil}}},
	} {
		got, err := ParseArgs(strings.Split(x.args, "|"))
		if err != nil || !reflect.DeepEqual(got, x.want) {
			t.Errorf("%q: %+v %v", x.args, got, err)
		}
	}
	for _, bad := range []string{"--password=x", "-p", "--session", "--session=", "ssh://a:secret@h", "a:secret@h", "telnet://h", "ssh://", "ssh://h:99999", strings.Repeat("h|", 21) + "h"} {
		if got, err := ParseArgs(strings.Split(bad, "|")); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: %+v %v", bad, got, err)
		}
	}
	if _, err := ParseArgs([]string{"x", "--help"}); !errors.Is(err, ErrUsage) {
		t.Error(err)
	}
}

func TestOpenFindsSessions(t *testing.T) {
	ctx := context.Background()
	c, err := NewCore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	a, _ := c.Sessions.SaveFolder(ctx, sessions.Folder{Name: "Aarhus"})
	b, _ := c.Sessions.SaveFolder(ctx, sessions.Folder{Name: "Odense"})
	sub, _ := c.Sessions.SaveFolder(ctx, sessions.Folder{Name: "Rack", ParentID: b.ID})
	for _, s := range []*sessions.Session{
		{Name: "sw1", Host: "h1", Protocol: "ssh", FolderID: a.ID}, {Name: "sw1", Host: "h2", Protocol: "ssh", FolderID: sub.ID}, {Name: "core", Host: "h3", Protocol: "ssh"},
	} {
		if err := c.Sessions.Save(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	targets, err := ParseArgs([]string{"CORE", "rack/sw1", "Odense/Rack/sw1", "Aarhus/sw1", "sw1", "admin@new:2222", "-s", "gone"})
	if err != nil {
		t.Fatal(err)
	}
	var o Opening
	if err := json.Unmarshal([]byte(strings.TrimPrefix(c.Open(ctx, targets), "open:")), &o); err != nil {
		t.Fatal(err)
	}
	var hosts []string
	for _, s := range o.Sessions {
		hosts = append(hosts, s.Host)
	}
	if !reflect.DeepEqual(hosts, []string{"h3", "h2", "h2", "h1"}) || !reflect.DeepEqual(o.Quick, []Quick{{"new", 2222, "admin"}}) {
		t.Errorf("%+v", o)
	}
	if len(o.Errors) != 2 || !strings.Contains(o.Errors[0], "Odense/Rack/sw1") || !strings.Contains(o.Errors[1], "gone") {
		t.Error(o.Errors)
	}
}

func TestInstanceKey(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	keys := make([][32]byte, 8)
	var all sync.WaitGroup
	for i := range keys {
		all.Go(func() {
			var err error
			if keys[i], err = InstanceKey(dir); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	for _, k := range keys {
		if k != keys[0] || k == [32]byte{} {
			t.Fatal("the keys differ")
		}
	}
	if i, _ := os.Stat(filepath.Join(dir, "instance.key")); runtime.GOOS != "windows" && i.Mode().Perm() != 0o600 {
		t.Error(i.Mode())
	}
	if l, _ := os.ReadDir(dir); len(l) != 1 {
		t.Error(l)
	}
	os.WriteFile(filepath.Join(dir, "instance.key"), []byte("x"), 0o600)
	if _, err := InstanceKey(dir); err == nil {
		t.Error("a damaged key was used")
	}
}
