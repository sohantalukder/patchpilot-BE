package play

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"golang.org/x/oauth2"
	"google.golang.org/api/googleapi"
)

var (
	// ErrBadCredential means the key file is not a usable service account key, or Google refused it.
	ErrBadCredential = errors.New("invalid Google Play service account key")
	// ErrAppNotFound means Play has no app with this package name the account can see.
	ErrAppNotFound = errors.New("app not found in Play Console: create it and upload the first build by hand")
	// ErrPermission means the service account lacks a Play Console permission for this app.
	ErrPermission = errors.New("the service account is not allowed to do this in Play Console: check its app permissions")
	// ErrReviewInProgress means Play refused the commit because changes are in review; PatchPilot never cancels a review.
	ErrReviewInProgress = errors.New("a review is in progress in Play Console: wait for it to finish, then try again")
	// ErrEditConflict means another change to the app replaced this edit, twice in a row.
	ErrEditConflict = errors.New("another change to this app in Play Console replaced this one: try again")
	// ErrTrackNotFound means the track name does not exist for this app.
	ErrTrackNotFound = errors.New("track not found in Play Console")
	// ErrInvalidRelease means the release asked for breaks a Play rule checked before any call.
	ErrInvalidRelease = errors.New("invalid release")
)

// mapError turns a Google API error into one of the errors above where one
// fits. Google's message is kept: it never holds the key or the token.
func mapError(err error) error {
	if err == nil {
		return nil
	}
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		return fmt.Errorf("%w: Google refused it (%s)", ErrBadCredential, re.ErrorCode)
	}
	var ge *googleapi.Error
	if !errors.As(err, &ge) {
		return err
	}
	switch {
	case isEditInvalid(ge):
		return fmt.Errorf("%w (google: %s)", ErrEditConflict, ge.Message)
	case ge.Code == http.StatusUnauthorized:
		return fmt.Errorf("%w (google: %s)", ErrBadCredential, ge.Message)
	case ge.Code == http.StatusForbidden:
		return fmt.Errorf("%w (google: %s)", ErrPermission, ge.Message)
	}
	return fmt.Errorf("google play: %d %s", ge.Code, ge.Message)
}

// isEditInvalid spots an edit that another commit or Play itself ended.
// Google documents no reason code for this, so the message is matched too.
func isEditInvalid(ge *googleapi.Error) bool {
	if ge.Code == http.StatusConflict {
		return true
	}
	for _, it := range ge.Errors {
		if strings.HasPrefix(it.Reason, "edit") {
			return true
		}
	}
	m := strings.ToLower(ge.Message)
	return strings.Contains(m, "edit") && (strings.Contains(m, "deleted") || strings.Contains(m, "expired") ||
		strings.Contains(m, "no longer valid") || strings.Contains(m, "conflict"))
}

// isReviewInProgress spots the commit refusal that
// changesInReviewBehavior=ERROR_IF_IN_REVIEW causes.
func isReviewInProgress(err error) bool {
	var ge *googleapi.Error
	if !errors.As(err, &ge) || ge.Code >= 500 {
		return false
	}
	return strings.Contains(strings.ToLower(ge.Message), "review")
}

func isNotFound(err error) bool {
	var ge *googleapi.Error
	return errors.As(err, &ge) && ge.Code == http.StatusNotFound
}
