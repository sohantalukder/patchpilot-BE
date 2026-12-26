package appstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// BuildUpload describes one .ipa to upload.
type BuildUpload struct {
	AppID       string
	Version     string // CFBundleShortVersionString, e.g. "1.2.0"
	BuildNumber string // CFBundleVersion, e.g. "45"
	FileName    string
	File        io.ReaderAt
	Size        int64
}

type uploadOperation struct {
	Method         string `json:"method"`
	URL            string `json:"url"`
	Offset         int64  `json:"offset"`
	Length         int64  `json:"length"`
	RequestHeaders []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"requestHeaders"`
}

// UploadBuild reserves a build upload, sends the .ipa in the parts Apple
// asks for, and commits it with its SHA-256. It returns the build upload ID
// to pass to WaitForBuild. progress, when not nil, gets the bytes sent so far.
func (c *Client) UploadBuild(ctx context.Context, b BuildUpload, progress func(sent, total int64)) (string, error) {
	if b.AppID == "" || b.Version == "" || b.BuildNumber == "" || b.FileName == "" || b.Size <= 0 {
		return "", fmt.Errorf("%w: app, version, build number, file name and a non-empty file are needed", ErrInvalid)
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, io.NewSectionReader(b.File, 0, b.Size)); err != nil {
		return "", fmt.Errorf("read the build: %w", err)
	}

	var up struct {
		Data resource `json:"data"`
	}
	err := c.do(ctx, "POST", "/v1/buildUploads", map[string]any{"data": map[string]any{
		"type": "buildUploads",
		"attributes": map[string]any{
			"cfBundleShortVersionString": b.Version,
			"cfBundleVersion":            b.BuildNumber,
			"platform":                   "IOS",
		},
		"relationships": map[string]any{"app": rel{resource{"apps", b.AppID}}},
	}}, &up)
	if err != nil {
		return "", err
	}

	var file struct {
		Data struct {
			ID         string `json:"id"`
			Attributes struct {
				UploadOperations []uploadOperation `json:"uploadOperations"`
			} `json:"attributes"`
		} `json:"data"`
	}
	err = c.do(ctx, "POST", "/v1/buildUploadFiles", map[string]any{"data": map[string]any{
		"type": "buildUploadFiles",
		"attributes": map[string]any{
			"assetType": "ASSET",
			"fileName":  b.FileName,
			"fileSize":  b.Size,
			"uti":       "com.apple.ipa",
		},
		"relationships": map[string]any{"buildUpload": rel{resource{"buildUploads", up.Data.ID}}},
	}}, &file)
	if err != nil {
		return "", err
	}

	var sent int64
	for _, op := range file.Data.Attributes.UploadOperations {
		if err := c.uploadPart(ctx, b, op); err != nil {
			return "", err
		}
		sent += op.Length
		if progress != nil {
			progress(sent, b.Size)
		}
	}
	if sent != b.Size {
		return "", fmt.Errorf("app store connect: the upload parts cover %d of %d bytes", sent, b.Size)
	}

	return up.Data.ID, c.do(ctx, "PATCH", "/v1/buildUploadFiles/"+file.Data.ID, map[string]any{"data": map[string]any{
		"type": "buildUploadFiles",
		"id":   file.Data.ID,
		"attributes": map[string]any{
			"uploaded": true,
			"sourceFileChecksums": map[string]any{
				"file": map[string]any{"hash": hex.EncodeToString(sum.Sum(nil)), "algorithm": "SHA_256"},
			},
		},
	}}, nil)
}

// uploadPart sends one part to the presigned URL Apple gave. It carries no
// API token, and only https is accepted.
func (c *Client) uploadPart(ctx context.Context, b BuildUpload, op uploadOperation) error {
	u, err := url.Parse(op.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("app store connect: an upload operation URL is not https")
	}
	if op.Offset < 0 || op.Length <= 0 || op.Offset+op.Length > b.Size {
		return fmt.Errorf("app store connect: an upload operation is outside the file")
	}
	part := make([]byte, op.Length)
	if _, err := b.File.ReadAt(part, op.Offset); err != nil {
		return fmt.Errorf("read the build: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, partTimeout)
	defer cancel()
	method := op.Method
	if method == "" {
		method = http.MethodPut
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(part))
	if err != nil {
		return err
	}
	for _, h := range op.RequestHeaders {
		req.Header.Set(h.Name, h.Value)
	}
	res, err := c.hc.Do(req)
	if err != nil {
		// Drop the URL from the error: its presigned query is a short-lived credential.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("app store connect: upload part to %s: %w", u.Host, err)
	}
	io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("app store connect: upload part at offset %d: HTTP %d", op.Offset, res.StatusCode)
	}
	return nil
}
