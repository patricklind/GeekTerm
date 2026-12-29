package noc

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestEveryLicensedSignatureMatchesItsDocumentedTemplate(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Signatures(); got != 109 {
		t.Fatalf("got %d signatures, want 109", got)
	}
	var records []Signature
	if err := json.Unmarshal(bundled, &records); err != nil {
		t.Fatal(err)
	}
	for _, signature := range records {
		t.Run(signature.ID, func(t *testing.T) {
			if signature.SourceLicense != "Apache-2.0" || signature.UpstreamCommit == "" {
				t.Fatalf("missing rights provenance: %+v", signature)
			}
			fixture := regexp.MustCompile(`\{[A-Za-z0-9_]+\}`).ReplaceAllString(signature.ExampleLog, "sample-value")
			for _, got := range m.Match(fixture) {
				if got.ID == signature.ID {
					return
				}
			}
			t.Fatalf("documented example did not match: %q", fixture)
		})
	}
}

func TestCommonWordsAloneAreNotFaultMatches(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"BGP", "System operational", "local", "forward", "LOGIN", "Interface is up"} {
		if got := m.Match(line); len(got) != 0 {
			t.Errorf("%q matched %+v", line, got)
		}
	}
}

func TestRedactsEvidenceAndMatchesStructuredLog(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	line := "BGP-5-ADJCHANGE: peer 192.0.2.10 (VRF blue AS 64512) old state Established event Down new state Idle password=secret authorization: Bearer abc123 host=sw1 username=alice tenant=acme peer6=fe80::1"
	if got := m.Match(line); len(got) == 0 {
		t.Fatal("structured BGP event did not match")
	}
	redacted := redact(line)
	for _, sensitive := range []string{"192.0.2.10", "password=secret", "abc123", "sw1", "alice", "acme", "fe80::1"} {
		if strings.Contains(redacted, sensitive) {
			t.Fatalf("sensitive value %q remained: %q", sensitive, redacted)
		}
	}
}

func TestHostWordInDocumentedMessageIsNotRedactedAsIdentity(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	line := "orchagent Set operation status DOWN to host interface Ethernet0"
	for _, got := range m.Match(line) {
		if got.ID == "NPL-SONIC-INTERFACE_DOWN-01" {
			return
		}
	}
	t.Fatal("structured SONiC host-interface message did not match")
}

func TestSanitizeKeepsUTF8ValidWhenItTruncates(t *testing.T) {
	got := Sanitize(strings.Repeat("é", 321))
	if !utf8.ValidString(got) || len([]rune(got)) != 320 {
		t.Fatalf("invalid or incorrectly truncated excerpt: %q", got)
	}
}
