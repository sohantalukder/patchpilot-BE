package tenancy

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/storerelease"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// StoreRelease is one build on one store track, as the CLI reported it or a sync read it.
type StoreRelease struct {
	ID uuid.UUID
	storerelease.Release
	Source    string // cli, sync or worker
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ReportEvents are what the CLI reports, each audited as store_release.<event>.
var ReportEvents = []string{storerelease.OpUpload, storerelease.OpPromote, storerelease.OpRollout, storerelease.OpHalt, storerelease.OpComplete, storerelease.OpSubmit}

// ReportStoreRelease records what the CLI just did in a store (event is
// upload, promote, rollout, halt, complete or submit): the build's row on
// its track is created or updated, and a release now serving the track
// supersedes the ones it replaced. Reporting never changes the store.
func (s *Service) ReportStoreRelease(ctx context.Context, a Actor, orgID, appID uuid.UUID, event string, r storerelease.Release) (StoreRelease, error) {
	if !slices.Contains(ReportEvents, event) {
		return StoreRelease{}, fmt.Errorf("%w: event must be upload, promote, rollout, halt, complete or submit", ErrInvalidArgument)
	}
	if err := r.Validate(); err != nil {
		return StoreRelease{}, fmt.Errorf("%w: %w", ErrInvalidArgument, err)
	}
	action := storerelease.AuditAction(event)
	var out StoreRelease
	err := s.as(ctx, a, orgID, needStoreManage, action, func(q *tenantstore.Queries, m member) error {
		if err := appHasPlatform(ctx, q, orgID, appID, r.Platform); err != nil {
			return err
		}
		id, err := upsertStoreRelease(ctx, q, orgID, appID, r, "cli")
		if err != nil {
			return err
		}
		if err := audit(ctx, q, m, action, "success", "store_release", id); err != nil {
			return err
		}
		out, err = findStoreRelease(ctx, q, orgID, appID, id)
		return err
	})
	return out, err
}

// ListStoreReleases lists one page of an app's store releases, most recently
// changed first, and the token for the next page ("" at the end).
func (s *Service) ListStoreReleases(ctx context.Context, a Actor, orgID, appID uuid.UUID, p paging.Request) ([]StoreRelease, string, error) {
	bt, bid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []StoreRelease
	var next string
	err = s.as(ctx, a, orgID, needStoreRead, "store_release.list", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		var err error
		out, err = storeReleases(ctx, q, tenantstore.ListStoreReleasesParams{OrgID: orgID, AppID: appID, BeforeTime: bt, BeforeID: bid, Search: search, MaxRows: limit + 1})
		if len(out) > int(limit) {
			out = out[:limit]
			next = paging.TimeToken(out[limit-1].UpdatedAt, out[limit-1].ID)
		}
		return err
	})
	return out, next, err
}

func upsertStoreRelease(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, r storerelease.Release, source string) (uuid.UUID, error) {
	p := tenantstore.UpsertStoreReleaseParams{OrgID: orgID, AppID: appID, Platform: r.Platform, Version: r.Version, Build: r.Build,
		StoreBuildID: optText(r.StoreBuildID), Track: r.Track, Status: r.Status, PhasedState: optText(r.PhasedState),
		ReviewState: optText(r.ReviewState), Source: source}
	if r.RolloutFraction != 0 {
		p.RolloutFraction = pgtype.Float8{Float64: r.RolloutFraction, Valid: true}
	}
	if r.PhasedDay != nil {
		p.PhasedDay = pgtype.Int2{Int16: int16(*r.PhasedDay), Valid: true}
	}
	if r.Priority != nil {
		p.InAppPriority = pgtype.Int2{Int16: int16(*r.Priority), Valid: true}
	}
	id, err := q.UpsertStoreRelease(ctx, p)
	if err != nil {
		return uuid.Nil, fmt.Errorf("upsert store release: %w", err)
	}
	if replaced := storerelease.Supersedes(r.Status); replaced != nil {
		if err := q.SupersedeStoreReleases(ctx, tenantstore.SupersedeStoreReleasesParams{OrgID: orgID, AppID: appID, Platform: r.Platform,
			Track: r.Track, KeepID: id, Statuses: replaced}); err != nil {
			return uuid.Nil, fmt.Errorf("supersede store releases: %w", err)
		}
	}
	return id, nil
}

func storeReleases(ctx context.Context, q *tenantstore.Queries, params tenantstore.ListStoreReleasesParams) ([]StoreRelease, error) {
	rows, err := q.ListStoreReleases(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list store releases: %w", err)
	}
	out := make([]StoreRelease, 0, len(rows))
	for _, r := range rows {
		rel := StoreRelease{ID: r.ID, Source: r.Source, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time, Release: storerelease.Release{
			Platform: r.Platform, Version: r.Version, Build: r.Build, StoreBuildID: r.StoreBuildID.String, Track: r.Track, Status: r.Status,
			RolloutFraction: r.RolloutFraction.Float64, PhasedState: r.PhasedState.String, ReviewState: r.ReviewState.String}}
		if r.PhasedDay.Valid {
			d := int(r.PhasedDay.Int16)
			rel.PhasedDay = &d
		}
		if r.InAppPriority.Valid {
			p := int64(r.InAppPriority.Int16)
			rel.Priority = &p
		}
		out = append(out, rel)
	}
	return out, nil
}

func findStoreRelease(ctx context.Context, q *tenantstore.Queries, orgID, appID, id uuid.UUID) (StoreRelease, error) {
	// shortcut: looks among the 200 most recently changed releases only; add a get-by-ID query if an app keeps more.
	list, err := storeReleases(ctx, q, tenantstore.ListStoreReleasesParams{OrgID: orgID, AppID: appID, MaxRows: 200})
	if err != nil {
		return StoreRelease{}, err
	}
	for _, r := range list {
		if r.ID == id {
			return r, nil
		}
	}
	return StoreRelease{}, ErrNotFound
}

func optText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }
