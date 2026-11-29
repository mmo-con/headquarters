package app

import (
	"context"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// OutgoingRange is the set of local commits that the upstream lacks: the
// commits reachable from Head but not from Upstream. Ahead is their number.
// Head or Upstream is "" if the commit is unknown; the commits cannot be
// listed then.
type OutgoingRange struct {
	Head     string
	Upstream string
	Ahead    int
}

// Listable reports whether the range has commits that can be read.
func (r OutgoingRange) Listable() bool {
	return r.Ahead > 0 && r.Head != "" && r.Upstream != ""
}

// OutgoingOf returns the outgoing range of r as of its last inspection. It
// reports false if the state of HEAD or the upstream is unknown. A
// repository without commits, with a detached HEAD, or without an existing
// upstream has an empty range.
func OutgoingOf(r *domain.Repository) (OutgoingRange, bool) {
	if !r.IsAvailable() || !r.Head.Valid || !r.Upstream.Valid {
		return OutgoingRange{}, false
	}
	h, u := r.Head.Value, r.Upstream.Value
	if h.Unborn || h.Detached || !u.Configured || u.Gone {
		return OutgoingRange{}, true
	}
	return OutgoingRange{Head: h.CommitID, Upstream: u.CommitID, Ahead: u.Ahead}, true
}

// OutgoingPayload is attached to the event of an outgoing job.
type OutgoingPayload struct {
	Range   OutgoingRange
	Commits []domain.CommitSummary
}

// OutgoingJob creates a read-only job that reads up to n commits of rng in
// r from local objects; it never fetches. It runs in the inspection pool and
// takes no lock.
func OutgoingJob(client git.Interface, r domain.Repository, rng OutgoingRange, n int, timeout time.Duration) jobs.Job {
	loc := r.Location
	return jobs.Job{
		Kind:         jobs.KindInspect,
		RepositoryID: r.ID,
		StoreID:      r.StoreID,
		Timeout:      timeout,
		Run: func(ctx context.Context) (any, error) {
			commits, err := client.OutgoingCommits(ctx, loc, rng.Head, rng.Upstream, n)
			return OutgoingPayload{Range: rng, Commits: commits}, err
		},
	}
}
