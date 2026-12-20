package app

import (
	"context"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// fetchTargets returns the first available target of each repository store,
// in the order of targets; a store is fetched once.
func fetchTargets(targets []domain.Repository) []domain.Repository {
	var out []domain.Repository
	seen := map[domain.StoreID]bool{}
	for _, t := range targets {
		if !t.IsAvailable() || t.StoreID == "" || seen[t.StoreID] {
			continue
		}
		seen[t.StoreID] = true
		out = append(out, t)
	}
	return out
}

// fetchPlan is the row of a fetch: the target of a repository store.
type fetchPlan struct{ target domain.Repository }

func (p fetchPlan) job(a *Application, members []domain.RepositoryID) jobs.Job {
	return fetchJob(a.Git, members, p.target, a.FetchOptions(), a.Config.Git.FetchTimeout)
}

// fetchJob creates the fetch job of the store of t. It lists members, every
// entry of the store, including worktrees that are not targeted, so that all
// of them are reinspected afterward.
func fetchJob(client git.Interface, members []domain.RepositoryID, t domain.Repository, opts git.FetchOptions, timeout time.Duration) jobs.Job {
	loc := t.Location
	return storeJob(jobs.KindFetch, domain.OperationFetch, t, members, timeout, func(ctx context.Context) (any, error) {
		return nil, client.Fetch(ctx, loc, opts)
	})
}
