package cli

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"os"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

// sign signs a root or content payload locally, or adds a signature to an
// envelope that already has some (multi-signer roots and rotations).
func sign(_ context.Context, args []string, env Env) error {
	fs := flags("sign", env)
	typ := fs.String("type", "", "root or content")
	keyFile := fs.String("key", "", "the private key PEM to sign with")
	in := fs.String("in", "", "an unsigned payload, or an envelope to add a signature to")
	out := fs.String("out", "", "where to write the envelope (may equal --in to add a signature in place)")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := required(fs, map[string]string{"type": *typ, "key": *keyFile, "in": *in, "out": *out}); err != nil {
		return err
	}
	payloadType, limit := map[string]string{"root": signing.RootType, "content": signing.ContentType}[*typ], signing.MaxRootEnvelope
	if payloadType == "" {
		return fmt.Errorf("--type must be root or content")
	}
	if *typ == "content" {
		limit = signing.MaxContentEnvelope
	}
	key, err := readPrivateKey(*keyFile)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(*in)
	if err != nil {
		return err
	}
	env2, err := signing.ParseEnvelope(raw, limit)
	if err != nil {
		env2 = signing.NewEnvelope(payloadType, raw)
	} else if env2.PayloadType != payloadType {
		return fmt.Errorf("%s is a %s envelope, not %s", *in, env2.PayloadType, *typ)
	}
	payload, _ := env2.PayloadBytes()
	if err := checkPayload(*typ, payload); err != nil {
		return fmt.Errorf("refusing to sign %s: %w", *in, err)
	}
	if err := env2.Sign(key); err != nil {
		return err
	}
	b, err := json.Marshal(env2)
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		return err
	}
	id, _ := signing.KeyID(&key.PublicKey)
	fmt.Fprintf(env.Stdout, "Signed with %s; %s now has %d signature(s).\n", id, *out, len(env2.Signatures))
	return nil
}

// checkPayload refuses to sign bytes that aren't a valid document of typ.
func checkPayload(typ string, payload []byte) error {
	if typ == "root" {
		_, err := signing.ParseRoot(payload)
		return err
	}
	_, err := signing.ParseManifest(payload)
	return err
}
