package cli

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// checkDataStep parses a prepared data deployment step and checks it against
// the deployment, this project and the revision's own bytes before signing.
func checkDataStep(ctx context.Context, c *apiClient, project projectConfig, depID uuid.UUID, d apiclient.Deployment, step apiclient.DeploymentStep, payload []byte) (*signing.DataDeployment, error) {
	doc, err := signing.ParseDataDeployment(payload)
	if err != nil {
		return nil, fmt.Errorf("refusing to sign: %w", err)
	}
	if d.Schema == nil || d.RevisionNumber == nil {
		return nil, errors.New("the API returned a data deployment without its revision")
	}
	res, err := c.GetDataRevisionWithResponse(ctx, project.AppID, *d.RevisionNumber)
	if err != nil {
		return nil, fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return nil, apiError(res.StatusCode(), res.Body)
	}
	content, err := base64.StdEncoding.DecodeString(deref(res.JSON200.Data.Payload))
	if err != nil || len(content) == 0 {
		return nil, errors.New("the API returned a revision without a payload")
	}
	sum := sha256.Sum256(content)
	schema := signing.SchemaRef{Name: d.Schema.Name, Major: d.Schema.Major}
	switch {
	case doc.DeploymentID != depID.String() || doc.AppID != project.AppID.String() || doc.Channel != d.Channel || doc.Schema != schema ||
		doc.Platform != string(d.Platform) || doc.RevisionID != res.JSON200.Data.Id.String():
		return nil, errors.New("refusing to sign: the document is for another deployment, app, revision, schema or channel")
	case doc.ContentDigest != hex.EncodeToString(sum[:]):
		return nil, errors.New("refusing to sign: the document names other data than the revision")
	case doc.Generation != step.Generation || doc.RolloutBasisPoints != step.BasisPoints:
		return nil, errors.New("refusing to sign: the document doesn't match the step the API describes")
	case doc.Action == signing.ActionActivate && doc.RolloutBasisPoints > d.MaxBasisPoints:
		return nil, errors.New("refusing to sign: the rollout is above the deployment's approved maximum")
	}
	return doc, nil
}

// parseSchemaRef reads name@major.
func parseSchemaRef(s string) (signing.SchemaRef, error) {
	name, major, ok := strings.Cut(s, "@")
	n, err := strconv.Atoi(major)
	ref := signing.SchemaRef{Name: name, Major: n}
	if !ok || err != nil || !ref.Valid() {
		return ref, fmt.Errorf("%q is not a schema as name@major, e.g. app-config@1", s)
	}
	return ref, nil
}
