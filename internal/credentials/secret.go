// Package credentials resolves credential references through external secret
// providers. Only references are stored; values exist for the duration of one
// authentication attempt.
package credentials

import "errors"

// Secret holds a resolved value. It redacts itself in every formatting and
// encoding path so it cannot reach logs or the frontend by accident.
type Secret struct{ b []byte }

const redacted = "[redacted]"

func NewSecret(b []byte) *Secret { return &Secret{b} }

// Reveal returns the value. The SSH library takes passwords as Go strings,
// which cannot be wiped; see docs/SECURITY-ARCHITECTURE.md.
func (s *Secret) Reveal() string { return string(s.b) }
func (s *Secret) Bytes() []byte  { return s.b }

func (s *Secret) Wipe() {
	if s != nil {
		clear(s.b)
		s.b = nil
	}
}

func (s *Secret) String() string               { return redacted }
func (s *Secret) GoString() string             { return redacted }
func (s *Secret) MarshalText() ([]byte, error) { return nil, errors.New("secrets cannot be encoded") }
