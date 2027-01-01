package tenancy

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/signing"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// DataScreen is one signed UI screen of a revision (ADR-0035): its resolved form for the console's preview (image
// files are their resource paths), or why a device would refuse it.
type DataScreen struct {
	Path     string
	Resolved string
	Failure  string // a ui-v1 failure class with its message; empty when the screen passes
}

func isScreenPath(p string) bool {
	return strings.HasPrefix(p, signing.ScreenPathPrefix) && strings.HasSuffix(p, ".json")
}

// checkScreens checks every ui/<id>.json resource of man as a device would: parse for the newest catalog, the id
// matching the file name, then resolve against the revision's config and resources. Documents come from what the
// worker kept when it verified each file.
func checkScreens(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, man *signing.DataManifest) ([]DataScreen, error) {
	var shas []string
	types := map[string]string{}
	for _, r := range man.Resources {
		types[r.Path] = r.ContentType
		if isScreenPath(r.Path) {
			shas = append(shas, r.SHA256)
		}
	}
	if len(shas) == 0 {
		return nil, nil
	}
	rows, err := q.ListScreenDocs(ctx, tenantstore.ListScreenDocsParams{OrgID: orgID, AppID: appID, Shas: shas})
	if err != nil {
		return nil, fmt.Errorf("list screen docs: %w", err)
	}
	docs := map[string][]byte{}
	for _, r := range rows {
		docs[r.Sha256] = r.Doc
	}
	var out []DataScreen
	for _, r := range man.Resources {
		if !isScreenPath(r.Path) {
			continue
		}
		resolved, err := resolveScreen(r.Path, docs[r.SHA256], man.Config, types)
		d := DataScreen{Path: r.Path, Resolved: string(resolved)}
		if err != nil {
			d.Failure = err.Error()
		}
		out = append(out, d)
	}
	return out, nil
}

func resolveScreen(path string, doc []byte, config map[string]signing.TypedValue, types map[string]string) ([]byte, error) {
	if doc == nil {
		return nil, fmt.Errorf("%s: it is not a ui-v1 screen (no top-level \"ui\" member), or it was uploaded before screens were kept; upload it again", signing.ErrParse)
	}
	s, err := signing.ParseScreen(doc, signing.ScreenCatalog)
	if err != nil {
		return nil, err
	}
	if id := strings.TrimSuffix(strings.TrimPrefix(path, signing.ScreenPathPrefix), ".json"); s.ID != id {
		return nil, fmt.Errorf("%s: the screen is %q but its path names %q", signing.ErrParse, s.ID, id)
	}
	if err := s.Resolve(config, types); err != nil {
		return nil, err
	}
	return s.ResolvedJSON(config, func(src string) string { return src })
}
