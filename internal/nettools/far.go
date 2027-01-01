package nettools

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// A host goes into a command line on the server, so nothing that a shell could
// read as more than a name is let through.
var farHost = regexp.MustCompile(`^[A-Za-z0-9:_][A-Za-z0-9._:-]{0,252}$`)

const farPings = 3600 // when no number is chosen, so that none is left for ever

// farCommands gives what is run on the server, and what is tried instead when
// it does not have the first.
func farCommands(server, tool, host string, p Probe) ([]string, error) {
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "" {
		return nil, errors.New("write a host name or an address")
	}
	if !farHost.MatchString(host) {
		return nil, errors.New("the name or address has a character that cannot be used here")
	}
	if p.Count < 0 || p.Count > 10000 || p.Size < 0 || p.Size > 65000 {
		return nil, errors.New("the size can be at most 65000 bytes, and the number of packets 10000")
	}
	if p.Whole {
		return nil, errors.New("this can only be done from this computer")
	}
	n := p.Count
	if n == 0 {
		n = farPings
	}
	windows, size := strings.Contains(server, "Windows"), ""
	switch {
	case tool == "trace" && windows:
		return []string{"tracert -d " + host}, nil
	case tool == "trace":
		return []string{"traceroute -n " + host, "tracepath -n " + host}, nil
	case windows:
		if p.Size > 0 {
			size = fmt.Sprintf("-l %d ", p.Size)
		}
		return []string{fmt.Sprintf("ping -n %d %s%s", n, size, host)}, nil
	}
	if p.Size > 0 {
		size = fmt.Sprintf("-s %d ", p.Size)
	}
	return []string{fmt.Sprintf("ping -c %d %s%s", n, size, host)}, nil
}

// Far runs ping or traceroute on an SSH server, with the programs it has. The
// first line is the command, so that the user sees what was run there.
func Far(ctx context.Context, cl *ssh.Client, tool, host string, p Probe, line func(string)) error {
	commands, err := farCommands(string(cl.ServerVersion()), tool, host, p)
	if err != nil {
		return err
	}
	for i, cmd := range commands {
		line("$ " + cmd)
		code, err := farRun(ctx, cl, cmd, line)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		if code != 127 && code != 9009 { // the shell did not find it
			return nil
		}
		if i == len(commands)-1 {
			return errors.New("the server has no program for it")
		}
	}
	return nil
}

// session opens a channel, and does not wait longer for the server than ctx
// lasts. The connection belongs to the terminal, so it is left alone.
func session(ctx context.Context, cl *ssh.Client) (*ssh.Session, error) {
	type opened struct {
		s   *ssh.Session
		err error
	}
	c := make(chan opened, 1)
	go func() {
		s, err := cl.NewSession()
		c <- opened{s, err}
	}()
	select {
	case o := <-c:
		return o.s, o.err
	case <-ctx.Done():
		go func() {
			if o := <-c; o.err == nil {
				o.s.Close() // it came too late
			}
		}()
		return nil, ctx.Err()
	}
}

// letGo is how long something that was stopped may take to end. After that it is
// left alone, and ends with the connection at the latest.
const letGo = 2 * time.Second

// until gives a function that does nothing more once over has been called.
func until[T any](f func(T)) (told func(T), over func()) {
	var mu sync.Mutex
	done := false
	return func(x T) {
			mu.Lock()
			defer mu.Unlock()
			if !done {
				f(x)
			}
		}, func() {
			mu.Lock()
			defer mu.Unlock()
			done = true
		}
}

// farRun runs a command on the server until it ends, or soon after ctx ends,
// also when the server has stopped answering.
func farRun(ctx context.Context, cl *ssh.Client, cmd string, line func(string)) (int, error) {
	type ended struct {
		code int
		err  error
	}
	line, over := until(line)
	defer over()
	c := make(chan ended, 1)
	go func() {
		code, err := farWait(ctx, cl, cmd, line)
		c <- ended{code, err}
	}()
	select {
	case e := <-c:
		return e.code, e.err
	case <-ctx.Done():
	}
	select {
	case e := <-c:
		return e.code, e.err
	case <-time.After(letGo):
		return 0, ctx.Err()
	}
}

func farWait(ctx context.Context, cl *ssh.Client, cmd string, line func(string)) (int, error) {
	s, err := session(ctx, cl)
	if err != nil {
		return 0, fmt.Errorf("the server does not allow one more session on this connection: %w", err)
	}
	defer s.Close()
	defer context.AfterFunc(ctx, func() { s.Close() })()
	// With a terminal the lines come at once, and the program ends with it.
	if err := s.RequestPty("dumb", 40, 200, ssh.TerminalModes{ssh.ECHO: 0}); err != nil {
		return 0, fmt.Errorf("the server refused to run it: %w", err)
	}
	// Without it the input ends at once, and Dropbear then hangs up.
	if _, err := s.StdinPipe(); err != nil {
		return 0, err
	}
	w := &lines{line: line, text: true}
	s.Stdout, s.Stderr = w, w
	if err := s.Start(cmd); err != nil {
		return 0, fmt.Errorf("the server refused to run it: %w", err)
	}
	err = s.Wait()
	w.end()
	var exit *ssh.ExitError
	var none *ssh.ExitMissingError
	switch {
	case err == nil, errors.As(err, &none), errors.Is(err, io.EOF):
		return 0, nil
	case errors.As(err, &exit): // no answer; the lines tell
		return exit.ExitStatus(), nil
	}
	return 0, err
}
