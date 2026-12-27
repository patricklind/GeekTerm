package terminal

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/geekterm/geekterm/internal/connection"
	"github.com/geekterm/geekterm/internal/modem"
)

// maxRaw is how much may wait to be read before the network is slowed down.
const maxRaw = 1 << 20

// Raw is the bare connection of a terminal. While it is open nothing that
// arrives is shown or logged, and nothing that is typed is sent.
type Raw struct {
	p   *Tap
	see bool // output is still shown, as nothing reads it here

	// Guarded by term.mu.
	buf  []byte
	shut bool
	wake func() bool

	bye   []byte     // what stops the transfer, if it is not the usual
	stuck chan error // a write that did not end when it was stopped
}

// Raw takes the connection from the terminal. With show, output goes on to the
// screen and cannot be read here.
func (p *Tap) Raw(show bool) *Raw {
	r := &Raw{p: p, see: show}
	t := p.t
	r.wake = context.AfterFunc(p.ctx, func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.cond.Broadcast()
	})
	t.mu.Lock()
	t.raw = r
	conn := t.conn
	t.mu.Unlock()
	if b, ok := conn.(connection.Binary); ok {
		b.Binary(true)
	}
	return r
}

// take keeps b for the reader, and reports whether it did. Only pump calls it.
func (t *term) take(b []byte) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.raw
	if r == nil || r.see {
		return false
	}
	for len(r.buf) > maxRaw && !r.shut && t.ctx.Err() == nil {
		t.cond.Wait()
	}
	r.buf = append(r.buf, b...)
	t.cond.Broadcast()
	return true
}

func (r *Raw) Read(b []byte, wait time.Duration) (int, error) {
	t := r.p.t
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(r.buf) == 0 && wait > 0 {
		late := false
		h := time.AfterFunc(wait, func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			late = true
			t.cond.Broadcast()
		})
		defer h.Stop()
		for len(r.buf) == 0 && !late && r.p.ctx.Err() == nil {
			t.cond.Wait()
		}
	}
	if err := context.Cause(r.p.ctx); err != nil {
		return 0, err
	}
	if len(r.buf) == 0 {
		return 0, modem.ErrSilent
	}
	n := copy(b, r.buf)
	r.buf = r.buf[n:]
	t.cond.Broadcast()
	return n, nil
}

func (r *Raw) Unread(b []byte) {
	r.p.t.mu.Lock()
	defer r.p.t.mu.Unlock()
	r.buf = slices.Concat(b, r.buf)
}

// Parting keeps what to say if the transfer is stopped. Only the one that uses
// the line calls it.
func (r *Raw) Parting(b []byte) { r.bye = b }

// Write sends in small pieces, so that little is sent after it was stopped.
func (r *Raw) Write(b []byte) error {
	for len(b) > 0 {
		if err := context.Cause(r.p.ctx); err != nil {
			return err
		}
		n := min(len(b), 1024)
		// The other end may take nothing, and then this never ends.
		done, piece := make(chan error, 1), slices.Clone(b[:n])
		go func() {
			_, err := r.p.t.conn.Write(piece)
			done <- err
		}()
		select {
		case err := <-done:
			if err != nil {
				return err
			}
		case <-r.p.ctx.Done():
			r.stuck = done
			return context.Cause(r.p.ctx)
		}
		b = b[n:]
	}
	return nil
}

// abort tells the other end to stop, and throws away what it had under way. A
// line that takes nothing is not waited for.
func (r *Raw) abort() {
	t := r.p.t
	done := make(chan struct{})
	go func() {
		defer close(done)
		if r.bye != nil {
			_, _ = t.conn.Write(r.bye)
			return
		}
		modem.Abort(plainWriter{t.conn})
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
	}
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end) && t.ctx.Err() == nil; {
		t.mu.Lock()
		some := len(r.buf) > 0
		r.buf = nil
		t.cond.Broadcast()
		t.mu.Unlock()
		if !some {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
}

type plainWriter struct{ connection.Conn }

func (w plainWriter) Read([]byte, time.Duration) (int, error) { return 0, errors.ErrUnsupported }
func (w plainWriter) Unread([]byte)                           {}
func (w plainWriter) Write(b []byte) error                    { _, err := w.Conn.Write(b); return err }

// Close gives the connection back to the terminal. What was not read is shown,
// but after a transfer that failed it is only the rest of the file.
func (r *Raw) Close(ok bool) {
	t := r.p.t
	if r.stuck != nil {
		select {
		case <-r.stuck:
		case <-time.After(3 * time.Second):
			// It could end later, in the middle of what the user types.
			t.conn.Close()
		}
	}
	if !ok && !r.see {
		time.Sleep(200 * time.Millisecond) // what was on its way
		r.abort()
	}
	if b, is := t.conn.(connection.Binary); is {
		b.Binary(false)
	}
	r.wake()
	t.mu.Lock()
	r.shut = true
	t.cond.Broadcast()
	t.mu.Unlock()
	// pump holds route while it hands something on, so that nothing newer is
	// shown first.
	t.route.Lock()
	defer t.route.Unlock()
	t.mu.Lock()
	left := r.buf
	r.buf, t.raw = nil, nil
	t.mu.Unlock()
	if !ok {
		return
	}
	for len(left) > 0 {
		n := min(len(left), readSize)
		if !t.show(append([]byte{frameData}, left[:n]...)) {
			return
		}
		left = left[n:]
	}
}
