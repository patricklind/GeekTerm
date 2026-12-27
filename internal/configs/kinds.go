// Package configs fetches the configuration of network equipment, keeps the
// versions encrypted, and shows what differs between them.
package configs

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

// Kind is a family of equipment. The commands only show something.
type Kind struct {
	ID, Name string
	commands []string       // the next is tried when one is refused
	version  *regexp.Regexp // what it answers when asked for its version
	last     *regexp.Regexp // stands in the last lines of a whole configuration
	has      *regexp.Regexp // stands somewhere in it
	noise    *regexp.Regexp // lines that differ without a change
}

func re(s string) *regexp.Regexp { return regexp.MustCompile("(?m)" + s) }

// Kinds are looked through in order, so a narrow pattern comes first.
var Kinds = []Kind{
	{"iosxr", "Cisco IOS XR", []string{"show running-config"}, re(`(?i)IOS[ -]?XR`), re(`^end$`), nil, re(`^(Mon|Tue|Wed|Thu|Fri|Sat|Sun) \w{3} +\d+ [\d:.]+ \S+$|^!! Last configuration change|` + message)},
	{"nxos", "Cisco NX-OS", []string{"show running-config"}, re(`(?i)NX-?OS|Nexus Operating System`), nil, re(`^(hostname|switchname|version) `), re(`^!(Time: |Running configuration last done at: |No configuration change since last restart)|` + message)},
	{"asa", "Cisco ASA", []string{"show running-config"}, re(`(?i)Adaptive Security Appliance|Threat Defense`), re(`^: end$`), nil, re(`^: (Saved|Written by )|^Cryptochecksum:`)},
	// Below the highest level IOS shows only what that level may change, and
	// still ends as usual.
	{"ios", "Cisco IOS / IOS XE", []string{"show running-config"}, re(`(?i)Cisco IOS|IOS-XE|Cisco Internetwork Operating System`), re(`^end$`), re(`^hostname `), re(`^! (Last configuration change|NVRAM config last updated|No configuration change since)|^Current configuration : |^Building configuration|^ntp clock-period |^Load for five secs: |^Time source is |` + message)},
	{"eos", "Arista EOS", []string{"show running-config"}, re(`(?i)\bArista\b`), re(`^end$`), nil, re(`^! (Time|Last configuration change)`)},
	{"junos", "Juniper Junos", []string{"show configuration | no-more"}, re(`(?i)\bJUNOS\b`), re(`^\}`), nil, re(`^## Last (commit|changed): |^\{(master|backup|linecard|primary|secondary)\b.*\}$`)},
	{"sros", "Nokia SR OS", []string{"admin display-config", "admin show configuration | no-more"}, re(`TiMOS`), re(`^# Finished |^\}`), nil, re(`^# (Generated|Finished) `)},
	{"vrp", "Huawei VRP", []string{"display current-configuration"}, re(`(?i)Huawei Versatile Routing|\bVRP\b`), re(`^return$`), nil, re(`^!Last configuration was (updated|saved) at `)},
	{"comware", "HPE Comware", []string{"display current-configuration"}, re(`(?i)Comware`), re(`^return$`), nil, nil},
	{"panos", "Palo Alto PAN-OS", []string{"show config running"}, re(`^sw-version: `), re(`^(\}|</config>)`), nil, nil},
	{"aoscx", "Aruba", []string{"show running-config"}, re(`(?i)ArubaOS|\bAOS-CX\b|ProCurve|Image stamp`), nil, re(`^(hostname|version) |^!Version |Configuration Editor`), nil},
	// These two do not know the question, and are known by what they say to it.
	{"fortios", "Fortinet FortiOS", []string{"show"}, re(`(?i)command parse error before 'version'|Command fail\. Return code`), re(`^end$`), nil, re(`^#conf_file_ver=`)},
	// The short form has the whole path on each line, and does not break them.
	{"routeros", "MikroTik RouterOS", []string{"/export terse", "/export"}, re(`(?i)bad command name show|RouterOS`), nil, re(`by RouterOS `), re(`^# .* by RouterOS |^# (managed by |operated by |channel: )`)},
}

