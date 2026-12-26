package tenancy

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/signing"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Deployment rules (ADR-0015).
const (
	// ApprovalTTL is how long an approval may be used to start publishing.
	ApprovalTTL = 7 * 24 * time.Hour
	// StepValidity is the validity window of each signed step.
	StepValidity = 90 * 24 * time.Hour
	// StepUpWindow is how recent an approver's sign-in must be.
	StepUpWindow = 10 * time.Minute
	// PolicyVersion is the deployment policy in force; it is signed into every step.
	PolicyVersion = 1
)

// ErrStepUpRequired means the caller must sign in again before this action.
var ErrStepUpRequired = errors.New("sign in again to confirm this action (step-up)")

// Deployment puts one signed update on one code target (app, platform,
// runtime, channel), or one signed data revision on one data target (app,
// platform, schema, channel; ADR-0028).
type Deployment struct {
	ID                  uuid.UUID
	Track               string // code or data
	Platform            string
	RuntimeID           uuid.UUID // code only
	Channel             string
	UpdateID            uuid.UUID // code only
	UpdateNumber        int
	RevisionID          uuid.UUID         // data only
	RevisionNumber      int               // data only
	Schema              signing.SchemaRef // data only
	State               string
	MaxBasisPoints      int
	CurrentBasisPoints  int
	LatestGeneration    int64
	RolloutSeed         string
	ApprovalRequired    bool
	ApprovalDigest      string
	ApprovalRequest     []byte
	RequestedBy         string // "identity" or "api_token"
	RequestedByIdentity uuid.UUID
	DecidedBy           *uuid.UUID
	DecidedAt           *time.Time
	ApprovalExpiresAt   *time.Time
	CreatedAt           time.Time
	Guardrail           Guardrail // only from GetDeployment
	Steps               []Step    // only from GetDeployment
	Hold                *Hold     // an open staff incident hold (ADR-0021); only from GetDeployment
}

// Hold is an open staff incident hold: the deployment stays paused until PatchPilot releases it.
type Hold struct {
	StaffName, Reason string
	HeldAt            time.Time
}

// NewDeployment asks to put a signed update, or a signed data revision (by
// number), on a channel, up to a maximum rollout. Exactly one is set.
type NewDeployment struct {
	UpdateID       uuid.UUID
	RevisionNumber int
	Channel        string
	MaxBasisPoints int
}

// approvalRequest is what an approval binds; its canonical JSON is hashed.
type approvalRequest struct {
	Version        int    `json:"version"`
	OrgID          string `json:"orgId"`
	AppID          string `json:"appId"`
	Platform       string `json:"platform"`
	RuntimeID      string `json:"runtimeId"`
	Channel        string `json:"channel"`
	UpdateID       string `json:"updateId"`
	ContentDigest  string `json:"contentDigest"`
	MaxBasisPoints int    `json:"maxBasisPoints"`
	RolloutSeed    string `json:"rolloutSeed"`
	PolicyVersion  int    `json:"policyVersion"`
	RequestedBy    string `json:"requestedBy"`
	RequestedAt    string `json:"requestedAt"`
}

// dataApprovalRequest is what an approval of a data deployment binds.
type dataApprovalRequest struct {
	Version        int               `json:"version"`
	Track          string            `json:"track"`
	OrgID          string            `json:"orgId"`
	AppID          string            `json:"appId"`
	Platform       string            `json:"platform"`
	Schema         signing.SchemaRef `json:"schema"`
	Channel        string            `json:"channel"`
	RevisionID     string            `json:"revisionId"`
	ContentDigest  string            `json:"contentDigest"`
	MaxBasisPoints int               `json:"maxBasisPoints"`
	RolloutSeed    string            `json:"rolloutSeed"`
	PolicyVersion  int               `json:"policyVersion"`
	RequestedBy    string            `json:"requestedBy"`
	RequestedAt    string            `json:"requestedAt"`
}

var (
	needDeploymentsManage  = need{perm: authz.DeploymentsManage, scope: ScopeDeploymentsWrite}
	needDeploymentsApprove = need{perm: authz.DeploymentsApprove} // members only, never tokens
)

