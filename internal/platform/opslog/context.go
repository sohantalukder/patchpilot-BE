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
	noBody    bool
	noReqBody bool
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

// OmitResponseBody keeps the request's response body out of the request log
// (its size is still recorded), for responses staff must not read.
func OmitResponseBody(ctx context.Context) {
	if t, ok := ctx.Value(tagsKey{}).(*tags); ok {
		t.mu.Lock()
		t.noBody = true
		t.mu.Unlock()
	}
}

// ResponseBodyOmitted reports whether OmitResponseBody was called for the request.
func ResponseBodyOmitted(ctx context.Context) bool {
	t, ok := ctx.Value(tagsKey{}).(*tags)
	if !ok {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.noBody
}

// OmitRequestBody keeps the request's body out of the request log (its size
// is still recorded), for requests that carry a secret, such as a store key.
func OmitRequestBody(ctx context.Context) {
	if t, ok := ctx.Value(tagsKey{}).(*tags); ok {
		t.mu.Lock()
		t.noReqBody = true
		t.mu.Unlock()
	}
}

// RequestBodyOmitted reports whether OmitRequestBody was called for the request.
func RequestBodyOmitted(ctx context.Context) bool {
	t, ok := ctx.Value(tagsKey{}).(*tags)
	if !ok {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.noReqBody
}
