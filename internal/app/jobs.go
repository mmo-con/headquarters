package app

import (
	"context"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// detailJob creates a read-only job for r that runs in the detail pool and
// takes no lock.
func detailJob(r domain.Repository, timeout time.Duration, run func(ctx context.Context) (any, error)) jobs.Job {
	return jobs.Job{
		Kind:         jobs.KindDetail,
		RepositoryID: r.ID,
		StoreID:      r.StoreID,
		Timeout:      timeout,
		Run:          run,
	}
}
