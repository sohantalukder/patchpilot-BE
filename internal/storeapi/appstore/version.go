package appstore

import (
	"context"
	"net/url"
)

// Version is an App Store version of an app.
type Version struct {
	ID            string
	VersionString string
	// State is Apple's appVersionState, e.g. PREPARE_FOR_SUBMISSION,
	// WAITING_FOR_REVIEW, IN_REVIEW, PENDING_DEVELOPER_RELEASE, READY_FOR_DISTRIBUTION.
	State string
}

type versionDoc struct {
	ID         string `json:"id"`
	Attributes struct {
		VersionString   string `json:"versionString"`
		AppVersionState string `json:"appVersionState"`
	} `json:"attributes"`
}

func (d versionDoc) version() Version {
	return Version{ID: d.ID, VersionString: d.Attributes.VersionString, State: d.Attributes.AppVersionState}
}

// EnsureVersion returns the app's iOS version with this version string,
// creating it when there is none.
func (c *Client) EnsureVersion(ctx context.Context, appID, versionString string) (Version, error) {
	var list struct {
		Data []versionDoc `json:"data"`
	}
	q := url.Values{"filter[versionString]": {versionString}, "filter[platform]": {"IOS"}}
	if err := c.do(ctx, "GET", "/v1/apps/"+url.PathEscape(appID)+"/appStoreVersions?"+q.Encode(), nil, &list); err != nil {
		return Version{}, err
	}
	for _, v := range list.Data {
		if v.Attributes.VersionString == versionString {
			return v.version(), nil
		}
	}
	var created struct {
		Data versionDoc `json:"data"`
	}
	err := c.do(ctx, "POST", "/v1/appStoreVersions", map[string]any{"data": map[string]any{
		"type":          "appStoreVersions",
		"attributes":    map[string]any{"platform": "IOS", "versionString": versionString},
		"relationships": map[string]any{"app": rel{resource{"apps", appID}}},
	}}, &created)
	return created.Data.version(), err
}

// Version reads one App Store version.
func (c *Client) Version(ctx context.Context, versionID string) (Version, error) {
	var res struct {
		Data versionDoc `json:"data"`
	}
	err := c.do(ctx, "GET", "/v1/appStoreVersions/"+url.PathEscape(versionID), nil, &res)
	return res.Data.version(), err
}

// AttachBuild makes buildID the build of an App Store version.
func (c *Client) AttachBuild(ctx context.Context, versionID, buildID string) error {
	return c.do(ctx, "PATCH", "/v1/appStoreVersions/"+url.PathEscape(versionID)+"/relationships/build",
		rel{resource{"builds", buildID}}, nil)
}

// Versions lists an app's iOS App Store versions: at most 20, in Apple's order.
func (c *Client) Versions(ctx context.Context, appID string) ([]Version, error) {
	var list struct {
		Data []versionDoc `json:"data"`
	}
	q := url.Values{"filter[platform]": {"IOS"}, "limit": {"20"}}
	err := c.do(ctx, "GET", "/v1/apps/"+url.PathEscape(appID)+"/appStoreVersions?"+q.Encode(), nil, &list)
	out := make([]Version, 0, len(list.Data))
	for _, v := range list.Data {
		out = append(out, v.version())
	}
	return out, err
}

// VersionBuild reads the build attached to an App Store version; nil when none is.
func (c *Client) VersionBuild(ctx context.Context, versionID string) (*Build, error) {
	var res struct {
		Data *buildDoc `json:"data"`
	}
	if err := c.do(ctx, "GET", "/v1/appStoreVersions/"+url.PathEscape(versionID)+"/build", nil, &res); err != nil || res.Data == nil {
		return nil, err
	}
	b := res.Data.build()
	return &b, nil
}
