package tenancy

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// BuildSizeRow is one build's size summary with its platform's previous build, for comparison (ADR-0055).
type BuildSizeRow struct {
	Platform, AppVersion, AppBuild string
	Size                           monitor.BuildSize
	UpdatedAt                      time.Time
	// PrevVersion and PrevBuild are "" when this is the platform's first build; PrevDownload and PrevInstall are then -1.
	PrevVersion, PrevBuild    string
	PrevDownload, PrevInstall int64
}

// PutBuildSize saves one build's size summary, replacing an earlier one. API tokens with symbols:write, from CI;
// audited.
func (s *Service) PutBuildSize(ctx context.Context, a Actor, orgID, appID uuid.UUID, platform, appVersion, appBuild string, b monitor.BuildSize) error {
	if err := checkBuild(platform, appVersion, appBuild); err != nil {
		return err
	}
	b, err := monitor.CleanBuildSize(b)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	}
	cats, err := json.Marshal(b.Categories)
	if err != nil {
		return err
	}
	files, err := json.Marshal(b.Files)
	if err != nil {
		return err
	}
	return s.as(ctx, a, orgID, needSymbolsWrite, "monitoring.build_size", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := q.PutBuildSize(ctx, tenantstore.PutBuildSizeParams{OrgID: orgID, AppID: appID, Platform: platform, AppVersion: appVersion,
			AppBuild: appBuild, Format: b.Format, Download: b.Download, Install: b.Install, Categories: cats, Files: files}); err != nil {
			return fmt.Errorf("put build size: %w", err)
		}
		return audit(ctx, q, m, "monitoring.build_size", "success", "app", appID)
	})
}

// ListBuildSizes returns an app's newest 100 build size summaries, newest first.
func (s *Service) ListBuildSizes(ctx context.Context, a Actor, orgID, appID uuid.UUID) ([]BuildSizeRow, error) {
	var out []BuildSizeRow
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.build_sizes", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListBuildSizes(ctx, tenantstore.ListBuildSizesParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return fmt.Errorf("build sizes: %w", err)
		}
		for _, r := range rows {
			row := BuildSizeRow{Platform: r.Platform, AppVersion: r.AppVersion, AppBuild: r.AppBuild, UpdatedAt: r.UpdatedAt.Time,
				PrevVersion: r.PrevVersion, PrevBuild: r.PrevBuild, PrevDownload: r.PrevDownload, PrevInstall: r.PrevInstall,
				Size: monitor.BuildSize{Format: r.Format, Download: r.Download, Install: r.Install}}
			if err := json.Unmarshal(r.Categories, &row.Size.Categories); err != nil {
				return err
			}
			if err := json.Unmarshal(r.Files, &row.Size.Files); err != nil {
				return err
			}
			out = append(out, row)
		}
		return nil
	})
	return out, err
}
