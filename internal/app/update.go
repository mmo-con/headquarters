package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// Verdict is the outcome of the safety check of the safe update: the
// repository is eligible, already up to date, or blocked for a reason.
type Verdict struct {
	kind   verdictKind
	reason string
}

type verdictKind int

const (
	verdictEligible verdictKind = iota
	verdictUpToDate
	verdictBlocked
)

// Blocked returns a verdict that keeps a repository from being updated.
func Blocked(reason string) Verdict { return Verdict{kind: verdictBlocked, reason: reason} }

var upToDate = Verdict{kind: verdictUpToDate, reason: "already up to date"}

// Eligible reports whether the repository can be fast-forwarded.
func (v Verdict) Eligible() bool { return v.kind == verdictEligible }

// UpToDate reports whether the repository needs no update.
func (v Verdict) UpToDate() bool { return v.kind == verdictUpToDate }

// String describes why the repository is not updated; it is empty for an
// eligible repository.
func (v Verdict) String() string { return v.reason }

// Eligibility checks every safety condition of the safe update.
func Eligibility(r domain.Repository, storeBusy bool) Verdict {
	switch {
	case !r.IsAvailable():
		return Blocked("repository is " + r.Availability.String())
	case r.Inspected.Err != nil || !r.Head.Valid || !r.Worktree.Valid || !r.Upstream.Valid || !r.Operation.Valid:
		return Blocked("state is unknown")
	case r.Operation.Value != domain.NoOperation:
		return Blocked(r.Operation.Value.String() + " in progress")
	case r.Worktree.Value.OnlySubmoduleCommits():
		return Blocked("submodules not updated; run git submodule update")
	case r.Worktree.Value.HasTrackedChanges():
		return Blocked("worktree contains local changes")
	case r.Head.Value.Detached:
		return Blocked("detached HEAD")
	case r.Head.Value.Unborn:
		return Blocked("branch has no commits")
	case !r.Upstream.Value.Configured:
		return Blocked("no upstream")
	case r.Upstream.Value.Gone:
		return Blocked("upstream gone")
	case r.Upstream.Value.Diverged():
		return Blocked("diverged from upstream")
	case r.Upstream.Value.Ahead > 0:
		return Blocked("ahead of upstream")
	case r.Upstream.Value.Behind == 0:
		return upToDate
	case r.Upstream.Value.CommitID == "":
		return Blocked("upstream commit is unknown")
	case storeBusy:
		return Blocked("another operation or Git client session is active")
	}
	return Verdict{}
}

// UpdateCandidate is one row of the update preview.
type UpdateCandidate struct {
	Repository domain.Repository
	Verdict    Verdict
}

// PlanUpdate splits targets into eligible and skipped repositories.
func PlanUpdate(targets []domain.Repository, storeBusy func(domain.StoreID) bool) (eligible, skipped []UpdateCandidate) {
	for _, r := range targets {
		c := UpdateCandidate{Repository: r, Verdict: Eligibility(r, r.StoreID != "" && storeBusy(r.StoreID))}
		if c.Verdict.Eligible() {
			eligible = append(eligible, c)
		} else {
			skipped = append(skipped, c)
		}
	}
	return eligible, skipped
}

// UpdateJobs creates fast-forward jobs. Each job inspects the repository again
// while holding the store lock and skips it if any condition no longer holds
// or if the state differs from the preview the user confirmed.
func UpdateJobs(client git.Interface, all []domain.Repository, eligible []UpdateCandidate, timeout time.Duration) []jobs.Job {
	var out []jobs.Job
	for _, c := range eligible {
		r := c.Repository
		out = append(out, jobs.Job{
			Kind:         jobs.KindUpdate,
			Operation:    domain.OperationUpdate,
			RepositoryID: r.ID,
			Repositories: StoreMembers(all, map[domain.StoreID]bool{r.StoreID: true}),
			StoreID:      r.StoreID,
			Mutating:     true,
			Timeout:      timeout,
			Run: func(ctx context.Context) (any, error) {
				in, err := client.Inspect(ctx, r.Location, git.InspectOptions{Untracked: domain.UntrackedNo})
				if err != nil {
					return nil, fmt.Errorf("recheck failed: %w", err)
				}
				fresh := r
				fresh.ApplyInspection(fresh.Inspected.Generation, in, nil, time.Now())
				if v := Eligibility(fresh, false); !v.Eligible() {
					return nil, &jobs.SkipError{Reason: "update skipped: " + v.String()}
				}
				if change := changedSincePreview(r, fresh); change != "" {
					return nil, &jobs.SkipError{Reason: "update skipped: " + change + " since the update was planned; press u to try again"}
				}
				return nil, client.MergeFastForwardOnly(ctx, r.Location, r.Upstream.Value.CommitID)
			},
		})
	}
	return out
}

// changedSincePreview names the part of the state that differs between the
// confirmed preview and a fresh inspection, or returns "".
func changedSincePreview(preview, fresh domain.Repository) string {
	ph, fh := preview.Head.Value, fresh.Head.Value
	pu, fu := preview.Upstream.Value, fresh.Upstream.Value
	switch {
	case ph.Branch != fh.Branch:
		return "branch changed"
	case ph.CommitID != fh.CommitID:
		return "HEAD moved"
	case pu.Ref != fu.Ref:
		return "upstream changed"
	case pu.CommitID != fu.CommitID:
		return "upstream moved"
	}
	return ""
}

// BranchUpdate is a pinned branch that is not checked out, as planned for a
// safe update: fast-forwarded, or listed with the reason it is kept.
type BranchUpdate struct {
	// Repository is the entry that reads the store.
	Repository domain.Repository
	Branch     string
	// CommitID and UpstreamRef are the state the update was planned with.
	CommitID    string
	Upstream    string
	UpstreamRef string
	Behind      int
	Reason      string
}

