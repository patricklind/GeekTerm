package configs

import (
	"regexp"
	"strings"
	"testing"
)

func TestProfiles(t *testing.T) {
	if len(profiles) != len(Kinds) {
		t.Error(len(profiles), len(Kinds))
	}
	shows := regexp.MustCompile(`^(show|display|get|diagnose (ip address list|sys session stat)|/[a-z -]+ print|/export)\b`)
	for _, k := range Kinds {
		p := ProfileOf(k.ID)
		if p.Prompt == "" || len(p.Commands) == 0 || len(p.Marks) == 0 || strings.ContainsAny(p.Pager, "\r\n") {
			t.Error(k.ID, p)
		}
		for _, c := range p.Commands {
			if !shows.MatchString(c) || strings.ContainsAny(c, "\r\n;") {
				t.Errorf("%s: %q does not only show something", k.ID, c)
			}
		}
		for _, m := range p.Marks {
			if _, err := regexp.Compile(m.Pattern); err != nil {
				t.Error(k.ID, err)
			}
		}
	}
	marked := func(id, line, want string) {
		t.Helper()
		for _, m := range ProfileOf(id).Marks {
			s := m.Pattern
			if !m.Case {
				s = "(?i)" + s
			}
			if regexp.MustCompile(s).MatchString(line) {
				if m.Color != want {
					t.Errorf("%s %q: %s", id, line, m.Color)
				}
				return
			}
		}
		if want != "" {
			t.Errorf("%s %q is not marked", id, line)
		}
	}
	marked("ios", "*Mar  1 00:01:02: %LINK-3-UPDOWN: Interface", "red")
	marked("ios", "*Mar  1 00:01:02: %SYS-4-X: y", "yellow")
	marked("ios", "*Mar  1 00:01:02: %SYS-5-CONFIG_I: Configured", "")
	marked("ios", "% Invalid input detected at '^' marker.", "red")
	marked("ios", "CPU 5% unknown", "")
	marked("nxos", "%ETHPORT-FEX-2-IF_X: down", "red")
	marked("asa", "%ASA-3-106014: Deny", "red")
	marked("asa", "access-list a line 1 (hitcnt=0) 0x1", "yellow")
	marked("junos", "ge-0/0/1.0   up", "blue")
	marked("junos", "irb.100", "blue")
	marked("junos", "locked", "")
	marked("panos", "ethernet1/3", "blue")
	marked("aoscx", "1/1/24  up", "blue")
	marked("vrp", "Error: Unrecognized command found", "red")
	marked("routeros", "sfp-sfpplus1", "blue")
	if Pager("sros", "A:admin@r1#") != "environment more false" || Pager("sros", "A:r1#") != "environment no more" || Pager("nope", "") != "" || Pager("fortios", "") != "" {
		t.Error("pager")
	}
}
