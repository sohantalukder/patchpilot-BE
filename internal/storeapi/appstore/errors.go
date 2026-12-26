package appstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

var (
	// ErrBadCredential means the API key is unusable, or Apple refused it.
	ErrBadCredential = errors.New("invalid App Store Connect API key")
	// ErrPermission means the key's role does not allow this call.
	ErrPermission = errors.New("the App Store Connect API key's role is not allowed to do this")
	// ErrAppNotFound means no app with this bundle ID is visible to the key.
	ErrAppNotFound = errors.New("app not found in App Store Connect: create it there first")
	// ErrBetaGroupNotFound means the app has no TestFlight group with that name.
	ErrBetaGroupNotFound = errors.New("no TestFlight group with that name")
	// ErrBuildNotFound means App Store Connect has no such build for the app.
	ErrBuildNotFound = errors.New("build not found in App Store Connect")
	// ErrProcessingFailed means Apple refused or could not process an uploaded build.
	ErrProcessingFailed = errors.New("build processing failed in App Store Connect")
	// ErrInvalid means a request broke a rule checked before any call.
	ErrInvalid = errors.New("invalid App Store Connect request")
)

// APIError is an App Store Connect error answer. Apple's text never holds the token.
type APIError struct {
	Status int
	Code   string
	Detail string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("app store connect: %d %s: %s", e.Status, e.Code, e.Detail)
}

func apiError(status int, body []byte) error {
	var doc struct {
		Errors []struct {
			Code   string `json:"code"`
			Title  string `json:"title"`
			Detail string `json:"detail"`
		} `json:"errors"`
	}
	e := &APIError{Status: status}
	if json.Unmarshal(body, &doc) == nil && len(doc.Errors) > 0 {
		e.Code = doc.Errors[0].Code
		e.Detail = strings.TrimSpace(doc.Errors[0].Title + ". " + doc.Errors[0].Detail)
	}
	switch status {
	case http.StatusUnauthorized:
		return fmt.Errorf("%w: %w", ErrBadCredential, e)
	case http.StatusForbidden:
		return fmt.Errorf("%w: %w", ErrPermission, e)
	}
	return e
}

func isNotFound(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}
