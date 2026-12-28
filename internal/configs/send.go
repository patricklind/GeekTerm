package configs

import (
	"cmp"
	"crypto/x509"
	"encoding/pem"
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
	open  string         // sent after that
	mode  *regexp.Regexp // the prompt inside the configuration; nil when there is no such thing
	above *regexp.Regexp // what says the same on the line above the prompt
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
	stages         bool           // some of it waits for a commit, which its prompt tells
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

	nokiaUser = re(`^\W*[A-Z]:[^@\s]+@`) // only the newer of its two command lines shows the user
)

// wayOf gives the name of the way, as Nokia has two.
func wayOf(id, prompt string) string {
	if id == "sros" && nokiaUser.MatchString(prompt) {
		return "sros-md"
	}
	return id
}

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
	"vrp": {enter: "system-view", mode: inView, leave: []string{"return"}, byHand: true, stages: true, remark: viewRemark,
		frame: re(`(?i)^(sys(tem-view)?|return|commit)$`), never: re(`(?i)^(return|save|commit|abort|clear conf\w*|undo commit)( |$)`)},
	// The older command line, where each line takes effect at once.
	"sros": {enter: "/configure", mode: re(`>config[^#$]*[#$]$`), leave: []string{"exit all"}, save: "admin save", saved: re(`(?i)\bcompleted?\b`), remark: re(`^(#|echo )`), quotes: true,
		frame: re(`(?i)^(/?configure|exit all)$`), never: re(`(?i)^(exit all|logout|/?(admin|bof|file|tools|debug|clear|environment|candidate)( .*)?|/)$`)},
	// The newer one. It says in the line above the prompt where it stands: (ex)
	// for what is entered here, and a star when something is not committed.
	"sros-md": {enter: "edit-config exclusive", open: "/configure", above: re(`^[*!]*\(ex\)\[`), leave: []string{"quit-config"}, top: "exit all", commit: "commit", committed: re(`^\(ex\)\[/\]\s*$`),
		abort: []string{"exit all", "discard", "quit-config"}, save: "admin save", saved: re(`(?i)\bcompleted?\b`), remark: hash, quotes: true,
		frame: re(`(?i)^(/?configure( (exclusive|global|private))?|edit-config .*|commit|quit-config|exit all)$`),
		never: re(`(?i)^(/?(comm|commi|commit|disca\w*|quit\S*|edit-\S*|rollb\w*|logou?t?|exec|load|update)( |$)|/([^c]|cl))`)},
	"comware":  {enter: "system-view", mode: inView, leave: []string{"return"}, save: "save force", saved: re(`(?i)success`), remark: viewRemark, frame: viewFrame, never: viewNever},
	"fortios":  {mode: re(`\([^()]+\)\s*[#$]$`), remark: hash, never: re(`(?i)^(exit|quit|abort)\b`), quotes: true, blocks: true},
	"routeros": {enter: "/", leave: []string{"/"}, remark: hash, never: re(`(?i)^/?(quit|exit)\b`), quotes: true},
}

// Risk is a line to think about once more.
type Risk struct {
	Line int    `json:"line"` // counted from 0 in Lines
	Why  string `json:"why"`  // "cut", "lose" or "certificate"
}

// Plan is all that will be sent to one kind of equipment.
type Plan struct {
	Kind   string   `json:"kind"`
	Name   string   `json:"name"` // of the kind
	Before []string `json:"before"`
	Lines  []string `json:"lines"`
	After  []string `json:"after"`
	Whole  bool     `json:"whole"`  // all of it takes effect, or nothing
	Maybe  string   `json:"maybe"`  // sent before After, if the equipment turns out to wait for it
	Save   string   `json:"save"`   // the command that keeps it after a restart
	ByHand bool     `json:"byHand"` // the user must do that
	Risks  []Risk   `json:"risks"`

	way   string
	texts map[int]int // where a text over several lines begins, and how many it has
}

const (
	maxChange = 5000 // lines
	maxLine   = 1000
	lineLimit = 30 * time.Second
	saveLimit = 2 * time.Minute
	textLimit = 5 * time.Minute // a slow serial line
)

