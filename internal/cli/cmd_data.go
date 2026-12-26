package cli

import (
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

const dataUsage = `usage:
  patchpilot data schema create --file <schema.json>       create a schema major ({"name","major","keys"})
  patchpilot data schema list                              list the app's schemas
  patchpilot data pull --schema <name@major> --platform <android|ios> [--out data.json]
                                                           write the schema's latest values, flags and resources to a file
  patchpilot data push [--file data.json]                  draft a revision from the file
  patchpilot data sign <revision number> --key <content key> [--file data.json]
                                                           check the revision against the file, sign it locally and submit
  patchpilot data resource add <file> [--type <content type>]
                                                           upload a resource (JSON, text, PNG, JPEG, WebP or SVG)
  patchpilot data embed --schema <name@major> --platform <android|ios> --delivery-url <url> [--channel production] [--app-store-id <id>] [--out <file>]
                                                           write PatchPilotData.embedded.json for a store build
  Each takes [--dir <path>].
`

// data handles the data commands (ADR-0028). Revisions are signed here with
// the customer's content key; the server only receives the envelope.
func data(ctx context.Context, args []string, env Env) error {
	if len(args) == 0 {
		fmt.Fprint(env.Stderr, dataUsage)
		return errUsage
	}
	switch {
	case args[0] == "schema" && len(args) > 1 && (args[1] == "create" || args[1] == "list"):
		return dataSchema(ctx, args[1], args[2:], env)
	case args[0] == "pull":
		return dataPull(ctx, args[1:], env)
	case args[0] == "push":
		return dataPush(ctx, args[1:], env)
	case args[0] == "sign" && len(args) > 1:
		return dataSign(ctx, args[1], args[2:], env)
	case args[0] == "embed":
		return dataEmbed(ctx, args[1:], env)
	case args[0] == "resource" && len(args) > 2 && args[1] == "add":
		return dataResourceAdd(ctx, args[2], args[3:], env)
	}
	fmt.Fprint(env.Stderr, dataUsage)
	return errUsage
}

// dataFile is the local form of a revision: plain values per schema key,
// flags in the data protocol's form and resources by path.
type dataFile struct {
	Platform  string                    `json:"platform"`
	Schema    signing.SchemaRef         `json:"schema"`
	Values    map[string]jsontext.Value `json:"values"`
	Flags     []signing.Flag            `json:"flags"`
	Resources []dataFileResource        `json:"resources"`
}

type dataFileResource struct {
	Path       string    `json:"path"`
	ArtifactID uuid.UUID `json:"artifactId"`
}

func readDataFile(path string) (dataFile, error) {
	var f dataFile
	b, err := os.ReadFile(path)
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f, json.RejectUnknownMembers(true)); err != nil {
		return f, fmt.Errorf("%s is not a data file: %v", path, err)
	}
	return f, nil
}

func dataPull(ctx context.Context, args []string, env Env) error {
	fs := flags("data pull", env)
	schema := fs.String("schema", "", "the schema as name@major")
	platform := fs.String("platform", "", "android or ios")
	dir := fs.String("dir", env.WorkDir, "the project root")
	out := fs.String("out", "", "where to write the data file (default data.json in --dir)")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := required(fs, map[string]string{"schema": *schema, "platform": *platform}); err != nil {
		return err
	}
	ref, err := parseSchemaRef(*schema)
	if err != nil {
		return err
	}
	if *out == "" {
		*out = filepath.Join(*dir, "data.json")
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	sc, err := c.GetDataSchemaWithResponse(ctx, project.AppID, ref.Name, ref.Major)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if sc.JSON200 == nil {
		return apiError(sc.StatusCode(), sc.Body)
	}
	f := dataFile{Platform: *platform, Schema: ref, Values: map[string]jsontext.Value{}, Flags: []signing.Flag{}, Resources: []dataFileResource{}}
	var keys []struct {
		Key     string         `json:"key"`
		Default jsontext.Value `json:"default"`
	}
	if err := json.Unmarshal(sc.JSON200.Data.Keys, &keys); err != nil {
		return fmt.Errorf("the API returned unreadable schema keys: %v", err)
	}
	for _, k := range keys {
		f.Values[k.Key] = k.Default
	}
	number, err := latestRevision(ctx, c, project.AppID, *platform, ref)
	if err != nil {
		return err
	}
	if number > 0 {
		if err := fillFromRevision(ctx, c, project.AppID, number, &f); err != nil {
			return err
		}
	}
	b, err := json.Marshal(f, jsontext.WithIndent("  "), json.Deterministic(true))
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
		return err
	}
	from := "the schema's defaults"
	if number > 0 {
		from = fmt.Sprintf("revision #%d", number)
	}
	fmt.Fprintf(env.Stdout, "Wrote %s from %s (%s@%d, %s).\n", *out, from, ref.Name, ref.Major, *platform)
	return nil
}

