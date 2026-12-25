package opslog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

const (
	queueSize  = 10000
	batchSize  = 500
	flushEvery = time.Second
)

// writer stores a batch; the Postgres one lives in store.go, tests use fakes.
type writer interface {
	write(ctx context.Context, service string, batch []any) error
}

// Sink queues records and writes them in the background. Every method is
// safe on a nil *Sink, which keeps nothing (tests, tools).
type Sink struct {
	service string
	full    bool
	w       writer
	q       chan any
	dropped atomic.Int64
	stderr  io.Writer
	stop    chan struct{}
	done    chan struct{}
	once    sync.Once
}

func newSink(w writer, service string, full bool, stderr io.Writer) *Sink {
	return &Sink{service: service, full: full, w: w, q: make(chan any, queueSize), stderr: stderr, stop: make(chan struct{}), done: make(chan struct{})}
}

// Full reports whether request and response bodies are kept (DEBUG_CAPTURE=full).
func (s *Sink) Full() bool { return s != nil && s.full }

// Service names the binary the sink writes for.
func (s *Sink) Service() string {
	if s == nil {
		return ""
	}
	return s.service
}

// Request queues a request log.
func (s *Sink) Request(r Request) { s.put(r) }

// Log queues an app log line.
func (s *Sink) Log(l Log) { s.put(l) }

// Crash queues a crash.
func (s *Sink) Crash(c Crash) { s.put(c) }

// Dropped is how many records were lost because the queue was full.
func (s *Sink) Dropped() int64 {
	if s == nil {
		return 0
	}
	return s.dropped.Load()
}

func (s *Sink) put(rec any) {
	if s == nil {
		return
	}
	select {
	case s.q <- rec:
	default:
		if s.dropped.Add(1)%1000 == 1 {
			fmt.Fprintf(s.stderr, "opslog: queue full, %d records dropped so far\n", s.dropped.Load())
		}
	}
}

// Start runs the writer until Stop.
func (s *Sink) Start(context.Context) error {
	if s == nil {
		return nil
	}
	go s.run()
	return nil
}

// Stop writes what is queued and stops the writer, waiting at most until ctx ends.
func (s *Sink) Stop(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.once.Do(func() { close(s.stop) })
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("opslog: stop: %w", ctx.Err())
	}
}

func (s *Sink) run() {
	defer close(s.done)
	tick := time.NewTicker(flushEvery)
	defer tick.Stop()
	var batch []any
	flush := func() {
		if len(batch) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := s.w.write(ctx, s.service, batch); err != nil {
			fmt.Fprintf(s.stderr, "opslog: writing %d records: %v\n", len(batch), err)
		}
		cancel()
		batch = batch[:0]
	}
	for {
		select {
		case rec := <-s.q:
			batch = append(batch, rec)
			if len(batch) >= batchSize {
				flush()
			}
		case <-tick.C:
			flush()
		case <-s.stop:
			for {
				select {
				case rec := <-s.q:
					batch = append(batch, rec)
					if len(batch) >= batchSize {
						flush()
					}
				default:
					flush()
					return
				}
			}
		}
	}
}

// jsonOf encodes attrs and headers for jsonb columns; values that don't
// encode become their %v text.
func jsonOf(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		b, _ = json.Marshal(fmt.Sprintf("%v", v))
	}
	return b
}
