package configs

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// way is how a kind of equipment takes a change.
type way struct {
	enter string         // "" when there is nothing to send first
	mode  *regexp.Regexp // the prompt inside the configuration; nil when there is no such thing
	leave []string
	// Equipment with a candidate takes all of the change or nothing.
	top, commit    string // top goes before the commit
	committed      *regexp.Regexp
	abort          []string
	save           string         // keeps it after a restart; "" when that happens by itself
	saved          *regexp.Regexp // what it answers when that went well
	byHand         bool           // it must be saved, and asks questions about it
	remark         *regexp.Regexp // lines that say nothing to the equipment
	frame          *regexp.Regexp // GeekTerm sends these itself, so they are left out first and last
	never          *regexp.Regexp // lines that would end the change, or the login
	only           *regexp.Regexp // when not nil, the only lines that can be sent
	quotes, blocks bool           // a text may go on over several lines; config and end belong together
	marks          bool           // a banner stands between two marks
}

var (
	// A controller from Aruba has its name in brackets, so there must be
	// something before them. Arista writes (s1) for one of two supervisors.
	inConfig   = re(`\S\s*\((?:[^()s][^()]*|s[^()\d][^()]*)\)\s*#$`)
	inView     = re(`^(HRP_[A-Z])?\[.*\]$`)
	bang       = re(`^!`)
	hash       = re(`^#`)
	ciscoFrame = re(`(?i)^(conf(igure)?( t(erminal)?)?|end)$`)
	ciscoNever = re(`(?i)^(end|(do )?wr(i|it|ite)?( (m|t).*)?|(do )?copy .*)$`)
	viewFrame  = re(`(?i)^(sys(tem-view)?|return)$`)
	viewNever  = re(`(?i)^(return|save( .*)?)$`)
	// In these a line with only the mark ends a section, as when it is pasted.
	viewRemark = re(`^#\s*[^\s#]`)
)

var ways = map[string]way{
	"ios":   {marks: true, enter: "configure terminal", mode: inConfig, leave: []string{"end"}, save: "write memory", saved: re(`(?i)\[OK\]|configuration saved`), remark: bang, frame: ciscoFrame, never: ciscoNever},
	"nxos":  {marks: true, enter: "configure terminal", mode: inConfig, leave: []string{"end"}, save: "copy running-config startup-config", saved: re(`(?i)copy complete`), remark: bang, frame: ciscoFrame, never: ciscoNever},
	"asa":   {enter: "configure terminal", mode: inConfig, leave: []string{"end"}, save: "write memory", saved: re(`\[OK\]`), remark: re(`^[!:]`), frame: ciscoFrame, never: ciscoNever},
	"eos":   {enter: "configure terminal", mode: inConfig, leave: []string{"end"}, save: "write memory", saved: re(`(?i)copy completed`), remark: bang, frame: ciscoFrame, never: ciscoNever},
	"aoscx": {marks: true, enter: "configure terminal", mode: inConfig, leave: []string{"end"}, save: "write memory", saved: re(`(?i)success|saved|^\s*$`), remark: re(`^[!;]`), frame: ciscoFrame, never: ciscoNever},
	"iosxr": {marks: true, enter: "configure exclusive", mode: inConfig, leave: []string{"end"}, commit: "commit", abort: []string{"abort"}, remark: re(`^(!!|!\s*[^\s!])`),
		frame: re(`(?i)^(conf(igure)?( t(erminal)?| exclusive)?|end|commit)$`), never: re(`(?i)^(commit?|abor?t?|abo|end|clear?|do)( |$)`)},
	"junos": {enter: "configure exclusive", mode: re(`#$`), leave: []string{"exit configuration-mode"}, top: "top", commit: "commit", committed: re(`(?m)^\s*commit complete`),
		abort: []string{"top", "rollback 0", "exit configuration-mode"}, remark: hash, quotes: true,
		frame: re(`(?i)^(configure( exclusive| private)?|edit|commit( and-quit)?)$`), only: re(`^((top|up)( \d+)?|(top |up )?(set|delete|edit|activate|deactivate|rename|insert|copy|annotate|replace|protect|unprotect|wildcard) .*)$`)},
	"vrp":      {enter: "system-view", mode: inView, leave: []string{"return"}, byHand: true, remark: viewRemark, frame: viewFrame, never: viewNever},
	"comware":  {enter: "system-view", mode: inView, leave: []string{"return"}, save: "save force", saved: re(`(?i)success`), remark: viewRemark, frame: viewFrame, never: viewNever},
	"fortios":  {mode: re(`\([^()]+\)\s*[#$]$`), remark: hash, never: re(`(?i)^(exit|quit|abort)\b`), quotes: true, blocks: true},
	"routeros": {enter: "/", leave: []string{"/"}, remark: hash, never: re(`(?i)^/?(quit|exit)\b`), quotes: true},
}

