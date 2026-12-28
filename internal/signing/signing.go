// Package signing implements the update protocol's trust documents
// (ADR-0005, ADR-0014, docs/spec/update-protocol-v1.md): P-256 keys, DSSE
// envelopes, root documents, content manifests, deployment steps, and the
// data protocol's manifests and steps (docs/spec/data-protocol-v1.md). The
// server and the CLI share it; it uses only the standard library's cryptography.
package signing

import (
	"errors"
	"fmt"
)

// Payload types of the signed documents.
const (
	RootType       = "application/vnd.patchpilot.root.v1+json"
	ContentType    = "application/vnd.patchpilot.content.v1+json"
	DeploymentType = "application/vnd.patchpilot.deployment.v1+json"
	DataType       = "application/vnd.patchpilot.data.v1+json"
	DataDeployType = "application/vnd.patchpilot.datadeploy.v1+json"
)

// Limits from the protocol spec.
const (
	MaxRootEnvelope       = 64 << 10
	MaxDeploymentEnvelope = 16 << 10
	MaxContentEnvelope    = 1 << 20
	MaxDataEnvelope       = 1 << 20
	MaxDataDeployEnvelope = 16 << 10
	MaxSignatures         = 4
	MaxKeys               = 32
	MaxArtifacts          = 2000
	MaxPathBytes          = 512
)

// Failure classes. Every verification error wraps exactly one of them, so
// callers and the cross-language test vectors can compare outcomes.
var (
	ErrParse       = errors.New("parse")
	ErrPayloadType = errors.New("payload_type")
	ErrSignature   = errors.New("signature")
	ErrThreshold   = errors.New("threshold")
	ErrVersion     = errors.New("version")
	ErrApp         = errors.New("app")
	ErrExpired     = errors.New("expired")
	ErrTarget      = errors.New("target")
	ErrDigest      = errors.New("digest")
	ErrPath        = errors.New("path")
	ErrScope       = errors.New("scope")
	ErrGeneration  = errors.New("generation")
)

// Code is the failure class of err ("ok" for nil), as used by the test vectors.
func Code(err error) string {
	if err == nil {
		return "ok"
	}
	for _, e := range []error{ErrParse, ErrPayloadType, ErrSignature, ErrThreshold, ErrVersion, ErrApp, ErrExpired, ErrTarget, ErrDigest, ErrPath, ErrScope, ErrGeneration, ErrLimit, ErrComponent, ErrAction, ErrBinding} {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return "unknown"
}

func fail(class error, format string, args ...any) error {
	return fmt.Errorf("%w: %s", class, fmt.Sprintf(format, args...))
}