// CreateDeployment requests that a signed update or data revision go to a
// channel. On a protected channel it waits for an approval; otherwise it
// starts approved.
func (s *Service) CreateDeployment(ctx context.Context, a Actor, orgID, appID uuid.UUID, in NewDeployment) (Deployment, error) {
	if in.MaxBasisPoints < 1 || in.MaxBasisPoints > 10000 {
		return Deployment{}, fmt.Errorf("%w: the maximum rollout is 1 to 10000 basis points (0.01%% to 100%%)", ErrInvalidArgument)
	}
	if (in.UpdateID == uuid.Nil) == (in.RevisionNumber == 0) {
		return Deployment{}, fmt.Errorf("%w: deploy either an update or a data revision", ErrInvalidArgument)
	}
	var out Deployment
	err := s.as(ctx, a, orgID, needDeploymentsManage, "deployment.create", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		ch, err := q.GetChannelByName(ctx, tenantstore.GetChannelByNameParams{OrgID: orgID, AppID: appID, Name: in.Channel})
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: this app has no channel %q", ErrInvalidArgument, in.Channel)
		}
		if err != nil {
			return fmt.Errorf("get channel: %w", err)
		}
		seed, err := newSeed()
		if err != nil {
			return err
		}
		person := personOf(a)
		var tk targetKey
		var request any
		p := tenantstore.InsertDeploymentParams{OrgID: orgID, AppID: appID, ChannelID: ch.ID, MaxBasisPoints: int32(in.MaxBasisPoints),
			RolloutSeed: seed, PolicyVersion: PolicyVersion, ApprovalRequired: ch.Protected, RequestedByType: m.actorTypeOrIdentity(),
			RequestedBy: m.identityID, RequestedByIdentity: person}
		requestedAt := time.Now().UTC().Format(time.RFC3339)
		if in.RevisionNumber != 0 {
			rev, err := q.GetRevisionForDeployment(ctx, tenantstore.GetRevisionForDeploymentParams{OrgID: orgID, AppID: appID, Number: int32(in.RevisionNumber)})
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: this app has no data revision #%d", ErrInvalidArgument, in.RevisionNumber)
			}
			if err != nil {
				return fmt.Errorf("get data revision: %w", err)
			}
			if rev.Status != "signed" {
				return fmt.Errorf("%w: revision #%d is not signed yet", ErrInvalidArgument, in.RevisionNumber)
			}
			tk = targetKey{org: orgID, app: appID, platform: rev.Platform, schema: uuid.NullUUID{UUID: rev.SchemaID, Valid: true}, channel: ch.ID}
			sum := sha256.Sum256(rev.Payload)
			request = dataApprovalRequest{Version: 1, Track: "data", OrgID: orgID.String(), AppID: appID.String(), Platform: rev.Platform,
				Schema: signing.SchemaRef{Name: rev.SchemaName, Major: int(rev.SchemaMajor)}, Channel: ch.Name, RevisionID: rev.ID.String(),
				ContentDigest: hex.EncodeToString(sum[:]), MaxBasisPoints: in.MaxBasisPoints, RolloutSeed: seed, PolicyVersion: PolicyVersion,
				RequestedBy: person.String(), RequestedAt: requestedAt}
			p.SchemaID, p.RevisionID = tk.schema, uuid.NullUUID{UUID: rev.ID, Valid: true}
			if err := q.EnsureTarget(ctx, tk.ensure()); err != nil {
				return fmt.Errorf("ensure target: %w", err)
			}
		} else {
			upd, err := q.GetUpdateForDeployment(ctx, tenantstore.GetUpdateForDeploymentParams{OrgID: orgID, AppID: appID, ID: in.UpdateID})
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: update %s is not an update of this app", ErrInvalidArgument, in.UpdateID)
			}
			if err != nil {
				return fmt.Errorf("get update: %w", err)
			}
			if upd.Status != "signed" {
				return fmt.Errorf("%w: update %s is not signed yet", ErrInvalidArgument, in.UpdateID)
			}
			tk = targetKey{org: orgID, app: appID, platform: upd.Platform, runtime: uuid.NullUUID{UUID: upd.RuntimeID, Valid: true}, channel: ch.ID}
			sum := sha256.Sum256(upd.Payload)
			request = approvalRequest{
				Version: 1, OrgID: orgID.String(), AppID: appID.String(), Platform: upd.Platform, RuntimeID: upd.RuntimeID.String(), Channel: ch.Name,
				UpdateID: upd.ID.String(), ContentDigest: hex.EncodeToString(sum[:]), MaxBasisPoints: in.MaxBasisPoints, RolloutSeed: seed,
				PolicyVersion: PolicyVersion, RequestedBy: person.String(), RequestedAt: requestedAt,
			}
			p.RuntimeID, p.UpdateID = tk.runtime, uuid.NullUUID{UUID: upd.ID, Valid: true}
			if err := q.EnsureTarget(ctx, tk.ensure()); err != nil {
				return fmt.Errorf("ensure target: %w", err)
			}
			target, err := q.LockTarget(ctx, tk.lock())
			if err != nil {
				return fmt.Errorf("lock target: %w", err)
			}
			if err := checkSchema(ctx, q, orgID, target.ActiveDeploymentID, upd.Payload); err != nil {
				return err
			}
			// Data deployments are not metered in P10 (ADR-0028 §9).
			if err := allowDeployment(ctx, q, tk, upd.ID); err != nil {
				return err
			}
		}
		req, err := json.Marshal(request)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(req)
		p.Platform, p.ApprovalRequest, p.ApprovalDigest, p.State = tk.platform, req, hex.EncodeToString(digest[:]), "approved"
		if ch.Protected {
			p.State = "awaiting_approval"
		}
		row, err := q.InsertDeployment(ctx, p)
		if err != nil {
			return fmt.Errorf("insert deployment: %w", err)
		}
		if err := audit(ctx, q, m, "deployment.create", "success", "deployment", row.ID); err != nil {
			return err
		}
		out, err = loadDeployment(ctx, q, orgID, appID, row.ID)
		return err
	})
	return out, err
}

