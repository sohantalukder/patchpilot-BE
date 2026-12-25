package tenancy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/signing"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Step is one signed (or to-be-signed) deployment document of a deployment.
type Step struct {
	ID            uuid.UUID
	Generation    int64
	Action        string // activate or withdraw
	BasisPoints   int
	Status        string // prepared or published
	Payload       []byte
	PayloadSHA256 string
	ExpiresAt     time.Time
	Envelope      []byte
	RootVersion   int64
	SignerKeyIDs  []string
	PublishedAt   *time.Time
	CreatedAt     time.Time
}

// PrepareStep builds the next deployment document for a deployment, to be
// signed by a deployment key: activate at basisPoints (at most the approved
// maximum) or withdraw. It replaces any other prepared step on the target.
func (s *Service) PrepareStep(ctx context.Context, a Actor, orgID, appID, deploymentID uuid.UUID, action string, basisPoints int) (Step, error) {
	switch {
	case action == signing.ActionWithdraw:
		basisPoints = 10000
	case action != signing.ActionActivate:
		return Step{}, fmt.Errorf("%w: action must be activate or withdraw", ErrInvalidArgument)
	case basisPoints < 1 || basisPoints > 10000:
		return Step{}, fmt.Errorf("%w: a rollout is 1 to 10000 basis points", ErrInvalidArgument)
	}
	var out Step
	err := s.as(ctx, a, orgID, needDeploymentsManage, "deployment.step", func(q *tenantstore.Queries, m member) error {
		d, tk, target, err := lockForStep(ctx, q, orgID, appID, deploymentID)
		if err != nil {
			return err
		}
		if err := stepAllowed(d, action, basisPoints); err != nil {
			return err
		}
		if target.Generation >= math.MaxInt64-1 {
			return fmt.Errorf("%w: this target has used every generation number", ErrConflict)
		}
		now := time.Now().UTC().Truncate(time.Second)
		payload, err := buildStep(ctx, q, orgID, appID, d, now, target.Generation+1, action, basisPoints)
		if err != nil {
			return err
		}
		if err := q.DiscardPreparedSteps(ctx, tenantstore.DiscardPreparedStepsParams(tk.ensure())); err != nil {
			return fmt.Errorf("discard prepared steps: %w", err)
		}
		sum := sha256.Sum256(payload)
		row, err := q.InsertStep(ctx, tenantstore.InsertStepParams{
			OrgID: orgID, AppID: appID, DeploymentID: d.ID, Platform: d.Platform, RuntimeID: tk.runtime, SchemaID: tk.schema, ChannelID: tk.channel,
			Generation: target.Generation + 1, Action: action, BasisPoints: int32(basisPoints), Payload: payload,
			PayloadSha256: hex.EncodeToString(sum[:]), ExpiresAt: timestamptz(now.Add(StepValidity)),
			CreatedByType: m.actorTypeOrIdentity(), CreatedBy: m.identityID,
		})
		if err != nil {
			return fmt.Errorf("insert step: %w", err)
		}
		out = stepOf(row)
		return audit(ctx, q, m, "deployment.step", "success", "deployment", d.ID)
	})
	return out, err
}

