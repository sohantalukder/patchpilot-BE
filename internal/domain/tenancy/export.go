package tenancy

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

const (
	// ExportCooldown is how long an organization waits between exports.
	ExportCooldown = 5 * time.Minute
	// MaxExportAuditEvents caps the audit log in an export to its newest events.
	MaxExportAuditEvents = 10000
)

// Export is an organization's data as a zip of JSON files (ADR-0025).
type Export struct {
	FileName string
	Zip      []byte
}

// ExportOrganization builds the organization's export in one read-only
// snapshot. Owners and admins, after a sign-in within StepUpWindow; one at
// a time per organization and one per ExportCooldown; audited.
func (s *Service) ExportOrganization(ctx context.Context, identityID uuid.UUID, authTime time.Time, orgID uuid.UUID) (Export, error) {
	var out Export
	err := s.withMember(ctx, identityID, orgID, authz.OrgExport, "organization.export", func(q *tenantstore.Queries, m member) error {
		if authTime.IsZero() || time.Since(authTime) > StepUpWindow {
			return ErrStepUpRequired
		}
		ok, err := q.LockOrgExport(ctx, orgID)
		if err != nil {
			return fmt.Errorf("lock export: %w", err)
		}
		if !ok {
			return fmt.Errorf("%w: an export of this organization is already running", ErrConflict)
		}
		last, err := q.LastOrgExport(ctx, orgID)
		if err != nil {
			return fmt.Errorf("last export: %w", err)
		}
		if next := last.Time.Add(ExportCooldown); time.Now().Before(next) {
			return fmt.Errorf("%w: one export every %d minutes; try again after %s UTC", ErrConflict, int(ExportCooldown.Minutes()), next.UTC().Format("15:04"))
		}
		now := time.Now().UTC()
		zipped, err := exportZip(ctx, q, orgID, identityID, now)
		if err != nil {
			return err
		}
		out = Export{FileName: "patchpilot-export-" + now.Format("20060102-150405") + ".zip", Zip: zipped}
		return audit(ctx, q, m, "organization.export", "success", "organization", orgID)
	})
	return out, err
}

// exportZip reads each section and writes it as an indented JSON file.
func exportZip(ctx context.Context, q *tenantstore.Queries, orgID, by uuid.UUID, now time.Time) ([]byte, error) {
	manifest, err := json.Marshal(map[string]any{
		"format": 1, "exportedAt": now, "exportedBy": by, "organizationId": orgID,
		"auditEvents": fmt.Sprintf("the newest %d events at most", MaxExportAuditEvents),
		"notIncluded": "signed update manifests and signatures, artifact and resource files, API token secrets, support tickets, device telemetry",
	})
	if err != nil {
		return nil, err
	}
	sections := []struct {
		name string
		read func() ([]byte, error)
	}{
		{"manifest.json", func() ([]byte, error) { return manifest, nil }},
		{"organization.json", func() ([]byte, error) { return q.ExportOrganization(ctx, orgID) }},
		{"members.json", func() ([]byte, error) { return q.ExportMembers(ctx, orgID) }},
		{"apps.json", func() ([]byte, error) { return q.ExportApps(ctx, orgID) }},
		{"releases.json", func() ([]byte, error) { return q.ExportReleases(ctx, orgID) }},
		{"updates.json", func() ([]byte, error) { return q.ExportUpdates(ctx, orgID) }},
		{"data-schemas.json", func() ([]byte, error) { return q.ExportDataSchemas(ctx, orgID) }},
		{"data-revisions.json", func() ([]byte, error) { return q.ExportDataRevisions(ctx, orgID) }},
		{"deployments.json", func() ([]byte, error) { return q.ExportDeployments(ctx, orgID) }},
		{"audit-events.json", func() ([]byte, error) {
			return q.ExportAuditEvents(ctx, tenantstore.ExportAuditEventsParams{OrgID: orgID, MaxRows: MaxExportAuditEvents})
		}},
		{"api-tokens.json", func() ([]byte, error) { return q.ExportAPITokens(ctx, orgID) }},
		{"billing.json", func() ([]byte, error) { return q.ExportBilling(ctx, orgID) }},
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, sec := range sections {
		raw, err := sec.read()
		if err != nil {
			return nil, fmt.Errorf("export %s: %w", sec.name, err)
		}
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, raw, "", "  "); err != nil {
			return nil, fmt.Errorf("export %s: %w", sec.name, err)
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: sec.name, Method: zip.Deflate, Modified: now})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(append(pretty.Bytes(), '\n')); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
