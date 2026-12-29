package app

import (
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
