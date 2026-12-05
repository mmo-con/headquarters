package app

import (
	"context"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// SizePayload is attached to the event of a size job. Generation is the
// inspection of the repository when the job was created.
type SizePayload struct {
	Generation uint64
	Size       int64
}

// SizeJob creates a read-only job that reads the size of the object store
// of r for the detail panel. It runs in the detail pool and takes no lock.
func SizeJob(client git.Interface, r domain.Repository, timeout time.Duration) jobs.Job {
	loc, gen := r.Location, r.Inspected.Generation
	return jobs.Job{
		Kind:         jobs.KindDetail,
		RepositoryID: r.ID,
		StoreID:      r.StoreID,
		Timeout:      timeout,
		Run: func(ctx context.Context) (any, error) {
			size, err := client.StoreSize(ctx, loc)
			return SizePayload{Generation: gen, Size: size}, err
		},
	}
}
