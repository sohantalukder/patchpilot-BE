package tenancy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// BuildPackages is the packages one app build was made with, as its CI uploaded them (ADR-0042 §6).
type BuildPackages struct {
	Packages  []monitor.Package
	UpdatedAt time.Time
}

// checkBuild checks the platform, version and build that name an app build.
func checkBuild(platform, appVersion, appBuild string) error {
	switch {
	case platform != "android" && platform != "ios":
		return fmt.Errorf("%w: platform must be android or ios", ErrInvalidArgument)
	case appVersion == "" || len(appVersion) > 64 || appBuild == "" || len(appBuild) > 64:
		return fmt.Errorf("%w: appVersion and appBuild are 1 to 64 characters", ErrInvalidArgument)
	}
	return nil
}

// PutBuildPackages saves the packages of one app build, replacing an earlier
// list. API tokens with symbols:write, from CI; audited.
func (s *Service) PutBuildPackages(ctx context.Context, a Actor, orgID, appID uuid.UUID, platform, appVersion, appBuild string, packages []monitor.Package) (int, error) {
	if err := checkBuild(platform, appVersion, appBuild); err != nil {
		return 0, err
	}
	list, err := monitor.CleanPackages(packages)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	}
	body, err := json.Marshal(list)
	if err != nil {
		return 0, err
	}
	err = s.as(ctx, a, orgID, needSymbolsWrite, "monitoring.packages", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := q.PutBuildPackages(ctx, tenantstore.PutBuildPackagesParams{OrgID: orgID, AppID: appID, Platform: platform,
			AppVersion: appVersion, AppBuild: appBuild, Packages: body}); err != nil {
			return fmt.Errorf("put packages: %w", err)
		}
		return audit(ctx, q, m, "monitoring.packages", "success", "app", appID)
	})
	return len(list), err
}

// GetBuildPackages returns the packages of one app build; NotFound when its CI uploaded none.
func (s *Service) GetBuildPackages(ctx context.Context, a Actor, orgID, appID uuid.UUID, platform, appVersion, appBuild string) (BuildPackages, error) {
	if err := checkBuild(platform, appVersion, appBuild); err != nil {
		return BuildPackages{}, err
	}
	var out BuildPackages
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.packages_read", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		row, err := q.BuildPackages(ctx, tenantstore.BuildPackagesParams{OrgID: orgID, AppID: appID, Platform: platform, AppVersion: appVersion, AppBuild: appBuild})
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: no packages were uploaded for this build", ErrNotFound)
		}
		if err != nil {
			return fmt.Errorf("packages: %w", err)
		}
		out.UpdatedAt = row.UpdatedAt.Time
		return json.Unmarshal(row.Packages, &out.Packages)
	})
	return out, err
}