// Risk is a line to think about once more.
type Risk struct {
	Line int    `json:"line"` // counted from 0 in Lines
	Why  string `json:"why"`  // "cut" or "lose"
}

// Plan is all that will be sent to one kind of equipment.
type Plan struct {
	Kind   string   `json:"kind"`
	Name   string   `json:"name"` // of the kind
	Before []string `json:"before"`
	Lines  []string `json:"lines"`
	After  []string `json:"after"`
	Whole  bool     `json:"whole"`  // all of it takes effect, or nothing
	Save   string   `json:"save"`   // the command that keeps it after a restart
	ByHand bool     `json:"byHand"` // the user must do that
	Risks  []Risk   `json:"risks"`
}

const (
	maxChange = 5000 // lines
	maxLine   = 1000
	lineLimit = 30 * time.Second
	saveLimit = 2 * time.Minute
)

var (
	// What may take away the way to the equipment, or something that cannot
	// be put back.
	loses = regexp.MustCompile(`(?i)^(/|do |run )?\s*(system[ /])?(reload|reboot|reset|erase|format|delete|wr\w* er|execute (reboot|shutdown|factory|erase|format|restore|disk)|default |factory|purge|unset|remove|restore|undo (vlan|interface)|no (vlan|int\w*|feature|router|vrf|username|ip route|crypto|aaa)\b)|/(system )?(reset-configuration|reboot|shutdown)|^/.*\bremove\b`)
	cuts  = regexp.MustCompile(`(?i)^(/\S+ )?\s*(shut(down)?$|no switchport$|disable$|deactivate |set .* disable$|set status down|(no |undo )?ip (address|access-group|default-gateway|route)|(no |undo )?(aaa|username|line vty|transport input|access-class|login|enable (secret|password)|ip ssh|crypto key|ssh |management|switchport trunk allowed vlan \d|spanning-tree mode|user-interface|stelnet)|set (allowaccess|ip |vdom)|set (system (login|services)|firewall|interfaces fxp|interfaces em))|/ip (address|firewall|service|route)|/interface .*disable|/user `)

	banner = regexp.MustCompile(`(?i)^banner\s+(?:[a-z-]+\s+)?(\S.*)$`)
)

func bad(n int, why string) error { return fmt.Errorf("line %d: %s", n, why) }

