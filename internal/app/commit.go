package app

import (
	"context"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// CommitPayload is attached to the event of a commit job.
type CommitPayload struct {
	Commit  string
	Details domain.CommitDetails
}

// CommitJob creates a read-only job that reads the details of one commit of
// r for the commit box. It runs in the detail pool and takes no lock.
func CommitJob(client git.Interface, r domain.Repository, commit string, timeout time.Duration) jobs.Job {
	loc := r.Location
	return jobs.Job{
		Kind:         jobs.KindDetail,
		RepositoryID: r.ID,
		StoreID:      r.StoreID,
		Timeout:      timeout,
		Run: func(ctx context.Context) (any, error) {
			d, err := client.CommitDetails(ctx, loc, commit)
			return CommitPayload{Commit: commit, Details: d}, err
		},
	}
}
