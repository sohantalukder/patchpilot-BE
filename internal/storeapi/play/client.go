// Package play publishes Android App Bundles to Google Play through the
// official Android Publisher API v3 (ADR-0031). It never stores the key it
// is given and never puts it in an error.
package play

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	"google.golang.org/api/androidpublisher/v3"
	"google.golang.org/api/option"
)

const (
	googleTokenURL = "https://oauth2.googleapis.com/token"
	// callTimeout bounds each metadata call (edits, tracks, commit).
	callTimeout = time.Minute
	// requestTimeout bounds any single HTTP request, including one upload chunk.
	requestTimeout = 10 * time.Minute
	// chunkSize is the resumable upload chunk: a multiple of Google's 256 KiB minimum.
	chunkSize = 4 << 20
)

// Client calls the Play Developer API as one service account.
type Client struct {
	svc   *androidpublisher.Service
	email string
}

// Option changes how New builds a Client.
type Option func(*settings)

type settings struct {
	baseURL string
	hc      *http.Client
}

// WithTestServer points the client, its token exchange included, at a fake
// Play server (storetest.Play). Tests only: without it the client talks to
// Google's own hosts and nothing else.
func WithTestServer(baseURL string, hc *http.Client) Option {
	return func(s *settings) { s.baseURL, s.hc = baseURL, hc }
}

// New checks credentialJSON (a service account key file) and returns a
// client that signs in with it.
func New(ctx context.Context, credentialJSON []byte, opts ...Option) (*Client, error) {
	var s settings
	for _, o := range opts {
		o(&s)
	}
	conf, err := parseCredentials(credentialJSON)
	if err != nil {
		return nil, err
	}
	// Pinned: a key file can name any token_uri, and the signed assertion must only go to Google.
	conf.TokenURL = googleTokenURL
	base := &http.Client{Timeout: requestTimeout}
	if s.baseURL != "" {
		conf.TokenURL = s.baseURL + "/token"
		base = s.hc
	}
	// The token source outlives ctx, so it gets its own background context.
	hc := conf.Client(context.WithValue(context.Background(), oauth2.HTTPClient, base))
	hc.Timeout = requestTimeout
	// A discarding logger: GOOGLE_SDK_GO_LOGGING_LEVEL must not turn on request logging here.
	svcOpts := []option.ClientOption{option.WithHTTPClient(hc), option.WithLogger(slog.New(slog.DiscardHandler))}
	if s.baseURL != "" {
		svcOpts = append(svcOpts, option.WithEndpoint(s.baseURL+"/"))
	}
	svc, err := androidpublisher.NewService(ctx, svcOpts...)
	if err != nil {
		return nil, fmt.Errorf("play client: %w", err)
	}
	return &Client{svc: svc, email: conf.Email}, nil
}

// Account is the service account's email, safe to show as a hint.
func (c *Client) Account() string { return c.email }
