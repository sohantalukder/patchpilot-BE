package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
	"github.com/sohantalukder/patchpilot/internal/fingerprint"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

const embedUsage = `usage: patchpilot embed --platform <android|ios> --delivery-url <url> [--channel production] [--telemetry] [--variant <name>] [--dir <path>]
`

var channelPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,38}$`)

// embeddedFile is what the SDK reads at startup (ADR-0016 §3). Field order is the file's order.
type embeddedFile struct {
	Schema         int                `json:"schema"`
	DeliveryURL    string             `json:"deliveryUrl"`
	OrganizationID string             `json:"organizationId"`
	AppID          string             `json:"appId"`
	Platform       string             `json:"platform"`
	RuntimeID      string             `json:"runtimeId"`
	Fingerprint    string             `json:"fingerprint"`
	Channel        string             `json:"channel"`
	Telemetry      bool               `json:"telemetry"`
	Root           apiclient.Envelope `json:"root"`
}

// embed registers this build's runtime and writes patchpilot/<platform>/PatchPilot.embedded.json, the file the
// store build carries: target, delivery URL and the trust root. Run it before every store build.
func embed(ctx context.Context, args []string, env Env) error {
	fs := flags("embed", env)
	platform := fs.String("platform", "", "android or ios")
	delivery := fs.String("delivery-url", "", "the delivery API devices call, e.g. https://updates.example.com")
	channel := fs.String("channel", "production", "the channel this build follows")
	telemetry := fs.Bool("telemetry", false, "send update and session events (ADR-0017); the app can still turn them off")
	variant := fs.String("variant", "", "the build variant (default: release on Android, Release on iOS)")
	dir := fs.String("dir", env.WorkDir, "the React Native project root")
	if err := parse(fs, args); err != nil {
		fmt.Fprint(env.Stderr, embedUsage)
		return err
	}
	if err := required(fs, map[string]string{"platform": *platform, "delivery-url": *delivery}); err != nil {
		return err
	}
	if !channelPattern.MatchString(*channel) {
		return fmt.Errorf("channel %q must be 1 to 39 lowercase letters, digits or '-'", *channel)
	}
	if err := checkDeliveryURL(*delivery); err != nil {
		return err
	}
	if *variant == "" {
		*variant = defaultVariant[*platform]
	}
	project, err := loadProject(*dir)
	if err != nil {
		return err
	}
	in, err := fingerprint.Collect(*dir, *platform, *variant)
	if err != nil {
		return err
	}
	cfg, err := credentials(env)
	if err != nil {
		return err
	}
	c, err := client(env, cfg.APIURL, cfg.Token)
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
	rt, err := c.RegisterRuntimeWithResponse(ctx, project.AppID, runtimeBody(in))
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	reg := rt.JSON201
	if reg == nil {
		reg = rt.JSON200
	}
	if reg == nil {
		return apiError(rt.StatusCode(), rt.Body)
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

	out := embeddedFile{
		Schema: 1, DeliveryURL: *delivery, OrganizationID: tok.JSON200.Data.OrganizationId.String(), AppID: project.AppID.String(),
		Platform: *platform, RuntimeID: reg.Data.Runtime.Id.String(), Fingerprint: reg.Data.Runtime.Fingerprint, Channel: *channel,
		Telemetry: *telemetry, Root: root.JSON200.Data.Envelope,
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(*dir, "patchpilot", *platform, "PatchPilot.embedded.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		return err
	}
	state := "existing runtime"
	if reg.Data.NewRuntime {
		state = "new runtime"
	}
	fmt.Fprintf(env.Stdout, "Wrote %s\nRuntime %s (%s, %s), root v%d, channel %s, telemetry %s\n", path, reg.Data.Runtime.Fingerprint, reg.Data.Runtime.Id, state,
		root.JSON200.Data.Version, *channel, map[bool]string{true: "on", false: "off"}[*telemetry])
	return nil
}

func runtimeBody(in fingerprint.Inputs) apiclient.RuntimeInputs {
	return apiclient.RuntimeInputs{
		Schema: apiclient.RuntimeInputsSchema(in.Schema), SdkProtocol: apiclient.RuntimeInputsSdkProtocol(in.SDKProtocol),
		Platform: apiclient.Platform(in.Platform), BuildVariant: in.BuildVariant, Framework: in.Framework,
		FrameworkVersion: in.FrameworkVersion, Engine: in.Engine, EngineVersion: in.EngineVersion,
		NewArchitecture: in.NewArchitecture, NativeModules: in.NativeModules, NativeLockDigest: in.NativeLockDigest,
		NativeSourceDigest: in.NativeSourceDigest, Abis: in.ABIs,
	}
}

// checkDeliveryURL applies the SDK's own rule, so a build never embeds a URL its devices would refuse.
func checkDeliveryURL(raw string) error { return checkOrigin("delivery-url", raw) }

// checkOrigin is the SDKs' URL rule for the flag named name: a bare https origin, or plain http to loopback.
func checkOrigin(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%s must be a bare https origin, like https://updates.example.com", name)
	}
	h := u.Hostname()
	if u.Scheme == "https" || (u.Scheme == "http" && (h == "127.0.0.1" || h == "localhost" || h == "::1")) {
		return nil
	}
	return fmt.Errorf("%s must use https (plain http only to 127.0.0.1 or localhost, for local testing)", name)
}

// checkEmbeddedRoot is what the SDK checks at startup: a valid root for this app, signed by a threshold of its own
// root keys. It also refuses a root that expires within 30 days, because the build would stop updating soon.
func checkEmbeddedRoot(env apiclient.Envelope, appID string, now time.Time) error {
	b, err := json.Marshal(env)
	if err != nil {
		return err
	}
	e, err := signing.ParseEnvelope(b, signing.MaxRootEnvelope)
	if err != nil {
		return fmt.Errorf("the app's root is malformed: %w", err)
	}
	payload, err := base64.StdEncoding.Strict().DecodeString(env.Payload)
	if err != nil {
		return fmt.Errorf("the app's root is malformed: %w", err)
	}
	r, err := signing.ParseRoot(payload)
	if err != nil {
		return fmt.Errorf("the app's root is malformed: %w", err)
	}
	if r.AppID != appID {
		return fmt.Errorf("the API returned a root for app %s, not %s", r.AppID, appID)
	}
	if err := signing.SelfSigned(r, e); err != nil {
		return fmt.Errorf("the app's root is not signed by its own root keys: %w", err)
	}
	if r.Expires().Before(now.Add(30 * 24 * time.Hour)) {
		return fmt.Errorf("the app's root expires %s; rotate it before embedding (docs/ops/key-rotation.md)", r.ExpiresAt)
	}
	return nil
}
