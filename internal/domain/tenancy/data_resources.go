package tenancy

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/artifacts"
	"github.com/sohantalukder/patchpilot/internal/signing"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// CreateDataResourceIntent starts or restarts the upload of one data
// resource: a non-executable file of an allowed content type, at most 10 MiB
// (ADR-0028 §4). fileName is only checked for an executable extension.
func (s *Service) CreateDataResourceIntent(ctx context.Context, a Actor, orgID, appID uuid.UUID, fileName, contentType, sha256 string, size int64) (ArtifactIntent, error) {
	if !slices.Contains(signing.ResourceContentTypes, contentType) {
		return ArtifactIntent{}, fmt.Errorf("%w: a data resource is one of %v", ErrInvalidArgument, signing.ResourceContentTypes)
	}
	if err := signing.CheckResourceName(fileName); err != nil {
		return ArtifactIntent{}, fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	}
	return s.createIntent(ctx, a, orgID, appID, needDataWrite, "data.resource.intent", artifacts.DataResource, contentType, sha256, size)
}

// CompleteDataResourceUpload hands an uploaded data resource to the worker,
// which checks its bytes against the declared content type.
func (s *Service) CompleteDataResourceUpload(ctx context.Context, a Actor, orgID, appID, artifactID uuid.UUID) (Artifact, error) {
	return s.completeUpload(ctx, a, orgID, appID, artifactID, needDataWrite, "data.resource.complete", true)
}

// ListDataResources lists an app's data resources, newest first.
func (s *Service) ListDataResources(ctx context.Context, a Actor, orgID, appID uuid.UUID) ([]Artifact, error) {
	var out []Artifact
	err := s.as(ctx, a, orgID, needDataRead, "data.resource.list", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListDataResources(ctx, tenantstore.ListDataResourcesParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return fmt.Errorf("list data resources: %w", err)
		}
		for _, r := range rows {
			out = append(out, artifactOf(r))
		}
		return nil
	})
	return out, err
}
