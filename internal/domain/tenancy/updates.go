package tenancy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/artifacts"
	"github.com/sohantalukder/patchpilot/internal/fingerprint"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/signing"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// NewUpdate is what a draft asks for: a target runtime and the files at their paths.
type NewUpdate struct {
	Platform       string
	RuntimeID      uuid.UUID
	Format         string
	DataSchemaFrom int
	DataSchemaTo   int
	Files          []UpdateFile
}

// UpdateFile places a verified artifact at a path of the update.
type UpdateFile struct {
	Path       string
	ArtifactID uuid.UUID
}

// Update is a drafted or signed update (ADR-0014).
type Update struct {
	ID uuid.UUID
	// Number counts the app's updates per platform from 1; people see "Update #12", never the ID.
	Number        int
	Platform      string
	RuntimeID     uuid.UUID
	Format        string
	Status        string // draft or signed
	Payload       []byte // the manifest bytes that are (or get) signed
	PayloadSHA256 string
	ArtifactCount int
	Envelope      []byte
	RootVersion   int64
	SignerKeyIDs  []string
	SignedAt      *time.Time
	CreatedBy     string
	CreatedAt     time.Time
	Files         []UpdateArtifact // only from GetUpdate and drafts
}

// UpdateArtifact is one file of an update with its artifact's current state.
type UpdateArtifact struct {
	Path       string
	ArtifactID uuid.UUID
	Kind       artifacts.Kind
	SHA256     string
	SizeBytes  int64
	Status     string
}

var needUpdatesWrite = need{scope: ScopeUpdatesWrite}

// DraftUpdate checks a new update and, unless dryRun, stores it as a draft
// with its server-built manifest. A dry run only reports problems.
func (s *Service) DraftUpdate(ctx context.Context, a Actor, orgID, appID uuid.UUID, in NewUpdate, dryRun bool) (Update, error) {
	if in.Format != signing.FormatRNHermesV1 {
		return Update{}, fmt.Errorf("%w: format must be %s", ErrInvalidArgument, signing.FormatRNHermesV1)
	}
	if in.Platform != fingerprint.Android && in.Platform != fingerprint.IOS {
		return Update{}, fmt.Errorf("%w: platform must be android or ios", ErrInvalidArgument)
	}
	if n := len(in.Files); n < 1 || n > signing.MaxArtifacts {
		return Update{}, fmt.Errorf("%w: an update has 1 to %d files", ErrInvalidArgument, signing.MaxArtifacts)
	}
	action := "update.draft"
	if dryRun {
		action = "update.validate"
	}
	var out Update
	err := s.as(ctx, a, orgID, needUpdatesWrite, action, func(q *tenantstore.Queries, m member) error {
		if err := requireReactNative(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := checkRuntime(ctx, q, orgID, appID, in.Platform, in.RuntimeID); err != nil {
			return err
		}
		files, entry, err := resolveFiles(ctx, q, orgID, appID, in.Files)
		if err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		man := signing.Manifest{
			ManifestVersion: 1, AppID: appID.String(), Platform: in.Platform, RuntimeID: in.RuntimeID.String(), UpdateID: id.String(),
			Format: in.Format, Entry: entry, DataSchema: signing.DataSchema{From: in.DataSchemaFrom, To: in.DataSchemaTo},
			CreatedAt: time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		}
		for _, f := range files {
			man.Artifacts = append(man.Artifacts, signing.Artifact{Path: f.Path, SHA256: f.SHA256, SizeBytes: f.SizeBytes})
		}
		payload, err := signing.BuildManifest(man)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidArgument, err)
		}
		sum := sha256.Sum256(payload)
		out = Update{ID: id, Platform: in.Platform, RuntimeID: in.RuntimeID, Format: in.Format, Status: "draft", Payload: payload,
			PayloadSHA256: hex.EncodeToString(sum[:]), ArtifactCount: len(files), CreatedBy: m.actorTypeOrIdentity(), CreatedAt: time.Now(), Files: files}
		if dryRun {
			return nil
		}
		if err := q.LockAppUpdates(ctx, appID); err != nil {
			return fmt.Errorf("lock app updates: %w", err)
		}
		created, err := q.InsertUpdate(ctx, tenantstore.InsertUpdateParams{
			ID: id, OrgID: orgID, AppID: appID, Platform: in.Platform, RuntimeID: in.RuntimeID, Format: in.Format,
			Payload: payload, PayloadSha256: out.PayloadSHA256, ArtifactCount: int32(len(files)),
			CreatedByType: m.actorTypeOrIdentity(), CreatedBy: m.identityID,
		})
		if err != nil {
			return fmt.Errorf("insert update: %w", err)
		}
		out.CreatedAt, out.Number = created.CreatedAt.Time, int(created.Number)
		p := tenantstore.InsertUpdateArtifactsParams{OrgID: orgID, AppID: appID, UpdateID: id}
		for _, f := range files {
			p.Paths, p.ArtifactIds = append(p.Paths, f.Path), append(p.ArtifactIds, f.ArtifactID)
		}
		if err := q.InsertUpdateArtifacts(ctx, p); err != nil {
			return fmt.Errorf("insert update artifacts: %w", err)
		}
		return audit(ctx, q, m, "update.draft", "success", "update", id)
	})
	return out, err
}

