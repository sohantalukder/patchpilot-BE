package appstore_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
)

func TestUploadSendsEveryPartAndCommitsTheChecksum(t *testing.T) {
	c, fake, appID := newClient(t)
	ipa := make([]byte, 200<<10+17) // four parts of 64 KiB, the last one short
	_, _ = rand.Read(ipa)
	var sent []int64
	id, err := c.UploadBuild(context.Background(), appstore.BuildUpload{AppID: appID, Version: "1.2.0", BuildNumber: "45", FileName: "App.ipa", File: bytes.NewReader(ipa), Size: int64(len(ipa))},
		func(s, total int64) { sent = append(sent, s) })
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(fake.UploadedBytes(id), ipa) {
		t.Fatal("the uploaded bytes differ from the file")
	}
	if len(sent) != 4 || sent[3] != int64(len(ipa)) {
		t.Fatalf("progress %v", sent)
	}
	if fake.PartsCarriedToken() {
		t.Fatal("a presigned part request carried the API token")
	}
	b, err := c.WaitForBuild(context.Background(), id)
	if err != nil || b.ProcessingState != "VALID" || b.BuildNumber != "45" {
		t.Fatalf("build %+v, %v", b, err)
	}
	found, err := c.FindBuild(context.Background(), appID, "1.2.0", "45")
	if err != nil || found.ID != b.ID {
		t.Fatalf("FindBuild = %+v, %v", found, err)
	}
	if _, err := c.FindBuild(context.Background(), appID, "1.2.0", "46"); !errors.Is(err, appstore.ErrBuildNotFound) {
		t.Fatalf("missing build: %v", err)
	}
}

func TestAFailedUploadIsReported(t *testing.T) {
	c, fake, appID := newClient(t)
	fake.FailNextUpload("ITMS-90062")
	id, err := c.UploadBuild(context.Background(), appstore.BuildUpload{AppID: appID, Version: "1.2.0", BuildNumber: "45", FileName: "App.ipa", File: bytes.NewReader([]byte("ipa")), Size: 3}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.WaitForBuild(context.Background(), id)
	if !errors.Is(err, appstore.ErrProcessingFailed) || !bytes.Contains([]byte(err.Error()), []byte("ITMS-90062")) {
		t.Fatalf("err = %v", err)
	}
}

func TestAnInvalidBuildIsReported(t *testing.T) {
	c, fake, appID := newClient(t)
	fake.SetBuildOutcome("INVALID")
	id, err := c.UploadBuild(context.Background(), appstore.BuildUpload{AppID: appID, Version: "1.2.0", BuildNumber: "45", FileName: "App.ipa", File: bytes.NewReader([]byte("ipa")), Size: 3}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.WaitForBuild(context.Background(), id); !errors.Is(err, appstore.ErrProcessingFailed) {
		t.Fatalf("err = %v", err)
	}
}

func TestUploadChecksItsInput(t *testing.T) {
	c, _, appID := newClient(t)
	_, err := c.UploadBuild(context.Background(), appstore.BuildUpload{AppID: appID, Version: "1.2.0", FileName: "App.ipa", File: bytes.NewReader([]byte("ipa")), Size: 3}, nil)
	if !errors.Is(err, appstore.ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
}
