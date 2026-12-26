package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
)

// approved runs do once PatchPilot allows the action. Without --request it
// asks first: an allowed step runs now, and one that needs approval is
// printed and stops with errApprovalPending. With --request it claims that
// approved request, runs do, and records how it went. In CLI-only mode this
// is a team rule the CLI keeps; the store itself doesn't enforce it (ADR-0031 §3).
func (s *storeSession) approved(ctx context.Context, in apiclient.StoreActionInput, what string, do func() error) error {
	in.Platform = apiclient.Platform(s.platform)
	if s.request != "" {
		return s.runRequest(ctx, in, do)
	}
	res, err := s.c.CheckStoreActionWithResponse(ctx, s.appID, in)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	if res.JSON200.Data.Decision == "allowed" {
		return do()
	}
	req := res.JSON200.Data.Request
	if req == nil {
		return errors.New("the API asked for approval without a request")
	}
	fmt.Fprintf(s.env.Stdout, "Approval needed to %s.\nRequest %s (digest %s), expires %s.\n", what, req.Id, req.ApprovalDigest, req.ExpireTime.Format("2006-01-02 15:04 MST"))
	fmt.Fprintf(s.env.Stdout, "Ask another member to approve it in the console (the app's Store page), then run the same command with --request %s\n", req.Id)
	return errApprovalPending
}

// runRequest uses an approved request once: it must describe exactly this
// command's change, is claimed with its digest, and is finished whatever
// the store answers.
func (s *storeSession) runRequest(ctx context.Context, in apiclient.StoreActionInput, do func() error) error {
	id, err := uuid.Parse(s.request)
	if err != nil {
		return fmt.Errorf("--request must be a request ID")
	}
	got, err := s.c.GetStoreActionWithResponse(ctx, s.appID, id)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if got.JSON200 == nil {
		return apiError(got.StatusCode(), got.Body)
	}
	a := got.JSON200.Data
	if err := matchRequest(a, s.appID, in); err != nil {
		return err
	}
	claim, err := s.c.ClaimStoreActionWithResponse(ctx, s.appID, id, apiclient.ClaimStoreActionRequest{ApprovalDigest: a.ApprovalDigest})
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if claim.JSON200 == nil {
		return apiError(claim.StatusCode(), claim.Body)
	}
	runErr := do()
	outcome, msg := apiclient.FinishStoreActionRequestOutcomeSucceeded, "done by the CLI"
	if runErr != nil {
		outcome, msg = apiclient.FinishStoreActionRequestOutcomeFailed, runErr.Error()
	}
	fin, err := s.c.FinishStoreActionWithResponse(ctx, s.appID, id, apiclient.FinishStoreActionRequest{Outcome: outcome, Message: &msg})
	if err == nil && fin.JSON200 == nil {
		err = apiError(fin.StatusCode(), fin.Body)
	}
	if err != nil {
		fmt.Fprintf(s.env.Stderr, "warning: PatchPilot did not record how request %s went: %v\n", id, err)
	}
	return runErr
}

// actionFields are the parts of a canonical request that say what changes.
type actionFields struct {
	AppID        string  `json:"appId"`
	Platform     string  `json:"platform"`
	Op           string  `json:"op"`
	Track        string  `json:"track,omitempty"`
	VersionCodes []int64 `json:"versionCodes,omitempty"`
	UserFraction float64 `json:"userFraction,omitempty"`
	Priority     *int64  `json:"inAppUpdatePriority,omitempty"`
	AppVersion   string  `json:"appVersion,omitempty"`
	Build        string  `json:"build,omitempty"`
	Phased       bool    `json:"phased,omitempty"`
}

// matchRequest checks that the approved canonical request hashes to its
// digest and asks for exactly the change this command would make.
func matchRequest(a apiclient.StoreAction, appID uuid.UUID, in apiclient.StoreActionInput) error {
	sum := sha256.Sum256([]byte(a.CanonicalRequest))
	if hex.EncodeToString(sum[:]) != a.ApprovalDigest {
		return fmt.Errorf("request %s: its digest doesn't match its canonical request; refusing to run it", a.Id)
	}
	var got actionFields
	if err := json.Unmarshal([]byte(a.CanonicalRequest), &got); err != nil {
		return fmt.Errorf("request %s has an unreadable canonical request", a.Id)
	}
	want := actionFields{AppID: appID.String(), Platform: string(in.Platform), Op: string(in.Op), Track: deref(in.Track),
		UserFraction: deref(in.UserFraction), Priority: in.InAppUpdatePriority, AppVersion: deref(in.AppVersion), Build: deref(in.Build), Phased: deref(in.Phased)}
	if in.VersionCodes != nil {
		want.VersionCodes = *in.VersionCodes
	}
	if !reflect.DeepEqual(got, want) {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		return fmt.Errorf("request %s was approved for a different change, so it was not used:\n  approved:     %s\n  this command: %s\nrun the command that matches it, or run this one without --request to ask for a new approval", a.Id, g, w)
	}
	return nil
}
