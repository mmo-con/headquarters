package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// CleanupCandidate is one row of the preview of deleting merged branches: a
// branch that is deleted, or a branch or repository that is skipped with a
// reason.
type CleanupCandidate struct {
	Repository domain.Repository
	// Branch is empty for a repository that cannot be planned at all.
	Branch   string
	CommitID string
	Reason   string
	// RefDelete deletes the branch with update-ref at CommitID instead of
	// git branch -d, whose merge check would refuse it.
	RefDelete bool
	// ContainedIn is the commit of the default branch that has all changes
	// of a branch merged by content; the recheck checks only this commit.
	ContainedIn string
	// Server, Merge, Upstream, CommitTime, and Subject describe the branch;
	// they are zero for a repository row without Branch. Default is the
	// short name of the default branch, such as origin/main, or "" if it is
	// unknown.
	// Keep is the kind of Reason of a kept branch; it is KeepNone for a
	// deleted branch and for a repository row.
	Keep       CleanupKeep
	Server     CleanupServer
	Merge      CleanupMerge
	Upstream   string
	Default    string
	CommitTime time.Time
	Subject    string
}

// CleanupKeep is the kind of reason to keep a branch.
type CleanupKeep int

const (
	KeepNone CleanupKeep = iota
	KeepCheckedOut
	KeepPinned
	KeepUnchecked
	KeepChangesLeft
	KeepRebase
	KeepBisect
	KeepUnpushed
	KeepOnServer
	KeepNoOwnCommits
	KeepUpdateFirst
	KeepSearchLimit
	KeepPartialClone
	KeepNotMerged
)

// CleanupServer is the state of the upstream of a branch on the server, as
// of the last fetch.
type CleanupServer int

const (
	// ServerNone means the branch has no upstream.
	ServerNone CleanupServer = iota
	ServerExists
	ServerGone
)

// CleanupMerge tells how the default branch contains a branch.
type CleanupMerge int

const (
	// NotMerged means merging the branch would change the default branch.
	NotMerged CleanupMerge = iota
	// MergedByAncestry means the default branch reaches the branch.
	MergedByAncestry
	// MergedByContent means merging the branch would change nothing, for
	// example after a squash or rebase merge.
	MergedByContent
	// MergeUnchecked means the content was not compared, which needs Git
	// 2.38.
	MergeUnchecked
)

// Deletable reports whether the branch is deleted.
func (c CleanupCandidate) Deletable() bool { return c.Branch != "" && c.Reason == "" }

// CleanupTargets returns one available target per store, which reads the
// branches of its store, and blocked rows for the other targets that cannot
// be planned.
func CleanupTargets(all, targets []domain.Repository) (read []domain.Repository, blocked []CleanupCandidate) {
	// Branches belong to the store, so a branch pinned by any of its entries
	// is kept.
	pinned := map[domain.StoreID][]string{}
	for _, r := range all {
		for _, name := range r.BranchPolicy.Pinned {
			if !slices.Contains(pinned[r.StoreID], name) {
				pinned[r.StoreID] = append(pinned[r.StoreID], name)
			}
		}
	}
	seen := map[domain.StoreID]bool{}
	for _, r := range targets {
		switch {
		case !r.IsAvailable():
			blocked = append(blocked, CleanupCandidate{Repository: r, Reason: "repository is " + r.Availability.String()})
		case !seen[r.StoreID]:
			seen[r.StoreID] = true
			r.BranchPolicy.Pinned = append(slices.Clone(r.BranchPolicy.Pinned), pinned[r.StoreID]...)
			read = append(read, r)
		}
	}
	return read, blocked
}

