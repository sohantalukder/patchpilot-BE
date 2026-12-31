//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/jobs"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// s3URLEnv is the local SeaweedFS S3 endpoint, set by `make integration`.
const s3URLEnv = "PP_TEST_S3_URL"

// storageFor is the storage configuration of one SeaweedFS identity
// (infra/docker/seaweedfs/s3.json), with both buckets named.
func storageFor(t *testing.T, identity string) config.Storage {
	t.Helper()
	u := os.Getenv(s3URLEnv)
	if u == "" {
		t.Fatalf("%s not set; run `make integration`", s3URLEnv)
	}
	return config.Storage{Endpoint: u, Region: "auto", AccessKeyID: identity, SecretAccessKey: identity + "-local-dev-only",
		StagingBucket: "pp-staging", VerifiedBucket: "pp-verified"}
}

func testStore(t *testing.T, identity string) *objstore.Store {
	return objstore.Open(storageFor(t, identity))
}

// testMonitorStore is the monitoring bucket with its own identity (ADR-0036 §20).
func testMonitorStore(t *testing.T) *objstore.Store {
	c := storageFor(t, "pp-monitor")
	c.StagingBucket, c.VerifiedBucket, c.MonitorBucket = "", "", "pp-monitor"
	return objstore.Open(c)
}

// testMonitorReadStore is customer-api's read-only view of the monitoring bucket (attachments/ only).
func testMonitorReadStore(t *testing.T) *objstore.Store {
	c := storageFor(t, "pp-monitor-read")
	c.StagingBucket, c.VerifiedBucket, c.MonitorBucket = "", "", "pp-monitor"
	return objstore.Open(c)
}

// rawS3 is a plain S3 client with one identity, for checks objstore doesn't offer.
func rawS3(t *testing.T, identity string) *s3.Client {
	c := storageFor(t, identity)
	return s3.New(s3.Options{Region: c.Region, BaseEndpoint: aws.String(c.Endpoint), UsePathStyle: true,
		Credentials: credentials.NewStaticCredentialsProvider(c.AccessKeyID, c.SecretAccessKey, "")})
}

func inserter(t *testing.T, p *pgxpool.Pool) *river.Client[pgx.Tx] {
	t.Helper()
	c, err := jobs.Inserter(p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// startWorker runs the real worker (pp_worker role, worker storage identity)
// until the test ends.
func startWorker(t *testing.T) *river.Client[pgx.Tx] {
	t.Helper()
	c, err := worker.New(pool(t, workerURL), testStore(t, "pp-worker"), testMonitorStore(t), nil, worker.Webhooks{}, worker.EmailAlerts{}, worker.ContactMail{}, worker.Store{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = c.Stop(ctx)
	})
	return c
}

// hermesFile is a minimal file that starts like Hermes bytecode version 96.
func hermesFile(body string) []byte {
	b := make([]byte, 12, 12+len(body))
	binary.LittleEndian.PutUint64(b, 0x1F1903C103BC1FC6)
	binary.LittleEndian.PutUint32(b[8:], 96)
	return append(b, body...)
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// intent declares an artifact upload and returns the status code and answer.
func intent(t *testing.T, srv *httptest.Server, token, appID, kind string, declared []byte) (int, map[string]any) {
	t.Helper()
	return rest(t, srv, "POST", "/v1/apps/"+appID+"/artifacts", token,
		map[string]any{"kind": kind, "sha256": sha256Hex(declared), "sizeBytes": len(declared)})
}

// put sends data to a presigned upload exactly as the CLI would.
func put(t *testing.T, upload map[string]any, data []byte) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, upload["url"].(string), bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range upload["headers"].(map[string]any) {
		if k != "Content-Length" {
			req.Header.Set(k, v.(string))
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

// upload declares, PUTs and completes one file, and returns the artifact ID.
func upload(t *testing.T, srv *httptest.Server, token, appID, kind string, declared, sent []byte) string {
	t.Helper()
	code, in := intent(t, srv, token, appID, kind, declared)
	if code != 200 || in["upload"] == nil {
		t.Fatalf("intent = %d %v", code, in)
	}
	if code := put(t, in["upload"].(map[string]any), sent); code != 200 {
		t.Fatalf("PUT = %d", code)
	}
	id := in["artifact"].(map[string]any)["id"].(string)
	if code, a := rest(t, srv, "POST", "/v1/apps/"+appID+"/artifacts/"+id+"/complete", token, nil); code != 200 {
		t.Fatalf("complete = %d %v", code, a)
	}
	return id
}

// settled polls an artifact until the worker has decided.
func settled(t *testing.T, srv *httptest.Server, token, appID, id string) map[string]any {
	t.Helper()
	return waitFor(t, srv, token, appID, id, func(status string) bool { return status != "verifying" })
}

// waitFor polls an artifact until done accepts its status.
func waitFor(t *testing.T, srv *httptest.Server, token, appID, id string, done func(status string) bool) map[string]any {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		code, a := rest(t, srv, "GET", "/v1/apps/"+appID+"/artifacts/"+id, token, nil)
		if code != 200 {
			t.Fatalf("GET artifact = %d %v", code, a)
		}
		if done(a["status"].(string)) {
			return a
		}
		if time.Now().After(deadline) {
			t.Fatalf("artifact %s still %v", id, a["status"])
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// readVerified reads a verified object with the delivery identity (read-only on verified).
func readVerified(t *testing.T, key string) ([]byte, error) {
	t.Helper()
	out, err := rawS3(t, "pp-delivery-api").GetObject(context.Background(), &s3.GetObjectInput{Bucket: aws.String("pp-verified"), Key: aws.String(key)})
	if err != nil {
		return nil, err
	}
	defer out.Body.Close()
	return io.ReadAll(out.Body)
}