// latestRevision is the newest revision number for a platform and schema, or 0.
func latestRevision(ctx context.Context, c *apiClient, appID uuid.UUID, platform string, ref signing.SchemaRef) (int, error) {
	res, err := c.ListDataRevisionsWithResponse(ctx, appID)
	if err != nil {
		return 0, fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return 0, apiError(res.StatusCode(), res.Body)
	}
	best := 0
	for _, r := range res.JSON200.Data.Revisions {
		if string(r.Platform) == platform && r.Schema.Name == ref.Name && r.Schema.Major == ref.Major && r.Number > best {
			best = r.Number
		}
	}
	return best, nil
}

// fillFromRevision copies a revision's values, flags and resources into f;
// resources are mapped back to their artifacts by SHA-256.
func fillFromRevision(ctx context.Context, c *apiClient, appID uuid.UUID, number int, f *dataFile) error {
	m, err := fetchManifest(ctx, c, appID, number)
	if err != nil {
		return err
	}
	for k, v := range m.Config {
		f.Values[k] = v.Value
	}
	f.Flags = m.Flags
	if len(m.Resources) == 0 {
		return nil
	}
	res, err := c.ListDataResourcesWithResponse(ctx, appID)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	byDigest := map[string]uuid.UUID{}
	for _, a := range res.JSON200.Data.Resources {
		byDigest[a.Sha256] = a.Id
	}
	for _, r := range m.Resources {
		f.Resources = append(f.Resources, dataFileResource{Path: r.Path, ArtifactID: byDigest[r.SHA256]})
	}
	return nil
}

// fetchManifest gets a revision and parses its payload.
func fetchManifest(ctx context.Context, c *apiClient, appID uuid.UUID, number int) (*signing.DataManifest, error) {
	payload, _, err := fetchRevision(ctx, c, appID, number)
	if err != nil {
		return nil, err
	}
	return signing.ParseDataManifest(payload)
}

func fetchRevision(ctx context.Context, c *apiClient, appID uuid.UUID, number int) ([]byte, *apiclient.DataRevision, error) {
	res, err := c.GetDataRevisionWithResponse(ctx, appID, number)
	if err != nil {
		return nil, nil, fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return nil, nil, apiError(res.StatusCode(), res.Body)
	}
	payload, err := base64.StdEncoding.DecodeString(deref(res.JSON200.Data.Payload))
	if err != nil || len(payload) == 0 {
		return nil, nil, errors.New("the API returned a revision without a payload")
	}
	return payload, &res.JSON200.Data, nil
}

func dataPush(ctx context.Context, args []string, env Env) error {
	fs := flags("data push", env)
	dir := fs.String("dir", env.WorkDir, "the project root")
	file := fs.String("file", "", "the data file (default data.json in --dir)")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *file == "" {
		*file = filepath.Join(*dir, "data.json")
	}
	f, err := readDataFile(*file)
	if err != nil {
		return err
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	values, err := json.Marshal(f.Values, json.Deterministic(true))
	if err != nil {
		return err
	}
	if f.Flags == nil {
		f.Flags = []signing.Flag{}
	}
	flagsJSON, err := json.Marshal(f.Flags, json.Deterministic(true))
	if err != nil {
		return err
	}
	rawValues, rawFlags := apiRaw(values), apiRaw(flagsJSON)
	req := apiclient.DraftDataRevisionRequest{Platform: apiclient.Platform(f.Platform),
		Schema: apiclient.DataSchemaRef{Name: f.Schema.Name, Major: f.Schema.Major}, Values: &rawValues, Flags: &rawFlags}
	resources := []apiclient.DataResourceRef{}
	for _, r := range f.Resources {
		resources = append(resources, apiclient.DataResourceRef{Path: r.Path, ArtifactId: r.ArtifactID})
	}
	req.Resources = &resources
	res, err := c.DraftDataRevisionWithResponse(ctx, project.AppID, req)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON201 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	r := res.JSON201.Data
	fmt.Fprintf(env.Stdout, "Revision #%d drafted for %s@%d on %s (manifest sha256 %s)\n", r.Number, r.Schema.Name, r.Schema.Major, r.Platform, r.PayloadSha256)
	fmt.Fprintf(env.Stdout, "Sign it with: patchpilot data sign %d --key <content key>\n", r.Number)
	return nil
}
