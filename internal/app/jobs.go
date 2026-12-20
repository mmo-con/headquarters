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

// storeJob creates a job for r that changes its store: it holds the store
// lock while it runs (ADR 0005), and members are the entries of the store,
// which are inspected again afterward.
func storeJob(kind jobs.Kind, op domain.OperationType, r domain.Repository, members []domain.RepositoryID, timeout time.Duration, run func(ctx context.Context) (any, error)) jobs.Job {
	return jobs.Job{
		Kind:         kind,
		Operation:    op,
		RepositoryID: r.ID,
		Repositories: members,
		StoreID:      r.StoreID,
		Mutating:     true,
		Timeout:      timeout,
		Run:          run,
	}
}

// storeMembers returns the IDs of the entries of all that share the store
// of r.
func storeMembers(all []domain.Repository, r domain.Repository) []domain.RepositoryID {
	return StoreMembers(all, map[domain.StoreID]bool{r.StoreID: true})
}
