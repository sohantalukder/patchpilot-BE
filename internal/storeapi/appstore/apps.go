package appstore

import (
	"context"
	"net/url"
)

// AppID finds the App Store Connect app ID for a bundle ID.
func (c *Client) AppID(ctx context.Context, bundleID string) (string, error) {
	var res struct {
		Data []struct {
			ID         string `json:"id"`
			Attributes struct {
				BundleID string `json:"bundleId"`
			} `json:"attributes"`
		} `json:"data"`
	}
	q := url.Values{"filter[bundleId]": {bundleID}, "fields[apps]": {"bundleId"}}
	if err := c.do(ctx, "GET", "/v1/apps?"+q.Encode(), nil, &res); err != nil {
		return "", err
	}
	// The filter can match by prefix; only an exact match counts.
	for _, a := range res.Data {
		if a.Attributes.BundleID == bundleID {
			return a.ID, nil
		}
	}
	return "", ErrAppNotFound
}
