package tenancy

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// SymbolFile is one symbol file upload for a debug ID (ADR-0036 §19): a
// source map for a bundle digest, an R8 mapping for an app build, or a native
// line table for a GNU build ID.
type SymbolFile struct {
	ID                      uuid.UUID
	DebugID, Kind, Platform string
	AppVersion, MapSHA256   string
	SizeBytes               int64
	Status, RejectReason    string
	CreatedAt, ReadyAt      time.Time
}

// NewSymbolFile is what the CLI declares when it starts an upload.
type NewSymbolFile struct {
	Kind, Platform, DebugID, MapSHA256, AppVersion string
	SizeBytes                                      int64
}

// SymbolIntent is a new upload and where to PUT the map.
type SymbolIntent struct {
	File   SymbolFile
	Upload objstore.Upload
}

var (
	needSymbolsWrite = need{scope: ScopeSymbolsWrite}
	sha256Pattern    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// debugIDs is the form of a debug ID for each symbol file kind.
	debugIDs = map[string]*regexp.Regexp{
		monitor.SymbolJS:      sha256Pattern,
		monitor.SymbolR8:      regexp.MustCompile(`^[0-9]{1,19}$`),
		monitor.SymbolNative:  regexp.MustCompile(`^[0-9a-f]{8,64}$`),
		monitor.SymbolDartMap: regexp.MustCompile(`^[0-9a-f]{8,64}$`),
	}
)

// checkDebugID refuses a debug ID that doesn't have its kind's form.
func checkDebugID(kind, id string) error {
	p, ok := debugIDs[kind]
	switch {
	case !ok:
		return fmt.Errorf("%w: kind must be js_source_map, r8_mapping, native_lines or dart_obfuscation", ErrInvalidArgument)
	case !p.MatchString(id):
		return fmt.Errorf("%w: %s needs a debug ID of the form %s", ErrInvalidArgument, kind, p)
	}
	return nil
}

// symbolStatus shows an open upload past its time as expired.
func symbolStatus(status string, created time.Time) string {
	if status == "awaiting_upload" && time.Since(created) > monitor.SymbolUploadTTL {
		return "expired"
	}
	return status
}

func symbolOf(r tenantstore.SymbolFileByDebugIDRow) SymbolFile {
	return SymbolFile{ID: r.ID, DebugID: r.DebugID, Kind: r.Kind, Platform: r.Platform, AppVersion: r.AppVersion.String, MapSHA256: r.MapSha256,
		SizeBytes: r.SizeBytes, Status: symbolStatus(r.Status, r.CreatedAt.Time), RejectReason: r.RejectReason.String, CreatedAt: r.CreatedAt.Time, ReadyAt: r.ReadyAt.Time}
}

// CreateSymbolUpload opens a symbol file upload for a debug ID. The first
// file of a kind for a debug ID wins: a ready or processing one makes this a
// conflict. API tokens with symbols:write; audited.
func (s *Service) CreateSymbolUpload(ctx context.Context, a Actor, orgID, appID uuid.UUID, in NewSymbolFile) (SymbolIntent, error) {
	if err := checkDebugID(in.Kind, in.DebugID); err != nil {
		return SymbolIntent{}, err
	}
	switch {
	case in.Platform != "android" && in.Platform != "ios":
		return SymbolIntent{}, fmt.Errorf("%w: platform must be android or ios", ErrInvalidArgument)
	case in.Kind != monitor.SymbolJS && in.Kind != monitor.SymbolNative && in.Platform != "android":
		return SymbolIntent{}, fmt.Errorf("%w: %s is for android", ErrInvalidArgument, in.Kind)
	case !sha256Pattern.MatchString(in.MapSHA256):
		return SymbolIntent{}, fmt.Errorf("%w: mapSha256 is 64 lowercase hexadecimal characters", ErrInvalidArgument)
	case in.SizeBytes < 1 || in.SizeBytes > monitor.MaxSourceMapBytes:
		return SymbolIntent{}, fmt.Errorf("%w: a symbol file is 1 byte to %d MiB", ErrInvalidArgument, monitor.MaxSourceMapBytes>>20)
	case len(in.AppVersion) > 64:
		return SymbolIntent{}, fmt.Errorf("%w: appVersion is at most 64 characters", ErrInvalidArgument)
	}
	var out SymbolIntent
	err := s.as(ctx, a, orgID, needSymbolsWrite, "symbols.upload", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		cur, err := q.SymbolFileByDebugID(ctx, tenantstore.SymbolFileByDebugIDParams{OrgID: orgID, AppID: appID, Kind: in.Kind, DebugID: in.DebugID})
		switch {
		case err == nil && (cur.Status == "ready" || cur.Status == "processing"):
			return fmt.Errorf("%w: a %s for this debug ID is already %s; the first one wins", ErrConflict, in.Kind, cur.Status)
		case err != nil && !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("symbol file: %w", err)
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if err := q.CreateSymbolFile(ctx, tenantstore.CreateSymbolFileParams{OrgID: orgID, AppID: appID, ID: id, DebugID: in.DebugID,
			Kind: in.Kind, Platform: in.Platform, AppVersion: pgtype.Text{String: in.AppVersion, Valid: in.AppVersion != ""},
			MapSha256: in.MapSHA256, SizeBytes: in.SizeBytes, CreatedBy: m.identityID}); err != nil {
			return fmt.Errorf("create symbol file: %w", err)
		}
		up, err := s.staging.PresignUpload(ctx, monitor.SymbolStagingKey(orgID, appID, id), in.SizeBytes, monitor.SymbolUploadTTL)
		if err != nil {
			return err
		}
		out = SymbolIntent{File: SymbolFile{ID: id, DebugID: in.DebugID, Kind: in.Kind, Platform: in.Platform, AppVersion: in.AppVersion,
			MapSHA256: in.MapSHA256, SizeBytes: in.SizeBytes, Status: "awaiting_upload", CreatedAt: time.Now()}, Upload: up}
		return audit(ctx, q, m, "symbols.upload", "success", "app", appID)
	})
	return out, err
}

