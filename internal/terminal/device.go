package terminal

import (
	"bytes"
	"hash/maphash"
	"net"
	"regexp"
	"strings"
	"time"
)

// deviceQuiet is how long output must pause before the last line is taken for a
// prompt here. It is longer than quiet, as half a line of output must not count.
const deviceQuiet = 300 * time.Millisecond

const deviceWord = `([A-Za-z0-9][\w.-]{0,63})`

var (
	// lab@sw1:~$, [lab@sw1 ~]$, admin@fw1(active)>, [admin@rb1] /ip address>, A:admin@sr1#
	userPrompt = regexp.MustCompile(`^(?:\([\w .-]{1,40}\) ?)?\[?[*!]?(?:[A-D]:)?[\w.+$\\-]{1,64}@` + deviceWord + `(?:[\s:/(>\]~].*)?[#>$%]$`)
	// sw1#, sw1(config-if)#, RP/0/RSP0/CPU0:cr1#, asa1/act(config)#, *A:sr1>config>router#, fw1 (port1) #
	barePrompt = regexp.MustCompile(`^(?:(?:RP|LC)/\d+/\w+/CPU\d+:)?[*!]?(?:[A-D]:)?` + deviceWord + `(?:/[\w.-]+)*((?:\([^()\s]{1,60}\))*)(?: \([\w .-]{1,60}\))?(?:>[\w">:./()-]{1,200})?(#|>| [#$])$`)
	// [admin@Core Aarhus 1] /ip address>, also with <SAFE>: a name that may have spaces.
	routerPrompt = regexp.MustCompile(`^\[[\w.+-]{1,64}@([^\]]{1,64})\] (?:/[\w /-]{0,200})?(?:>|<SAFE>(?: ?>)?)$`)
	wholeName    = regexp.MustCompile(`^` + deviceWord + `$`)
	// <sw1>, HRP_M<fw1>, RBM_P<fw1>.
	anglePrompt = regexp.MustCompile(`^(?:(?:HRP|RBM)_[A-Z])?<` + deviceWord + `>$`)
	// [sw1], [~sw1-GigabitEthernet0/0/1]: it cannot be seen for sure where the name ends.
	squarePrompt = regexp.MustCompile(`^(?:(?:HRP|RBM)_[A-Z])?\[[~*]?([A-Za-z][\w.-]{0,63})(?:/[^\]\s]{0,60})?\]$`)
	squareView   = regexp.MustCompile(`(?i)-(?:vlanif|vlan\d|vlan-interface|(?:x|ten-|forty|100)?-?gigabitethernet|\d+ge|meth|m-gigabit|eth-trunk|ethernet|bridge-aggregation|route-aggregation|loopback|tunnel|null0|ospf|isis|bgp|rip|mpls|aaa|ui-|line-|user-interface|acl-|port-group|vpn-instance|route-policy|traffic|policy|classifier|behavior|radius|domain|diagnose|probe|security-|zone-).*$`)

	// Programs and shells that have a prompt of their own on the same equipment.
	program   = regexp.MustCompile(`(?i)^(guestshell|virsh|module-\d+|fex-\d+|mysql|mariadb|sqlite|sqlite3|psql|postgres|sqlplus|sql|mongosh?|test|admin|redis|ftp|sftp|lftp|tftp|telnet|ssh|smb|ldap|nslookup|python\d*|irb|node|lua|gdb|openssl|rpm|grub|grub2|uefi|shell|loader|rommon|bash|dash|zsh|ksh|ash|sh|csh|fish|sudo|more|quote|dquote|heredoc|cmdsubst|for|while|if|sysadmin-vm|localhost|none|select|choice|option|menu|command|console|cli|login|username|user|password|enter|press|(ba|da|z|k|a)?sh-\d[\w.-]*)$`)
	container = regexp.MustCompile(`^[0-9a-f]{12}$`) // the name one gets by itself
	letter    = regexp.MustCompile(`[A-Za-z]`)
	screens   = regexp.MustCompile("\x1b(?:\\[\\?(?:47|1047|1049)([hl])|c)")
)

// called follows what the equipment calls itself in its prompt.
type called struct {
	name   string
	user   bool   // the prompt has a user name too
	full   bool   // a program has the whole screen, whose last line is no prompt
	half   []byte // the start of an escape sequence, when the rest is in the next output
	raw    string // all that was in [sw1-Vlanif10], when the name is from there
	spaced string // from a line that may also be "Loading #", or from [sw1]
	at     int    // the line it was on
	typed  int    // the last line that is typed on, counted from 1; it may not be shown yet, as in a paste
	enter  int    // the newest line when the user last pressed Enter, counted from 1
	ends   int    // how often that was, before a newer line was shown
	// What the user has written that may look like a prompt, as sums, so that no
	// secret is kept: the line it was shown on, or 0.
	own   map[uint64]int
	sum   maphash.Hash // of the line that is being written
	timer *time.Timer
}

// maxWrote is enough for a paste of many lines that look like prompts.
const maxWrote = 4096

// writes follows the text of the lines that the user writes. Output can come in
// between, so they cannot be known by their place alone.
func (d *called) writes(b []byte) {
	for _, c := range bytes.TrimPrefix(b, []byte("\x1b[200~")) {
		switch c {
		case '\r', '\n', 3, 4, 21:
			d.sum.Reset()
			continue
		}
		_ = d.sum.WriteByte(c)
		if bytes.IndexByte([]byte("#>$%]"), c) >= 0 {
			if d.own == nil || len(d.own) >= maxWrote {
				d.own = map[uint64]int{}
			}
			d.own[d.sum.Sum64()] = 0
		}
	}
}

