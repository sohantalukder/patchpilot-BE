package signing

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"math"
	"slices"
	"time"
)

// DataDeployment is a data deployment step: which signed data revision runs
// on one data target (app, platform, schema name and major, channel), for
// which share of installations, from which generation on. It has the fields
// of Deployment except that Schema and RevisionID replace RuntimeID and UpdateID.
type DataDeployment struct {
	DeploymentVersion  int       `json:"deploymentVersion"`
	DeploymentID       string    `json:"deploymentId"`
	AppID              string    `json:"appId"`
	Platform           string    `json:"platform"`
	Schema             SchemaRef `json:"schema"`
	Channel            string    `json:"channel"`
	Generation         int64     `json:"generation"`
	Action             string    `json:"action"`
	RevisionID         string    `json:"revisionId"`
	ContentDigest      string    `json:"contentDigest"`
	RolloutBasisPoints int       `json:"rolloutBasisPoints"`
	RolloutSeed        string    `json:"rolloutSeed"`
	NotBefore          string    `json:"notBefore"`
	ExpiresAt          string    `json:"expiresAt"`
	PolicyVersion      int       `json:"policyVersion"`
	ApprovalDigest     string    `json:"approvalDigest"`

	notBefore, expires time.Time
}

// NotBeforeTime and ExpiresTime are the parsed validity window.
func (d *DataDeployment) NotBeforeTime() time.Time { return d.notBefore }
func (d *DataDeployment) ExpiresTime() time.Time   { return d.expires }

// BuildDataDeployment checks d and returns its canonical bytes, the bytes that get signed.
func BuildDataDeployment(d DataDeployment) ([]byte, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	return json.Marshal(d)
}

// ParseDataDeployment strictly decodes and checks a data deployment payload. It checks no signature.
func ParseDataDeployment(payload []byte) (*DataDeployment, error) {
	var d DataDeployment
	if err := decodeStrict(payload, &d); err != nil {
		return nil, err
	}
	if err := d.check(); err != nil {
		return nil, err
	}
	return &d, nil
}

func (d *DataDeployment) check() error {
	switch {
	case d.DeploymentVersion != 1:
		return fail(ErrParse, "deploymentVersion must be 1")
	case !uuidPattern.MatchString(d.DeploymentID) || !uuidPattern.MatchString(d.AppID) || !uuidPattern.MatchString(d.RevisionID):
		return fail(ErrParse, "deploymentId, appId and revisionId must be lowercase UUIDs")
	case d.Platform != "android" && d.Platform != "ios":
		return fail(ErrParse, "platform must be android or ios")
	case !d.Schema.valid():
		return fail(ErrParse, "schema needs a name like %s and a major of 1 to %d", channelPattern, MaxSchemaMajor)
	case !channelPattern.MatchString(d.Channel):
		return fail(ErrParse, "invalid channel")
	case d.Generation < 1 || d.Generation == math.MaxInt64:
		return fail(ErrParse, "generation must be at least 1 and below the int64 maximum")
	case d.Action != ActionActivate && d.Action != ActionWithdraw:
		return fail(ErrParse, "action must be activate or withdraw")
	case d.Action == ActionActivate && (d.RolloutBasisPoints < 1 || d.RolloutBasisPoints > 10000):
		return fail(ErrParse, "an activation rolls out to 1 to 10000 basis points")
	case d.Action == ActionWithdraw && d.RolloutBasisPoints != 10000:
		return fail(ErrParse, "a withdrawal applies to every installation (10000 basis points)")
	case !digestPattern.MatchString(d.ContentDigest) || !digestPattern.MatchString(d.ApprovalDigest):
		return fail(ErrParse, "contentDigest and approvalDigest must be lowercase hex SHA-256")
	case !seedPattern.MatchString(d.RolloutSeed):
		return fail(ErrParse, "rolloutSeed must be 16 to 128 letters, digits, '_' or '-'")
	case d.PolicyVersion < 1:
		return fail(ErrParse, "policyVersion must be at least 1")
	}
	var err error
	if d.notBefore, err = parseTime(d.NotBefore); err != nil {
		return err
	}
	if d.expires, err = parseTime(d.ExpiresAt); err != nil {
		return err
	}
	if !d.notBefore.Before(d.expires) || d.expires.Sub(d.notBefore) > MaxDeploymentWindow {
		return fail(ErrParse, "notBefore must be before expiresAt, at most 366 days apart")
	}
	return nil
}

// VerifyDataDeployment checks a data deployment envelope against the app's
// current root, in the order VerifyDeployment uses: root not expired, a
// threshold of the root's deployment keys signed the exact payload, the
// payload is valid, for the root's app, on a channel the root lets
// deployment keys sign for, and valid at now (allowing ClockSkew).
func VerifyDataDeployment(root *Root, env *Envelope, now time.Time) (*DataDeployment, error) {
	if env.PayloadType != DataDeployType {
		return nil, fail(ErrPayloadType, "want %s", DataDeployType)
	}
	if !now.Before(root.expires) {
		return nil, fail(ErrExpired, "the trusted root expired at %s", root.ExpiresAt)
	}
	role := Role{KeyIDs: root.Roles.Deployment.KeyIDs, Threshold: root.Roles.Deployment.Threshold}
	if err := threshold(env, root, role); err != nil {
		return nil, err
	}
	payload, err := env.PayloadBytes()
	if err != nil {
		return nil, err
	}
	d, err := ParseDataDeployment(payload)
	if err != nil {
		return nil, err
	}
	switch {
	case d.AppID != root.AppID:
		return nil, fail(ErrApp, "data deployment is for another app")
	case !slices.Contains(root.Roles.Deployment.Channels, d.Channel):
		return nil, fail(ErrScope, "the root does not let deployment keys sign for channel %q", d.Channel)
	case now.Add(ClockSkew).Before(d.notBefore):
		return nil, fail(ErrExpired, "data deployment is not valid before %s", d.NotBefore)
	case !now.Before(d.expires):
		return nil, fail(ErrExpired, "data deployment expired at %s", d.ExpiresAt)
	}
	return d, nil
}

// CheckDevice is what a device checks after VerifyDataDeployment: the
// target is its own, the generation is above the highest it accepted for
// this data target, and the data manifest it was given is the one named.
func (d *DataDeployment) CheckDevice(appID, platform string, schema SchemaRef, channel string, storedGeneration int64, dataPayload []byte) error {
	if d.AppID != appID || d.Platform != platform || d.Schema != schema || d.Channel != channel {
		return fail(ErrTarget, "data deployment is for %s/%s/%s@%d/%s", d.AppID, d.Platform, d.Schema.Name, d.Schema.Major, d.Channel)
	}
	if d.Generation <= storedGeneration {
		return fail(ErrGeneration, "generation %d is not above %d", d.Generation, storedGeneration)
	}
	if dataPayload != nil {
		sum := sha256.Sum256(dataPayload)
		if hex.EncodeToString(sum[:]) != d.ContentDigest {
			return fail(ErrDigest, "the data manifest is not the one this deployment names")
		}
	}
	return nil
}
