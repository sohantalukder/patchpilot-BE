package tenancy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/artifacts"
	"github.com/sohantalukder/patchpilot/internal/domain/dataschema"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/signing"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// NewDataRevision is what a draft asks for: plain JSON config values (keys
// of the schema; missing keys take their defaults), flags in the protocol's
// form, and verified data resources at their paths.
type NewDataRevision struct {
	Platform  string
	Schema    signing.SchemaRef
	Values    []byte // a JSON object, or empty for all defaults
	Flags     []byte // a JSON array of flags, or empty for none
	Resources []DataResourceRef
}

// maxManifestBytes keeps the base64 envelope under the protocol's 1 MiB (migration 00023).
const maxManifestBytes = 768 << 10

// DataResourceRef places a verified data resource at a path of a revision.
type DataResourceRef struct {
	Path       string
	ArtifactID uuid.UUID
}

// DataRevision is a drafted or signed data revision (ADR-0028 §3).
type DataRevision struct {
	ID uuid.UUID
	// Number counts the app's revisions from 1; people see "Revision #3", never the ID.
	Number        int
	Platform      string
	Schema        signing.SchemaRef
	Status        string // draft or signed
	Payload       []byte // the manifest bytes that are (or get) signed; only from Get and drafts
	PayloadSHA256 string
	Envelope      []byte
	RootVersion   int64
	SignerKeyIDs  []string
	SignedAt      *time.Time
	CreatedBy     string
	CreatedAt     time.Time
	Manifest      *signing.DataManifest // the decoded payload; only from Get and drafts
	Screens       []DataScreen          // its ui/*.json screens, checked; only from Get
}

// DraftDataRevision checks a new revision against its schema and the data
// protocol, then stores it as a draft with its server-built manifest.
func (s *Service) DraftDataRevision(ctx context.Context, a Actor, orgID, appID uuid.UUID, in NewDataRevision) (DataRevision, error) {
	if in.Platform != "android" && in.Platform != "ios" {
		return DataRevision{}, fmt.Errorf("%w: platform must be android or ios", ErrInvalidArgument)
	}
	values := map[string]jsontext.Value{}
	if len(bytes.TrimSpace(in.Values)) > 0 {
		if err := json.Unmarshal(in.Values, &values); err != nil || values == nil {
			return DataRevision{}, fmt.Errorf("%w: values must be a JSON object of config keys without repeats: %v", ErrInvalidArgument, err)
		}
	}
	flags := []signing.Flag{}
	if len(bytes.TrimSpace(in.Flags)) > 0 {
		if err := json.Unmarshal(in.Flags, &flags, json.RejectUnknownMembers(true)); err != nil || flags == nil {
			return DataRevision{}, fmt.Errorf("%w: flags must be a JSON array of flags (data protocol v1): %v", ErrInvalidArgument, err)
		}
	}
	if len(in.Resources) > signing.MaxResources {
		return DataRevision{}, fmt.Errorf("%w: a revision has at most %d resources", ErrInvalidArgument, signing.MaxResources)
	}
	var out DataRevision
	err := s.as(ctx, a, orgID, needDataWrite, "data.revision.create", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		schema, err := loadSchema(ctx, q, orgID, appID, in.Schema.Name, in.Schema.Major)
		if errors.Is(err, ErrNotFound) {
			return fmt.Errorf("%w: this app has no schema %s@%d", ErrInvalidArgument, in.Schema.Name, in.Schema.Major)
		}
		if err != nil {
			return err
		}
		config, err := dataschema.Resolve(schema.Keys, values)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidArgument, err)
		}
		resources, err := resolveResources(ctx, q, orgID, appID, in.Resources)
		if err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		payload, err := signing.BuildDataManifest(signing.DataManifest{
			DataVersion: 1, AppID: appID.String(), Platform: in.Platform, RevisionID: id.String(), Schema: in.Schema,
			Config: config, Flags: flags, Resources: resources, CreatedAt: time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		})
		if err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidArgument, err)
		}
		if len(payload) > maxManifestBytes {
			return fmt.Errorf("%w: the manifest is %d bytes; a revision's manifest is at most %d", ErrInvalidArgument, len(payload), maxManifestBytes)
		}
		// The bytes a device will parse must pass the strict parser too.
		man, err := signing.ParseDataManifest(payload)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidArgument, err)
		}
		// A screen a device would refuse is refused here, with the same failure class (ADR-0035).
		screens, err := checkScreens(ctx, q, orgID, appID, man)
		if err != nil {
			return err
		}
		for _, sc := range screens {
			if sc.Failure != "" {
				return fmt.Errorf("%w: %s: %s", ErrInvalidArgument, sc.Path, sc.Failure)
			}
		}
		if err := q.LockAppDataRevisions(ctx, appID); err != nil {
			return fmt.Errorf("lock app data revisions: %w", err)
		}
		sum := sha256.Sum256(payload)
		created, err := q.InsertDataRevision(ctx, tenantstore.InsertDataRevisionParams{
			ID: id, OrgID: orgID, AppID: appID, Platform: in.Platform, SchemaID: schema.ID, Payload: payload,
			PayloadSha256: hex.EncodeToString(sum[:]), CreatedByType: m.actorTypeOrIdentity(), CreatedBy: m.identityID,
		})
		if err != nil {
			return fmt.Errorf("insert data revision: %w", err)
		}
		out = DataRevision{ID: id, Number: int(created.Number), Platform: in.Platform, Schema: in.Schema, Status: "draft", Payload: payload,
			PayloadSHA256: hex.EncodeToString(sum[:]), CreatedBy: m.actorTypeOrIdentity(), CreatedAt: created.CreatedAt.Time, Manifest: man}
		return audit(ctx, q, m, "data.revision.create", "success", "data_revision", id)
	})
	return out, err
}

