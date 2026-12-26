package appstore

import (
	"context"
	"fmt"
	"net/url"
)

// PhasedState is the state of a 7-day phased release.
type PhasedState string

const (
	PhasedInactive PhasedState = "INACTIVE"
	PhasedActive   PhasedState = "ACTIVE"
	PhasedPaused   PhasedState = "PAUSED"
	PhasedComplete PhasedState = "COMPLETE"
)

// PhasedRelease is a version's phased release.
type PhasedRelease struct {
	ID               string
	State            PhasedState
	CurrentDayNumber int
	StartDate        string
}

type phasedDoc struct {
	ID         string `json:"id"`
	Attributes struct {
		PhasedReleaseState PhasedState `json:"phasedReleaseState"`
		CurrentDayNumber   int         `json:"currentDayNumber"`
		StartDate          string      `json:"startDate"`
	} `json:"attributes"`
}

func (d phasedDoc) phased() PhasedRelease {
	return PhasedRelease{ID: d.ID, State: d.Attributes.PhasedReleaseState, CurrentDayNumber: d.Attributes.CurrentDayNumber, StartDate: d.Attributes.StartDate}
}

// PhasedRelease reads a version's phased release; nil means it has none.
func (c *Client) PhasedRelease(ctx context.Context, versionID string) (*PhasedRelease, error) {
	var res struct {
		Data *phasedDoc `json:"data"`
	}
	err := c.do(ctx, "GET", "/v1/appStoreVersions/"+url.PathEscape(versionID)+"/appStoreVersionPhasedRelease", nil, &res)
	if isNotFound(err) || (err == nil && res.Data == nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p := res.Data.phased()
	return &p, nil
}

// SetPhasedRelease starts (INACTIVE until the version goes live, or
// ACTIVE), pauses, resumes (ACTIVE) or completes a version's phased release.
func (c *Client) SetPhasedRelease(ctx context.Context, versionID string, state PhasedState) (PhasedRelease, error) {
	cur, err := c.PhasedRelease(ctx, versionID)
	if err != nil {
		return PhasedRelease{}, err
	}
	var res struct {
		Data phasedDoc `json:"data"`
	}
	if cur == nil {
		if state != PhasedInactive && state != PhasedActive {
			return PhasedRelease{}, fmt.Errorf("%w: a phased release starts as INACTIVE or ACTIVE", ErrInvalid)
		}
		err = c.do(ctx, "POST", "/v1/appStoreVersionPhasedReleases", map[string]any{"data": map[string]any{
			"type":          "appStoreVersionPhasedReleases",
			"attributes":    map[string]any{"phasedReleaseState": state},
			"relationships": map[string]any{"appStoreVersion": rel{resource{"appStoreVersions", versionID}}},
		}}, &res)
		return res.Data.phased(), err
	}
	if state != PhasedActive && state != PhasedPaused && state != PhasedComplete {
		return PhasedRelease{}, fmt.Errorf("%w: a started phased release moves to ACTIVE, PAUSED or COMPLETE", ErrInvalid)
	}
	err = c.do(ctx, "PATCH", "/v1/appStoreVersionPhasedReleases/"+url.PathEscape(cur.ID), map[string]any{"data": map[string]any{
		"type":       "appStoreVersionPhasedReleases",
		"id":         cur.ID,
		"attributes": map[string]any{"phasedReleaseState": state},
	}}, &res)
	return res.Data.phased(), err
}
