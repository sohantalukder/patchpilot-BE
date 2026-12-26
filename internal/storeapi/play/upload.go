package play

import (
	"context"
	"fmt"
	"io"

	"google.golang.org/api/googleapi"
)

// Upload sends an Android App Bundle with a resumable upload, puts its
// version code on track as release r, and commits, all in one edit. It
// returns the version code Play read from the bundle. progress, when not
// nil, is called after each chunk with the bytes sent so far.
func (c *Client) Upload(ctx context.Context, pkg string, aab io.ReaderAt, size int64, track string, r Release, progress func(sent, total int64)) (int64, error) {
	if size <= 0 {
		return 0, fmt.Errorf("%w: the bundle is empty", ErrInvalidRelease)
	}
	if err := r.validate(); err != nil {
		return 0, err
	}
	var code int64
	err := c.inEdit(ctx, pkg, true, func(ctx context.Context, editID string) error {
		call := c.svc.Edits.Bundles.Upload(pkg, editID).
			Media(io.NewSectionReader(aab, 0, size), googleapi.ChunkSize(chunkSize), googleapi.ContentType("application/octet-stream")).
			Context(ctx)
		if progress != nil {
			call.ProgressUpdater(func(sent, _ int64) { progress(sent, size) })
		}
		b, err := call.Do()
		if err != nil {
			return err
		}
		code = b.VersionCode
		r.VersionCodes = []int64{code}
		return c.putRelease(ctx, pkg, editID, track, r)
	})
	if err != nil {
		return 0, err
	}
	return code, nil
}
