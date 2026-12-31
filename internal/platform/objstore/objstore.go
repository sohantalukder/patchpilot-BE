// Package objstore talks to the S3-compatible artifact store (ADR-0006,
// ADR-0013) with one service's own credential. It only offers the operations
// that services need: presigned staging uploads, reading staged bytes,
// conditional writes of verified bytes and deleting staged objects. There is
// no listing and no delete of verified objects.
package objstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"

	"github.com/sohantalukder/patchpilot/internal/platform/config"
)

// ErrNotFound reports a missing object.
var ErrNotFound = errors.New("object not found")

// ErrNoBucket reports an operation on a bucket this Store was not given.
var ErrNoBucket = errors.New("no bucket configured")

// Store is a client for the staging and verified buckets.
type Store struct {
	client   *s3.Client
	presign  *s3.PresignClient
	staging  string
	verified string
	monitor  string
}

// Open returns a Store for cfg. It does not contact the store.
func Open(cfg config.Storage) *Store {
	c := s3.New(s3.Options{
		Region: cfg.Region, BaseEndpoint: aws.String(cfg.Endpoint), UsePathStyle: true,
		Credentials: credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
	})
	return &Store{client: c, presign: s3.NewPresignClient(c), staging: cfg.StagingBucket, verified: cfg.VerifiedBucket, monitor: cfg.MonitorBucket}
}

// Upload is a presigned PUT. Headers must be sent exactly as given.
type Upload struct {
	URL       string
	Headers   map[string]string
	ExpiresAt time.Time
}

// PresignUpload lets the holder PUT exactly size bytes to key in the staging
// bucket until ttl passes. The storage refuses any other length.
func (s *Store) PresignUpload(ctx context.Context, key string, size int64, ttl time.Duration) (Upload, error) {
	expires := time.Now().Add(ttl)
	req, err := s.presign.PresignPutObject(ctx, &s3.PutObjectInput{Bucket: &s.staging, Key: &key, ContentLength: &size},
		s3.WithPresignExpires(ttl))
	if err != nil {
		return Upload{}, fmt.Errorf("presign upload: %w", err)
	}
	return Upload{URL: req.URL, Headers: map[string]string{"Content-Length": strconv.FormatInt(size, 10)}, ExpiresAt: expires}, nil
}

// PresignDownload lets the holder GET the verified object at key until ttl
// passes. A download URL proves nothing about content; devices verify hashes
// and signatures (ADR-0006).
func (s *Store) PresignDownload(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	expires := time.Now().Add(ttl)
	req, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{Bucket: &s.verified, Key: &key}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("presign download: %w", err)
	}
	return req.URL, expires, nil
}

// PresignAttachment is PresignDownload for a file a person saves: the
// response is sent as an attachment named fileName with contentType, so a
// browser never renders it in the app's origin.
func (s *Store) PresignAttachment(ctx context.Context, key, fileName, contentType string, ttl time.Duration) (string, time.Time, error) {
	if s.verified == "" {
		return "", time.Time{}, ErrNoBucket
	}
	expires := time.Now().Add(ttl)
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": fileName})
	req, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{Bucket: &s.verified, Key: &key,
		ResponseContentDisposition: &disposition, ResponseContentType: &contentType}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("presign download: %w", err)
	}
	return req.URL, expires, nil
}

// ReadStaged copies the staged object at key to w, stopping after limit+1
// bytes so the caller can tell an oversize object from an exact one.
func (s *Store) ReadStaged(ctx context.Context, key string, w io.Writer, limit int64) (int64, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.staging, Key: &key})
	if isCode(err, "NoSuchKey", "NotFound") {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("get staged object: %w", err)
	}
	defer out.Body.Close()
	n, err := io.Copy(w, io.LimitReader(out.Body, limit+1))
	if err != nil {
		return n, fmt.Errorf("read staged object: %w", err)
	}
	return n, nil
}

// PutVerified writes body (size bytes) to key in the verified bucket only if
// nothing is there yet. created is false when the key already existed; the
// existing object is left unchanged.
func (s *Store) PutVerified(ctx context.Context, key string, body io.ReadSeeker, size int64) (created bool, err error) {
	_, err = s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: &s.verified, Key: &key, Body: body, ContentLength: &size, IfNoneMatch: aws.String("*"),
	})
	if isStatus(err, http.StatusPreconditionFailed) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("put verified object: %w", err)
	}
	return true, nil
}

// DeleteStaged removes the staged object at key. A missing object is not an error.
func (s *Store) DeleteStaged(ctx context.Context, key string) error {
	if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.staging, Key: &key}); err != nil && !isCode(err, "NoSuchKey", "NotFound") {
		return fmt.Errorf("delete staged object: %w", err)
	}
	return nil
}

// DeleteVerified removes the verified object at key, only when its
// organization is purged (ADR-0038). A missing object is not an error.
func (s *Store) DeleteVerified(ctx context.Context, key string) error {
	if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.verified, Key: &key}); err != nil && !isCode(err, "NoSuchKey", "NotFound") {
		return fmt.Errorf("delete verified object: %w", err)
	}
	return nil
}

func isCode(err error, codes ...string) bool {
	var api smithy.APIError
	if !errors.As(err, &api) {
		return false
	}
	for _, c := range codes {
		if api.ErrorCode() == c {
			return true
		}
	}
	return false
}

func isStatus(err error, status int) bool {
	var re interface{ HTTPStatusCode() int }
	return errors.As(err, &re) && re.HTTPStatusCode() == status
}

// PutMonitor writes data to key in the monitoring bucket, replacing what is there.
func (s *Store) PutMonitor(ctx context.Context, key string, data []byte) error {
	if s.monitor == "" {
		return ErrNoBucket
	}
	size := int64(len(data))
	if _, err := s.client.PutObject(ctx, &s3.PutObjectInput{Bucket: &s.monitor, Key: &key, Body: bytes.NewReader(data), ContentLength: &size}); err != nil {
		return fmt.Errorf("put monitoring object: %w", err)
	}
	return nil
}

// ReadMonitor returns the object at key in the monitoring bucket, at most limit bytes.
func (s *Store) ReadMonitor(ctx context.Context, key string, limit int64) ([]byte, error) {
	if s.monitor == "" {
		return nil, ErrNoBucket
	}
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.monitor, Key: &key})
	if isCode(err, "NoSuchKey", "NotFound") {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get monitoring object: %w", err)
	}
	defer out.Body.Close()
	data, err := io.ReadAll(io.LimitReader(out.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read monitoring object: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("monitoring object %s is over %d bytes", key, limit)
	}
	return data, nil
}

// DeleteMonitor removes the object at key in the monitoring bucket. A missing object is not an error.
func (s *Store) DeleteMonitor(ctx context.Context, key string) error {
	if s.monitor == "" {
		return ErrNoBucket
	}
	if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.monitor, Key: &key}); err != nil && !isCode(err, "NoSuchKey", "NotFound") {
		return fmt.Errorf("delete monitoring object: %w", err)
	}
	return nil
}