var (
	// What may take away the way to the equipment, or something that cannot
	// be put back.
	loses = regexp.MustCompile(`(?i)^(/|do |run )?\s*(system[ /])?(reload|reboot|reset|erase|format|delete|wr\w* er|execute (reboot|shutdown|factory|erase|format|restore|disk)|default |factory|purge|unset|remove|restore|undo (vlan|interface)|no (vlan|int\w*|feature|router|vrf|username|ip route|crypto|aaa)\b)|/(system )?(reset-configuration|reboot|shutdown)|^/.*\bremove\b`)
	cuts  = regexp.MustCompile(`(?i)^(/\S+ )?\s*(shut(down)?$|no switchport$|disable$|deactivate |set .* disable$|set status down|(no |undo )?ip (address|access-group|default-gateway|route)|(no |undo )?(aaa|username|line vty|transport input|access-class|login|enable (secret|password)|ip ssh|crypto key|ssh |management|switchport trunk allowed vlan \d|spanning-tree mode|user-interface|stelnet)|set (allowaccess|ip |vdom)|set (system (login|services)|firewall|interfaces fxp|interfaces em))|/ip (address|firewall|service|route)|/interface .*disable|/user |admin-state disable$|^(/?configure )?(system (security|management-interface)|router .*(interface|static-route))`)

	banner     = regexp.MustCompile(`(?i)^banner\s+(?:[a-z-]+\s+)?(\S.*)$`)
	eosBanner  = regexp.MustCompile(`(?i)^banner\s+(login|motd)$`)
	certImport = regexp.MustCompile(`(?i)^crypto pki import \S+ (?:cert|certificate)$`)
	certAuth   = regexp.MustCompile(`(?i)^crypto pki authenticate \S+$`)
)

func acceptsCertificateText(id string) bool {
	return id == "ios"
}

func validCertificateText(lines []string) bool {
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "-----BEGIN CERTIFICATE-----" || strings.TrimSpace(lines[len(lines)-1]) != "-----END CERTIFICATE-----" {
		return false
	}
	block, rest := pem.Decode([]byte(strings.Join(lines, "\n")))
	if block == nil || block.Type != "CERTIFICATE" || strings.TrimSpace(string(rest)) != "" {
		return false
	}
	_, err := x509.ParseCertificate(block.Bytes)
	return err == nil
}

func bad(n int, why string) error { return fmt.Errorf("line %d: %s", n, why) }

