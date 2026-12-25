package opslog

import (
	"context"
	"io"
	"sync"
)

// Memory keeps what a sink wrote, for tests in other packages.
type Memory struct {
	mu   sync.Mutex
	recs []any
}

// NewMemory returns a started sink that writes into the returned Memory; call
// the sink's Stop before reading.
func NewMemory(service string, full bool) (*Sink, *Memory) {
	m := &Memory{}
	s := newSink(m, service, full, io.Discard)
	_ = s.Start(context.Background())
	return s, m
}

func (m *Memory) write(_ context.Context, _ string, batch []any) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recs = append(m.recs, batch...)
	return nil
}

// Records returns everything written so far.
func (m *Memory) Records() []any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]any(nil), m.recs...)
}