// DecideDeployment approves or rejects a deployment on a protected channel.
// Only signed-in members with the approve permission decide; the approver
// must not be the requester, must have signed in within StepUpWindow, and
// must name the exact approval digest they reviewed.
func (s *Service) DecideDeployment(ctx context.Context, identityID uuid.UUID, authTime time.Time, orgID, appID, deploymentID uuid.UUID, digest string, approve bool) (Deployment, error) {
	action := "deployment.reject"
	if approve {
		action = "deployment.approve"
	}
	var out Deployment
	err := s.withMember(ctx, identityID, orgID, needDeploymentsApprove.perm, action, func(q *tenantstore.Queries, m member) error {
		if authTime.IsZero() || time.Since(authTime) > StepUpWindow {
			return ErrStepUpRequired
		}
		if _, err := q.LockDeployment(ctx, tenantstore.LockDeploymentParams{OrgID: orgID, AppID: appID, ID: deploymentID}); err != nil {
			return notFound(err, "lock deployment")
		}
		d, err := loadDeployment(ctx, q, orgID, appID, deploymentID)
		if err != nil {
			return err
		}
		switch {
		case d.State != "awaiting_approval":
			return fmt.Errorf("%w: this deployment is %s, not awaiting approval", ErrConflict, d.State)
		case digest != d.ApprovalDigest:
			return fmt.Errorf("%w: the approval digest doesn't match this request; reload it and review again", ErrInvalidArgument)
		case d.RequestedByIdentity == identityID:
			return fmt.Errorf("%w: you requested this deployment, so someone else must decide it", ErrPermissionDenied)
		}
		p := tenantstore.DecideDeploymentParams{OrgID: orgID, ID: deploymentID, State: "rejected", DecidedBy: uuid.NullUUID{UUID: identityID, Valid: true}}
		if approve {
			p.State, p.ApprovalExpiresAt = "approved", timestamptz(time.Now().Add(ApprovalTTL))
		}
		if n, err := q.DecideDeployment(ctx, p); err != nil || n != 1 {
			return fmt.Errorf("decide deployment (%d rows): %w", n, err)
		}
		if err := audit(ctx, q, m, action, "success", "deployment", deploymentID); err != nil {
			return err
		}
		out, err = loadDeployment(ctx, q, orgID, appID, deploymentID)
		return err
	})
	if errors.Is(err, ErrStepUpRequired) {
		return out, errors.Join(err, s.auditDenied(ctx, member{identityID: identityID, orgID: orgID}, action))
	}
	return out, err
}