// Prepare works out what a text will send, and refuses what cannot be sent one
// line at a time with a prompt after each.
func Prepare(id, text string) (*Plan, error) {
	k := kind(id)
	if k == nil {
		return nil, errors.New("GeekTerm does not know this equipment yet; save its configuration once first")
	}
	w, ok := ways[id]
	if !ok {
		return nil, fmt.Errorf("GeekTerm cannot send to this kind of equipment: %s", k.Name)
	}
	p := &Plan{Kind: id, Name: k.Name, Before: []string{}, After: []string{}, Lines: []string{}, Risks: []Risk{}, Whole: w.commit != "", Save: w.save, ByHand: w.byHand}
	type line struct {
		n int
		s string
	}
	var all []line
	for i, s := range strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n") {
		s = strings.TrimRight(strings.ReplaceAll(s, "\t", " "), " ")
		if t := strings.TrimSpace(s); t != "" && !w.remark.MatchString(t) {
			all = append(all, line{i + 1, s})
		}
	}
	framed := func(l line) bool { return w.frame != nil && w.frame.MatchString(strings.TrimSpace(l.s)) }
	for len(all) > 0 && framed(all[0]) {
		all = all[1:]
	}
	for len(all) > 0 && framed(all[len(all)-1]) {
		all = all[:len(all)-1]
	}
	if len(all) == 0 {
		return nil, errors.New("there is nothing to send")
	}
	if len(all) > maxChange {
		return nil, fmt.Errorf("at most %d lines can be sent at a time", maxChange)
	}
	depth := 0
	for i, l := range all {
		t := strings.TrimSpace(l.s)
		switch {
		case len(l.s) > maxLine:
			return nil, bad(l.n, "it is too long")
		case strings.ContainsFunc(l.s, func(r rune) bool { return unicode.IsControl(r) || r == unicode.ReplacementChar }):
			return nil, bad(l.n, "it holds a character that cannot be sent")
		case strings.Contains(l.s, "?"):
			return nil, bad(l.n, "a question mark asks the equipment for help, so it cannot be sent")
		case w.never != nil && w.never.MatchString(t), w.only != nil && !w.only.MatchString(t):
			return nil, bad(l.n, "this cannot be sent as part of a change; GeekTerm opens, ends and saves it itself")
		case w.quotes && strings.Count(strings.ReplaceAll(strings.ReplaceAll(t, `\\`, ""), `\"`, ""), `"`)%2 != 0,
			id == "routeros" && strings.HasSuffix(t, `\`):
			return nil, bad(l.n, "a text that goes on over several lines cannot be sent here")
		}
		if m := banner.FindStringSubmatch(t); m != nil && w.marks && !closed(m[1]) || id == "eos" && strings.HasPrefix(strings.ToLower(t), "banner ") {
			return nil, bad(l.n, "a text that goes on over several lines cannot be sent here")
		}
		if w.blocks {
			if word, _, _ := strings.Cut(t, " "); word == "config" {
				depth++
			} else if word == "end" {
				depth--
			}
			if depth < 0 {
				return nil, bad(l.n, "this end has no config before it")
			}
		}
		if loses.MatchString(t) {
			p.Risks = append(p.Risks, Risk{i, "lose"})
		} else if cuts.MatchString(t) {
			p.Risks = append(p.Risks, Risk{i, "cut"})
		}
		p.Lines = append(p.Lines, l.s)
	}
	if depth > 0 {
		return nil, errors.New("a config is without its end")
	}
	if w.enter != "" {
		p.Before = append(p.Before, w.enter)
	}
	for _, c := range append([]string{w.top, w.commit}, w.leave...) {
		if c != "" {
			p.After = append(p.After, c)
		}
	}
	return p, nil
}

// closed reports whether a banner ends on the line it starts on. Cisco writes
// ^C for the mark, and otherwise it is the first character.
func closed(s string) bool {
	mark := s[:1]
	if strings.HasPrefix(s, "^") && len(s) > 1 {
		mark = s[:2]
	}
	return strings.Contains(s[len(mark):], mark)
}

// Console is a Runner that knows what the last prompt was.
type Console interface {
	Runner
	Prompt() string
}

// Sent tells how a change went.
type Sent struct {
	Lines  int  // how many the equipment took
	Undone bool // nothing of it is in effect
	Asks   bool // the terminal does not stand at a prompt, so nothing more can be sent
}

var (
	refused = re(`(?i)^\s*(command rejected|failure: |error: |expected |input does not match|no such item|missing argument|value parse error|node_check_object fail|object (check|set) operator error|attribute .* must be set|entry not found|configuration (database )?(is )?locked|.*\boverlaps with |.* at '\^' (marker|position)|bad mask |bgp is already running|invalid |incomplete |ambiguous |module not present|value of .* out of range|.*NOT performed from Standby)`)
	caret   = re(`^\s*\^\s*$`)
	// A line that starts with % is a refusal, unless it is one of these.
	harmless = re(`(?i)^\s*%+ ?(warning|note|info|[a-z][\w-]*-\d-\w+:|command accepted|generating|the key|you already have|portfast has been|access vlan does not exist|applying|saving|please wait|default route without gateway|ip addresses from|interface .* (disabled and address|removed due))`)
)

// answer gives the line where the equipment refuses something, or "".
func answer(out string) string {
	marked, after := false, ""
	for l := range strings.Lines(out) {
		t := strings.TrimSpace(l)
		if harmless.MatchString(l) {
			continue
		}
		if strings.HasPrefix(t, "%") || no.MatchString(l) || refused.MatchString(l) {
			return t
		}
		if marked && after == "" {
			after = t
		}
		marked = marked || caret.MatchString(l)
	}
	if marked && after == "" {
		return "^"
	}
	return after
}

var scenery = re(`^\s*(\^|\[edit.*\]|\{[\w:-]+\}(\[edit.*\])?)?\s*$`)

// said is what the equipment answered that is worth showing.
func said(out string) string {
	var keep []string
	for l := range strings.Lines(out) {
		if l = strings.TrimRight(l, "\r\n "); !scenery.MatchString(l) {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

// Inside tells whether a prompt stands in the configuration, where the lines
// would go to another place than shown, or be committed with something else.
func Inside(id, prompt string) bool {
	w := ways[id]
	return w.mode != nil && w.mode.MatchString(prompt)
}

// ErrInside is why nothing is sent then.
var ErrInside = errors.New("the terminal already stands in the configuration; leave it there first")

// Send makes the change. It stops at the first line that is refused. After each
// line it looks at the prompt, so that nothing meant for the configuration is
// run as a command. The caller has made sure that the terminal is at a prompt.
func Send(c Console, p *Plan, tell func(line int, answer string)) (done Sent, err error) {
	w, ok := ways[p.Kind]
	if !ok {
		return done, errors.New("GeekTerm cannot send to this kind of equipment")
	}
	inside := func() bool { return Inside(p.Kind, c.Prompt()) }
	if inside() {
		done.Undone = true
		return done, ErrInside
	}
	run := func(cmd string, limit time.Duration) (string, error) {
		out, err := c.Run(cmd, limit)
		done.Asks = err != nil
		return out, err
	}
	// back leaves things as they should be when it cannot go on.
	back := func(why error) (Sent, error) {
		out := w.leave
		switch {
		case w.commit != "":
			out = w.abort
		case w.blocks:
			out = []string{"abort", "abort", "abort", "abort", "abort"}
		}
		for _, s := range out {
			if w.mode != nil && !inside() {
				break
			}
			if _, err := run(s, lineLimit); err != nil {
				return done, why
			}
		}
		done.Undone = w.commit != "" && !inside()
		return done, why
	}
	if w.enter != "" {
		was := c.Prompt()
		out, err := run(w.enter, lineLimit)
		if err != nil {
			return done, err
		}
		if s := answer(out); s != "" || w.mode != nil && !inside() {
			if c.Prompt() != was { // it did open something
				_, _ = run(w.leave[0], lineLimit)
			}
			done.Undone = true
			return done, errors.New("the equipment did not open its configuration: " + lastLine(s, said(out)))
		}
		// This one has a candidate that others may have changes in.
		if p.Kind == "vrp" && strings.ContainsAny(c.Prompt(), "~*") {
			_, err := back(errors.New("this equipment waits for a commit, which GeekTerm cannot do safely on it yet"))
			done.Undone = true
			return done, err
		}
	}
	for i, l := range p.Lines {
		out, err := run(l, lineLimit)
		if err != nil {
			return done, fmt.Errorf("after line %d: %w", i+1, err)
		}
		if s := answer(out); s != "" {
			return back(fmt.Errorf("refused at line %d: %s", i+1, s))
		}
		done.Lines++
		tell(i+1, said(out))
		if w.enter != "" && w.mode != nil && !inside() {
			return done, fmt.Errorf("line %d left the configuration, so the rest was not sent", i+1)
		}
	}
	if w.blocks && inside() {
		return back(errors.New("the equipment is still inside a config, so it was left without the last part"))
	}
	if w.top != "" {
		if _, err := run(w.top, lineLimit); err != nil {
			return done, err
		}
	}
	var complaint error
	if w.commit != "" {
		out, err := run(w.commit, fetchTime)
		if err != nil {
			return done, err
		}
		s, sure := answer(out), w.committed != nil && w.committed.MatchString(out)
		switch {
		case s != "" && sure:
			complaint = errors.New("the change was committed, but the equipment also says: " + s)
		case s != "" || w.committed != nil && !sure:
			return back(errors.New("the equipment did not accept the change: " + lastLine(s, said(out))))
		}
	}
	for _, s := range w.leave {
		if _, err := run(s, lineLimit); err != nil {
			return done, err
		}
	}
	return done, complaint
}

// Keep makes the change last after a restart.
func Keep(c Console, id string) error {
	w := ways[id]
	if w.save == "" {
		return nil
	}
	out, err := c.Run(w.save, saveLimit)
	if err == nil {
		if s := answer(out); s != "" || !w.saved.MatchString(out) {
			err = errors.New(lastLine(s, said(out)))
		}
	}
	if err != nil {
		return fmt.Errorf("the change is in effect, but it could not be seen that it was saved for the next restart: %w", err)
	}
	return nil
}

func lastLine(first, text string) string {
	if first != "" {
		return first
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