// PublishStep accepts the deployment key's signature over a prepared step and
// publishes it: the signature verifies against the latest root's deployment
// role and channel scope, the payload is exactly the prepared one, and its
// generation is still the target's next. Refused signatures are audited.
func (s *Service) PublishStep(ctx context.Context, a Actor, orgID, appID, deploymentID, stepID uuid.UUID, envelope []byte) (Step, error) {
	if err := refusePrivateKeys(envelope); err != nil {
		return Step{}, err
	}
	// Both step types have the same 16 KiB limit.
	env, err := signing.ParseEnvelope(envelope, max(signing.MaxDeploymentEnvelope, signing.MaxDataDeployEnvelope))
	if err != nil {
		return Step{}, invalidSignature(err)
	}
	var out Step
	err = s.as(ctx, a, orgID, needDeploymentsManage, "deployment.publish", func(q *tenantstore.Queries, m member) error {
		d, tk, target, err := lockForStep(ctx, q, orgID, appID, deploymentID)
		if err != nil {
			return err
		}
		st, err := q.LockStep(ctx, tenantstore.LockStepParams{OrgID: orgID, DeploymentID: deploymentID, ID: stepID})
		if err != nil {
			return notFound(err, "lock step")
		}
		if st.Status != "prepared" {
			return fmt.Errorf("%w: this step is %s; prepare a new one", ErrConflict, st.Status)
		}
		if err := stepAllowed(d, st.Action, int(st.BasisPoints)); err != nil {
			return err
		}
		root, rootRow, err := latestRoot(ctx, q, orgID, appID)
		if err != nil {
			return err
		}
		if err := verifyStep(root, env, d.Track); err != nil {
			return invalidSignature(err)
		}
		if payload, _ := env.PayloadBytes(); !bytes.Equal(payload, st.Payload) {
			return invalidSignature(fmt.Errorf("%w: the signed payload is not this step's document", signing.ErrDigest))
		}
		if st.Generation != target.Generation+1 {
			return fmt.Errorf("%w: another step was published first; prepare a new one", ErrConflict)
		}
		var signers []string
		for _, sig := range env.Signatures {
			if slices.Contains(root.Roles.Deployment.KeyIDs, sig.KeyID) {
				signers = append(signers, sig.KeyID)
			}
		}
		if n, err := q.PublishStep(ctx, tenantstore.PublishStepParams{OrgID: orgID, ID: stepID, Envelope: envelope,
			RootVersion: pgtype.Int8{Int64: rootRow.Version, Valid: true}, SignerKeyids: signers}); err != nil || n != 1 {
			return fmt.Errorf("publish step (%d rows): %w", n, err)
		}
		active := uuid.NullUUID{UUID: d.ID, Valid: true}
		if st.Action == signing.ActionWithdraw {
			active = uuid.NullUUID{}
		}
		adv := tenantstore.AdvanceTargetParams{OrgID: orgID, AppID: appID, Platform: d.Platform, RuntimeID: tk.runtime, SchemaID: tk.schema,
			ChannelID: tk.channel, Generation: st.Generation, ActiveDeploymentID: active}
		if n, err := q.AdvanceTarget(ctx, adv); err != nil || n != 1 {
			return fmt.Errorf("advance target (%d rows): %w", n, err)
		}
		if err := moveStates(ctx, q, orgID, d, target.ActiveDeploymentID, st.Action); err != nil {
			return err
		}
		if err := audit(ctx, q, m, "deployment.publish", "success", "deployment", d.ID); err != nil {
			return err
		}
		published, err := q.LatestPublishedStep(ctx, tenantstore.LatestPublishedStepParams{OrgID: orgID, DeploymentID: d.ID})
		out = stepOf(published)
		return err
	})
	if errors.Is(err, ErrInvalidArgument) {
		return out, errors.Join(err, s.auditFailure(ctx, a, orgID, "deployment.publish", "deployment", deploymentID))
	}
	return out, err
}

// buildStep builds the document of a deployment's next step: deployment v1
// for code, datadeploy v1 for data (ADR-0028 §6).
func buildStep(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, d Deployment, now time.Time, generation int64, action string, basisPoints int) ([]byte, error) {
	notBefore, expires := now.Format("2006-01-02T15:04:05Z"), now.Add(StepValidity).Format("2006-01-02T15:04:05Z")
	var payload []byte
	var err error
	if d.Track == "data" {
		content, err := q.GetRevisionPayload(ctx, tenantstore.GetRevisionPayloadParams{OrgID: orgID, AppID: appID, ID: d.RevisionID})
		if err != nil {
			return nil, fmt.Errorf("get data revision: %w", err)
		}
		sum := sha256.Sum256(content)
		payload, err = signing.BuildDataDeployment(signing.DataDeployment{
			DeploymentVersion: 1, DeploymentID: d.ID.String(), AppID: appID.String(), Platform: d.Platform, Schema: d.Schema,
			Channel: d.Channel, Generation: generation, Action: action, RevisionID: d.RevisionID.String(),
			ContentDigest: hex.EncodeToString(sum[:]), RolloutBasisPoints: basisPoints, RolloutSeed: d.RolloutSeed,
			NotBefore: notBefore, ExpiresAt: expires, PolicyVersion: PolicyVersion, ApprovalDigest: d.ApprovalDigest,
		})
		if err != nil {
			return nil, fmt.Errorf("build data deployment document: %w", err)
		}
		return payload, nil
	}
	upd, err := q.GetUpdateForDeployment(ctx, tenantstore.GetUpdateForDeploymentParams{OrgID: orgID, AppID: appID, ID: d.UpdateID})
	if err != nil {
		return nil, fmt.Errorf("get update: %w", err)
	}
	content := sha256.Sum256(upd.Payload)
	payload, err = signing.BuildDeployment(signing.Deployment{
		DeploymentVersion: 1, DeploymentID: d.ID.String(), AppID: appID.String(), Platform: d.Platform, RuntimeID: d.RuntimeID.String(),
		Channel: d.Channel, Generation: generation, Action: action, UpdateID: d.UpdateID.String(),
		ContentDigest: hex.EncodeToString(content[:]), RolloutBasisPoints: basisPoints, RolloutSeed: d.RolloutSeed,
		NotBefore: notBefore, ExpiresAt: expires, PolicyVersion: PolicyVersion, ApprovalDigest: d.ApprovalDigest,
	})
	if err != nil {
		return nil, fmt.Errorf("build deployment document: %w", err)
	}
	return payload, nil
}

