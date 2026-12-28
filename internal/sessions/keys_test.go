package sessions

import (
	"context"
	"strings"
	"testing"
)

func TestCheckKeys(t *testing.T) {
	for _, bad := range [][]Key{
		{{Key: "", Text: "x"}}, {{Key: "F1"}}, {{Key: "F1", Menu: KeyScript}}, {{Key: "F1", Text: "a\rb"}}, {{Key: "F1", Menu: "<b>"}}, {{Key: "Shift+Ctrl+F1", Text: "x"}},
		{{Key: "F1", Text: "x"}, {Key: "F1", Menu: "copy"}}, {{Key: "F1", Text: strings.Repeat("x", 5000)}}, make([]Key, 201),
	} {
		if CheckKeys(bad) == nil {
			t.Error(bad)
		}
	}
	if err := CheckKeys([]Key{{Key: "F1", Text: " "}, {Key: "Ctrl+KeyB", Menu: KeyScript, Text: "Backup"}, {Key: "F3", Menu: KeyUsual}}); err != nil {
		t.Error(err)
	}
}

// The closest counts for each key, and the others are still there.
func TestKeysOfSession(t *testing.T) {
	st, ctx := newStore(t), context.Background()
	f, err := st.SaveFolder(ctx, Folder{Name: "F", Settings: Settings{Maps: []Key{{Key: "F1", Text: "folder"}, {Key: "F2", Text: "folder"}}}})
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{Name: "s", Protocol: ProtocolLocal, FolderID: f.ID, Settings: Settings{Maps: []Key{{Key: "F2", Menu: KeyUsual}, {Key: "F3", Text: "own"}}}}
	if err := st.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	e, err := st.Effective(ctx, s)
	if err != nil || len(e.Maps) != 3 || e.Maps[0].Menu != KeyUsual || e.Maps[1].Text != "own" || e.Maps[2] != (Key{Key: "F1", Text: "folder"}) {
		t.Error(e.Maps, err)
	}
	s.Settings.Maps[1].Text = "a\nb"
	if st.Save(ctx, s) == nil {
		t.Error("a line break was saved")
	}
}