// resolveResources requires each artifact to be a verified data resource of this app.
func resolveResources(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, in []DataResourceRef) ([]signing.Resource, error) {
	out := []signing.Resource{}
	if len(in) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, 0, len(in))
	for _, r := range in {
		ids = append(ids, r.ArtifactID)
	}
	rows, err := q.ListArtifactsByID(ctx, tenantstore.ListArtifactsByIDParams{OrgID: orgID, AppID: appID, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("list artifacts: %w", err)
	}
	for _, ref := range in {
		i := slices.IndexFunc(rows, func(r tenantstore.ListArtifactsByIDRow) bool { return r.ID == ref.ArtifactID })
		switch {
		case i < 0 || artifacts.Kind(rows[i].Kind) != artifacts.DataResource:
			return nil, fmt.Errorf("%w: %s is not a data resource of this app", ErrInvalidArgument, ref.ArtifactID)
		case rows[i].Status != "verified":
			return nil, fmt.Errorf("%w: resource %s is %s, not verified", ErrInvalidArgument, ref.ArtifactID, rows[i].Status)
		}
		out = append(out, signing.Resource{Artifact: signing.Artifact{Path: ref.Path, SHA256: rows[i].Sha256, SizeBytes: rows[i].SizeBytes},
			ContentType: rows[i].ContentType.String})
	}
	return out, nil
}

// SignDataRevision accepts a customer's DSSE signature over a draft's exact
// manifest bytes, verified against the app's latest root's content keys.
// Refused signatures are audited.
func (s *Service) SignDataRevision(ctx context.Context, a Actor, orgID, appID uuid.UUID, number int, envelope []byte) (DataRevision, error) {
	if err := refusePrivateKeys(envelope); err != nil {
		return DataRevision{}, err
	}
	env, err := signing.ParseEnvelope(envelope, signing.MaxDataEnvelope)
	if err != nil {
		return DataRevision{}, invalidSignature(err)
	}
	var out DataRevision
	var revisionID uuid.UUID
	err = s.as(ctx, a, orgID, needDataWrite, "data.revision.sign", func(q *tenantstore.Queries, m member) error {
		row, err := q.LockDataRevision(ctx, tenantstore.LockDataRevisionParams{OrgID: orgID, AppID: appID, Number: int32(number)})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get data revision: %w", err)
		}
		revisionID = row.ID
		if row.Status == "signed" {
			return fmt.Errorf("%w: this revision is already signed", ErrConflict)
		}
		root, rootRow, err := latestRoot(ctx, q, orgID, appID)
		if err != nil {
			return err
		}
		if _, err := signing.VerifyData(root, env, time.Now()); err != nil {
			return invalidSignature(err)
		}
		if payload, _ := env.PayloadBytes(); !bytes.Equal(payload, row.Payload) {
			return invalidSignature(fmt.Errorf("%w: the signed payload is not this revision's manifest", signing.ErrDigest))
		}
		var signers []string
		for _, sig := range env.Signatures {
			if slices.Contains(root.Roles.Content.KeyIDs, sig.KeyID) {
				signers = append(signers, sig.KeyID)
			}
		}
		n, err := q.MarkDataRevisionSigned(ctx, tenantstore.MarkDataRevisionSignedParams{
			OrgID: orgID, ID: row.ID, Envelope: envelope, RootVersion: pgtype.Int8{Int64: rootRow.Version, Valid: true}, SignerKeyids: signers,
		})
		if err != nil || n != 1 {
			return fmt.Errorf("mark data revision signed (%d rows): %w", n, err)
		}
		if err := audit(ctx, q, m, "data.revision.sign", "success", "data_revision", row.ID); err != nil {
			return err
		}
		out, err = loadRevision(ctx, q, orgID, appID, number)
		return err
	})
	if errors.Is(err, ErrInvalidArgument) {
		return out, errors.Join(err, s.auditFailure(ctx, a, orgID, "data.revision.sign", "data_revision", revisionID))
	}
	return out, err
}