// PlanCleanup decides for every local branch of the store of r, as read by
// st, whether it is deleted, listed with a reason, or not listed.
func PlanCleanup(r domain.Repository, st git.BranchCleanup) []CleanupCandidate {
	switch {
	case st.Remote == "":
		return []CleanupCandidate{{Repository: r, Reason: "no remote; the default branch is unknown"}}
	case st.Default == "":
		return []CleanupCandidate{{Repository: r, Reason: "default branch unknown: refs/remotes/" + st.Remote +
			"/HEAD is not set; run git remote set-head " + st.Remote + " --auto"}}
	}
	def := strings.TrimPrefix(st.Default, "refs/remotes/")
	local := strings.TrimPrefix(st.Default, "refs/remotes/"+st.Remote+"/")
	head := "HEAD"
	for _, b := range st.Branches {
		if b.Worktree == r.Location.WorktreeRoot {
			head = b.Name
		}
	}
	reported := reportedBranches(r, st)
	var deletable, skipped []CleanupCandidate
	for _, b := range st.Branches {
		gone := b.Upstream != "" && b.Gone
		if b.Name == local || !(b.MergedDefault || gone || reported[b.Name]) {
			continue
		}
		c := CleanupCandidate{Repository: r, Branch: b.Name, CommitID: b.CommitID,
			ContainedIn: b.ContainedIn, Server: cleanupServer(b), Merge: cleanupMerge(b, st.ContainmentChecked),
			Upstream: b.Upstream, Default: def, CommitTime: b.CommitTime, Subject: b.Subject}
		switch {
		case b.Worktree == r.Location.WorktreeRoot:
			c.Reason, c.Keep = "checked out", KeepCheckedOut
		case b.Worktree != "":
			c.Reason, c.Keep = "checked out in "+b.Worktree, KeepCheckedOut
		case slices.Contains(r.BranchPolicy.Pinned, b.Name):
			c.Reason, c.Keep = "pinned", KeepPinned
		case !b.MergedDefault && !gone:
			// A reported branch that is not merged is kept, so that the
			// preview names every branch the detail panel reports.
			switch {
			case b.Upstream == "":
				c.Reason, c.Keep = "has no upstream and is not merged into "+def+"; push it or delete it in the Git client", KeepNotMerged
			case b.Ahead > 0:
				c.Reason, c.Keep = "has commits not pushed to "+b.Upstream, KeepUnpushed
			default:
				c.Reason, c.Keep = "upstream "+b.Upstream+" still exists", KeepOnServer
			}
		case !b.MergedDefault && !st.ContainmentChecked && st.PartialClone:
			c.Reason, c.Keep = "upstream gone; squash check in a partial clone needs Git 2.44", KeepPartialClone
		case !b.MergedDefault && !st.ContainmentChecked:
			c.Reason, c.Keep = "upstream gone; squash check needs Git 2.38", KeepUnchecked
		case !b.MergedDefault && b.MissingObjects:
			c.Reason, c.Keep = "upstream gone; squash check needs objects missing from this partial clone", KeepPartialClone
		case !b.MergedDefault && b.SearchLimited:
			c.Reason, c.Keep = "upstream gone, changes not in the first "+strconv.Itoa(st.SearchLimit)+
				" commits of "+def+" since the branch", KeepSearchLimit
		case !b.MergedDefault && b.ContainedIn == "":
			c.Reason, c.Keep = "upstream gone, changes not in "+def, KeepChangesLeft
		case b.Gone && (!b.MergedDefault || !b.MergedHead) && st.InProgress != domain.NoOperation:
			// The checked ref would be deleted without Git's check of the
			// worktrees, which refuses a branch that a rebase or bisect uses
			// while its worktree's HEAD is detached.
			c.Reason, c.Keep = operationName(st.InProgress)+" in progress; finish it first", operationKeep(st.InProgress)
		case b.Gone:
			// Everything is in the default branch: by ancestry, or because a
			// squash or rebase merge left nothing to merge. git branch -d
			// checks HEAD or would refuse a squash-merged branch, so the
			// checked ref is deleted instead.
			c.RefDelete = !b.MergedDefault || !b.MergedHead
		case b.Upstream != "" && b.Ahead > 0:
			c.Reason, c.Keep = "has commits not pushed to "+b.Upstream, KeepUnpushed
		case b.Upstream != "":
			// A branch that still exists on the server, such as develop or
			// a release branch, is in use even if it is merged.
			c.Reason, c.Keep = "upstream "+b.Upstream+" still exists", KeepOnServer
		case b.CommitID == st.DefaultID || b.OnlyCreated:
			// A branch that was only created, perhaps for work about to
			// start, is merged into the default branch as soon as that
			// moves on (ADR 0039).
			c.Reason, c.Keep = "no commits of its own", KeepNoOwnCommits
		case !b.MergedHead:
			c.Reason, c.Keep = "merged into "+def+" but not into "+head+"; update "+head+" first", KeepUpdateFirst
		}
		if c.Reason == "" {
			deletable = append(deletable, c)
		} else {
			skipped = append(skipped, c)
		}
	}
	return append(deletable, skipped...)
}

// reportedBranches returns the names of the branches of st that the detail
// panel reports as needing attention, selected by the branch policy of r
// from this read rather than from the last inspection (ADR 0042).
func reportedBranches(r domain.Repository, st git.BranchCleanup) map[string]bool {
	all := make([]domain.BranchState, 0, len(st.Branches))
	for _, b := range st.Branches {
		all = append(all, domain.BranchState{Name: b.Name, Upstream: b.Upstream, Gone: b.Gone, Ahead: b.Ahead,
			Behind: b.Behind, Worktree: b.Worktree, CommitTime: b.CommitTime})
	}
	policy := r.BranchPolicy
	policy.ReportMissing = false
	out := map[string]bool{}
	for _, b := range policy.Select(all, time.Now()) {
		out[b.Name] = true
	}
	return out
}