// Prepare works out what a text will send, and refuses what cannot be sent one
// line at a time with a prompt after each. The prompt is the one it stands at.
func Prepare(id, prompt, text string) (*Plan, error) {
	k := kind(id)
	if k == nil {
		return nil, errors.New("GeekTerm does not know this equipment yet; save its configuration once first")
	}
	name := wayOf(id, prompt)
	w, ok := ways[name]
	if !ok {
		return nil, fmt.Errorf("GeekTerm cannot send to this kind of equipment: %s", k.Name)
	}
	p := &Plan{Kind: id, Name: k.Name, Before: []string{}, After: []string{}, Lines: []string{}, Risks: []Risk{}, Whole: w.commit != "", Save: w.save, ByHand: w.byHand, way: name, texts: map[int]int{}}
	if w.stages {
		p.Maybe = "commit"
	}
	type line struct {
		n int
		s string
	}
	var all []line
	texts := map[int]int{} // how many lines to send together at each starting line
	end, from := "", 0
	textStart, certStart, certText := 0, 0, false
	for i, s := range strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n") {
		s = strings.TrimRight(strings.ReplaceAll(s, "\t", " "), " ")
		if from > 0 {
			all = append(all, line{i + 1, s})
			if certText {
				if strings.TrimSpace(s) == end {
					body := make([]string, 0, len(all)-certStart-1)
					for _, l := range all[certStart+1:] {
						body = append(body, l.s)
					}
					if !validCertificateText(body) {
						return nil, bad(from, "write one complete PEM certificate after the import command")
					}
					all = append(all, line{i + 1, "quit"})
					texts[from] = len(all) - textStart
					from, certText = 0, false
				}
				continue
			}
			over, err := ending(s, end)
			if err != nil {
				return nil, bad(i+1, err.Error())
			}
			if over {
				texts[from], from = len(all)-textStart, 0
			}
			continue
		}
		if t := strings.TrimSpace(s); t != "" && !w.remark.MatchString(t) {
			all = append(all, line{i + 1, s})
			if acceptsCertificateText(id) && certAuth.MatchString(t) {
				return nil, bad(i+1, "certificate authentication requires a separate fingerprint check; use the import certificate command for a pasted PEM")
			}
			certText = acceptsCertificateText(id) && certImport.MatchString(t)
			mark, err := "", error(nil)
			if certText {
				mark = "-----END CERTIFICATE-----"
			} else {
				mark, err = w.begins(id, t)
			}
			if err != nil {
				return nil, bad(i+1, err.Error())
			}
			if mark != "" {
				end, from = mark, i+1
				textStart = len(all) - 1
				certStart = textStart
			}
		}
	}
	if from > 0 {
		return nil, bad(from, "this text has no end")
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
	for i := 0; i < len(all); {
		l := all[i]
		t := strings.TrimSpace(l.s)
		n := max(texts[l.n], 1)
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
		for j := 1; j < n; j++ {
			body := all[i+j]
			switch {
			case len(body.s) > maxLine:
				return nil, bad(body.n, "it is too long")
			case strings.ContainsFunc(body.s, func(r rune) bool { return unicode.IsControl(r) || r == unicode.ReplacementChar }):
				return nil, bad(body.n, "it holds a character that cannot be sent")
			case strings.Contains(body.s, "?"):
				return nil, bad(body.n, "a question mark asks the equipment for help, so it cannot be sent")
			}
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
		if certImport.MatchString(t) && acceptsCertificateText(id) {
			p.Risks = append(p.Risks, Risk{i, "certificate"})
		} else if loses.MatchString(t) {
			p.Risks = append(p.Risks, Risk{i, "lose"})
		} else if cuts.MatchString(t) {
			p.Risks = append(p.Risks, Risk{i, "cut"})
		}
		p.Lines = append(p.Lines, l.s)
		if n > 1 {
			p.texts[i] = n
			for j := 1; j < n; j++ {
				p.Lines = append(p.Lines, all[i+j].s)
			}
		}
		i += n
	}
	if depth > 0 {
		return nil, errors.New("a config is without its end")
	}
	if w.enter != "" {
		p.Before = append(p.Before, w.enter)
	}
	if w.open != "" {
		p.Before = append(p.Before, w.open)
	}
	for _, c := range append([]string{w.top, w.commit}, w.leave...) {
		if c != "" {
			p.After = append(p.After, c)
		}
	}
	return p, nil
}

// begins gives the mark that ends a banner, when it goes on after its first
// line. Cisco writes ^C for the mark, and otherwise it is the first character.
func (w *way) begins(id, t string) (string, error) {
	if id == "eos" {
		if eosBanner.MatchString(t) {
			return "EOF", nil
		}
		if strings.HasPrefix(strings.ToLower(t), "banner ") {
			return "", errors.New("write only which banner it is on this line, then the text, and EOF on a line of its own")
		}
		return "", nil
	}
	m := banner.FindStringSubmatch(t)
	if m == nil || !w.marks {
		return "", nil
	}
	mark := m[1][:1]
	if strings.HasPrefix(m[1], "^") && len(m[1]) > 1 {
		mark = m[1][:2]
	}
	rest := m[1][len(mark):]
	if strings.Contains(rest, mark) {
		return "", nil
	}
	if c := mark[0]; c >= 0x80 || unicode.IsLetter(rune(c)) || unicode.IsDigit(rune(c)) || c == '"' {
		return "", errors.New("begin the text with a mark that is not in it, such as ^C, and end it with the same")
	}
	_, err := ending(rest, mark)
	return mark, err
}

var errMark = errors.New("the mark that ends the text is also in it, so the rest would be run as commands")

// ending reports whether a line is the end of a text. The mark may not be
// anywhere else, or the equipment would take what follows for commands.
func ending(s, mark string) (bool, error) {
	if mark == "EOF" {
		return strings.TrimSpace(s) == mark, nil
	}
	// Some equipment sees only the ^ of ^C.
	before, after, found := strings.Cut(s, mark)
	if strings.Contains(before, mark[:1]) || strings.TrimSpace(after) != "" {
		return false, errMark
	}
	return found, nil
}

// Console is a Runner that knows what the last prompt was.
type Console interface {
	Runner
	Prompt() string
	// Text sends lines that have no prompt between them. Those after the first
	// are only sent if the equipment waits for a text; otherwise opened is false.
	Text(lines []string, limit time.Duration) (out string, opened bool, err error)
}

// Sent tells how a change went.
type Sent struct {
	Lines  int  // how many the equipment took
	Undone bool // nothing of it is in effect
	Asks   bool // the terminal does not stand at a prompt, so nothing more can be sent
}

var (
	refused = re(`(?i)^\s*(command rejected|failure: |error: |expected |input does not match|no such item|missing argument|value parse error|node_check_object fail|object (check|set) operator error|attribute .* must be set|entry not found|(major|critical): |configuration (database )?(is )?locked|.*\boverlaps with |.* at '\^' (marker|position)|bad mask |bgp is already running|invalid |incomplete |ambiguous |module not present|value of .* out of range|.*NOT performed from Standby)`)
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

var scenery = re(`^\s*(\^|INFO: CLI #20\d\d: .*|[*!]*(\((ex|gl|pr|ro)\))?\[((ex|gl|pr|ro):)?/.*\]|\[edit.*\]|\{[\w:-]+\}(\[edit.*\])?)?\s*$`)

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
	w := ways[wayOf(id, prompt)]
	return w.mode != nil && w.mode.MatchString(prompt)
}

// ErrInside is why nothing is sent then.
var ErrInside = errors.New("the terminal already stands in the configuration; leave it there first")

var errWaiting = errors.New("the equipment has changes that wait for a commit; commit them or throw them away first")

// Send makes the change. It stops at the first line that is refused. After each
// line it looks at the prompt, so that nothing meant for the configuration is
// run as a command. The caller has made sure that the terminal is at a prompt.
func Send(c Console, p *Plan, tell func(line int, answer string)) (done Sent, err error) {
	w, ok := ways[p.way]
	if !ok {
		return done, errors.New("GeekTerm cannot send to this kind of equipment")
	}
	above, modal := false, w.mode != nil || w.above != nil
	inside := func() bool { return above || w.mode != nil && w.mode.MatchString(c.Prompt()) }
	if inside() {
		done.Undone = true
		return done, ErrInside
	}
	look := func(out string, err error) (string, error) {
		if done.Asks = err != nil; err == nil && w.above != nil {
			lines := strings.Split(strings.TrimSpace(out), "\n")
			above = w.above.MatchString(lines[len(lines)-1])
		}
		return out, err
	}
	run := func(cmd string, limit time.Duration) (string, error) { return look(c.Run(cmd, limit)) }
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
			if modal && !inside() {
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
		if s := answer(out); s != "" || modal && !inside() {
			if c.Prompt() != was { // it did open something
				_, _ = run(w.leave[0], lineLimit)
			}
			done.Undone = true
			return done, errors.New("the equipment did not open its configuration: " + lastLine(s, said(out)))
		}
		if w.stages {
			switch _, s, _ := strings.Cut(c.Prompt(), "["); {
			case strings.HasPrefix(s, "*"):
				done.Undone = true
				return done, errWaiting
			case strings.HasPrefix(s, "~"):
				w.commit, w.committed, w.abort = p.Maybe, nil, []string{"clear configuration candidate", "return"}
			}
		}
		if strings.Contains(out, "*(ex)[") {
			done.Undone = true
			return done, errWaiting
		}
		if w.open != "" {
			out, err := run(w.open, lineLimit)
			if err != nil {
				return done, err
			}
			if s := answer(out); s != "" || !inside() {
				return back(errors.New("the equipment did not open its configuration: " + lastLine(s, said(out))))
			}
		}
	}
	for i := 0; i < len(p.Lines); {
		l, n := p.Lines[i], max(p.texts[i], 1)
		var out string
		var err error
		opened := true
		if n > 1 {
			out, opened, err = c.Text(p.Lines[i:i+n], textLimit)
			_, _ = look(out, err)
		} else {
			out, err = run(l, lineLimit)
		}
		if err != nil {
			return done, fmt.Errorf("after line %d: %w", i+1, err)
		}
		if s := answer(out); s != "" {
			return back(fmt.Errorf("refused at line %d: %s", i+1, s))
		}
		if !opened {
			return back(fmt.Errorf("refused at line %d: %s", i+1, cmp.Or(said(out), "the equipment did not ask for the text")))
		}
		i += n
		done.Lines = i
		tell(i, said(out))
		if w.enter != "" && modal && !inside() {
			return done, fmt.Errorf("line %d left the configuration, so the rest was not sent", i)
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
		if w.stages && s == "" && strings.Contains(c.Prompt(), "[*") {
			s = "the changes still wait for a commit"
		}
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
func Keep(c Console, p *Plan) error {
	w := ways[p.way]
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
