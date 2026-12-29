// Package noc provides bounded, offline CLI signature recognition.
package noc

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"
)

//go:embed signatures.json
var bundled []byte

type Signature struct {
	ID               string `json:"id"`
	Vendor           string `json:"vendor"`
	Platform         string `json:"platform"`
	Subsystem        string `json:"subsystem"`
	MessageID        string `json:"message_id"`
	Pattern          string `json:"pattern"`
	TemplatePattern  string `json:"template_pattern"`
	EventClass       string `json:"event_class"`
	FaultType        string `json:"fault_type"`
	Meaning          string `json:"meaning"`
	SafeNextCheck    string `json:"safe_next_check"`
	PossibleCauses   string `json:"possible_causes"`
	OperatorGuidance string `json:"operator_guidance"`
	SourceTitle      string `json:"source_title"`
	SourceURL        string `json:"source_url"`
	Confidence       string `json:"confidence"`
	SourceLicense    string `json:"source_license"`
	UpstreamCommit   string `json:"upstream_commit"`
	ExampleLog       string `json:"example_log"`
}

type Matcher struct {
	signatures []Signature
	patterns   []*regexp.Regexp
	templates  []*regexp.Regexp
}

// New loads and compiles the small bundled signature set. A malformed matcher
// fails startup in tests and development rather than silently reducing coverage.
func New() (*Matcher, error) {
	var signatures []Signature
	if err := json.Unmarshal(bundled, &signatures); err != nil {
		return nil, err
	}
	m := &Matcher{signatures: signatures, patterns: make([]*regexp.Regexp, 0, len(signatures)), templates: make([]*regexp.Regexp, 0, len(signatures))}
	for _, signature := range signatures {
		pattern, err := regexp.Compile(signature.Pattern)
		if err != nil {
			return nil, err
		}
		m.patterns = append(m.patterns, pattern)
		template, err := regexp.Compile(signature.TemplatePattern)
		if err != nil {
			return nil, err
		}
		m.templates = append(m.templates, template)
	}
	return m, nil
}

// Signatures reports the number of source-traceable, licensed matchers.
func (m *Matcher) Signatures() int { return len(m.signatures) }

// Sanitize returns a short safe excerpt without obvious credentials or device
// identifiers. It never writes the supplied terminal text anywhere.
func Sanitize(line string) string {
	line = redact(line)
	runes := []rune(line)
	if len(runes) > 320 {
		line = string(runes[:320])
	}
	return line
}

// Match returns at most four stable, source-traceable matches for one line.
// User-controlled values are redacted before matching and in the evidence.
func (m *Matcher) Match(line string) []Signature {
	line = redact(line)
	if len(line) > 4096 {
		line = line[:4096]
	}
	out := make([]Signature, 0, 2)
	for i, pattern := range m.patterns {
		if pattern.MatchString(line) && m.templates[i].MatchString(line) {
			out = append(out, m.signatures[i])
			if len(out) == 4 {
				break
			}
		}
	}
	return out
}

var (
	secretValue    = regexp.MustCompile(`(?i)\b(password|passphrase|token|secret|community|string|authorization|api[-_ ]?key)\s*[:=]\s*[^\s,;]+`)
	authorization  = regexp.MustCompile(`(?i)\bauthorization\s*[:=]\s*(?:bearer|basic)\s+[^\s,;]+`)
	quotedIdentity = regexp.MustCompile(`(?i)((?:\bhost(?:name)?\s*[:=]\s*|\b(?:username|user|tenant|site|serial(?:\s+(?:number|no\.?))?)\b(?:\s*[:=]\s*|\s+)))("[^"]*"|'[^']*')`)
	plainIdentity  = regexp.MustCompile(`(?i)((?:\bhost(?:name)?\s*[:=]\s*|\b(?:username|user|tenant|site|serial(?:\s+(?:number|no\.?))?)\b(?:\s*[:=]\s*|\s+)))[^\s,;()"']+`)
	byUser         = regexp.MustCompile(`(?i)(\bby\s+)(?:"[^"]*"|'[^']*'|[a-z0-9._-]+)(\s+(?:on|via|from)\b)`)
	ipv4           = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	ipv6           = regexp.MustCompile(`(?i)\b(?:[0-9a-f]{1,4}:){1,7}(?::[0-9a-f]{0,4})?\b|\b::(?:[0-9a-f]{1,4}:){0,6}[0-9a-f]{0,4}\b`)
	mac            = regexp.MustCompile(`(?i)\b(?:[0-9a-f]{2}[:-]){5}[0-9a-f]{2}\b`)
	serial         = regexp.MustCompile(`(?i)\b(?:serial(?:\s+(?:number|no\.?))?\s*[:=]?\s*)[a-z0-9-]{5,}\b`)
)

func redact(s string) string {
	s = strings.ToValidUTF8(s, "�")
	s = authorization.ReplaceAllString(s, "authorization=<REDACTED>")
	s = secretValue.ReplaceAllString(s, "$1=<REDACTED>")
	s = quotedIdentity.ReplaceAllStringFunc(s, func(value string) string {
		parts := quotedIdentity.FindStringSubmatch(value)
		quote := parts[2][:1]
		return parts[1] + quote + "<REDACTED>" + quote
	})
	s = plainIdentity.ReplaceAllString(s, "$1<REDACTED>")
	s = byUser.ReplaceAllString(s, "$1<USER>$2")
	s = ipv4.ReplaceAllString(s, "<IP>")
	s = ipv6.ReplaceAllString(s, "<IP>")
	s = mac.ReplaceAllString(s, "<MAC>")
	s = serial.ReplaceAllString(s, "serial=<REDACTED>")
	return strings.TrimSpace(s)
}
