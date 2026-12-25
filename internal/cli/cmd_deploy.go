package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

const deployUsage = `usage:
  patchpilot deploy create --update <id> --channel <name> --max-percent <p>   request a deployment (approval on protected channels)
  patchpilot deploy create --track data --revision <n> [--schema <name@major>] --channel <name> --max-percent <p>
                                                                            request a deployment of a signed data revision
  patchpilot deploy list                                                    list deployments
  patchpilot deploy step <deployment id> (--percent <p> | --withdraw) [--key <deployment key>]
                                                                            prepare the next signed step (and sign it)
  patchpilot deploy sign <deployment id> --key <deployment key>             sign and publish the prepared step
  patchpilot deploy pause|resume <deployment id>
  Each takes [--dir <path>].
`

// deploy handles the deployment commands (ADR-0015). Signing happens here
// with the customer's deployment key; the server only receives the envelope.
func deploy(ctx context.Context, args []string, env Env) error {
	if len(args) == 0 {
		fmt.Fprint(env.Stderr, deployUsage)
		return errUsage
	}
	cmd, rest := args[0], args[1:]
	var id string
	if cmd != "create" && cmd != "list" {
		if len(rest) == 0 || strings.HasPrefix(rest[0], "-") {
			fmt.Fprint(env.Stderr, deployUsage)
			return errUsage
		}
		id, rest = rest[0], rest[1:]
	}
	fs := flags("deploy "+cmd, env)
	dir := fs.String("dir", env.WorkDir, "the React Native project root")
	update := fs.String("update", "", "the signed update to deploy")
	track := fs.String("track", "code", "code (an update) or data (a data revision)")
	revision := fs.Int("revision", 0, "the signed data revision number to deploy (--track data)")
	schema := fs.String("schema", "", "the revision's schema as name@major, checked against the deployment (--track data)")
	channel := fs.String("channel", "", "the channel, e.g. production")
	maxPercent := fs.String("max-percent", "", "the largest rollout this deployment may reach, e.g. 25")
	percent := fs.String("percent", "", "the rollout of this step, e.g. 5")
	withdraw := fs.Bool("withdraw", false, "prepare a withdrawal instead of a rollout")
	keyFile := fs.String("key", "", "the deployment key to sign with")
	if err := parse(fs, rest); err != nil {
		return err
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	var depID uuid.UUID
	if id != "" {
		if depID, err = uuid.Parse(id); err != nil {
			return fmt.Errorf("%q is not a deployment ID", id)
		}
	}
	switch cmd {
	case "create":
		return deployCreate(ctx, env, c, project, deployRequest{track: *track, update: *update, revision: *revision, schema: *schema,
			channel: *channel, maxPercent: *maxPercent})
	case "list":
		return deployList(ctx, env, c, project)
	case "step":
		return deployStep(ctx, env, c, project, depID, *percent, *withdraw, *keyFile)
	case "sign":
		if *keyFile == "" {
			return fmt.Errorf("--key is required")
		}
		return deploySign(ctx, env, c, project, depID, *keyFile)
	case "pause", "resume":
		return deployRun(ctx, env, c, project, depID, cmd)
	}
	fmt.Fprint(env.Stderr, deployUsage)
	return errUsage
}

// deployRequest is what `deploy create` asks for.
type deployRequest struct {
	track, update, schema, channel, maxPercent string
	revision                                   int
}

func deployCreate(ctx context.Context, env Env, c *apiClient, project projectConfig, in deployRequest) error {
	bp, err := basisPoints(in.maxPercent)
	if err != nil {
		return fmt.Errorf("--max-percent: %w", err)
	}
	req := apiclient.CreateDeploymentRequest{Channel: in.channel, MaxBasisPoints: bp}
	switch in.track {
	case "code":
		updateID, err := uuid.Parse(in.update)
		if err != nil || in.channel == "" || in.revision != 0 || in.schema != "" {
			return errors.New("--update <update id> and --channel <name> are required (--revision and --schema are for --track data)")
		}
		req.UpdateId = &updateID
	case "data":
		if in.revision < 1 || in.channel == "" || in.update != "" {
			return errors.New("--track data needs --revision <n> and --channel <name>, and no --update")
		}
		if in.schema != "" {
			want, err := parseSchemaRef(in.schema)
			if err != nil {
				return err
			}
			rev, err := c.GetDataRevisionWithResponse(ctx, project.AppID, in.revision)
			if err != nil {
				return fmt.Errorf("could not reach the API: %w", err)
			}
			if rev.JSON200 == nil {
				return apiError(rev.StatusCode(), rev.Body)
			}
			if got := rev.JSON200.Data.Schema; got.Name != want.Name || got.Major != want.Major {
				return fmt.Errorf("revision #%d is for %s@%d, not %s@%d", in.revision, got.Name, got.Major, want.Name, want.Major)
			}
		}
		req.RevisionNumber = &in.revision
	default:
		return errors.New("--track is code or data")
	}
	res, err := c.CreateDeploymentWithResponse(ctx, project.AppID, req)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON201 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	d := res.JSON201
	fmt.Fprintf(env.Stdout, "Deployment %s: %s on %s up to %s, %s\n", d.Data.Id, contentOf(d.Data), d.Data.Channel, percentOf(d.Data.MaxBasisPoints), d.Data.State)
	if d.Data.State == apiclient.DeploymentStateAwaitingApproval {
		fmt.Fprintf(env.Stdout, "Waiting for approval in the dashboard by another member (approval digest %s).\n", deref(d.Data.ApprovalDigest))
	} else {
		fmt.Fprintf(env.Stdout, "Next: patchpilot deploy step %s --percent <p> --key <deployment key>\n", d.Data.Id)
	}
	return nil
}

// contentOf names what a deployment deploys: an update or a data revision.
func contentOf(d apiclient.Deployment) string {
	if d.Track == "data" && d.Schema != nil {
		return fmt.Sprintf("revision #%d (%s@%d)", deref(d.RevisionNumber), d.Schema.Name, d.Schema.Major)
	}
	return fmt.Sprintf("update %s", deref(d.UpdateId))
}

func deployList(ctx context.Context, env Env, c *apiClient, project projectConfig) error {
	res, err := c.ListDeploymentsWithResponse(ctx, project.AppID)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	if len(res.JSON200.Data.Deployments) == 0 {
		fmt.Fprintf(env.Stdout, "No deployments for %s yet.\n", project.AppSlug)
	}
	for _, d := range res.JSON200.Data.Deployments {
		fmt.Fprintf(env.Stdout, "%s  %-4s %-8s %-11s %-17s %s of %s  generation %d  %s\n", d.Id, d.Track, d.Platform, d.Channel, d.State,
			percentOf(d.CurrentBasisPoints), percentOf(d.MaxBasisPoints), d.LatestGeneration, contentOf(d))
	}
	return nil
}

func deployStep(ctx context.Context, env Env, c *apiClient, project projectConfig, depID uuid.UUID, percent string, withdraw bool, keyFile string) error {
	req := apiclient.PrepareStepRequest{Action: apiclient.PrepareStepRequestActionActivate}
	switch {
	case withdraw && percent != "":
		return errors.New("use either --percent or --withdraw")
	case withdraw:
		req.Action = apiclient.PrepareStepRequestActionWithdraw
	default:
		bp, err := basisPoints(percent)
		if err != nil {
			return fmt.Errorf("--percent: %w", err)
		}
		req.BasisPoints = &bp
	}
	res, err := c.PrepareDeploymentStepWithResponse(ctx, project.AppID, depID, req)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON201 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	fmt.Fprintf(env.Stdout, "Prepared generation %d: %s %s\n", res.JSON201.Data.Generation, res.JSON201.Data.Action, percentOf(res.JSON201.Data.BasisPoints))
	if keyFile == "" {
		fmt.Fprintf(env.Stdout, "Sign and publish it with: patchpilot deploy sign %s --key <deployment key>\n", depID)
		return nil
	}
	return deploySign(ctx, env, c, project, depID, keyFile)
}

// deploySign fetches the prepared step, checks it against the deployment and
// this project, signs it locally and publishes it.
func deploySign(ctx context.Context, env Env, c *apiClient, project projectConfig, depID uuid.UUID, keyFile string) error {
	res, err := c.GetDeploymentWithResponse(ctx, project.AppID, depID)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	d := res.JSON200
	var step *apiclient.DeploymentStep
	for _, st := range deref(d.Data.Steps) {
		if st.Status == apiclient.Prepared {
			step = &st
			break
		}
	}
	if step == nil {
		return errors.New("this deployment has no step waiting for a signature; prepare one with `patchpilot deploy step`")
	}
	payload, err := base64.StdEncoding.DecodeString(deref(step.Payload))
	if err != nil {
		return errors.New("the API returned a step without a payload")
	}
	payloadType, action, rollout, expires := signing.DeploymentType, "", 0, ""
	if d.Data.Track == "data" {
		doc, err := checkDataStep(ctx, c, project, depID, d.Data, *step, payload)
		if err != nil {
			return err
		}
		payloadType, action, rollout, expires = signing.DataDeployType, doc.Action, doc.RolloutBasisPoints, doc.ExpiresAt
	} else {
		doc, err := signing.ParseDeployment(payload)
		if err != nil {
			return fmt.Errorf("refusing to sign: %w", err)
		}
		switch {
		case doc.DeploymentID != depID.String() || doc.AppID != project.AppID.String() || doc.UpdateID != deref(d.Data.UpdateId).String() || doc.Channel != d.Data.Channel:
			return errors.New("refusing to sign: the document is for another deployment, app, update or channel")
		case doc.Generation != step.Generation || doc.RolloutBasisPoints != step.BasisPoints:
			return errors.New("refusing to sign: the document doesn't match the step the API describes")
		case doc.Action == signing.ActionActivate && doc.RolloutBasisPoints > d.Data.MaxBasisPoints:
			return errors.New("refusing to sign: the rollout is above the deployment's approved maximum")
		}
		action, rollout, expires = doc.Action, doc.RolloutBasisPoints, doc.ExpiresAt
	}
	key, err := readPrivateKey(keyFile)
	if err != nil {
		return err
	}
	e := signing.NewEnvelope(payloadType, payload)
	if err := e.Sign(key); err != nil {
		return err
	}
	body, err := json.Marshal(e)
	if err != nil {
		return err
	}
	pub, err := c.PublishDeploymentStepWithBodyWithResponse(ctx, project.AppID, depID, step.Id, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if pub.JSON200 == nil {
		return apiError(pub.StatusCode(), pub.Body)
	}
	fmt.Fprintf(env.Stdout, "Published generation %d on %s: %s %s (expires %s)\n", pub.JSON200.Data.Generation, d.Data.Channel, action,
		percentOf(rollout), expires)
	return nil
}

func deployRun(ctx context.Context, env Env, c *apiClient, project projectConfig, depID uuid.UUID, cmd string) error {
	var res interface {
		StatusCode() int
	}
	var d *apiclient.DeploymentEnvelope
	var body []byte
	if cmd == "pause" {
		r, err := c.PauseDeploymentWithResponse(ctx, project.AppID, depID)
		if err != nil {
			return fmt.Errorf("could not reach the API: %w", err)
		}
		res, d, body = r, r.JSON200, r.Body
	} else {
		r, err := c.ResumeDeploymentWithResponse(ctx, project.AppID, depID)
		if err != nil {
			return fmt.Errorf("could not reach the API: %w", err)
		}
		res, d, body = r, r.JSON200, r.Body
	}
	if d == nil {
		return apiError(res.StatusCode(), body)
	}
	fmt.Fprintf(env.Stdout, "Deployment %s is %s.\n", d.Data.Id, d.Data.State)
	return nil
}

// basisPoints reads a percentage (up to two decimals) as 1 to 10000 basis points.
func basisPoints(p string) (int, error) {
	f, err := strconv.ParseFloat(p, 64)
	if err != nil {
		return 0, errors.New("give a percentage such as 5 or 0.5")
	}
	bp := int(math.Round(f * 100))
	if bp < 1 || bp > 10000 || math.Abs(f*100-float64(bp)) > 1e-9 {
		return 0, errors.New("a rollout is 0.01 to 100 percent, with at most two decimals")
	}
	return bp, nil
}

func percentOf(bp int) string { return strconv.FormatFloat(float64(bp)/100, 'f', -1, 64) + "%" }
