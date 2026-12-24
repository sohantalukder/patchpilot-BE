package fingerprint

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Prefix marks fingerprints of input schema 1.
const Prefix = "rn1-"

// Canonical returns the canonical bytes of in (ADR-0012): JSON with keys in
// byte order, no insignificant whitespace and no HTML escaping. Validate first;
// Canonical does not check the values.
func Canonical(in Inputs) []byte {
	// Inputs declares its fields in key order, and nil lists encode as [].
	if in.ABIs == nil {
		in.ABIs = []string{}
	}
	if in.NativeModules == nil {
		in.NativeModules = []string{}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(in); err != nil {
		panic(err) // only strings, ints, bools and string lists: Encode can't fail
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}

// Of returns the fingerprint of in: Prefix and the hex SHA-256 of its canonical bytes.
func Of(in Inputs) string {
	sum := sha256.Sum256(Canonical(in))
	return Prefix + hex.EncodeToString(sum[:])
}