func cleanupServer(b git.CleanupBranch) CleanupServer {
	switch {
	case b.Upstream == "":
		return ServerNone
	case b.Gone:
		return ServerGone
	}
	return ServerExists
}

func cleanupMerge(b git.CleanupBranch, containmentChecked bool) CleanupMerge {
	switch {
	case b.MergedDefault:
		return MergedByAncestry
	case !b.Gone:
		// The content is compared only for a gone upstream.
		return NotMerged
	case !containmentChecked || b.MissingObjects:
		return MergeUnchecked
	case b.ContainedIn != "":
		return MergedByContent
	}
	return NotMerged
}

// CleanupReadJob reads the branches of the store of r for the preview and
// plans them; its payload is the []CleanupCandidate of PlanCleanup. It is
// read-only, runs in the detail pool, and takes no lock.
func CleanupReadJob(client git.Interface, r domain.Repository, timeout time.Duration) jobs.Job {
	return jobs.Job{
		Kind:         jobs.KindDetail,
		RepositoryID: r.ID,
		StoreID:      r.StoreID,
		Timeout:      timeout,
		Run: func(ctx context.Context) (any, error) {
			st, err := client.ReadBranchCleanup(ctx, r.Location, primaryRemoteName(r), nil)
			if err != nil {
				return nil, err
			}
			return PlanCleanup(r, st), nil
		},
	}
}

func primaryRemoteName(r domain.Repository) string {
	if r.PrimaryRemote == nil {
		return ""
	}
	return r.PrimaryRemote.Name
}

// operationKeep is the kind of reason to keep a branch during a rebase or
// bisect.
func operationKeep(op domain.OperationInProgress) CleanupKeep {
	if op == domain.Bisecting {
		return KeepBisect
	}
	return KeepRebase
}

// operationName names a rebase or bisect in a reason.
func operationName(op domain.OperationInProgress) string {
	switch op {
	case domain.Rebasing:
		return "rebase"
	case domain.Bisecting:
		return "bisect"
	}
	return op.String()
}

// CleanupJobs creates one job per deletable branch. Each job reads the
// branches again while holding the store lock and skips the branch if it is
// gone, moved since the preview, or no longer deletable. The recheck checks
// the containment of this branch only, at the commit the preview found.
func CleanupJobs(client git.Interface, all []domain.Repository, deletable []CleanupCandidate, timeout time.Duration) []jobs.Job {
	var out []jobs.Job
	for _, c := range deletable {
		r, name, commit := c.Repository, c.Branch, c.CommitID
		recheck := &git.Recheck{Branch: name, CommitID: commit, ContainedIn: c.ContainedIn}
		out = append(out, jobs.Job{
			Kind:         jobs.KindUpdate,
			Operation:    domain.OperationCleanup,
			RepositoryID: r.ID,
			Repositories: StoreMembers(all, map[domain.StoreID]bool{r.StoreID: true}),
			StoreID:      r.StoreID,
			Mutating:     true,
			Timeout:      timeout,
			Run: func(ctx context.Context) (any, error) {
				st, err := client.ReadBranchCleanup(ctx, r.Location, primaryRemoteName(r), recheck)
				if err != nil {
					return nil, fmt.Errorf("recheck failed: %w", err)
				}
				i := slices.IndexFunc(st.Branches, func(b git.CleanupBranch) bool { return b.Name == name })
				if i < 0 {
					return nil, &jobs.SkipError{Reason: "branch no longer exists"}
				}
				if st.Branches[i].CommitID != commit {
					return nil, &jobs.SkipError{Reason: "branch moved since the preview; press d to try again"}
				}
				fresh := PlanCleanup(r, st)
				j := slices.IndexFunc(fresh, func(c CleanupCandidate) bool { return c.Branch == name })
				switch {
				case j < 0:
					return nil, &jobs.SkipError{Reason: "branch is no longer merged"}
				case !fresh[j].Deletable():
					return nil, &jobs.SkipError{Reason: fresh[j].Reason}
				}
				if fresh[j].RefDelete {
					return nil, client.DeleteBranchRef(ctx, r.Location, name, commit)
				}
				return nil, client.DeleteBranch(ctx, r.Location, name)
			},
		})
	}
	return out
}
