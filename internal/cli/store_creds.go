package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
)

// maxKeyFile bounds a store key file; real ones are about 2.4 KB.
const maxKeyFile = 8 << 10

// errNoStoreKey means no key was named by flag or environment.
var errNoStoreKey = errors.New("no store key")

// storeKey names the customer's store key. Only paths and IDs live here; the
// key itself is read when a client is opened and never kept, printed or saved.
type storeKey struct{ file, keyID, issuerID string }

func (k *storeKey) register(fs *flag.FlagSet) {
	fs.StringVar(&k.file, "key", "", "the Play service account JSON or App Store Connect .p8 (default $PATCHPILOT_PLAY_KEY_FILE or $PATCHPILOT_ASC_KEY_FILE)")
	fs.StringVar(&k.keyID, "key-id", "", "the App Store Connect key ID (default $PATCHPILOT_ASC_KEY_ID)")
	fs.StringVar(&k.issuerID, "issuer-id", "", "the App Store Connect issuer ID (default $PATCHPILOT_ASC_ISSUER_ID)")
}

func or(v, fallback string) string {
	if v != "" {
		return v
	}
	return fallback
}

// openPlay opens a Play client with the key from --key or PATCHPILOT_PLAY_KEY_FILE.
func openPlay(ctx context.Context, env Env, k storeKey) (*play.Client, error) {
	path := or(k.file, env.Getenv("PATCHPILOT_PLAY_KEY_FILE"))
	if path == "" {
		return nil, fmt.Errorf("%w: pass --key <service-account.json> or set PATCHPILOT_PLAY_KEY_FILE", errNoStoreKey)
	}
	b, err := readKeyFile(path)
	if err != nil {
		return nil, err
	}
	return play.New(ctx, b, env.Stores.Play...)
}

// openAppStore opens an App Store Connect client with the key from the flags or PATCHPILOT_ASC_*.
func openAppStore(env Env, k storeKey) (*appstore.Client, error) {
	path := or(k.file, env.Getenv("PATCHPILOT_ASC_KEY_FILE"))
	keyID := or(k.keyID, env.Getenv("PATCHPILOT_ASC_KEY_ID"))
	issuer := or(k.issuerID, env.Getenv("PATCHPILOT_ASC_ISSUER_ID"))
	if path == "" {
		return nil, fmt.Errorf("%w: pass --key <AuthKey.p8> --key-id <id> --issuer-id <id>, or set PATCHPILOT_ASC_KEY_FILE, PATCHPILOT_ASC_KEY_ID and PATCHPILOT_ASC_ISSUER_ID", errNoStoreKey)
	}
	b, err := readKeyFile(path)
	if err != nil {
		return nil, err
	}
	return appstore.New(issuer, keyID, b, env.Stores.AppStore...)
}

// readKeyFile reads a key file of at most maxKeyFile bytes. Errors name the path, never the contents.
func readKeyFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("can't read the store key: %w", err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxKeyFile+1))
	if err != nil {
		return nil, fmt.Errorf("can't read the store key %s", path)
	}
	if len(b) > maxKeyFile {
		return nil, fmt.Errorf("%s is too large for a store key file (at most %d KiB)", path, maxKeyFile>>10)
	}
	return b, nil
}
