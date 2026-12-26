package tenancy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/storerelease"
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// StoreActionTTL is how long a store action request may wait for its
// approval and then be used.
const StoreActionTTL = 7 * 24 * time.Hour

// Answers to a production check from the CLI.
const (
	// StoreActionAllowed: go ahead, no approval is needed.
	StoreActionAllowed = "allowed"
	// StoreActionApprovalRequired: a request was created; wait for a second member to approve it.
	StoreActionApprovalRequired = "approval_required"
)

// StoreAction is a production store change that needs, or had, a second
// member's approval, or a change the worker runs with a saved key.
type StoreAction struct {
	ID     uuid.UUID
	Action storerelease.Action
	// Request is the canonical action the digest covers, byte for byte.
	Request          []byte
	Digest           string
	Production       bool
	ApprovalRequired bool
	// Runner is cli (the customer's CLI runs it) or worker (the saved key).
	Runner string
	// State is awaiting_approval, approved, rejected, executing, succeeded,
	// failed, or expired (awaiting or approved past ExpiresAt).
	State               string
	RequestedBy         string // identity or api_token
	RequestedByIdentity uuid.UUID
	DecidedBy           *uuid.UUID
	DecidedAt           *time.Time
	ExpiresAt           time.Time
	Result              string
	StartedAt           *time.Time
	FinishedAt          *time.Time
	CreatedAt           time.Time
}

// CheckStoreAction answers the CLI before a store change. Outside production,
// or with the platform's approval rule off, it is allowed. Otherwise it
// creates an approval request the CLI waits on, then claims once approved.
// PatchPilot can't enforce this in CLI-only mode (ADR-0031 §3).
func (s *Service) CheckStoreAction(ctx context.Context, a Actor, orgID, appID uuid.UUID, act storerelease.Action) (string, *StoreAction, error) {
	act, err := stamp(a, orgID, appID, act)
	if err != nil {
		return "", nil, err
	}
	answer := StoreActionAllowed
	var out *StoreAction
	err = s.as(ctx, a, orgID, needStoreManage, "store_action.request", func(q *tenantstore.Queries, m member) error {
		if err := appHasPlatform(ctx, q, orgID, appID, act.Platform); err != nil {
			return err
		}
		required, err := productionApproval(ctx, q, orgID, appID, act.Platform)
		if err != nil || !required || !act.Production() {
			return err
		}
		answer = StoreActionApprovalRequired
		x, err := insertStoreAction(ctx, q, m, personOf(a), act, "cli", true)
		if err != nil {
			return err
		}
		out = &x
		return audit(ctx, q, m, "store_action.request", "success", "store_action", x.ID)
	})
	return answer, out, err
}

// QueueStoreAction asks the worker to run a store change with the
// platform's saved key. A production change waits for a second member's
// approval while the platform's rule is on; anything else runs now.
func (s *Service) QueueStoreAction(ctx context.Context, identityID, orgID, appID uuid.UUID, act storerelease.Action) (StoreAction, error) {
	if s.storeKeys == nil {
		return StoreAction{}, ErrStoreKeysOff
	}
	a := IdentityActor(identityID)
	act, err := stamp(a, orgID, appID, act)
	if err != nil {
		return StoreAction{}, err
	}
	var out StoreAction
	err = s.withMember(ctx, identityID, orgID, authz.StoreManage, "store_action.queue", func(q *tenantstore.Queries, m member) error {
		if _, err := keyedConnection(ctx, q, orgID, appID, act.Platform); err != nil {
			return err
		}
		required, err := productionApproval(ctx, q, orgID, appID, act.Platform)
		if err != nil {
			return err
		}
		out, err = insertStoreAction(ctx, q, m, identityID, act, "worker", required && act.Production())
		if err != nil {
			return err
		}
		if out.State == "approved" {
			if err := s.insertJob(ctx, q, storerelease.ExecuteArgs{OrgID: orgID, ActionID: out.ID}, nil); err != nil {
				return err
			}
		}
		return audit(ctx, q, m, "store_action.queue", "success", "store_action", out.ID)
	})
	return out, err
}

