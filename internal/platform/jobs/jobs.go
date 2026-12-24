// Package jobs holds the River settings shared by the binaries that insert
// jobs and the worker that runs them (ADR-0006).
package jobs

import (
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
)

// Schema is where River's tables live (migration 00007).
const Schema = "river"

// MaxAttempts caps retries of every job.
const MaxAttempts = 5

// Inserter returns an insert-only River client for API binaries, which queue
// jobs in their own transactions but never run them.
func Inserter(pool *pgxpool.Pool) (*river.Client[pgx.Tx], error) {
	c, err := river.NewClient(riverpgxv5.New(pool), &river.Config{Schema: Schema, MaxAttempts: MaxAttempts})
	if err != nil {
		return nil, fmt.Errorf("river client: %w", err)
	}
	return c, nil
}
