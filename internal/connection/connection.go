// Package connection implements the transports behind a terminal.
package connection

import (
	"context"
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

// Question asks the user something. Exactly one of the kinds applies.
type Question struct {
	Kind        string   `json:"kind"` // "hostkey", "hostkey-changed" or "auth"
	Host        string   `json:"host"`
	Text        string   `json:"text"`
	Fingerprint string   `json:"fingerprint,omitempty"`
	Recorded    []string `json:"recorded,omitempty"`
	Fields      []Field  `json:"fields,omitempty"`
}

type Field struct {
	Label string `json:"label"`
	Echo  bool   `json:"echo"`
}

type Answer struct {
	OK     bool
	Values []string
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
