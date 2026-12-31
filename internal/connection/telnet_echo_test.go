package connection

import (
	"io"
	"testing"
	"time"
)

// What the terminal shows of a line must come before the line is sent. A server
// that answers at once would otherwise be shown first, and its question for a
// password would then be on a line that is over.
func TestTelnetShowsALineBeforeItIsSent(t *testing.T) {
	for _, x := range []struct {
		secret bool
		sent   string
		shown  string
	}{{false, "enable\r", "enable\r\n"}, {true, "s3cret\r", "\r\n"}, {false, "\x03", ""}} {
		pr, pw := io.Pipe()
		c := &plainConn{telnet: true, pr: pr, pw: pw, out: make(chan []byte), dead: make(chan struct{})}
		done := make(chan struct{})
		go func() { c.write([]byte(x.sent), x.secret); close(done) }()
		early := false
		if x.shown != "" {
			select { // nobody has read what is shown yet
			case <-c.out:
				t.Errorf("%q was sent before it was shown", x.sent)
				early = true
			case <-time.After(50 * time.Millisecond):
			}
			b := make([]byte, len(x.shown))
			if _, err := io.ReadFull(pr, b); err != nil || string(b) != x.shown {
				t.Errorf("%q is shown as %q, %v", x.sent, b, err)
			}
		}
		if !early { // Ctrl+C also when nobody reads the output
			select {
			case <-c.out:
			case <-time.After(5 * time.Second):
				t.Fatalf("%q was not sent", x.sent)
			}
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Errorf("%q still waits for the output to be read", x.sent)
		}
		pr.Close()
	}
}
