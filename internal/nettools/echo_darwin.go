package nettools

// Every such socket gets the answers of all programs, so the number in the
// packet tells which are ours.
const ownID = true

func wantErrors(int, bool) error { return nil }

func earlier(int) bool { return false }

func (p *pinger) next(b, _ []byte) (id, seq uint16, a answer, more bool) { return p.plainReply(b) }