// ListDeployments lists one page of an app's deployments, newest first, and the
// token for the next page ("" at the end). CurrentBasisPoints
// is the rollout of the latest published activation.
func (s *Service) ListDeployments(ctx context.Context, a Actor, orgID, appID uuid.UUID, p paging.Request) ([]Deployment, string, error) {
	bt, bid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []Deployment
	var next string
	err = s.as(ctx, a, orgID, needAppsRead, "deployment.list", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListDeployments(ctx, tenantstore.ListDeploymentsParams{OrgID: orgID, AppID: appID, BeforeTime: bt, BeforeID: bid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list deployments: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListDeploymentsRow) string { return paging.TimeToken(r.CreatedAt.Time, r.ID) })
		for _, r := range rows {
			d := Deployment{ID: r.ID, Track: trackOf(r.RevisionID), Platform: r.Platform, RuntimeID: r.RuntimeID.UUID, Channel: r.ChannelName,
				UpdateID: r.UpdateID.UUID, UpdateNumber: int(r.UpdateNumber), RevisionID: r.RevisionID.UUID, RevisionNumber: int(r.RevisionNumber),
				State: r.State, MaxBasisPoints: int(r.MaxBasisPoints), CurrentBasisPoints: int(r.CurrentBasisPoints),
				LatestGeneration: r.LatestGeneration, ApprovalRequired: r.ApprovalRequired, RequestedBy: r.RequestedByType, CreatedAt: r.CreatedAt.Time}
			if d.Track == "data" {
				d.Schema = signing.SchemaRef{Name: r.SchemaName, Major: int(r.SchemaMajor)}
			}
			out = append(out, d)
		}
		return nil
	})
	return out, next, err
}

// GetDeployment returns a deployment with its prepared and published steps.
func (s *Service) GetDeployment(ctx context.Context, a Actor, orgID, appID, deploymentID uuid.UUID) (Deployment, error) {
	var out Deployment
	err := s.as(ctx, a, orgID, needAppsRead, "deployment.get", func(q *tenantstore.Queries, _ member) error {
		var err error
		out, err = loadDeployment(ctx, q, orgID, appID, deploymentID)
		return err
	})
	return out, err
}

// checkSchema requires new content to read the data the active content may
// have written: new.dataSchema.to >= active.dataSchema.to (ADR-0015 §6).
func checkSchema(ctx context.Context, q *tenantstore.Queries, orgID uuid.UUID, active uuid.NullUUID, newPayload []byte) error {
	if !active.Valid {
		return nil
	}
	cur, err := q.ActiveUpdatePayload(ctx, tenantstore.ActiveUpdatePayloadParams{OrgID: orgID, ID: active.UUID})
	if err != nil {
		return fmt.Errorf("active update: %w", err)
	}
	a, err := signing.ParseManifest(cur)
	if err != nil {
		return fmt.Errorf("active manifest: %w", err)
	}
	b, err := signing.ParseManifest(newPayload)
	if err != nil {
		return fmt.Errorf("new manifest: %w", err)
	}
	if b.DataSchema.To < a.DataSchema.To {
		return fmt.Errorf("%w: this update reads data schemas up to %d, but the active update may have written schema %d", ErrInvalidArgument, b.DataSchema.To, a.DataSchema.To)
	}
	return nil
}