// Eligible reports whether the branch is fast-forwarded.
func (b BranchUpdate) Eligible() bool { return b.Reason == "" }

// PlanBranches lists the pinned branches of the stores of targets that are
// behind their upstream, from the inspected state: eligible, or kept with
// the reason. A branch that misses nothing of its upstream is not listed, so
// that it does not come back with every update; a branch checked out in any
// worktree is left to the update of its row.
func PlanBranches(all, targets []domain.Repository, storeBusy func(domain.StoreID) bool) []BranchUpdate {
	// Pinned branches, a rebase or bisect, and the reported branches belong
	// to the store. Every entry reports the branches that no worktree has
	// checked out; a branch that one entry filters is reported by another
	// entry that pins it.
	type store struct {
		pinned   []string
		op       domain.OperationInProgress
		branches []domain.BranchState
	}
	stores := map[domain.StoreID]*store{}
	for _, e := range all {
		if e.StoreID == "" {
			continue
		}
		st := stores[e.StoreID]
		if st == nil {
			st = &store{}
			stores[e.StoreID] = st
		}
		for _, name := range e.BranchPolicy.Pinned {
			if !slices.Contains(st.pinned, name) {
				st.pinned = append(st.pinned, name)
			}
		}
		if !e.IsAvailable() {
			continue
		}
		if e.Operation.Valid && (e.Operation.Value == domain.Rebasing || e.Operation.Value == domain.Bisecting) {
			st.op = e.Operation.Value
		}
		if e.Branches.Valid {
			st.branches = append(st.branches, e.Branches.Value...)
		}
	}
	var out []BranchUpdate
	planned := map[domain.StoreID]bool{}
	for _, r := range targets {
		st := stores[r.StoreID]
		if !r.IsAvailable() || st == nil || planned[r.StoreID] {
			continue
		}
		planned[r.StoreID] = true
		busy := storeBusy(r.StoreID)
		listed := map[string]bool{}
		for _, b := range st.branches {
			if b.Behind == 0 || b.Missing || listed[b.Name] || !slices.Contains(st.pinned, b.Name) {
				continue
			}
			listed[b.Name] = true
			u := BranchUpdate{Repository: r, Branch: b.Name, CommitID: b.CommitID, Upstream: b.Upstream,
				UpstreamRef: b.UpstreamRef, Behind: b.Behind}
			switch {
			case !strings.HasPrefix(b.UpstreamRef, "refs/remotes/"):
				u.Reason = "upstream " + b.Upstream + " is not a remote-tracking branch"
			case b.Ahead > 0:
				u.Reason = "diverged from " + b.Upstream
			case st.op != domain.NoOperation:
				u.Reason = operationName(st.op) + " in progress; finish it first"
			case busy:
				u.Reason = "another operation or Git client session is active"
			}
			out = append(out, u)
		}
	}
	return out
}

// BranchUpdateJobs creates one fast-forward job per eligible branch. Each
// job reads the branch again while holding the store lock and skips it if
// it is checked out, used by a rebase or bisect, or differs from the plan.
func BranchUpdateJobs(client git.Interface, all []domain.Repository, eligible []BranchUpdate, timeout time.Duration) []jobs.Job {
	var out []jobs.Job
	for _, b := range eligible {
		r := b.Repository
		out = append(out, jobs.Job{
			Kind:         jobs.KindUpdate,
			Operation:    domain.OperationUpdate,
			RepositoryID: r.ID,
			Repositories: StoreMembers(all, map[domain.StoreID]bool{r.StoreID: true}),
			StoreID:      r.StoreID,
			Mutating:     true,
			Timeout:      timeout,
			Run: func(ctx context.Context) (any, error) {
				tip, err := client.ReadBranchTip(ctx, r.Location, b.Branch, b.UpstreamRef)
				if err != nil {
					return nil, fmt.Errorf("recheck failed: %w", err)
				}
				skip := func(reason string) error { return &jobs.SkipError{Reason: "update skipped: " + reason} }
				switch {
				case tip.CommitID == "":
					return nil, skip("branch no longer exists")
				case tip.Worktree != "":
					return nil, skip("checked out in " + tip.Worktree)
				case tip.InProgress != domain.NoOperation:
					// While a rebase or bisect runs, the worktree's HEAD is
					// detached, so a branch can be in use without being
					// checked out.
					return nil, skip(operationName(tip.InProgress) + " in progress; finish it first")
				case tip.CommitID != b.CommitID:
					return nil, skip("branch moved since the update was planned; press u to try again")
				case tip.Upstream != b.UpstreamRef:
					return nil, skip("upstream changed since the update was planned; press u to try again")
				case tip.UpstreamID == "":
					return nil, skip("upstream " + b.Upstream + " gone")
				case tip.UpstreamID == tip.CommitID:
					return nil, skip("already up to date")
				}
				err = client.FastForwardBranch(ctx, r.Location, b.Branch, tip.CommitID, tip.UpstreamID)
				switch {
				case err == nil:
					return nil, nil
				case errors.Is(err, git.ErrNotFastForward):
					return nil, skip("not a fast-forward of " + b.Upstream)
				case ctx.Err() != nil:
					return nil, err
				}
				// The compare-and-swap fails if another tool moved the
				// branch after the recheck; Git reports that only in its
				// message, so the branch is read again instead.
				if now, rerr := client.ReadBranchTip(ctx, r.Location, b.Branch, b.UpstreamRef); rerr == nil && now.CommitID != tip.CommitID {
					return nil, skip("branch moved since the update was planned; press u to try again")
				}
				return nil, err
			},
		})
	}
	return out
}