// message is what Cisco writes on a console at any time.
const message = `^[*.]?\w{3} +\d+ [\d:.]+.*: %[A-Z][\w-]*-\d-\w+:`

// parts finds what equipment writes when it leaves something out.
var parts = re(`/\* ACCESS-DENIED \*/|^#(error exporting|interrupted)`)

func kind(id string) *Kind {
	for i := range Kinds {
		if Kinds[i].ID == id {
			return &Kinds[i]
		}
	}
	return nil
}

// Known reports whether there is a kind with this id.
func Known(id string) bool { return kind(id) != nil }

// Runner sends a command and gives its output, as terminal.Tap does.
type Runner interface {
	Run(cmd string, limit time.Duration) (string, error)
}

const (
	askLimit  = time.Minute
	fetchTime = 10 * time.Minute // a long one over a serial line
)

var no = re(`(?i)^\s*(error: *)?(%+ ?(invalid|unknown|incomplete|ambiguous|authorization|permission|unrecognized|bad|error|command)|.{0,20}unrecognized command|unknown (command|action)|syntax error|bad command|command parse error|command fail|invalid (input|syntax|command)|minor: |permission denied|command authorization failed|not authorized|not enough permissions|cannot execute command|server error|%+ ?this command is not authorized|error: *no permission to|.{0,40}command not found)`)

// refusal gives the equipment's own words when it did not take a command.
func refusal(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) > 12 {
		return ""
	}
	for _, l := range lines {
		if no.MatchString(l) {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

var errUnknown = errors.New("GeekTerm does not know this equipment; choose the kind of equipment in the session's settings")

// identify finds the kind by asking for the version.
func identify(r Runner) (*Kind, error) {
	for _, cmd := range []string{"show version", "display version", "show system info"} {
		out, err := r.Run(cmd, askLimit)
		if err != nil {
			return nil, err
		}
		for i := range Kinds {
			if v := Kinds[i].version; v != nil && v.MatchString(out) {
				return &Kinds[i], nil
			}
		}
		if refusal(out) == "" {
			break
		}
	}
	return nil, errUnknown
}

// Fetch reads the configuration. The kind may be "" when it is not known, and a
// command of the user's own goes before the one of the kind.
func Fetch(r Runner, id, command string) (string, string, error) {
	k, guessed := kind(id), false
	if k == nil {
		var err error
		if k, err = identify(r); err != nil && (command == "" || err != errUnknown) {
			return "", "", err
		}
		guessed = true
	}
	var commands []string
	if k != nil {
		id, commands = k.ID, k.commands
	}
	if command != "" {
		commands = []string{command}
	}
	why := ""
	for _, c := range commands {
		out, err := r.Run(c, fetchTime)
		if err != nil {
			return "", "", err
		}
		if s := refusal(out); s != "" {
			why = s
			continue
		}
		out = strings.Trim(out, "\n") + "\n"
		switch {
		case strings.TrimSpace(out) == "":
			return "", "", errors.New("the equipment gave no configuration")
		case parts.MatchString(out):
			return "", "", errors.New("the equipment left parts of the configuration out, so it was not saved; log in with the rights to see all of it")
		case command != "": // the user knows what it gives
		case k.last != nil && !ends(out, k.last):
			return "", "", errors.New("the configuration is not whole, so it was not saved: its last line is missing")
		case k.has != nil && !k.has.MatchString(out):
			return "", "", errors.New("this does not look like a whole configuration, so it was not saved; log in with the rights to see all of it")
		}
		return out, id, nil
	}
	if !guessed && command == "" {
		return "", "", &Refused{id, why}
	}
	return "", "", errors.New((&Refused{id, why}).Error())
}

// Refused means that the kind that was tried may be the wrong one.
type Refused struct{ kind, why string }

func (r *Refused) Error() string {
	switch r.kind {
	case "ios", "asa", "eos":
		return "the equipment refused the command; log in with enable first: " + r.why
	}
	return "the equipment refused the command: " + r.why
}

// ends allows for a few lines after the last one, as a checksum.
func ends(s string, last *regexp.Regexp) bool {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for _, l := range lines[max(0, len(lines)-4):] {
		if last.MatchString(strings.TrimRight(l, " \t\r")) {
			return true
		}
	}
	return false
}