// written reports whether the user wrote what is on line n. It counts for one
// line only, as a paste can hold the real prompt too.
func (d *called) written(line string, n int) bool {
	sum := maphash.String(d.sum.Seed(), strings.TrimRight(line, " "))
	at, ok := d.own[sum]
	if ok && at == 0 {
		d.own[sum] = n
	}
	return ok && (at == 0 || at == n)
}

// wrote notes that the user has typed while line n was the newest. Each Enter
// that is not shown yet puts it on a later line.
func (d *called) wrote(n int) {
	if d.enter == n {
		n += d.ends
	}
	d.typed = max(d.typed, n)
}

// entered notes that the user has pressed Enter while line n was the newest. A
// program with the whole screen gives no new line for it.
func (d *called) entered(n int) {
	if d.full {
		return
	}
	if d.enter != n {
		d.enter, d.ends = n, 0
	}
	d.ends++
}

// read gives the name in a prompt, or "" when the line does not say for sure.
// n tells one line from the next.
func (d *called) read(line string, n int) string {
	line = strings.TrimSpace(line)
	if len(line) > 300 {
		return ""
	}
	name, user := "", false
	if m := routerPrompt.FindStringSubmatch(line); m != nil {
		if name = strings.Join(strings.Fields(m[1]), "-"); !wholeName.MatchString(name) {
			return ""
		}
		user = true
	} else if m := userPrompt.FindStringSubmatch(line); m != nil {
		name, user = m[1], true
	} else if m := barePrompt.FindStringSubmatch(line); m != nil {
		// A program in a shell looks like a switch before "enable".
		if d.user && m[3] == ">" && !strings.Contains(line[:len(line)-1], ">") {
			return ""
		}
		// A long name is cut to make room for the mode.
		if m[2] != "" && len(m[1]) >= 8 && strings.HasPrefix(d.name, m[1]) {
			return ""
		}
		name = m[1]
		if len(m[3]) == 2 && d.name != "" && d.name != name {
			if seen := d.spaced == name && d.at != n; !seen {
				d.spaced, d.at = name, n
				return ""
			}
		}
	} else if m := anglePrompt.FindStringSubmatch(line); m != nil {
		name = m[1]
	}
	// A host name does not end with "-", but psql says "sales-#" in the middle of a command.
	if !letter.MatchString(name) || strings.HasSuffix(name, "-") || net.ParseIP(name) != nil || program.MatchString(name) || container.MatchString(name) {
		return ""
	}
	d.user = user
	return name
}

// square gives what is in a prompt such as [sw1-Vlanif10], when nothing better
// is known. "[confirm]" and "[eth0]" look the same, so it must come twice.
func (d *called) square(line string, n int) string {
	m := squarePrompt.FindStringSubmatch(strings.TrimSpace(line))
	if d.name != "" || m == nil || !strings.ContainsAny(m[1], "0123456789-") || program.MatchString(m[1]) {
		return ""
	}
	if d.spaced == m[1] && d.at != n {
		return m[1]
	}
	d.spaced, d.at = m[1], n
	return ""
}

// screen notes whether a program has taken the whole screen, or given it back.
func (d *called) screen(b []byte) {
	if len(d.half) > 0 {
		b = append(d.half, b...)
		d.half = nil
	}
	i := bytes.LastIndexByte(b, 0x1b)
	if i < 0 {
		return
	}
	if len(b)-i < len("\x1b[?1049h") {
		d.half = bytes.Clone(b[i:])
	}
	if bytes.Contains(b, []byte("\x1b[?")) || bytes.Contains(b, []byte("\x1bc")) {
		if all := screens.FindAllSubmatch(b, -1); len(all) > 0 {
			d.full = string(all[len(all)-1][1]) == "h"
		}
	}
}

// seeDevice looks at the last line when the output has paused. The caller holds
// term.mu.
func (t *term) seeDevice(b []byte) {
	if t.alone != nil {
		return
	}
	t.device.screen(b)
	if t.device.timer == nil {
		t.device.timer = time.AfterFunc(deviceQuiet, t.tellDevice)
	} else {
		t.device.timer.Reset(deviceQuiet)
	}
}

// tellDevice tells of a new name. A line that the user has typed on is never
// read, as what was typed may be a secret that the equipment shows.
func (t *term) tellDevice() {
	t.mu.Lock()
	name, raw := "", ""
	if t.ctx.Err() == nil && !t.device.full && t.out.lines+1 > t.device.typed && time.Since(t.out.at) >= deviceQuiet && !t.device.written(t.out.text(), t.out.lines+1) {
		name = t.device.read(t.out.text(), t.out.lines)
		if name == "" {
			raw = t.device.square(t.out.text(), t.out.lines)
			name = squareView.ReplaceAllString(raw, "")
		}
	}
	if name == t.device.name && t.device.raw == "" {
		name = ""
	}
	if name != "" {
		t.device.name, t.device.raw = name, raw
	}
	t.mu.Unlock()
	if name != "" {
		t.send(event{Type: "device", Text: name, Raw: raw})
	}
}
