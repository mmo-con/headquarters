package app

import (
	"context"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// UnpublishedOf returns the commit that the unpublished commits of r start
// at, as of its last inspection: HEAD of a checked-out branch without an
// existing upstream in a repository with a remote, so that no upstream
// tells which of its commits exist only here. It returns "" if r has no
// such list: with an existing upstream, the outgoing commits answer that;
// a detached or unborn HEAD has no branch or no commits; and a repository
// without a remote has nowhere to publish to. It reports false if a state
// that this depends on is unknown.
func UnpublishedOf(r *domain.Repository) (string, bool) {
	if !r.IsAvailable() || !r.Head.Valid || !r.Upstream.Valid {
		return "", false
	}
	h, u := r.Head.Value, r.Upstream.Value
	switch {
	case h.Unborn || h.Detached || u.Configured && !u.Gone:
		return "", true
	case !r.Remotes.Valid || h.CommitID == "":
		return "", false
	case len(r.Remotes.Value) == 0:
		return "", true
	}
	return h.CommitID, true
}

// UnpublishedPayload is attached to the event of an unpublished job. Head is
// the commit the list starts at, and Total counts all its commits, or is -1
// if only their count failed: Commits are valid then, despite the error of
// the job.
type UnpublishedPayload struct {
	Head    string
	Commits []domain.CommitSummary
	Total   int
}

// UnpublishedJob creates a read-only job that reads up to n unpublished
// commits of r from head and their total from local refs; it never fetches.
// It runs in the detail pool and takes no lock.
func UnpublishedJob(client git.Interface, r domain.Repository, head string, n int, timeout time.Duration) jobs.Job {
	loc := r.Location
	return jobs.Job{
		Kind:         jobs.KindDetail,
		RepositoryID: r.ID,
		StoreID:      r.StoreID,
		Timeout:      timeout,
		Run: func(ctx context.Context) (any, error) {
			commits, total, err := client.UnpublishedCommits(ctx, loc, head, n)
			return UnpublishedPayload{Head: head, Commits: commits, Total: total}, err
		},
	}
}
