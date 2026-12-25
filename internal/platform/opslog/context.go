package opslog

import (
	"context"
	"sync"

	"github.com/google/uuid"
)

type tagsKey struct{}

// tags is filled in while a request runs: who called and for which organization.
type tags struct {
	mu        sync.Mutex
	actorType string
	actorID   uuid.UUID
	orgID     uuid.UUID
}

// WithTags gives a request a place for SetActor and SetOrg.
func WithTags(ctx context.Context) context.Context {
	return context.WithValue(ctx, tagsKey{}, &tags{})
}

// SetActor records who made the request ("identity", "api_token" or "staff").
func SetActor(ctx context.Context, actorType string, id uuid.UUID) {
	if t, ok := ctx.Value(tagsKey{}).(*tags); ok {
		t.mu.Lock()
		t.actorType, t.actorID = actorType, id
		t.mu.Unlock()
	}
}

// SetOrg records the organization a request acted on.
func SetOrg(ctx context.Context, id uuid.UUID) {
	if t, ok := ctx.Value(tagsKey{}).(*tags); ok {
		t.mu.Lock()
		t.orgID = id
		t.mu.Unlock()
	}
}

func tagsOf(ctx context.Context) (string, uuid.UUID, uuid.UUID) {
	t, ok := ctx.Value(tagsKey{}).(*tags)
	if !ok {
		return "", uuid.Nil, uuid.Nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.actorType, t.actorID, t.orgID
}

// Tags returns what SetActor and SetOrg recorded for the request.
func Tags(ctx context.Context) (actorType string, actorID, orgID uuid.UUID) { return tagsOf(ctx) }