// CompleteSymbolUpload hands the newest upload of a kind for a debug ID to
// the worker. Calling it again while processing or once ready is harmless;
// an expired or rejected upload needs a new one.
func (s *Service) CompleteSymbolUpload(ctx context.Context, a Actor, orgID, appID uuid.UUID, kind, debugID string) (SymbolFile, error) {
	if err := checkDebugID(kind, debugID); err != nil {
		return SymbolFile{}, err
	}
	var out SymbolFile
	err := s.as(ctx, a, orgID, needSymbolsWrite, "symbols.complete", func(q *tenantstore.Queries, m member) error {
		cur, err := q.SymbolFileByDebugID(ctx, tenantstore.SymbolFileByDebugIDParams{OrgID: orgID, AppID: appID, Kind: kind, DebugID: debugID})
		if err != nil {
			return notFound(err, "symbol file")
		}
		out = symbolOf(cur)
		switch out.Status {
		case "processing", "ready":
			return nil
		case "expired", "rejected":
			return fmt.Errorf("%w: this upload is %s; start a new one", ErrConflict, out.Status)
		}
		n, err := q.StartSymbolProcessing(ctx, tenantstore.StartSymbolProcessingParams{OrgID: orgID, AppID: appID, ID: cur.ID})
		if err != nil {
			return fmt.Errorf("start processing: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("%w: another file for this debug ID is being processed", ErrConflict)
		}
		if err := s.insertJob(ctx, q, monitor.SymbolArgs{OrgID: orgID, ID: cur.ID}, nil); err != nil {
			return err
		}
		out.Status = "processing"
		return audit(ctx, q, m, "symbols.complete", "success", "app", appID)
	})
	return out, err
}

// GetSymbolFile returns the newest upload of a kind for a debug ID.
func (s *Service) GetSymbolFile(ctx context.Context, a Actor, orgID, appID uuid.UUID, kind, debugID string) (SymbolFile, error) {
	if err := checkDebugID(kind, debugID); err != nil {
		return SymbolFile{}, err
	}
	var out SymbolFile
	err := s.as(ctx, a, orgID, needAppsRead, "symbols.get", func(q *tenantstore.Queries, _ member) error {
		cur, err := q.SymbolFileByDebugID(ctx, tenantstore.SymbolFileByDebugIDParams{OrgID: orgID, AppID: appID, Kind: kind, DebugID: debugID})
		if err != nil {
			return notFound(err, "symbol file")
		}
		out = symbolOf(cur)
		return nil
	})
	return out, err
}

// ListSymbolFiles returns an app's newest 50 symbol files, for the console.
func (s *Service) ListSymbolFiles(ctx context.Context, a Actor, orgID, appID uuid.UUID) ([]SymbolFile, error) {
	var out []SymbolFile
	err := s.as(ctx, a, orgID, needMonitoringRead, "symbols.list", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListSymbolFiles(ctx, tenantstore.ListSymbolFilesParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return fmt.Errorf("list symbol files: %w", err)
		}
		for _, r := range rows {
			out = append(out, SymbolFile{DebugID: r.DebugID, Kind: r.Kind, Platform: r.Platform, AppVersion: r.AppVersion.String, MapSHA256: r.MapSha256,
				SizeBytes: r.SizeBytes, Status: r.Status, RejectReason: r.RejectReason.String, CreatedAt: r.CreatedAt.Time, ReadyAt: r.ReadyAt.Time})
		}
		return nil
	})
	return out, err
}
