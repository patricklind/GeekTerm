package sessions

import "testing"

func TestLoginStepRules(t *testing.T) {
	for _, x := range []struct {
		s  LoginStep
		ok bool
	}{
		{LoginStep{Wait: "Username:", Send: "text", Text: `admin\r`}, true},
		{LoginStep{Send: "text", Text: `\r`}, true},
		{LoginStep{Wait: "Password:", Send: "password"}, true},
		{LoginStep{Wait: "Password:", Send: "text", Text: `\r`}, true},
		{LoginStep{Wait: "Password:", Send: "text", Text: `hunter2\r`}, false},
		{LoginStep{Send: "password"}, false},
		{LoginStep{Wait: "a\rb", Send: "text"}, false},
		{LoginStep{Wait: "a", Send: "text", Text: `\q`}, false},
		{LoginStep{Wait: "a", Send: "file"}, false},
	} {
		for _, protocol := range []string{ProtocolSSH, ProtocolSerial, ProtocolLocal} {
			s := &Session{Name: "n", Host: "COM3", Protocol: protocol, Settings: Settings{LoginSteps: []LoginStep{x.s}}}
			err := s.Check()
			if protocol == ProtocolLocal {
				if err != nil || s.Settings.LoginSteps != nil {
					t.Error("a local terminal has login steps")
				}
			} else if (err == nil) != x.ok || len(s.Settings.LoginSteps) != 1 {
				t.Errorf("%s %+v: %v", protocol, x.s, err)
			}
		}
	}
	if err := (&Session{Name: "n", Host: "h", Protocol: ProtocolSSH, Settings: Settings{LoginSteps: make([]LoginStep, 21)}}).Check(); err == nil {
		t.Error("too many steps")
	}
}
