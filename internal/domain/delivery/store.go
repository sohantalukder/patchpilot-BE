package delivery

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/flags"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/store/deliverystore"
)

// Answers to a store check (ADR-0031).
const (
	StoreUpdateAvailable = "update_available"
	StoreUpToDate        = "up_to_date"
	StoreUnknown         = "unknown"
)

// StoreRequest asks whether a newer store build is live for an app platform.
type StoreRequest struct {
	OrgID, AppID               uuid.UUID
	Platform, InstalledVersion string
}

// StoreAnswer is the latest live production version, and the in-app update
// priority on Android when it is newer than the installed one. It never
// names a store URL: the app opens its own store page.
type StoreAnswer struct {
	Status        string
	LatestVersion string
	Priority      *int64
}

// CheckStore compares the installed version with the newest store release
// serving production users (completed, or rolling out: a Play staged
// rollout or an Apple phased release). Versions outside MAJOR.MINOR.PATCH
// can't be compared and answer unknown.
func (s *Service) CheckStore(ctx context.Context, r StoreRequest) (StoreAnswer, error) {
	var rows []deliverystore.LiveProductionStoreReleasesRow
	err := db.InTenantTx(ctx, s.pool, r.OrgID, func(tx pgx.Tx) error {
		var err error
		rows, err = deliverystore.New(tx).LiveProductionStoreReleases(ctx, deliverystore.LiveProductionStoreReleasesParams{OrgID: r.OrgID, AppID: r.AppID, Platform: r.Platform})
		return err
	})
	if err != nil {
		return StoreAnswer{}, err
	}
	var latest *deliverystore.LiveProductionStoreReleasesRow
	for i := range rows {
		if _, ok := flags.CompareVersions(rows[i].Version, "0"); !ok {
			continue
		}
		if c, _ := flags.CompareVersions(rows[i].Version, latestVersion(latest)); latest == nil || c > 0 {
			latest = &rows[i]
		}
	}
	if latest == nil {
		return StoreAnswer{Status: StoreUnknown}, nil
	}
	out := StoreAnswer{Status: StoreUnknown, LatestVersion: latest.Version}
	c, ok := flags.CompareVersions(r.InstalledVersion, latest.Version)
	switch {
	case !ok:
	case c >= 0:
		out.Status = StoreUpToDate
	default:
		out.Status = StoreUpdateAvailable
		if latest.InAppPriority.Valid {
			p := int64(latest.InAppPriority.Int16)
			out.Priority = &p
		}
	}
	return out, nil
}

func latestVersion(r *deliverystore.LiveProductionStoreReleasesRow) string {
	if r == nil {
		return "0"
	}
	return r.Version
}
