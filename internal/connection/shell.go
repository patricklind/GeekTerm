package connection

// Shell is a program that a local terminal can run. Only its name is saved, so
// that saved data cannot make GeekTerm start another program.
type Shell struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	path string
	args []string
}

// shellFor finds a chosen shell. One that is no longer installed gives the
// standard one, as a terminal is then more useful than a message.
func shellFor(id string) (Shell, error) {
	if id != "" {
		for _, s := range Shells() {
			if s.ID == id {
				return s, nil
			}
		}
	}
	return standardShell()
}
