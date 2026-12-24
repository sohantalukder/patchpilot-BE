package cli

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"os"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

// keys handles `keys generate` and `keys show`. Private keys stay on this
// machine: no command sends one anywhere (ADR-0014).
func keys(_ context.Context, args []string, env Env) error {
	if len(args) == 0 || (args[0] != "generate" && args[0] != "show") {
		fmt.Fprint(env.Stderr, "usage: patchpilot keys generate --out <file> | patchpilot keys show --key <file>\n")
		return errUsage
	}
	fs := flags("keys "+args[0], env)
	out := fs.String("out", "", "where to write the new private key (the public key goes to <file>.pub)")
	keyFile := fs.String("key", "", "a private or public key PEM file")
	if err := parse(fs, args[1:]); err != nil {
		return err
	}
	if args[0] == "show" {
		if err := required(fs, map[string]string{"key": *keyFile}); err != nil {
			return err
		}
		b, err := os.ReadFile(*keyFile)
		if err != nil {
			return err
		}
		pub, err := signing.ParsePublicKeyPEM(b)
		if err != nil {
			return err
		}
		return printKey(env, pub)
	}
	if err := required(fs, map[string]string{"out": *out}); err != nil {
		return err
	}
	key, err := signing.GenerateKey()
	if err != nil {
		return err
	}
	priv, _ := signing.EncodePrivateKeyPEM(key)
	pub, _ := signing.EncodePublicKeyPEM(&key.PublicKey)
	if err := writeNew(*out, priv, 0o600); err != nil {
		return err
	}
	if err := writeNew(*out+".pub", pub, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Private key: %s (mode 0600; keep it offline for root keys, never commit or upload it)\nPublic key:  %s.pub\n", *out, *out)
	return printKey(env, &key.PublicKey)
}

func printKey(env Env, pub *ecdsa.PublicKey) error {
	id, err := signing.KeyID(pub)
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Key ID:      %s\n", id)
	return nil
}

// writeNew creates path with mode and refuses to overwrite anything.
func writeNew(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s already exists; refusing to overwrite a key", path)
	}
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// readPrivateKey loads a signing key and refuses files other users can read.
func readPrivateKey(path string) (*ecdsa.PrivateKey, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s is readable by other users (mode %o); run chmod 600 on it", path, st.Mode().Perm())
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return signing.ParsePrivateKeyPEM(b)
}
