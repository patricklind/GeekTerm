package files

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func resumableFixture(t *testing.T) (*Manager, string, []byte) {
	t.Helper()
	root := t.TempDir()
	data := bytes.Repeat([]byte("network-output-"), 5000)
	if err := os.WriteFile(filepath.Join(root, "f.part"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	m := &Manager{SaveResumes: func([]ResumeRecord) error { return nil }}
	ctx, cancel := context.WithCancelCause(context.Background())
	m.jobs = []*job{{
		t:     Transfer{ID: "transfer-id", Term: "old-terminal", Name: "f", State: "failed", Error: errLost.Error(), Total: int64(len(data) * 2), Done: int64(len(data)), Resume: true},
		place: "session host port user verified-host-key", to: root,
		rest: &rest{listed: true, at: 0, got: int64(len(data)), half: "f.part", list: []item{{from: "/source/f", to: "f", size: int64(len(data) * 2), time: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)}}},
		ctx:  ctx, cancel: cancel,
	}}
	return m, root, data
}

func savedFixture(t *testing.T) (ResumeRecord, string, []byte) {
	t.Helper()
	m, root, data := resumableFixture(t)
	var records []ResumeRecord
	m.SaveResumes = func(saved []ResumeRecord) error {
		records = slices.Clone(saved)
		return nil
	}
	m.persistResumes()
	if len(records) != 1 || records[0].PartialProof == "" {
		t.Fatalf("did not save partial download proof: %+v", records)
	}
	return records[0], root, data
}

func TestResumeRecordRestoresForTheSamePlace(t *testing.T) {
	record, _, _ := savedFixture(t)
	m := &Manager{Place: func(term string) string { return "session host port user verified-host-key" }}
	m.RestoreResumes([]ResumeRecord{record})
	if got := m.Transfers("new-terminal"); len(got) != 1 || got[0].ID != record.Transfer.ID || !got[0].Resume || got[0].Up {
		t.Fatalf("restored transfer: %+v", got)
	}
	if got := m.Transfers("another-terminal"); len(got) != 0 {
		t.Fatalf("a restored job was attached to more than one terminal: %+v", got)
	}
}

func TestRestoredJobCanBeCancelledAndClosed(t *testing.T) {
	record, _, _ := savedFixture(t)
	m := &Manager{}
	m.RestoreResumes([]ResumeRecord{record})
	m.Cancel(record.Transfer.ID)
	m.Close()
}

func TestRestoreRejectsChangedPartialAndLeavesItAlone(t *testing.T) {
	record, root, original := savedFixture(t)
	changed := bytes.Clone(original)
	changed[0] ^= 0xff // one of the recorded sample positions
	if err := os.WriteFile(filepath.Join(root, "f.part"), changed, 0o600); err != nil {
		t.Fatal(err)
	}
	m := &Manager{Place: func(string) string { return record.Place }}
	m.RestoreResumes([]ResumeRecord{record})
	if got := m.Transfers("new-terminal"); len(got) != 0 {
		t.Fatalf("changed partial was offered for resume: %+v", got)
	}
	if got, err := os.ReadFile(filepath.Join(root, "f.part")); err != nil || !bytes.Equal(got, changed) {
		t.Fatalf("changed partial was removed or rewritten: %v", err)
	}
}

func TestRestoreRejectsInvalidRecordAndMismatchedPlace(t *testing.T) {
	record, _, _ := savedFixture(t)
	bad := record
	bad.Version++
	m := &Manager{Place: func(string) string { return "different verified identity" }}
	m.RestoreResumes([]ResumeRecord{bad, record})
	if got := m.Transfers("new-terminal"); len(got) != 0 {
		t.Fatalf("invalid or different-place transfer was shown: %+v", got)
	}
	m.Place = func(string) string { return record.Place }
	if got := m.Transfers("new-terminal"); len(got) != 1 {
		t.Fatalf("valid transfer for the matching place was not retained: %+v", got)
	}
}

func TestCloseKeepsOnlyPersistedDownloadPartials(t *testing.T) {
	m, root, _ := resumableFixture(t)
	m.SaveResumes = func([]ResumeRecord) error { return nil }
	m.Close()
	if _, err := os.Stat(filepath.Join(root, "f.part")); err != nil {
		t.Fatalf("saved partial was removed: %v", err)
	}

	m, root, _ = resumableFixture(t)
	m.SaveResumes = func([]ResumeRecord) error { return errors.New("database unavailable") }
	m.Close()
	if _, err := os.Stat(filepath.Join(root, "f.part")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unsaved partial was kept: %v", err)
	}
}

func TestRemoteSampleCheckDetectsSameSizeContentChange(t *testing.T) {
	first := bytes.Repeat([]byte("a"), 256<<10)
	changed := bytes.Clone(first)
	changed[0] = 'b'
	if same, err := equalSamples(bytes.NewReader(first), bytes.NewReader(changed), int64(len(first))); same || err != nil {
		t.Fatal("same-size remote content change was accepted")
	}
	if same, err := equalSamples(bytes.NewReader(first), bytes.NewReader(bytes.Clone(first)), int64(len(first))); !same || err != nil {
		t.Fatal("unchanged remote content was rejected")
	}
}