// verifyStep checks a step's signature against the root for its track: a
// threshold of deployment keys, the channel scope and the validity window.
func verifyStep(root *signing.Root, env *signing.Envelope, track string) error {
	if track == "data" {
		_, err := signing.VerifyDataDeployment(root, env, time.Now())
		return err
	}
	_, err := signing.VerifyDeployment(root, env, time.Now())
	return err
}

// moveStates applies a published step: an activation makes the deployment
// active (a paused one stays paused) and supersedes the target's previous
// active deployment; a withdrawal ends the deployment.
func moveStates(ctx context.Context, q *tenantstore.Queries, orgID uuid.UUID, d Deployment, previous uuid.NullUUID, action string) error {
	move := func(id uuid.UUID, to string, from ...string) error {
		_, err := q.MoveDeployment(ctx, tenantstore.MoveDeploymentParams{OrgID: orgID, ID: id, ToState: to, FromStates: from})
		return err
	}
	if action == signing.ActionWithdraw {
		return move(d.ID, "withdrawn", "active", "paused")
	}
	if previous.Valid && previous.UUID != d.ID {
		if err := move(previous.UUID, "superseded", "active", "paused"); err != nil {
			return err
		}
	}
	return move(d.ID, "active", "approved")
}

// PauseDeployment stops offering an active deployment to installations that
// don't have it yet. Nothing on devices changes and no document is signed.
func (s *Service) PauseDeployment(ctx context.Context, a Actor, orgID, appID, deploymentID uuid.UUID) (Deployment, error) {
	return s.setRunning(ctx, a, orgID, appID, deploymentID, "deployment.pause", "paused", "active")
}

// ResumeDeployment offers a paused deployment again, if its latest signed
// step and the app's root are still valid.
func (s *Service) ResumeDeployment(ctx context.Context, a Actor, orgID, appID, deploymentID uuid.UUID) (Deployment, error) {
	return s.setRunning(ctx, a, orgID, appID, deploymentID, "deployment.resume", "active", "paused")
}

