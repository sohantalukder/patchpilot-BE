// Package appstore is a small App Store Connect API client on the standard
// library (ADR-0031): build uploads, TestFlight groups, versions, review
// submission and phased release. It never stores the key it is given and
// never puts the key or a token in an error.
package appstore

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

const (
	apiBaseURL = "https://api.appstoreconnect.apple.com"
	// callTimeout bounds each API call, retries included.
	callTimeout = time.Minute
	// maxAttempts bounds tries of one call that Apple rate-limits (HTTP 429).
	maxAttempts = 4
	// maxRetryWait caps how long one Retry-After can make us wait.
	maxRetryWait = 20 * time.Second
	// partTimeout bounds sending one upload part.
	partTimeout = 10 * time.Minute
)

// Client calls App Store Connect with one API key.
type Client struct {
	key      *ecdsa.PrivateKey
	keyID    string
	issuerID string
	baseURL  string
	// hc has no overall timeout: every request carries a context deadline instead.
	hc *http.Client
	// pollEvery is the first wait between build processing checks; it doubles up to a minute.
	pollEvery time.Duration
	now       func() time.Time
}

// Option changes how New builds a Client.
type Option func(*Client)

// WithTestServer points the client at a fake App Store Connect server
// (storetest.AppStore) and makes polling fast. Tests only: without it the
// client talks to api.appstoreconnect.apple.com and nothing else.
func WithTestServer(baseURL string, hc *http.Client) Option {
	return func(c *Client) { c.baseURL, c.hc, c.pollEvery = baseURL, hc, 10*time.Millisecond }
}

// New checks a team API key: its issuer ID, key ID and .p8 file (a PKCS#8
// P-256 private key).
func New(issuerID, keyID string, p8 []byte, opts ...Option) (*Client, error) {
	if issuerID == "" || keyID == "" {
		return nil, fmt.Errorf("%w: the issuer ID and key ID are both needed", ErrBadCredential)
	}
	key, err := signing.ParsePrivateKeyPEM(p8)
	if err != nil {
		return nil, fmt.Errorf("%w: the .p8 file is not a P-256 private key", ErrBadCredential)
	}
	c := &Client{key: key, keyID: keyID, issuerID: issuerID, baseURL: apiBaseURL, hc: &http.Client{}, pollEvery: 5 * time.Second, now: time.Now}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

// do sends one JSON:API call and decodes the answer into out (when not
// nil). A 429 is retried after Retry-After (or a short backoff), a bounded
// number of times.
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	for attempt := 1; ; attempt++ {
		res, err := c.send(ctx, method, path, payload)
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
		res.Body.Close()
		if err != nil {
			return fmt.Errorf("app store connect: read %s %s: %w", method, path, err)
		}
		if res.StatusCode == http.StatusTooManyRequests && attempt < maxAttempts {
			if err := sleep(ctx, retryWait(res.Header.Get("Retry-After"), attempt)); err != nil {
				return err
			}
			continue
		}
		if res.StatusCode >= 300 {
			return apiError(res.StatusCode, data)
		}
		if out == nil || len(data) == 0 {
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("app store connect: decode %s %s: %w", method, path, err)
		}
		return nil
	}
}

func (c *Client) send(ctx context.Context, method, path string, payload []byte) (*http.Response, error) {
	token, err := c.token()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.hc.Do(req)
	if err != nil {
		// The URL error names the host and path only; the token is in a header.
		return nil, fmt.Errorf("app store connect: %w", err)
	}
	return res, nil
}

func retryWait(header string, attempt int) time.Duration {
	if s, err := strconv.Atoi(header); err == nil && s >= 0 {
		return min(time.Duration(s)*time.Second, maxRetryWait)
	}
	return min(time.Duration(attempt)*time.Second, maxRetryWait)
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// resource is a JSON:API resource identifier.
type resource struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// rel is a to-one relationship.
type rel struct {
	Data resource `json:"data"`
}
