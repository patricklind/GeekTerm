package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/geekterm/geekterm/internal/noc"
)

func TestCLIAnalysisPayloadContainsOnlyRedactedEvidence(t *testing.T) {
	matcher, err := noc.New()
	if err != nil {
		t.Fatal(err)
	}
	line := "BGP-5-ADJCHANGE: peer 192.0.2.10 (VRF blue AS 64512) old state Established event Down new state Idle authorization: Bearer abc123"
	matches := matcher.Match(line)
	if len(matches) == 0 {
		t.Fatal("fixture did not match a signature")
	}
	finding := cliAnalysisFinding(matches[0], line)
	if !strings.Contains(finding.Evidence, "<IP>") || !strings.Contains(finding.Evidence, "<REDACTED>") {
		t.Fatalf("finding is missing redacted evidence: %+v", finding)
	}
	payload, err := json.Marshal(CLIAnalysisEvent{Term: "test-terminal", Finding: finding})
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"192.0.2.10", "abc123", "Bearer"} {
		if strings.Contains(string(payload), secret) {
			t.Fatalf("event payload exposes %q: %s", secret, payload)
		}
	}
}

func TestCheckCLI(t *testing.T) {
	ctx, s := context.Background(), NewNetService(core(t))
	down := "BGP-5-ADJCHANGE: peer 192.0.2.10 (VRF blue AS 64512) old state Established event Down new state Idle"
	found, err := s.CheckCLI(ctx, "sw1#show logging\n"+down+" first\n\n"+down+" authorization: Bearer abc123\nsw1#")
	if err != nil || len(found) != 1 {
		t.Fatalf("%v %+v", err, found)
	}
	if x := found[0]; x.Line != 4 || strings.Contains(x.Evidence, "abc123") || strings.Contains(x.Evidence, "192.0.2.10") {
		t.Errorf("%+v", x)
	}
	if found, err = s.CheckCLI(ctx, "nothing here"); err != nil || found == nil || len(found) != 0 {
		t.Errorf("%v %v", found, err)
	}
	if _, err = s.CheckCLI(ctx, strings.Repeat("x", 4*checkedText+1)); err == nil {
		t.Error("too much is checked")
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err = s.CheckCLI(stopped, "x"); err == nil {
		t.Error("a check that is given up goes on")
	}
}