// DecideStoreAction approves or rejects a store action request, with the
// deployment approval rules: a signed-in member with store.approve, not the
// requester, who signed in within StepUpWindow and names the exact digest.
// An approved worker action is queued at once.
func (s *Service) DecideStoreAction(ctx context.Context, identityID uuid.UUID, authTime time.Time, orgID, appID, actionID uuid.UUID, digest string, approve bool) (StoreAction, error) {
	action := "store_action.reject"
	if approve {
		action = "store_action.approve"
	}
	var out StoreAction
	err := s.withMember(ctx, identityID, orgID, authz.StoreApprove, action, func(q *tenantstore.Queries, m member) error {
		if authTime.IsZero() || time.Since(authTime) > StepUpWindow {
			return ErrStepUpRequired
		}
		x, err := lockStoreAction(ctx, q, orgID, appID, actionID)
		if err != nil {
			return err
		}
		switch {
		case x.State != "awaiting_approval":
			return fmt.Errorf("%w: this request is %s, not awaiting approval", ErrConflict, x.State)
		case digest != x.Digest:
			return fmt.Errorf("%w: the approval digest doesn't match this request; reload it and review again", ErrInvalidArgument)
		case x.RequestedByIdentity == identityID:
			return fmt.Errorf("%w: you requested this store action, so someone else must decide it", ErrPermissionDenied)
		}
		state := "rejected"
		if approve {
			state = "approved"
		}
		if n, err := q.DecideStoreAction(ctx, tenantstore.DecideStoreActionParams{OrgID: orgID, ID: actionID, State: state,
			DecidedBy: uuid.NullUUID{UUID: identityID, Valid: true}}); err != nil || n != 1 {
			return fmt.Errorf("decide store action (%d rows): %w", n, err)
		}
		if approve && x.Runner == "worker" {
			if err := s.insertJob(ctx, q, storerelease.ExecuteArgs{OrgID: orgID, ActionID: actionID}, nil); err != nil {
				return err
			}
		}
		if err := audit(ctx, q, m, action, "success", "store_action", actionID); err != nil {
			return err
		}
		out, err = loadStoreAction(ctx, q, orgID, appID, actionID)
		return err
	})
	if errors.Is(err, ErrStepUpRequired) {
		return out, errors.Join(err, s.auditDenied(ctx, member{identityID: identityID, orgID: orgID}, action))
	}
	return out, err
}

// ClaimStoreAction is the CLI using an approved request, once: it must name
// the request's digest, and the request moves to executing. The CLI runs
// exactly the returned action, then reports with FinishStoreAction.
func (s *Service) ClaimStoreAction(ctx context.Context, a Actor, orgID, appID, actionID uuid.UUID, digest string) (StoreAction, error) {
	var out StoreAction
	err := s.as(ctx, a, orgID, needStoreManage, "store_action.claim", func(q *tenantstore.Queries, m member) error {
		x, err := lockStoreAction(ctx, q, orgID, appID, actionID)
		if err != nil {
			return err
		}
		switch {
		case x.Runner != "cli":
			return fmt.Errorf("%w: PatchPilot runs this action with the saved key", ErrConflict)
		case digest != x.Digest:
			return fmt.Errorf("%w: the digest doesn't match this request", ErrInvalidArgument)
		case x.State == "awaiting_approval":
			return fmt.Errorf("%w: this request is still waiting for approval", ErrConflict)
		case x.State != "approved":
			return fmt.Errorf("%w: this request is %s and can't be used", ErrConflict, x.State)
		}
		if n, err := q.ClaimStoreAction(ctx, tenantstore.ClaimStoreActionParams{OrgID: orgID, ID: actionID}); err != nil || n != 1 {
			return errors.Join(fmt.Errorf("%w: this request can't be used", ErrConflict), err)
		}
		if err := audit(ctx, q, m, "store_action.claim", "success", "store_action", actionID); err != nil {
			return err
		}
		out, err = loadStoreAction(ctx, q, orgID, appID, actionID)
		return err
	})
	return out, err
}

// FinishStoreAction records how a claimed request went in the store. The
// message is kept, clipped to 300 characters, for the team to read.
func (s *Service) FinishStoreAction(ctx context.Context, a Actor, orgID, appID, actionID uuid.UUID, succeeded bool, message string) (StoreAction, error) {
	state := "failed"
	if succeeded {
		state = "succeeded"
	}
	var out StoreAction
	err := s.as(ctx, a, orgID, needStoreManage, "store_action.finish", func(q *tenantstore.Queries, m member) error {
		if _, err := lockStoreAction(ctx, q, orgID, appID, actionID); err != nil {
			return err
		}
		n, err := q.FinishStoreAction(ctx, tenantstore.FinishStoreActionParams{OrgID: orgID, ID: actionID, State: state, Result: optText(cleanResult(message))})
		if err != nil {
			return fmt.Errorf("finish store action: %w", err)
		}
		if n != 1 {
			return fmt.Errorf("%w: only a claimed request can be finished", ErrConflict)
		}
		if err := audit(ctx, q, m, "store_action.finish", "success", "store_action", actionID); err != nil {
			return err
		}
		out, err = loadStoreAction(ctx, q, orgID, appID, actionID)
		return err
	})
	return out, err
}

// GetStoreAction returns one store action request.
func (s *Service) GetStoreAction(ctx context.Context, a Actor, orgID, appID, actionID uuid.UUID) (StoreAction, error) {
	var out StoreAction
	err := s.as(ctx, a, orgID, needStoreRead, "store_action.get", func(q *tenantstore.Queries, _ member) error {
		var err error
		out, err = loadStoreAction(ctx, q, orgID, appID, actionID)
		return err
	})
	return out, err
}