// GetDataRevision returns one revision with its payload and decoded manifest.
func (s *Service) GetDataRevision(ctx context.Context, a Actor, orgID, appID uuid.UUID, number int) (DataRevision, error) {
	var out DataRevision
	err := s.as(ctx, a, orgID, needDataRead, "data.revision.get", func(q *tenantstore.Queries, _ member) error {
		var err error
		if out, err = loadRevision(ctx, q, orgID, appID, number); err != nil || out.Manifest == nil {
			return err
		}
		out.Screens, err = checkScreens(ctx, q, orgID, appID, out.Manifest)
		return err
	})
	return out, err
}

// ListDataRevisions lists one page of an app's revisions, highest number
// first, without payloads, and the token for the next page ("" at the end).
func (s *Service) ListDataRevisions(ctx context.Context, a Actor, orgID, appID uuid.UUID, p paging.Request) ([]DataRevision, string, error) {
	bn, err := paging.IntArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []DataRevision
	var next string
	err = s.as(ctx, a, orgID, needDataRead, "data.revision.list", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListDataRevisions(ctx, tenantstore.ListDataRevisionsParams{OrgID: orgID, AppID: appID, BeforeNumber: bn, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list data revisions: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListDataRevisionsRow) string { return paging.IntToken(int64(r.Number)) })
		for _, r := range rows {
			out = append(out, DataRevision{ID: r.ID, Number: int(r.Number), Platform: r.Platform, Schema: signing.SchemaRef{Name: r.SchemaName, Major: int(r.SchemaMajor)},
				Status: r.Status, PayloadSHA256: r.PayloadSha256, RootVersion: r.RootVersion.Int64, SignedAt: optTime(r.SignedAt),
				CreatedBy: r.CreatedByType, CreatedAt: r.CreatedAt.Time})
		}
		return nil
	})
	return out, next, err
}

func loadRevision(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, number int) (DataRevision, error) {
	r, err := q.GetDataRevisionByNumber(ctx, tenantstore.GetDataRevisionByNumberParams{OrgID: orgID, AppID: appID, Number: int32(number)})
	if errors.Is(err, pgx.ErrNoRows) {
		return DataRevision{}, ErrNotFound
	}
	if err != nil {
		return DataRevision{}, fmt.Errorf("get data revision: %w", err)
	}
	man, err := signing.ParseDataManifest(r.Payload)
	if err != nil {
		return DataRevision{}, fmt.Errorf("stored data manifest: %w", err)
	}
	return DataRevision{ID: r.ID, Number: int(r.Number), Platform: r.Platform, Schema: signing.SchemaRef{Name: r.SchemaName, Major: int(r.SchemaMajor)},
		Status: r.Status, Payload: r.Payload, PayloadSHA256: r.PayloadSha256, Envelope: r.Envelope, RootVersion: r.RootVersion.Int64,
		SignerKeyIDs: r.SignerKeyids, SignedAt: optTime(r.SignedAt), CreatedBy: r.CreatedByType, CreatedAt: r.CreatedAt.Time, Manifest: man}, nil
}
