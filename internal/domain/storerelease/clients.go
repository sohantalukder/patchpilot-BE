package storerelease

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
)

// Clients opens store clients from opened (unsealed) credentials. The zero
// value talks to Google's and Apple's hosts; tests point it at the fakes in
// internal/storeapi/storetest with the options.
type Clients struct {
	Play     []play.Option
	AppStore []appstore.Option
}

// OpenPlay returns a Play client for a stored service account key file.
func (c Clients) OpenPlay(ctx context.Context, plain []byte) (*play.Client, error) {
	return play.New(ctx, plain, c.Play...)
}

// OpenAppStore returns an App Store Connect client for a stored AppStoreKey.
func (c Clients) OpenAppStore(plain []byte) (*appstore.Client, error) {
	var k AppStoreKey
	if err := json.Unmarshal(plain, &k); err != nil {
		return nil, fmt.Errorf("%w: the stored App Store Connect key is not readable", ErrBadCredential)
	}
	return appstore.New(k.IssuerID, k.KeyID, []byte(k.P8), c.AppStore...)
}
