// Package intake stores contact requests as customer-api (ADR-0033). It is
// separate from package contact so the worker never links customer-api's store.
package intake

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/contact"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Service stores requests as customer-api.
type Service struct {
	pool  *pgxpool.Pool
	jobs  *river.Client[pgx.Tx]
	ipKey []byte
}

// NewService uses pool (pp_customer_api) and jobs to queue the confirmation
// email; ipKey (32 bytes or more) keys the client address HMAC.
func NewService(pool *pgxpool.Pool, jobs *river.Client[pgx.Tx], ipKey []byte) *Service {
	return &Service{pool: pool, jobs: jobs, ipKey: ipKey}
}

// Submit stores a cleaned form as pending and queues its confirmation email.
func (s *Service) Submit(ctx context.Context, f contact.Form, clientIP string) error {
	mac := hmac.New(sha256.New, s.ipKey)
	mac.Write([]byte(clientIP))
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if err := tenantstore.New(tx).InsertContactRequest(ctx, tenantstore.InsertContactRequestParams{
			ID: id, Email: f.Email, Name: f.Name, Topic: f.Topic, Message: f.Message, IpHash: mac.Sum(nil),
		}); err != nil {
			return fmt.Errorf("insert contact request: %w", err)
		}
		if _, err := s.jobs.InsertTx(ctx, tx, contact.ConfirmEmailArgs{RequestID: id}, nil); err != nil {
			return fmt.Errorf("queue confirmation email: %w", err)
		}
		return nil
	})
}

// Confirm confirms the request behind a link's token, once and before it
// expires. False for any token that doesn't work.
func (s *Service) Confirm(ctx context.Context, token string) (bool, error) {
	hash, ok := contact.TokenHash(token)
	if !ok {
		return false, nil
	}
	return tenantstore.New(s.pool).ConfirmContactRequest(ctx, hash)
}