func loadDeployment(ctx context.Context, q *tenantstore.Queries, orgID, appID, id uuid.UUID) (Deployment, error) {
	r, err := q.GetDeployment(ctx, tenantstore.GetDeploymentParams{OrgID: orgID, AppID: appID, ID: id})
	if err != nil {
		return Deployment{}, notFound(err, "get deployment")
	}
	d := deploymentOf(r)
	steps, err := q.ListSteps(ctx, tenantstore.ListStepsParams{OrgID: orgID, DeploymentID: id})
	if err != nil {
		return Deployment{}, fmt.Errorf("list steps: %w", err)
	}
	var latestActivation int64
	for _, st := range steps {
		step := stepOf(st)
		if step.Status == "published" && step.Action == signing.ActionActivate && step.Generation > latestActivation {
			latestActivation, d.CurrentBasisPoints = step.Generation, step.BasisPoints
		}
		d.Steps = append(d.Steps, step)
		if step.Status == "published" && step.Generation > d.LatestGeneration {
			d.LatestGeneration = step.Generation
		}
	}
	hold, err := openHold(ctx, q, orgID, id)
	if err != nil {
		return Deployment{}, err
	}
	d.Hold = hold
	return d, nil
}

// deploymentOf maps a deployment row without its steps or hold.
func deploymentOf(r tenantstore.GetDeploymentRow) Deployment {
	d := Deployment{ID: r.ID, Track: trackOf(r.RevisionID), Platform: r.Platform, RuntimeID: r.RuntimeID.UUID, Channel: r.ChannelName,
		UpdateID: r.UpdateID.UUID, UpdateNumber: int(r.UpdateNumber), RevisionID: r.RevisionID.UUID, RevisionNumber: int(r.RevisionNumber),
		State: r.State, MaxBasisPoints: int(r.MaxBasisPoints), RolloutSeed: r.RolloutSeed, ApprovalRequired: r.ApprovalRequired,
		ApprovalDigest: r.ApprovalDigest, ApprovalRequest: r.ApprovalRequest, RequestedBy: r.RequestedByType, RequestedByIdentity: r.RequestedByIdentity,
		CreatedAt: r.CreatedAt.Time, Guardrail: Guardrail{MaxRollbackBP: int(r.GuardrailMaxRollbackBp.Int32), MinStarts: int(r.GuardrailMinStarts)}}
	if d.Track == "data" {
		d.Schema = signing.SchemaRef{Name: r.SchemaName, Major: int(r.SchemaMajor)}
	}
	if r.DecidedBy.Valid {
		d.DecidedBy = &r.DecidedBy.UUID
	}
	d.DecidedAt, d.ApprovalExpiresAt = optTime(r.DecidedAt), optTime(r.ApprovalExpiresAt)
	return d
}

// trackOf is a deployment's track: data when it deploys a revision.
func trackOf(revision uuid.NullUUID) string {
	if revision.Valid {
		return "data"
	}
	return "code"
}

// openHold returns the deployment's open staff hold, or nil.
func openHold(ctx context.Context, q *tenantstore.Queries, orgID, id uuid.UUID) (*Hold, error) {
	h, err := q.OpenHold(ctx, tenantstore.OpenHoldParams{OrgID: orgID, DeploymentID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open hold: %w", err)
	}
	return &Hold{StaffName: h.StaffName, Reason: h.Reason, HeldAt: h.HeldAt.Time}, nil
}

// targetKey names one target: a code target has a runtime, a data target a schema.
type targetKey struct {
	org, app uuid.UUID
	platform string
	runtime  uuid.NullUUID
	schema   uuid.NullUUID
	channel  uuid.UUID
}

func (k targetKey) ensure() tenantstore.EnsureTargetParams {
	return tenantstore.EnsureTargetParams{OrgID: k.org, AppID: k.app, Platform: k.platform, RuntimeID: k.runtime, SchemaID: k.schema, ChannelID: k.channel}
}

func (k targetKey) lock() tenantstore.LockTargetParams {
	return tenantstore.LockTargetParams(k.ensure())
}

// personOf is the member behind an actor: the identity, or a token's creator.
func personOf(a Actor) uuid.UUID {
	if a.token != nil {
		return a.token.CreatedBy
	}
	return a.identityID
}

func newSeed() (string, error) {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func optTime(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}
