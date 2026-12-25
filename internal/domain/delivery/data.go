package delivery

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/signing"
	"github.com/sohantalukder/patchpilot/internal/store/deliverystore"
)

// DataAvailable is the data check's answer when a signed revision is offered.
const DataAvailable = "data_available"

// DataRequest is a device's data check (ADR-0028 §7): a data target and
// what the installation already accepted for it. Flag attributes never
// leave the device, so they are not part of it.
type DataRequest struct {
	OrgID, AppID            uuid.UUID
	Platform, Channel       string
	Schema                  signing.SchemaRef
	InstallationID          string
	Generation, RootVersion int64
}

// CheckData decides which data revision one installation should use. An
// error means temporarily_unavailable: the device keeps what it has.
func (s *Service) CheckData(ctx context.Context, r DataRequest) (Answer, error) {
	var out Answer
	err := db.InTenantTx(ctx, s.pool, r.OrgID, func(tx pgx.Tx) error {
		var err error
		out, err = s.checkData(ctx, deliverystore.New(tx), r)
		return err
	})
	return out, err
}

func (s *Service) checkData(ctx context.Context, q *deliverystore.Queries, r DataRequest) (Answer, error) {
	none := Answer{Status: NoUpdate}
	ch, err := q.FindChannel(ctx, deliverystore.FindChannelParams{OrgID: r.OrgID, AppID: r.AppID, Name: r.Channel})
	if errors.Is(err, pgx.ErrNoRows) {
		return none, nil
	}
	if err != nil {
		return Answer{}, fmt.Errorf("find channel: %w", err)
	}
	schema, err := q.FindDataSchema(ctx, deliverystore.FindDataSchemaParams{OrgID: r.OrgID, AppID: r.AppID, Name: r.Schema.Name, Major: int32(r.Schema.Major)})
	if errors.Is(err, pgx.ErrNoRows) {
		return none, nil
	}
	if err != nil {
		return Answer{}, fmt.Errorf("find data schema: %w", err)
	}
	row, err := q.LatestPublishedData(ctx, deliverystore.LatestPublishedDataParams{OrgID: r.OrgID, AppID: r.AppID, Platform: r.Platform,
		SchemaID: uuid.NullUUID{UUID: schema, Valid: true}, ChannelID: ch})
	if errors.Is(err, pgx.ErrNoRows) {
		return none, nil
	}
	if err != nil {
		return Answer{}, fmt.Errorf("latest data step: %w", err)
	}
	step := published{DeploymentID: row.DeploymentID, Generation: row.Generation, Action: row.Action, BasisPoints: row.BasisPoints,
		Envelope: row.Envelope, ExpiresAt: row.ExpiresAt.Time, State: row.State, RolloutSeed: row.RolloutSeed}
	out, offer, err := s.decide(ctx, q, r.OrgID, r.AppID, r.Channel, r.InstallationID, r.Generation, r.RootVersion, step)
	if err != nil || !offer {
		return out, err
	}
	rev, err := q.SignedDataRevision(ctx, deliverystore.SignedDataRevisionParams{OrgID: r.OrgID, AppID: r.AppID, ID: row.RevisionID.UUID})
	if err != nil {
		return Answer{}, fmt.Errorf("signed data revision: %w", err)
	}
	m, err := signing.ParseDataManifest(rev.Payload)
	if err != nil {
		return Answer{}, fmt.Errorf("stored data manifest: %w", err)
	}
	out.Status, out.Content = DataAvailable, rev.Envelope
	for _, res := range m.Resources {
		if out.Downloads, err = s.presign(ctx, out.Downloads, r.OrgID, res.Artifact); err != nil {
			return Answer{}, err
		}
	}
	return out, nil
}
