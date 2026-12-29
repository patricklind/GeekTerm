package app

import (
	"context"
	"testing"

	"github.com/geekterm/geekterm/internal/files"
	"github.com/zalando/go-keyring"
)

func TestSFTPDownloadResumeSettingSurvivesCoreRestart(t *testing.T) {
	keyring.MockInit()
	defer keyring.MockInit()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := t.TempDir()
	place := "session host port user verified-host-key"
	to := t.TempDir()
	record := files.ResumeRecord{
		Version:  1,
		Transfer: files.Transfer{ID: "saved-transfer", Name: "device-config", State: "failed", Error: "the connection was lost", Resume: true},
		Place:    place,
		To:       to,
		Items:    []files.ResumeItem{{From: "/configs/device.cfg", To: "device.cfg"}},
	}

	first, err := NewCore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	first.Files.Place = func(string) string { return place }
	first.Files.RestoreResumes([]files.ResumeRecord{record})
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second, err := NewCore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	second.Files.Place = func(term string) string {
		if term == "matching-session" {
			return place
		}
		return "another-verified-identity"
	}
	if got := second.Files.Transfers("matching-session"); len(got) != 1 || got[0].ID != record.Transfer.ID || !got[0].Resume {
		t.Fatalf("restored transfer for the matching session: %+v", got)
	}
	if got := second.Files.Transfers("different-session"); len(got) != 0 {
		t.Fatalf("transfer became available to a different verified identity: %+v", got)
	}
}
