package appstore

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// SubmitForReview puts an App Store version in a review submission and
// submits it. An open (READY_FOR_REVIEW) submission is reused, since Apple
// allows one per platform. Nothing here cancels or replaces a submission
// that is already waiting for or in review.
func (c *Client) SubmitForReview(ctx context.Context, appID, versionID string) (string, error) {
	var open struct {
		Data []resource `json:"data"`
	}
	q := url.Values{"filter[app]": {appID}, "filter[platform]": {"IOS"}, "filter[state]": {"READY_FOR_REVIEW"}}
	if err := c.do(ctx, "GET", "/v1/reviewSubmissions?"+q.Encode(), nil, &open); err != nil {
		return "", err
	}
	var id string
	reused := len(open.Data) > 0
	if reused {
		id = open.Data[0].ID
	} else {
		var created struct {
			Data resource `json:"data"`
		}
		err := c.do(ctx, "POST", "/v1/reviewSubmissions", map[string]any{"data": map[string]any{
			"type":          "reviewSubmissions",
			"attributes":    map[string]any{"platform": "IOS"},
			"relationships": map[string]any{"app": rel{resource{"apps", appID}}},
		}}, &created)
		if err != nil {
			return "", err
		}
		id = created.Data.ID
	}

	err := c.do(ctx, "POST", "/v1/reviewSubmissionItems", map[string]any{"data": map[string]any{
		"type": "reviewSubmissionItems",
		"relationships": map[string]any{
			"reviewSubmission": rel{resource{"reviewSubmissions", id}},
			"appStoreVersion":  rel{resource{"appStoreVersions", versionID}},
		},
	}}, nil)
	// A reused submission may already hold this version from an earlier, interrupted run.
	var ae *APIError
	if err != nil && !(reused && errors.As(err, &ae) && ae.Status == http.StatusConflict) {
		return "", err
	}

	return id, c.do(ctx, "PATCH", "/v1/reviewSubmissions/"+url.PathEscape(id), map[string]any{"data": map[string]any{
		"type":       "reviewSubmissions",
		"id":         id,
		"attributes": map[string]any{"submitted": true},
	}}, nil)
}
