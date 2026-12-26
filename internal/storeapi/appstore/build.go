package appstore

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// processingTimeout is how long WaitForBuild waits when ctx has no deadline.
const processingTimeout = time.Hour

// Build is a build as App Store Connect reports it.
type Build struct {
	ID          string
	BuildNumber string
	// ProcessingState is PROCESSING, FAILED, INVALID or VALID.
	ProcessingState string
}

type buildDoc struct {
	ID         string `json:"id"`
	Attributes struct {
		Version         string `json:"version"`
		ProcessingState string `json:"processingState"`
	} `json:"attributes"`
}

func (d buildDoc) build() Build {
	return Build{ID: d.ID, BuildNumber: d.Attributes.Version, ProcessingState: d.Attributes.ProcessingState}
}

// WaitForBuild polls a build upload, then its build, until Apple has
// processed it (VALID). A FAILED upload or a FAILED or INVALID build is
// ErrProcessingFailed with Apple's reasons.
func (c *Client) WaitForBuild(ctx context.Context, uploadID string) (Build, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, processingTimeout)
		defer cancel()
	}
	wait := c.pollEvery
	for {
		b, done, err := c.checkUpload(ctx, uploadID)
		if done || err != nil {
			return b, err
		}
		if err := sleep(ctx, wait); err != nil {
			return Build{}, fmt.Errorf("app store connect: still processing: %w", err)
		}
		wait = min(wait*2, time.Minute)
	}
}

func (c *Client) checkUpload(ctx context.Context, uploadID string) (Build, bool, error) {
	var up struct {
		Data struct {
			Attributes struct {
				State struct {
					State  string `json:"state"`
					Errors []struct {
						Code        string `json:"code"`
						Description string `json:"description"`
					} `json:"errors"`
				} `json:"state"`
			} `json:"attributes"`
			Relationships struct {
				Build struct {
					Data *resource `json:"data"`
				} `json:"build"`
			} `json:"relationships"`
		} `json:"data"`
	}
	if err := c.do(ctx, "GET", "/v1/buildUploads/"+url.PathEscape(uploadID)+"?include=build", nil, &up); err != nil {
		return Build{}, false, err
	}
	st := up.Data.Attributes.State
	if st.State == "FAILED" {
		var why []string
		for _, e := range st.Errors {
			why = append(why, e.Code+": "+e.Description)
		}
		return Build{}, false, fmt.Errorf("%w: %s", ErrProcessingFailed, strings.Join(why, "; "))
	}
	ref := up.Data.Relationships.Build.Data
	if st.State != "COMPLETE" || ref == nil {
		return Build{}, false, nil
	}
	b, err := c.Build(ctx, ref.ID)
	if err != nil {
		return Build{}, false, err
	}
	switch b.ProcessingState {
	case "VALID":
		return b, true, nil
	case "FAILED", "INVALID":
		return b, false, fmt.Errorf("%w: build %s is %s", ErrProcessingFailed, b.BuildNumber, b.ProcessingState)
	}
	return Build{}, false, nil
}

// Build reads one build.
func (c *Client) Build(ctx context.Context, buildID string) (Build, error) {
	var res struct {
		Data buildDoc `json:"data"`
	}
	err := c.do(ctx, "GET", "/v1/builds/"+url.PathEscape(buildID), nil, &res)
	if isNotFound(err) {
		return Build{}, ErrBuildNotFound
	}
	return res.Data.build(), err
}

// FindBuild finds an app's build by version and build number.
func (c *Client) FindBuild(ctx context.Context, appID, version, buildNumber string) (Build, error) {
	var res struct {
		Data []buildDoc `json:"data"`
	}
	q := url.Values{"filter[app]": {appID}, "filter[version]": {buildNumber}, "filter[preReleaseVersion.version]": {version}, "limit": {"1"}}
	if err := c.do(ctx, "GET", "/v1/builds?"+q.Encode(), nil, &res); err != nil {
		return Build{}, err
	}
	if len(res.Data) == 0 {
		return Build{}, ErrBuildNotFound
	}
	return res.Data[0].build(), nil
}