// ListStoreActions lists one page of an app's store action requests, newest
// first, and the token for the next page ("" at the end).
func (s *Service) ListStoreActions(ctx context.Context, a Actor, orgID, appID uuid.UUID, p paging.Request) ([]StoreAction, string, error) {
	bt, bid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []StoreAction
	var next string
	err = s.as(ctx, a, orgID, needStoreRead, "store_action.list", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListStoreActions(ctx, tenantstore.ListStoreActionsParams{OrgID: orgID, AppID: appID, BeforeTime: bt, BeforeID: bid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list store actions: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListStoreActionsRow) string { return paging.TimeToken(r.CreatedAt.Time, r.ID) })
		for _, r := range rows {
			out = append(out, storeActionOf(tenantstore.GetStoreActionRow(r)))
		}
		return nil
	})
	return out, next, err
}

// stamp binds an action to its app and requester and checks it.
func stamp(a Actor, orgID, appID uuid.UUID, act storerelease.Action) (storerelease.Action, error) {
	act.Version, act.OrgID, act.AppID = 1, orgID.String(), appID.String()
	act.RequestedBy, act.RequestedAt = personOf(a).String(), time.Now().UTC().Format(time.RFC3339)
	if err := act.Validate(); err != nil {
		return act, fmt.Errorf("%w: %w", ErrInvalidArgument, err)
	}
	return act, nil
}

func insertStoreAction(ctx context.Context, q *tenantstore.Queries, m member, person uuid.UUID, act storerelease.Action, runner string, approval bool) (StoreAction, error) {
	req, digest, err := act.Canonical()
	if err != nil {
		return StoreAction{}, err
	}
	state := "approved"
	if approval {
		state = "awaiting_approval"
	}
	id, err := q.InsertStoreAction(ctx, tenantstore.InsertStoreActionParams{OrgID: m.orgID, AppID: uuid.MustParse(act.AppID), Platform: act.Platform,
		Op: act.Op, Request: req, Digest: digest, Production: act.Production(), ApprovalRequired: approval, Runner: runner, State: state,
		RequestedByType: m.actorTypeOrIdentity(), RequestedBy: m.identityID, RequestedByIdentity: person, ExpiresAt: timestamptz(time.Now().Add(StoreActionTTL))})
	if err != nil {
		return StoreAction{}, fmt.Errorf("insert store action: %w", err)
	}
	return loadStoreAction(ctx, q, m.orgID, uuid.MustParse(act.AppID), id)
}

func lockStoreAction(ctx context.Context, q *tenantstore.Queries, orgID, appID, id uuid.UUID) (StoreAction, error) {
	if _, err := q.LockStoreAction(ctx, tenantstore.LockStoreActionParams{OrgID: orgID, AppID: appID, ID: id}); err != nil {
		return StoreAction{}, notFound(err, "lock store action")
	}
	return loadStoreAction(ctx, q, orgID, appID, id)
}

func loadStoreAction(ctx context.Context, q *tenantstore.Queries, orgID, appID, id uuid.UUID) (StoreAction, error) {
	r, err := q.GetStoreAction(ctx, tenantstore.GetStoreActionParams{OrgID: orgID, AppID: appID, ID: id})
	if err != nil {
		return StoreAction{}, notFound(err, "get store action")
	}
	return storeActionOf(r), nil
}

func storeActionOf(r tenantstore.GetStoreActionRow) StoreAction {
	x := StoreAction{ID: r.ID, Request: r.Request, Digest: r.Digest, Production: r.Production, ApprovalRequired: r.ApprovalRequired,
		Runner: r.Runner, State: r.State, RequestedBy: r.RequestedByType, RequestedByIdentity: r.RequestedByIdentity,
		DecidedAt: optTime(r.DecidedAt), ExpiresAt: r.ExpiresAt.Time, Result: r.Result.String, StartedAt: optTime(r.StartedAt),
		FinishedAt: optTime(r.FinishedAt), CreatedAt: r.CreatedAt.Time}
	// Stored actions were validated when created; a parse failure leaves Action empty rather than hiding the row.
	x.Action, _ = storerelease.ParseAction(r.Request)
	if r.DecidedBy.Valid {
		x.DecidedBy = &r.DecidedBy.UUID
	}
	if (x.State == "awaiting_approval" || x.State == "approved") && time.Now().After(x.ExpiresAt) {
		x.State = "expired"
	}
	return x
}

// cleanResult keeps a printable, single-paragraph message of at most 300
// characters, with anything secret-shaped masked.
func cleanResult(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(opslog.Mask(s), ""))
	if r := []rune(strings.TrimSpace(s)); len(r) > 300 {
		return string(r[:300])
	}
	return strings.TrimSpace(s)
}
