package signing

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"regexp"
	"strconv"
)

// Envelope is a DSSE envelope: the exact payload bytes and signatures over
// PAE(payloadType, payload).
type Envelope struct {
	PayloadType string      `json:"payloadType"`
	Payload     string      `json:"payload"`
	Signatures  []Signature `json:"signatures"`
}

// Signature is one signer's DER ECDSA signature, base64.
type Signature struct {
	KeyID string `json:"keyid"`
	Sig   string `json:"sig"`
}

var keyIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// PAE is DSSE's pre-authentication encoding of a payload.
func PAE(payloadType string, payload []byte) []byte {
	b := []byte("DSSEv1 " + strconv.Itoa(len(payloadType)) + " " + payloadType + " " + strconv.Itoa(len(payload)) + " ")
	return append(b, payload...)
}

// NewEnvelope wraps payload without signatures.
func NewEnvelope(payloadType string, payload []byte) *Envelope {
	return &Envelope{PayloadType: payloadType, Payload: base64.StdEncoding.EncodeToString(payload), Signatures: []Signature{}}
}

// Sign adds key's signature over the envelope's payload, replacing an
// earlier signature by the same key.
func (e *Envelope) Sign(key *ecdsa.PrivateKey) error {
	payload, err := e.PayloadBytes()
	if err != nil {
		return err
	}
	id, err := KeyID(&key.PublicKey)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(PAE(e.PayloadType, payload))
	sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	if err != nil {
		return err
	}
	out := []Signature{}
	for _, s := range e.Signatures {
		if s.KeyID != id {
			out = append(out, s)
		}
	}
	e.Signatures = append(out, Signature{KeyID: id, Sig: base64.StdEncoding.EncodeToString(sig)})
	return nil
}

// PayloadBytes decodes the payload.
func (e *Envelope) PayloadBytes() ([]byte, error) {
	b, err := base64.StdEncoding.Strict().DecodeString(e.Payload)
	if err != nil {
		return nil, fail(ErrParse, "payload is not base64")
	}
	return b, nil
}

// Marshal encodes the envelope as JSON.
func (e *Envelope) Marshal() ([]byte, error) { return json.Marshal(e) }

// ParseEnvelope strictly decodes an envelope of at most maxBytes with 1 to
// MaxSignatures well-formed signatures. It checks no signature.
func ParseEnvelope(b []byte, maxBytes int) (*Envelope, error) {
	if len(b) > maxBytes {
		return nil, fail(ErrParse, "envelope is larger than %d bytes", maxBytes)
	}
	var e Envelope
	if err := decodeStrict(b, &e); err != nil {
		return nil, err
	}
	if n := len(e.Signatures); n < 1 || n > MaxSignatures {
		return nil, fail(ErrParse, "an envelope carries 1 to %d signatures", MaxSignatures)
	}
	for _, s := range e.Signatures {
		if !keyIDPattern.MatchString(s.KeyID) || len(s.Sig) == 0 || len(s.Sig) > 128 {
			return nil, fail(ErrParse, "malformed signature entry")
		}
	}
	if _, err := e.PayloadBytes(); err != nil {
		return nil, err
	}
	return &e, nil
}

// signers returns the IDs of keys in allowed whose signatures over e verify.
// Signatures by other keys, and invalid ones, are ignored (as in TUF); the
// caller compares the count with a threshold.
func (e *Envelope) signers(allowed map[string]*ecdsa.PublicKey) (map[string]bool, error) {
	payload, err := e.PayloadBytes()
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(PAE(e.PayloadType, payload))
	ok := map[string]bool{}
	for _, s := range e.Signatures {
		pub := allowed[s.KeyID]
		if pub == nil {
			continue
		}
		sig, err := base64.StdEncoding.Strict().DecodeString(s.Sig)
		if err == nil && ecdsa.VerifyASN1(pub, digest[:], sig) {
			ok[s.KeyID] = true
		}
	}
	return ok, nil
}

// decodeStrict rejects duplicate names, unknown fields, trailing data and
// numbers that don't fit the target type (encoding/json/v2 semantics).
func decodeStrict(b []byte, v any) error {
	if err := json.Unmarshal(b, v, json.RejectUnknownMembers(true)); err != nil {
		return fail(ErrParse, "%v", err)
	}
	return nil
}
