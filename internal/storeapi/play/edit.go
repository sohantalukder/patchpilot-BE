package play

import (
	"context"
	"errors"

	"google.golang.org/api/androidpublisher/v3"
)

// inEdit runs fn inside a fresh edit and commits it when commit is true;
// otherwise, or when anything fails, the edit is deleted. Play allows one
// open edit per account and any commit ends the others, so an edit that was
// ended under us is retried once from the start.
func (c *Client) inEdit(ctx context.Context, pkg string, commit bool, fn func(ctx context.Context, editID string) error) error {
	err := c.editOnce(ctx, pkg, commit, fn)
	if errors.Is(err, ErrEditConflict) {
		err = c.editOnce(ctx, pkg, commit, fn)
	}
	return err
}

func (c *Client) editOnce(ctx context.Context, pkg string, commit bool, fn func(ctx context.Context, editID string) error) error {
	ictx, cancel := context.WithTimeout(ctx, callTimeout)
	edit, err := c.svc.Edits.Insert(pkg, &androidpublisher.AppEdit{}).Context(ictx).Do()
	cancel()
	if isNotFound(err) {
		return ErrAppNotFound
	}
	if err != nil {
		return mapError(err)
	}
	committed := false
	defer func() {
		if !committed {
			c.deleteEdit(pkg, edit.Id)
		}
	}()
	if err := fn(ctx, edit.Id); err != nil {
		return mapError(err)
	}
	if !commit {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	// ERROR_IF_IN_REVIEW: the default would cancel a review already in progress.
	_, err = c.svc.Edits.Commit(pkg, edit.Id).ChangesInReviewBehavior("ERROR_IF_IN_REVIEW").Context(cctx).Do()
	if err != nil {
		if isReviewInProgress(err) && !errors.Is(mapError(err), ErrEditConflict) {
			return ErrReviewInProgress
		}
		return mapError(err)
	}
	committed = true
	return nil
}

// deleteEdit is best effort: an edit left open expires on its own, but it
// blocks other edits until then. It runs even when the caller's ctx is done.
func (c *Client) deleteEdit(pkg, editID string) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	_ = c.svc.Edits.Delete(pkg, editID).Context(ctx).Do()
}
