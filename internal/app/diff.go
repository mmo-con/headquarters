package app

import (
	"context"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// DiffPayload is attached to the event of a diff job.
type DiffPayload struct {
	Diff domain.Diff
}

// DiffJob creates a read-only job that reads the diff of the changed entry
// ch of r for the box of a focused change. It runs in the detail pool and
// takes no lock.
func DiffJob(client git.Interface, r domain.Repository, ch domain.Change, unborn bool, timeout time.Duration) jobs.Job {
	loc := r.Location
	return jobs.Job{
		Kind:         jobs.KindDetail,
		RepositoryID: r.ID,
		StoreID:      r.StoreID,
		Timeout:      timeout,
		Run: func(ctx context.Context) (any, error) {
			d, err := client.FileDiff(ctx, loc, ch, unborn)
			return DiffPayload{Diff: d}, err
		},
	}
}

// CommitDiffJob creates a read-only job that reads the diff of commit in r
// for the box of a focused commit. Like DiffJob, it runs in the detail pool
// and takes no lock.
func CommitDiffJob(client git.Interface, r domain.Repository, commit string, timeout time.Duration) jobs.Job {
	loc := r.Location
	return jobs.Job{
		Kind:         jobs.KindDetail,
		RepositoryID: r.ID,
		StoreID:      r.StoreID,
		Timeout:      timeout,
		Run: func(ctx context.Context) (any, error) {
			d, err := client.CommitDiff(ctx, loc, commit)
			return DiffPayload{Diff: d}, err
		},
	}
}
