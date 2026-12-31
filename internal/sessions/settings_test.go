package sessions

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

// terminalFields are the settings that Common leaves to the preferences, so
// this follows the struct when one is added.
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
	if len(all) != 26 {
		t.Fatalf("%d terminal settings are kept from older versions, not 26", len(all))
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
		if !reflect.DeepEqual(one, one.Common()) {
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
