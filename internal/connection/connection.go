// Package connection implements the transports behind a terminal.
package connection

import (
	"context"
	"errors"
	"io"

	"github.com/geekterm/geekterm/internal/credentials"
)

// Conn is a live terminal connection.
type Conn interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
	// Wait reports how the remote side ended, once Read has returned EOF.
	Wait() string
}

// Lost is what Wait reports when the network, not the remote side, ended it.
const Lost = "connection lost"

// LoggedOut is what Wait reports when a shell ended without an error.
const LoggedOut = "you logged out"

// early marks a failure from before anything was used to log in.
type early struct{ error }

func (e early) Unwrap() error { return e.error }

// Unreachable reports whether a failed attempt may be repeated by itself: the
// host did not answer. Anything after that point is excluded, as repeating a
// refused login can lock an account.
func Unreachable(err error) bool {
	var e early
	return errors.As(err, &e)
}

// Question asks the user something. Exactly one of the kinds applies.
type Question struct {
	Kind        string   `json:"kind"` // "hostkey", "hostkey-changed", "auth", or "unlock" for a password manager
	Host        string   `json:"host"`
	Text        string   `json:"text"`
	Said        string   `json:"said,omitempty"` // by the server, which can write anything
	Fingerprint string   `json:"fingerprint,omitempty"`
	Recorded    []string `json:"recorded,omitempty"`
	// Certificate is set when the key is that of a TLS server.
	Certificate *Certificate `json:"certificate,omitempty"`
	Fields      []Field      `json:"fields,omitempty"`
	Remember    bool         `json:"remember,omitempty"` // the user may choose to have the answer remembered
}

type Field struct {
	Label string `json:"label"`
	Echo  bool   `json:"echo"`
	// Required is set when the answer cannot be empty. A password can.
	Required bool `json:"required,omitempty"`
}

type Answer struct {
	OK       bool
	Values   []string
	Remember bool
	asked    int // when it came; see Memory.Generation
}

// UI is how a connection attempt talks to the person who started it.
type UI interface {
	Ask(ctx context.Context, q Question) (Answer, error)
	Notice(text string)
}

// Resolver turns secret references into values.
type Resolver interface {
	Resolve(ctx context.Context, ref string) (*credentials.Secret, error)
}
