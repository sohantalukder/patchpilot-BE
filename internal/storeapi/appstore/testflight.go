package appstore

import (
	"context"
	"fmt"
	"net/url"
)

// AddToBetaGroup adds a processed build to the app's TestFlight group with this exact name.
func (c *Client) AddToBetaGroup(ctx context.Context, appID, buildID, group string) error {
	var res struct {
		Data []struct {
			ID         string `json:"id"`
			Attributes struct {
				Name string `json:"name"`
			} `json:"attributes"`
		} `json:"data"`
	}
	q := url.Values{"filter[app]": {appID}, "filter[name]": {group}, "fields[betaGroups]": {"name"}}
	if err := c.do(ctx, "GET", "/v1/betaGroups?"+q.Encode(), nil, &res); err != nil {
		return err
	}
	for _, g := range res.Data {
		if g.Attributes.Name == group {
			return c.do(ctx, "POST", "/v1/betaGroups/"+url.PathEscape(g.ID)+"/relationships/builds",
				map[string]any{"data": []resource{{"builds", buildID}}}, nil)
		}
	}
	return fmt.Errorf("%w: %q", ErrBetaGroupNotFound, group)
}
