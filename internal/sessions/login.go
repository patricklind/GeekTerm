package sessions

import (
	"errors"
	"regexp"
	"unicode"
)

// What a login step answers with.
const (
	SendText     = "text"
	SendUsername = "username"
	SendPassword = "password"
	SendOTP      = "otp"
)

// LoginStep waits for a text from the equipment and answers it. Names and
// passwords are looked up in a credential profile when they are needed.
type LoginStep struct {
	Wait string `json:"wait"` // empty: do not wait
	Send string `json:"send"`
	Text string `json:"text,omitempty"` // for SendText; see Keys
	// CredentialID is the profile to use. Empty is the session's own.
	CredentialID string `json:"credentialId,omitempty"`
}

const maxLoginSteps = 20

// AsksSecret matches a line that asks for a password or a code.
var AsksSecret = regexp.MustCompile(`(?i)(pass(word|wort|wd|phrase|code)|adgangskode|kodeord|kennwort|contraseña|mot de passe|\bpin\b|secret|token|verification code|\botp\b).*[:?>]?\s*$`)

func (s *LoginStep) validate() error {
	if err := cleanText("login step", s.Wait, 256); err != nil {
		return err
	}
	switch s.Send {
	case SendText:
		s.CredentialID = ""
		if len(s.Text) > 1024 {
			return errors.New("login step is too long")
		}
		keys, err := Keys(s.Text)
		if err != nil {
			return err
		}
		// The text is stored as it is, so it must not be a password.
		if AsksSecret.MatchString(s.Wait) {
			for _, r := range string(keys) {
				if !unicode.IsControl(r) {
					return errors.New("a password cannot be written as text; choose Password and a credential profile")
				}
			}
		}
	case SendUsername, SendPassword, SendOTP:
		s.Text = ""
		if s.Wait == "" {
			return errors.New("a login step that sends a name or a password must wait for a text")
		}
	default:
		return errors.New("unknown kind of login step")
	}
	return nil
}
