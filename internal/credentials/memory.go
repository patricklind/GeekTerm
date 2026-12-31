package credentials

import (
	"bytes"
	"sync"
)

// Memory keeps typed passwords that the user asked to have remembered until
// the application quits. They are never written anywhere.
type Memory struct {
	mu  sync.Mutex
	m   map[string][]byte
	gen int
}

func (m *Memory) Get(what string) (string, bool) {
	if m == nil {
		return "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.m[what]
	return string(b), ok
}

// Generation changes each time everything is forgotten. Note it before the user
// is asked for something, and give it to Put.
func (m *Memory) Generation() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.gen
}

// Put remembers what the user was asked for in a generation. It does nothing
// when everything has been forgotten since.
func (m *Memory) Put(what, value string, generation int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.gen != generation {
		return
	}
	if m.m == nil {
		m.m = map[string][]byte{}
	}
	clear(m.m[what])
	m.m[what] = []byte(value)
}

// Drop forgets a value that did not work, but not a newer one.
func (m *Memory) Drop(what, value string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if b, ok := m.m[what]; ok && bytes.Equal(b, []byte(value)) {
		clear(b)
		delete(m.m, what)
	}
}

func (m *Memory) Clear() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.m {
		clear(b)
	}
	m.m = nil
	m.gen++
}
