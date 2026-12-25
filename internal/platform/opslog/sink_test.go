package opslog

import (
	"bytes"
	"context"
	"sync"
	"testing"
	"time"
)

type fakeWriter struct {
	mu      sync.Mutex
	batches [][]any
	block   chan struct{}
}

func (f *fakeWriter) write(_ context.Context, _ string, batch []any) error {
	if f.block != nil {
		<-f.block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.batches = append(f.batches, append([]any(nil), batch...))
	return nil
}

func (f *fakeWriter) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, b := range f.batches {
		n += len(b)
	}
	return n
}

func TestSinkBatchesAndFlushesOnStop(t *testing.T) {
	w := &fakeWriter{}
	s := newSink(w, "customer-api", true, &bytes.Buffer{})
	_ = s.Start(context.Background())
	for range 1200 {
		s.Log(Log{At: time.Now(), Level: "INFO", Message: "m"})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if w.count() != 1200 {
		t.Fatalf("written %d, want 1200", w.count())
	}
	for _, b := range w.batches {
		if len(b) > batchSize {
			t.Fatalf("batch of %d, want at most %d", len(b), batchSize)
		}
	}
}

func TestSinkDropsInsteadOfBlocking(t *testing.T) {
	w := &fakeWriter{block: make(chan struct{})}
	var stderr bytes.Buffer
	s := newSink(w, "delivery-api", false, &stderr)
	_ = s.Start(context.Background())
	start := time.Now()
	for range queueSize + batchSize + 100 {
		s.Request(Request{At: time.Now()})
	}
	if time.Since(start) > time.Second {
		t.Fatal("queueing blocked the caller")
	}
	if s.Dropped() == 0 || !bytes.Contains(stderr.Bytes(), []byte("dropped")) {
		t.Fatalf("dropped %d, stderr %q", s.Dropped(), stderr.String())
	}
	close(w.block)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.Stop(ctx)
}

func TestNilSinkKeepsNothing(t *testing.T) {
	var s *Sink
	s.Log(Log{})
	s.Request(Request{})
	s.Crash(Crash{})
	if s.Full() || s.Dropped() != 0 || s.Start(context.Background()) != nil || s.Stop(context.Background()) != nil {
		t.Fatal("nil sink misbehaved")
	}
}
