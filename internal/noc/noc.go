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

// MatchCLI checks licensed parser templates and a small set of generic,
// locally defined interface and counter patterns. Generic patterns are
// deliberately vendor-neutral and never validate commands for a device.
func (m *Matcher) MatchCLI(line string) []Signature {
	out := m.Match(line)
	clean := redact(line)
	for _, rule := range localRules {
		if !rule.pattern.MatchString(clean) {
			continue
		}
		if rule.counter && !hasPositiveCounter(clean) {
			continue
		}
		out = append(out, rule.signature)
		break
	}
	return out
}

type localRule struct {
	pattern   *regexp.Regexp
	counter   bool
	signature Signature
}

// A port in "show interfaces status" may have a description, which can hold any
// words. What follows the state, the VLAN and the duplex, tells them apart.
const (
	portTable    = `^[a-z][\w./:-]*\d\s+(?:\S.{0,200}?\s)?`
	portTableEnd = `\s+(?:\d+|trunk|routed|unassigned|--)\s+(?:a-)?(?:auto|full|half)\b`
)

// How Linux writes its counters: "rx_crc_errors: 5" from the driver, and
// "RX errors 5  dropped 3  overruns 0  frame 2" for an interface.
const (
	linuxCounter = `^(?:[a-z]+\.)?[rt]x_(?:\w+_)?(?:errors?|dropped|drops?|discards?)(?:_\w+)?\s*:\s*(\d+)$`
	linuxTotal   = `^[RT]X errors (\d+)\s+dropped (\d+)\s+overruns (\d+)\s+(?:frame|carrier) (\d+)\b`
)

var positiveCounter = regexp.MustCompile(`(?i)\b([\d,]+)\s+(?:input errors?|CRC|frame errors?|overruns?|ignored|output errors?|discards?|drops?)\b|\b(?:rx|tx)\s+(?:errors?|dropped|drops|overruns?|frame)\s*[:=]\s*([\d,]+)|\b(?:errors?|dropped|drops|overruns?|frame)\s*[:=]\s*([\d,]+)|` + linuxCounter + `|` + linuxTotal)

var localRules = []localRule{
	localPattern("GT-CLI-INTERFACE-ERRDISABLED", `(?i)^\S+\s+is\s+err-disabled\b|^\S+\s+err-disabled\b|`+portTable+`err-disabled`+portTableEnd+`|(?:^|\s)%PM-(?:\S{1,40}-)?4-ERR_DISABLE\s*:\s`, "Interface / physical link", "Interface is error-disabled", "The interface has been placed in an error-disabled state.", "A protection feature or a physical or configuration problem may have disabled the interface.", "Check the device log and identify the reported err-disable cause before changing the interface."),
	localPattern("GT-CLI-INTERFACE-ADMIN-DOWN", `(?i)^\S+\s+is\s+administratively down\b|^Physical interface:\s*\S+,\s*Disabled,\s*Physical link is\s+Down\b`, "Interface / physical link", "Interface is administratively down", "The interface is administratively disabled.", "It may be intentionally disabled by configuration or maintenance.", "Confirm whether this interface is intentionally shut down."),
	localPattern("GT-CLI-INTERFACE-DOWN", `(?i)^\S+\s+is\s+down,\s*line protocol is\s+down\b|^Physical interface:\s*\S+,\s*Enabled,\s*Physical link is\s+Down\b|^\d+:\s*[\w.-]+(?:@[\w.-]+)?:\s*<[^>]*>.*\bstate\s+(?:DOWN|LOWERLAYERDOWN)\b|(?:^|\s)%LINK-(?:\S{1,40}-)?3-UPDOWN\s*:\s*Interface\s+[^\s,]+,\s*changed state to down\b`, "Interface / physical link", "Interface is down", "The captured interface output reports a down physical or protocol state.", "The peer, cable, optic, interface configuration or remote port may be involved.", "Check the peer, cable or optic, and the interface configuration."),
	localPattern("GT-CLI-INTERFACE-COUNTER", positiveCounter.String(), "Interface / physical link", "Interface has errors or dropped traffic", "The captured interface output contains a non-zero error or drop counter.", "The link, optic, peer or interface settings may contribute; a single counter snapshot does not show whether the value is increasing.", "Compare the counters over time and inspect the link, optic, peer and interface settings."),
}

func localPattern(id, pattern, faultType, messageID, meaning, causes, next string) localRule {
	return localRule{
		pattern: regexp.MustCompile(pattern),
		counter: id == "GT-CLI-INTERFACE-COUNTER",
		signature: Signature{
			ID: id, Vendor: "Generic CLI", Platform: "Unverified", Subsystem: "Interface", MessageID: messageID,
			EventClass: "fault_or_warning", FaultType: faultType, Meaning: meaning, SafeNextCheck: next,
			PossibleCauses: causes, Confidence: "Generic local pattern; platform and release are unverified",
			SourceTitle: "GeekTerm local CLI pattern",
		},
	}
}

func hasPositiveCounter(line string) bool {
	for _, match := range positiveCounter.FindAllStringSubmatch(line, -1) {
		for _, value := range match[1:] {
			if value == "" {
				continue
			}
			value = strings.ReplaceAll(value, ",", "")
			if value != "0" && strings.TrimLeft(value, "0") != "" {
				return true
			}
		}
	}
	return false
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
