package app

import (
	"context"
	"time"
)

// SweepOrphans deletes stored objects that no database row references and
// that are older than minAge (doc 01 s7: "upload succeeds, DB commit fails").
// minAge must comfortably exceed the longest upload-to-commit gap, otherwise
// an object whose transaction is still running could be deleted.
func (a *App) SweepOrphans(ctx context.Context, minAge time.Duration) (int, error) {
	cutoff := time.Now().Add(-minAge)
	var deleted int
	err := a.Blobs.Walk(ctx, func(key string, mod time.Time) error {
		if mod.After(cutoff) {
			return nil
		}
		var referenced bool
		if err := a.Pool.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM registry.source_snapshot WHERE object_key = $1)
			    OR EXISTS (SELECT 1 FROM portal.submission_file WHERE object_key = $1)
			    OR EXISTS (SELECT 1 FROM blobstore.upload WHERE object_key = $1)`, key).Scan(&referenced); err != nil {
			return err
		}
		if referenced {
			return nil
		}
		if err := a.Blobs.Delete(ctx, key); err != nil {
			return err
		}
		deleted++
		a.Log.Info("deleted orphaned object", "key", key)
		return nil
	})
	return deleted, err
}
