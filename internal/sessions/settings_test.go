package sessions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// terminalFields are the settings that Common leaves to the preferences, so
// this follows the struct when one is added. The mark for production is kept in
// the same way, and is not for all sessions at once.
func terminalFields(t *testing.T) (all []int) {
	t.Helper()
	full := filled()
	var kept Settings
	kept.PreserveTerminalSettingsFrom(full)
	v := reflect.ValueOf(kept)
	for i := range v.NumField() {
		if v.Type().Field(i).IsExported() && !v.Field(i).IsZero() {
			all = append(all, i)
		}
	}
	if len(all) != 27 {
		t.Fatalf("%d settings are kept from older versions, not 27", len(all))
	}
	return
}

func filled() (s Settings) {
	v := reflect.ValueOf(&s).Elem()
	for i := range v.NumField() {
		if f := v.Field(i); v.Type().Field(i).IsExported() && f.Kind() == reflect.Pointer {
			f.Set(reflect.New(f.Type().Elem()))
		}
	}
	return
}

func TestTerminalSettingsAreCarriedToTheirOwnField(t *testing.T) {
	for _, i := range terminalFields(t) {
		var one, got Settings
		f := reflect.ValueOf(&one).Elem().Field(i)
		f.Set(reflect.New(f.Type().Elem())) // zero, false or empty is a choice too
		if !got.PreserveTerminalSettingsFrom(one) || !reflect.DeepEqual(got, one) {
			t.Errorf("%s was not carried over", reflect.TypeOf(one).Field(i).Name)
		}
		if !one.HasTerminalSettings() {
			t.Errorf("%s is not seen as a terminal setting", reflect.TypeOf(one).Field(i).Name)
		}
		if one.Production == nil && !reflect.DeepEqual(one, one.Common()) {
			t.Errorf("%s is lost from the common settings", reflect.TypeOf(one).Field(i).Name)
		}
	}
	if (Settings{Username: new(string)}).HasTerminalSettings() {
		t.Error("a user name is not a terminal setting")
	}
}

func TestClearedSettingsStayCleared(t *testing.T) {
	for _, in := range []string{`{"Username":"bob"}`, `{"USERNAME":"bob"}`, `{"username":null}`} {
		var s Settings
		if err := json.Unmarshal([]byte(in), &s); err != nil {
			t.Fatal(err)
		}
		s.Username = nil
		if out, err := json.Marshal(s); err != nil || string(out) != "{}" {
			t.Errorf("%s came back as %s %v", in, out, err)
		}
	}
}

func TestFolderNameIsNoOrigin(t *testing.T) {
	ctx, st, size := context.Background(), newStore(t), 18
	f, err := st.SaveFolder(ctx, Folder{Name: "settings", Settings: Settings{FontSize: &size}})
	if err != nil {
		t.Fatal(err)
	}
	e, err := st.Effective(ctx, &Session{FolderID: f.ID})
	if err != nil || e.FontSize != size || e.Origin["fontSize"] == "settings" {
		t.Fatalf("a folder looks like the settings of the program: %v %v", e.Origin["fontSize"], err)
	}
}

func TestSetKeyLeavesOtherSessionsAlone(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	folderKey, none := "~/.ssh/folder", ""
	f, err := st.SaveFolder(ctx, Folder{Name: "f", Settings: Settings{Key: &folderKey}})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, key := range []*string{nil, nil, &none} {
		s := &Session{FolderID: f.ID, Name: "s", Protocol: ProtocolSSH, Host: "h", Settings: Settings{Key: key}}
		if err := st.Save(ctx, s); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, s.ID)
	}
	read := func() (all []string) {
		for _, id := range ids[1:] {
			s, err := st.Get(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, js(s))
		}
		return
	}
	before := read()
	if err := st.SetKey(ctx, ids[0], "~/.ssh/chosen"); err != nil {
		t.Fatal(err)
	}
	if after := read(); !slices.Equal(before, after) {
		t.Fatalf("another session was changed: %v %v", before, after)
	}
}

func TestKnowPrompt(t *testing.T) {
	ctx, st := context.Background(), newStore(t)
	one, two := &Session{Name: "core", Protocol: "ssh", Host: "10.0.0.1"}, &Session{Name: "core 2", Protocol: "ssh", Host: "10.0.0.2"}
	if err := st.Save(ctx, one, two); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "a b", "-x", "a\x1b[0m", strings.Repeat("x", 65)} {
		if _, err := st.KnowPrompt(ctx, one.ID, name); err == nil {
			t.Errorf("%q was kept", name)
		}
	}
	if added, err := st.KnowPrompt(ctx, one.ID, "cr1"); err != nil || !added {
		t.Fatal(added, err)
	}
	if added, err := st.KnowPrompt(ctx, one.ID, "CR1"); err != nil || added {
		t.Error("the same name was kept twice", err)
	}
	for i := range maxPromptNames {
		if _, err := st.KnowPrompt(ctx, one.ID, fmt.Sprintf("sw%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.Get(ctx, one.ID)
	if err != nil || len(got.Settings.PromptNames) != maxPromptNames || got.Settings.PromptNames[0] != "sw0" {
		t.Errorf("%v %v", got.Settings.PromptNames, err)
	}
	if _, err := st.KnowPrompt(ctx, "gone", "cr1"); !errors.Is(err, ErrNotFound) {
		t.Error("a session that is gone:", err)
	}
	if got, err := st.Get(ctx, two.ID); err != nil || got.Settings.PromptNames != nil {
		t.Errorf("another session was changed: %v %v", got.Settings.PromptNames, err)
	}
}

func TestProductionComesFromTheFolder(t *testing.T) {
	ctx, st, on, off := context.Background(), newStore(t), true, false
	f, err := st.SaveFolder(ctx, Folder{Name: "Core", Settings: Settings{Production: &on, PromptNames: []string{"cr1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if f.Settings.PromptNames != nil {
		t.Error("a folder has a name in the prompt")
	}
	for _, x := range []struct {
		own  *bool
		want bool
	}{{nil, true}, {&off, false}, {&on, true}} {
		if e, err := st.Effective(ctx, &Session{FolderID: f.ID, Settings: Settings{Production: x.own}}); err != nil || e.Production != x.want {
			t.Errorf("production is %v, not %v: %v", e.Production, x.want, err)
		}
	}
}