func (s *Service) setRunning(ctx context.Context, a Actor, orgID, appID, deploymentID uuid.UUID, action, to, from string) (Deployment, error) {
	var out Deployment
	err := s.as(ctx, a, orgID, needDeploymentsManage, action, func(q *tenantstore.Queries, m member) error {
		if _, err := q.LockDeployment(ctx, tenantstore.LockDeploymentParams{OrgID: orgID, AppID: appID, ID: deploymentID}); err != nil {
			return notFound(err, "lock deployment")
		}
		cur, err := q.GetDeployment(ctx, tenantstore.GetDeploymentParams{OrgID: orgID, AppID: appID, ID: deploymentID})
		if err != nil {
			return notFound(err, "get deployment")
		}
		if cur.State != from {
			return fmt.Errorf("%w: this deployment is %s, not %s", ErrConflict, cur.State, from)
		}
		if to == "active" {
			hold, err := openHold(ctx, q, orgID, deploymentID)
			if err != nil {
				return err
			}
			if hold != nil {
				return fmt.Errorf("%w: PatchPilot (%s) is holding this deployment paused: %s. Contact support to release it; you can still withdraw it", ErrConflict, hold.StaffName, hold.Reason)
			}
			st, err := q.LatestPublishedStep(ctx, tenantstore.LatestPublishedStepParams{OrgID: orgID, DeploymentID: deploymentID})
			if err != nil {
				return fmt.Errorf("latest step: %w", err)
			}
			if !time.Now().Before(st.ExpiresAt.Time) {
				return fmt.Errorf("%w: the latest signed step expired; sign a new step before resuming", ErrInvalidArgument)
			}
			root, _, err := latestRoot(ctx, q, orgID, appID)
			if err != nil {
				return err
			}
			if !time.Now().Before(root.Expires()) {
				return fmt.Errorf("%w: the app's trust root expired; upload a new root before resuming", ErrInvalidArgument)
			}
		}
		n, err := q.MoveDeployment(ctx, tenantstore.MoveDeploymentParams{OrgID: orgID, ID: deploymentID, ToState: to, FromStates: []string{from}})
		if err != nil {
			return fmt.Errorf("move deployment: %w", err)
		}
		if n != 1 {
			return fmt.Errorf("%w: this deployment is no longer %s", ErrConflict, from)
		}
		if err := audit(ctx, q, m, action, "success", "deployment", deploymentID); err != nil {
			return err
		}
		out, err = loadDeployment(ctx, q, orgID, appID, deploymentID)
		return err
	})
	return out, err
}

// lockForStep locks the deployment and its target, in that order.
func lockForStep(ctx context.Context, q *tenantstore.Queries, orgID, appID, deploymentID uuid.UUID) (Deployment, targetKey, tenantstore.LockTargetRow, error) {
	if _, err := q.LockDeployment(ctx, tenantstore.LockDeploymentParams{OrgID: orgID, AppID: appID, ID: deploymentID}); err != nil {
		return Deployment{}, targetKey{}, tenantstore.LockTargetRow{}, notFound(err, "lock deployment")
	}
	r, err := q.GetDeployment(ctx, tenantstore.GetDeploymentParams{OrgID: orgID, AppID: appID, ID: deploymentID})
	if err != nil {
		return Deployment{}, targetKey{}, tenantstore.LockTargetRow{}, notFound(err, "get deployment")
	}
	d := deploymentOf(r)
	tk := targetKey{org: orgID, app: appID, platform: r.Platform, runtime: r.RuntimeID, schema: r.SchemaID, channel: r.ChannelID}
	target, err := q.LockTarget(ctx, tk.lock())
	if err != nil {
		return Deployment{}, targetKey{}, tenantstore.LockTargetRow{}, fmt.Errorf("lock target: %w", err)
	}
	return d, tk, target, nil
}

// stepAllowed applies the state machine and the approved envelope.
func stepAllowed(d Deployment, action string, basisPoints int) error {
	switch {
	case action == signing.ActionWithdraw && d.State != "active" && d.State != "paused":
		return fmt.Errorf("%w: only an active or paused deployment can be withdrawn (this one is %s)", ErrConflict, d.State)
	case action == signing.ActionActivate && d.State != "approved" && d.State != "active" && d.State != "paused":
		return fmt.Errorf("%w: this deployment is %s; it can't roll out", ErrConflict, d.State)
	case action == signing.ActionActivate && basisPoints > d.MaxBasisPoints:
		return fmt.Errorf("%w: the approval covers at most %d basis points; request a new deployment to go further", ErrInvalidArgument, d.MaxBasisPoints)
	case d.State == "approved" && d.ApprovalRequired && (d.ApprovalExpiresAt == nil || !time.Now().Before(*d.ApprovalExpiresAt)):
		return fmt.Errorf("%w: the approval expired before the first step was published; request a new deployment", ErrConflict)
	}
	return nil
}

func stepOf(r tenantstore.DeploymentStep) Step {
	st := Step{ID: r.ID, Generation: r.Generation, Action: r.Action, BasisPoints: int(r.BasisPoints), Status: r.Status, Payload: r.Payload,
		PayloadSHA256: r.PayloadSha256, ExpiresAt: r.ExpiresAt.Time, Envelope: r.Envelope, RootVersion: r.RootVersion.Int64,
		SignerKeyIDs: r.SignerKeyids, PublishedAt: optTime(r.PublishedAt), CreatedAt: r.CreatedAt.Time}
	return st
}
