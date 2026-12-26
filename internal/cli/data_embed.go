package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// dataEmbeddedFile is PatchPilotData.embedded.json, what the data SDKs read at startup (sdk/kotlin/README.md).
type dataEmbeddedFile struct {
	Format         int                       `json:"format"`
	DeliveryURL    string                    `json:"deliveryUrl"`
	OrganizationID string                    `json:"organizationId"`
	AppID          string                    `json:"appId"`
	Platform       string                    `json:"platform"`
	Channel        string                    `json:"channel"`
	Schema         signing.SchemaRef         `json:"schema"`
	Defaults       map[string]dataTypedValue `json:"defaults"`
	Root           apiclient.Envelope        `json:"root"`
	AppStoreID     string                    `json:"appStoreId,omitempty"`
}

// appStoreIDPattern matches what the data SDKs accept: a number without leading zeros.
var appStoreIDPattern = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)

type dataTypedValue struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
}

// dataEmbed writes the data SDKs' embedded file for one store build: the target, the schema's defaults and the
// app's latest root, checked the way the SDK checks it.
func dataEmbed(ctx context.Context, args []string, env Env) error {
	fs := flags("data embed", env)
	schema := fs.String("schema", "", "the schema this build reads, as name@major")
	platform := fs.String("platform", "", "android or ios")
	delivery := fs.String("delivery-url", "", "the delivery API devices call, e.g. https://updates.example.com")
	channel := fs.String("channel", "production", "the channel this build follows")
	dir := fs.String("dir", env.WorkDir, "the project root")
	appStoreID := fs.String("app-store-id", "", "iOS only: the app's numeric App Store ID, for the store update prompt")
	out := fs.String("out", "", "where to write the file (default patchpilot/<platform>/PatchPilotData.embedded.json in --dir)")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := required(fs, map[string]string{"schema": *schema, "platform": *platform, "delivery-url": *delivery}); err != nil {
		return err
	}
	if *platform != "android" && *platform != "ios" {
		return fmt.Errorf("platform must be android or ios, not %q", *platform)
	}
	if !channelPattern.MatchString(*channel) {
		return fmt.Errorf("channel %q must be 1 to 39 lowercase letters, digits or '-'", *channel)
	}
	if err := checkDeliveryURL(*delivery); err != nil {
		return err
	}
	if *appStoreID != "" && (*platform != "ios" || !appStoreIDPattern.MatchString(*appStoreID)) {
		return fmt.Errorf("--app-store-id must be the numeric App Store ID of an ios build, not %q", *appStoreID)
	}
	ref, err := parseSchemaRef(*schema)
	if err != nil {
		return err
	}
	if *out == "" {
		*out = filepath.Join(*dir, "patchpilot", *platform, "PatchPilotData.embedded.json")
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	tok, err := c.GetTokenWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if tok.JSON200 == nil {
		return apiError(tok.StatusCode(), tok.Body)
	}
	sc, err := c.GetDataSchemaWithResponse(ctx, project.AppID, ref.Name, ref.Major)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if sc.JSON200 == nil {
		return apiError(sc.StatusCode(), sc.Body)
	}
	var keys []struct {
		Key     string          `json:"key"`
		Type    string          `json:"type"`
		Default json.RawMessage `json:"default"`
	}
	if err := json.Unmarshal(sc.JSON200.Data.Keys, &keys); err != nil {
		return fmt.Errorf("the API returned unreadable schema keys: %v", err)
	}
	defaults := map[string]dataTypedValue{}
	for _, k := range keys {
		defaults[k.Key] = dataTypedValue{Type: k.Type, Value: k.Default}
	}
	root, err := c.GetLatestRootWithResponse(ctx, project.AppID)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if root.JSON200 == nil {
		return fmt.Errorf("the app has no trust root yet; run `patchpilot root create` and `root push` first: %w", apiError(root.StatusCode(), root.Body))
	}
	if err := checkEmbeddedRoot(root.JSON200.Data.Envelope, project.AppID.String(), time.Now()); err != nil {
		return err
	}
	f := dataEmbeddedFile{Format: 1, DeliveryURL: *delivery, OrganizationID: tok.JSON200.Data.OrganizationId.String(),
		AppID: project.AppID.String(), Platform: *platform, Channel: *channel, Schema: ref, Defaults: defaults,
		Root: root.JSON200.Data.Envelope, AppStoreID: *appStoreID}
	// Compact, so a json default reaches the app as the same text a signed revision would carry.
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Wrote %s (%s@%d, %d defaults, root v%d, channel %s)\n", *out, ref.Name, ref.Major, len(defaults),
		root.JSON200.Data.Version, *channel)
	return nil
}