// checkRuntime requires a runtime of this app and platform whose recorded
// inputs are still on the supported line (fingerprint.Inputs.Validate).
func checkRuntime(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, platform string, runtimeID uuid.UUID) error {
	row, err := q.GetRuntimeInputs(ctx, tenantstore.GetRuntimeInputsParams{OrgID: orgID, AppID: appID, Platform: platform, ID: runtimeID})
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: runtime %s is not a %s runtime of this app", ErrInvalidArgument, runtimeID, platform)
	}
	if err != nil {
		return fmt.Errorf("get runtime: %w", err)
	}
	var in fingerprint.Inputs
	if err := json.Unmarshal(row.Inputs, &in); err != nil {
		return fmt.Errorf("runtime inputs: %w", err)
	}
	if err := in.Validate(); err != nil {
		return fmt.Errorf("%w: runtime %s is no longer supported: %v", ErrInvalidArgument, runtimeID, err)
	}
	return nil
}

// resolveFiles loads the artifacts, requires each to be verified and of this
// app, and requires exactly one Hermes bundle, which becomes the entry.
func resolveFiles(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, in []UpdateFile) ([]UpdateArtifact, string, error) {
	ids := make([]uuid.UUID, 0, len(in))
	for _, f := range in {
		ids = append(ids, f.ArtifactID)
	}
	rows, err := q.ListArtifactsByID(ctx, tenantstore.ListArtifactsByIDParams{OrgID: orgID, AppID: appID, Ids: ids})
	if err != nil {
		return nil, "", fmt.Errorf("list artifacts: %w", err)
	}
	byID := map[uuid.UUID]tenantstore.ListArtifactsByIDRow{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	var out []UpdateArtifact
	var entries []string
	for _, f := range in {
		r, ok := byID[f.ArtifactID]
		if !ok {
			return nil, "", fmt.Errorf("%w: artifact %s is not an artifact of this app", ErrInvalidArgument, f.ArtifactID)
		}
		if r.Status != "verified" {
			return nil, "", fmt.Errorf("%w: artifact %s is %s, not verified", ErrInvalidArgument, f.ArtifactID, r.Status)
		}
		if artifacts.Kind(r.Kind) == artifacts.HermesBundle {
			entries = append(entries, f.Path)
		}
		out = append(out, UpdateArtifact{Path: f.Path, ArtifactID: r.ID, Kind: artifacts.Kind(r.Kind), SHA256: r.Sha256, SizeBytes: r.SizeBytes, Status: r.Status})
	}
	if len(entries) != 1 {
		return nil, "", fmt.Errorf("%w: an update has exactly one hermes_bundle (found %d)", ErrInvalidArgument, len(entries))
	}
	slices.SortFunc(out, func(a, b UpdateArtifact) int { return bytes.Compare([]byte(a.Path), []byte(b.Path)) })
	return out, entries[0], nil
}

// SignUpdate accepts a customer's DSSE signature over a draft's exact
// manifest bytes, verified against the app's latest root. Refused
// signatures are audited.
func (s *Service) SignUpdate(ctx context.Context, a Actor, orgID, appID, updateID uuid.UUID, envelope []byte) (Update, error) {
	if err := refusePrivateKeys(envelope); err != nil {
		return Update{}, err
	}
	env, err := signing.ParseEnvelope(envelope, signing.MaxContentEnvelope)
	if err != nil {
		return Update{}, invalidSignature(err)
	}
	var out Update
	err = s.as(ctx, a, orgID, needUpdatesWrite, "update.sign", func(q *tenantstore.Queries, m member) error {
		row, err := q.LockUpdate(ctx, tenantstore.LockUpdateParams{OrgID: orgID, AppID: appID, ID: updateID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get update: %w", err)
		}
		if row.Status == "signed" {
			return fmt.Errorf("%w: this update is already signed", ErrConflict)
		}
		root, rootRow, err := latestRoot(ctx, q, orgID, appID)
		if err != nil {
			return err
		}
		if _, err := signing.VerifyContent(root, env, time.Now()); err != nil {
			return invalidSignature(err)
		}
		if payload, _ := env.PayloadBytes(); !bytes.Equal(payload, row.Payload) {
			return invalidSignature(fmt.Errorf("%w: the signed payload is not this update's manifest", signing.ErrDigest))
		}
		var signers []string
		for _, sig := range env.Signatures {
			if slices.Contains(root.Roles.Content.KeyIDs, sig.KeyID) {
				signers = append(signers, sig.KeyID)
			}
		}
		n, err := q.MarkUpdateSigned(ctx, tenantstore.MarkUpdateSignedParams{
			OrgID: orgID, ID: updateID, Envelope: envelope, RootVersion: pgtype.Int8{Int64: rootRow.Version, Valid: true}, SignerKeyids: signers,
		})
		if err != nil || n != 1 {
			return fmt.Errorf("mark update signed (%d rows): %w", n, err)
		}
		if err := audit(ctx, q, m, "update.sign", "success", "update", updateID); err != nil {
			return err
		}
		out, err = loadUpdate(ctx, q, orgID, appID, updateID)
		return err
	})
	if errors.Is(err, ErrInvalidArgument) {
		return out, errors.Join(err, s.auditFailure(ctx, a, orgID, "update.sign", "update", updateID))
	}
	return out, err
}

// GetUpdate returns one update with its files.
func (s *Service) GetUpdate(ctx context.Context, a Actor, orgID, appID, updateID uuid.UUID) (Update, error) {
	var out Update
	err := s.as(ctx, a, orgID, needAppsRead, "update.get", func(q *tenantstore.Queries, _ member) error {
		var err error
		out, err = loadUpdate(ctx, q, orgID, appID, updateID)
		return err
	})
	return out, err
}

// ListUpdates lists one page of an app's updates, newest first, without files
// or payloads, and the token for the next page ("" at the end).
func (s *Service) ListUpdates(ctx context.Context, a Actor, orgID, appID uuid.UUID, p paging.Request) ([]Update, string, error) {
	bt, bid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []Update
	var next string
	err = s.as(ctx, a, orgID, needAppsRead, "update.list", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListUpdates(ctx, tenantstore.ListUpdatesParams{OrgID: orgID, AppID: appID, BeforeTime: bt, BeforeID: bid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list updates: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListUpdatesRow) string { return paging.TimeToken(r.CreatedAt.Time, r.ID) })
		for _, r := range rows {
			u := Update{ID: r.ID, Number: int(r.Number), Platform: r.Platform, RuntimeID: r.RuntimeID, Format: r.Format, Status: r.Status, PayloadSHA256: r.PayloadSha256,
				ArtifactCount: int(r.ArtifactCount), RootVersion: r.RootVersion.Int64, CreatedBy: r.CreatedByType, CreatedAt: r.CreatedAt.Time}
			if r.SignedAt.Valid {
				u.SignedAt = &r.SignedAt.Time
			}
			out = append(out, u)
		}
		return nil
	})
	return out, next, err
}

func loadUpdate(ctx context.Context, q *tenantstore.Queries, orgID, appID, updateID uuid.UUID) (Update, error) {
	r, err := q.GetUpdate(ctx, tenantstore.GetUpdateParams{OrgID: orgID, AppID: appID, ID: updateID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Update{}, ErrNotFound
	}
	if err != nil {
		return Update{}, fmt.Errorf("get update: %w", err)
	}
	u := Update{ID: r.ID, Number: int(r.Number), Platform: r.Platform, RuntimeID: r.RuntimeID, Format: r.Format, Status: r.Status, Payload: r.Payload,
		PayloadSHA256: r.PayloadSha256, ArtifactCount: int(r.ArtifactCount), Envelope: r.Envelope, RootVersion: r.RootVersion.Int64,
		SignerKeyIDs: r.SignerKeyids, CreatedBy: r.CreatedByType, CreatedAt: r.CreatedAt.Time}
	if r.SignedAt.Valid {
		u.SignedAt = &r.SignedAt.Time
	}
	files, err := q.ListUpdateArtifacts(ctx, tenantstore.ListUpdateArtifactsParams{OrgID: orgID, UpdateID: updateID})
	if err != nil {
		return Update{}, fmt.Errorf("list update artifacts: %w", err)
	}
	for _, f := range files {
		u.Files = append(u.Files, UpdateArtifact{Path: f.Path, ArtifactID: f.ID, Kind: artifacts.Kind(f.Kind), SHA256: f.Sha256, SizeBytes: f.SizeBytes, Status: f.Status})
	}
	return u, nil
}
