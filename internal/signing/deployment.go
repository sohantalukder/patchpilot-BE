package signing

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json/v2"
	"math"
	"regexp"
	"slices"
	"time"
)

// Deployment actions.
const (
	ActionActivate = "activate"
	ActionWithdraw = "withdraw"
)

// ClockSkew is how far a device clock may be ahead of notBefore.
const ClockSkew = 5 * time.Minute

// MaxDeploymentWindow bounds notBefore..expiresAt.
const MaxDeploymentWindow = 366 * 24 * time.Hour

// Deployment is deployment metadata: which signed content runs on one
// target (app, platform, runtime, channel), for which share of
// installations, from which generation on.
type Deployment struct {
	DeploymentVersion  int    `json:"deploymentVersion"`
	DeploymentID       string `json:"deploymentId"`
	AppID              string `json:"appId"`
	Platform           string `json:"platform"`
	RuntimeID          string `json:"runtimeId"`
	Channel            string `json:"channel"`
	Generation         int64  `json:"generation"`
	Action             string `json:"action"`
	UpdateID           string `json:"updateId"`
	ContentDigest      string `json:"contentDigest"`
	RolloutBasisPoints int    `json:"rolloutBasisPoints"`
	RolloutSeed        string `json:"rolloutSeed"`
	NotBefore          string `json:"notBefore"`
	ExpiresAt          string `json:"expiresAt"`
	PolicyVersion      int    `json:"policyVersion"`
	ApprovalDigest     string `json:"approvalDigest"`

	notBefore, expires time.Time
}

var seedPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

// NotBeforeTime and ExpiresTime are the parsed validity window.
func (d *Deployment) NotBeforeTime() time.Time { return d.notBefore }
func (d *Deployment) ExpiresTime() time.Time   { return d.expires }

// BuildDeployment checks d and returns its canonical bytes, the bytes that get signed.
func BuildDeployment(d Deployment) ([]byte, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	return json.Marshal(d)
}

// ParseDeployment strictly decodes and checks a deployment payload. It checks no signature.
func ParseDeployment(payload []byte) (*Deployment, error) {
	var d Deployment
	if err := decodeStrict(payload, &d); err != nil {
		return nil, err
	}
	if err := d.check(); err != nil {
		return nil, err
	}
	return &d, nil
}

func (d *Deployment) check() error {
	switch {
	case d.DeploymentVersion != 1:
		return fail(ErrParse, "deploymentVersion must be 1")
	case !uuidPattern.MatchString(d.DeploymentID) || !uuidPattern.MatchString(d.AppID) || !uuidPattern.MatchString(d.RuntimeID) || !uuidPattern.MatchString(d.UpdateID):
		return fail(ErrParse, "deploymentId, appId, runtimeId and updateId must be lowercase UUIDs")
	case d.Platform != "android" && d.Platform != "ios":
		return fail(ErrParse, "platform must be android or ios")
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

// VerifyDeployment checks a deployment envelope against the app's current
// root: root not expired, a threshold of the root's deployment keys signed
// the exact payload, the payload is valid, for the root's app, on a channel
// the root lets deployment keys sign for, and valid at now (allowing ClockSkew).
func VerifyDeployment(root *Root, env *Envelope, now time.Time) (*Deployment, error) {
	if env.PayloadType != DeploymentType {
		return nil, fail(ErrPayloadType, "want %s", DeploymentType)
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
	d, err := ParseDeployment(payload)
	if err != nil {
		return nil, err
	}
	switch {
	case d.AppID != root.AppID:
		return nil, fail(ErrApp, "deployment is for another app")
	case !slices.Contains(root.Roles.Deployment.Channels, d.Channel):
		return nil, fail(ErrScope, "the root does not let deployment keys sign for channel %q", d.Channel)
	case now.Add(ClockSkew).Before(d.notBefore):
		return nil, fail(ErrExpired, "deployment is not valid before %s", d.NotBefore)
	case !now.Before(d.expires):
		return nil, fail(ErrExpired, "deployment expired at %s", d.ExpiresAt)
	}
	return d, nil
}

// CheckDevice is what a device checks after VerifyDeployment: the target is
// its own, the generation is above the highest it accepted, and the content
// it was given is the content the deployment names.
func (d *Deployment) CheckDevice(appID, platform, runtimeID, channel string, storedGeneration int64, contentPayload []byte) error {
	if d.AppID != appID || d.Platform != platform || d.RuntimeID != runtimeID || d.Channel != channel {
		return fail(ErrTarget, "deployment is for %s/%s/%s/%s", d.AppID, d.Platform, d.RuntimeID, d.Channel)
	}
	if d.Generation <= storedGeneration {
		return fail(ErrGeneration, "generation %d is not above %d", d.Generation, storedGeneration)
	}
	if contentPayload != nil {
		sum := sha256.Sum256(contentPayload)
		if hex.EncodeToString(sum[:]) != d.ContentDigest {
			return fail(ErrDigest, "the content is not the content this deployment names")
		}
	}
	return nil
}

// Bucket is an installation's rollout bucket, 0 to 9999 (spec "Rollout bucket").
func Bucket(appID, channel, seed, installationID string) int {
	h := sha256.New()
	for _, s := range []string{appID, channel, seed, installationID} {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(s)))
		h.Write(n[:])
		h.Write([]byte(s))
	}
	return int(binary.BigEndian.Uint64(h.Sum(nil)[:8]) % 10000)
}

// Eligible reports whether an installation in bucket falls inside basisPoints.
func Eligible(bucket, basisPoints int) bool { return bucket < basisPoints }
