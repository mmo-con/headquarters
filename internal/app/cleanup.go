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
	// Reason says why a branch is kept or a repository cannot be planned; it
	// is empty for a deleted branch. A row with columns shows its label.
	Reason Reason
	// RefDelete deletes the branch with update-ref at CommitID instead of
	// git branch -d, whose merge check would refuse it.
	RefDelete bool
	// ContainedIn is the commit of the default branch that has all changes
	// of a branch merged by content; the recheck checks only this commit.
	ContainedIn string
	// Switch is set for a checked-out branch that is finished: its worktree
	// switches to the local default branch before the branch is deleted
	// (ADR 0094).
	Switch CleanupSwitch
	// Server, Merge, Upstream, CommitTime, and Subject describe the branch;
	// they are zero for a repository row without Branch. Default is the
	// short name of the default branch, such as origin/main, or "" if it is
	// unknown.
	Server     CleanupServer
	Merge      CleanupMerge
	Upstream   string
	Default    string
	CommitTime time.Time
	Subject    string
}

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

// CleanupSwitch is the switch of a worktree to the local default branch
// Branch, which is fast-forwarded from From to To, the commit of the default
// branch, first if they differ.
type CleanupSwitch struct {
	Branch, From, To string
}

// Finishes reports whether the worktree switches away from the branch
// before it is deleted.
func (c CleanupCandidate) Finishes() bool { return c.Switch.Branch != "" }

// Deletable reports whether the branch is deleted.
func (c CleanupCandidate) Deletable() bool { return c.Branch != "" && c.Reason == (Reason{}) }

// UncheckedInPartialClone reports whether the branch is kept because the
// squash check could not run in a partial clone.
func (c CleanupCandidate) UncheckedInPartialClone() bool { return c.Reason.Label == labelPartialClone }

// CleanupReadFailure is the row of the repository r whose branches could not
// be read, with the error of the read if there is one.
func CleanupReadFailure(r domain.Repository, err error) CleanupCandidate {
	text := "reading branches failed"
	if err != nil {
		text += ": " + err.Error()
	}
	return CleanupCandidate{Repository: r, Reason: Reason{labelReadFailed, text}}
}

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
			blocked = append(blocked, CleanupCandidate{Repository: r, Reason: Reason{labelUnavailable, "repository is " + r.Availability.String()}})
		case !seen[r.StoreID]:
			seen[r.StoreID] = true
			r.BranchPolicy.Pinned = append(slices.Clone(r.BranchPolicy.Pinned), pinned[r.StoreID]...)
			read = append(read, r)
		}
	}
	return read, blocked
}

// planCleanup decides for every local branch of the store of r, as read by
// st, whether it is deleted, listed with a reason, or not listed.
func planCleanup(r domain.Repository, st git.BranchCleanup) []CleanupCandidate {
	switch {
	case st.Remote == "":
		return []CleanupCandidate{{Repository: r, Reason: Reason{labelNoRemote, "no remote; the default branch is unknown"}}}
	case st.Default == "":
		return []CleanupCandidate{{Repository: r, Reason: Reason{labelDefaultUnknown, "default branch unknown: refs/remotes/" + st.Remote +
			"/HEAD is not set; run git remote set-head " + st.Remote + " --auto"}}}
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
			planBranch(&c, r, st, b, def, head)
			planFinish(&c, r, st, b, local, def)
		case b.Worktree != "":
			c.Reason = Reason{labelCheckedOut, "checked out in " + b.Worktree}
		default:
			planBranch(&c, r, st, b, def, head)
		}
		if c.Reason == (Reason{}) {
			deletable = append(deletable, c)
		} else {
			skipped = append(skipped, c)
		}
	}
	return append(deletable, skipped...)
}

// planBranch decides whether the branch b, as read by st, is deleted, as if
// no worktree had it checked out: it leaves the reason empty for a deleted
// branch and sets RefDelete if git branch -d would refuse it. def is the
// short name of the default branch, head the branch checked out in the
// worktree of r.
func planBranch(c *CleanupCandidate, r domain.Repository, st git.BranchCleanup, b git.CleanupBranch, def, head string) {
	gone := b.Upstream != "" && b.Gone
	switch {
	case b.AliasOf != "":
		// Deleting it would delete the branch it points to.
		c.Reason = Reason{labelAlias, "alias of " + aliasTarget(b.AliasOf)}
	case slices.Contains(r.BranchPolicy.Pinned, b.Name):
		c.Reason = Reason{labelPinned, "pinned"}
	case !b.MergedDefault && !gone:
		// A reported branch that is not merged is kept, so that the
		// preview names every branch the detail panel reports.
		switch {
		case b.Upstream == "":
			c.Reason = Reason{labelNotMerged, "has no upstream and is not merged into " + def + "; push it or delete it in the Git client"}
		case b.Ahead > 0:
			c.Reason = Reason{labelUnpushed, "has commits not pushed to " + b.Upstream}
		default:
			c.Reason = Reason{labelOnServer, "upstream " + b.Upstream + " still exists"}
		}
	case !b.MergedDefault && !st.ContainmentChecked && st.PartialClone.Valid && st.PartialClone.Value:
		c.Reason = Reason{labelPartialClone, "upstream gone; squash check in a partial clone needs Git 2.44"}
	case !b.MergedDefault && !st.ContainmentChecked:
		c.Reason = Reason{labelNeedsGit238, "upstream gone; squash check needs Git 2.38"}
	case !b.MergedDefault && b.MissingObjects:
		c.Reason = Reason{labelPartialClone, "upstream gone; squash check needs objects missing from this partial clone"}
	case !b.MergedDefault && b.SearchLimited:
		c.Reason = Reason{labelSearchLimit, "upstream gone, changes not in the first " + strconv.Itoa(st.SearchLimit) +
			" commits of " + def + " since the branch"}
	case !b.MergedDefault && b.ContainedIn == "":
		c.Reason = Reason{labelChangesLeft, "upstream gone, changes not in " + def}
	case b.Gone && (!b.MergedDefault || !b.MergedHead) && st.InProgress != domain.NoOperation:
		// The checked ref would be deleted without Git's check of the
		// worktrees, which refuses a branch that a rebase or bisect uses
		// while its worktree's HEAD is detached.
		c.Reason = Reason{st.InProgress.String(), operationName(st.InProgress) + " in progress; finish it first"}
	case b.Gone:
		// Everything is in the default branch: by ancestry, or because a
		// squash or rebase merge left nothing to merge. git branch -d
		// checks HEAD or would refuse a squash-merged branch, so the
		// checked ref is deleted instead.
		c.RefDelete = !b.MergedDefault || !b.MergedHead
	case b.Upstream != "" && b.Ahead > 0:
		c.Reason = Reason{labelUnpushed, "has commits not pushed to " + b.Upstream}
	case b.Upstream != "":
		// A branch that still exists on the server, such as develop or
		// a release branch, is in use even if it is merged.
		c.Reason = Reason{labelOnServer, "upstream " + b.Upstream + " still exists"}
	case b.CommitID == st.DefaultID || b.OnlyCreated:
		// A branch that was only created, perhaps for work about to
		// start, is merged into the default branch as soon as that
		// moves on (ADR 0090).
		c.Reason = Reason{labelNoOwnCommits, "no commits of its own"}
	case !b.MergedHead:
		c.Reason = Reason{labelUpdateFirst, "merged into " + def + " but not into " + head + "; update " + head + " first"}
	}
}

// planFinish decides for the branch b, checked out in the worktree of r and
// planned by planBranch, whether it is finished: if it would be deleted, the
// worktree switches to the local default branch local first, fast-forwarded
// to the default branch (ADR 0094). Otherwise it is kept as checked out.
func planFinish(c *CleanupCandidate, r domain.Repository, st git.BranchCleanup, b git.CleanupBranch, local, def string) {
	if !c.Deletable() {
		c.Reason = Reason{labelCheckedOut, "checked out"}
		return
	}
	keep := func(text string) { c.Reason, c.RefDelete = Reason{labelCheckedOut, text}, false }
	i := slices.IndexFunc(st.Branches, func(l git.CleanupBranch) bool { return l.Name == local })
	switch {
	case r.Inspected.Err != nil || !r.Head.Valid || !r.Worktree.Valid || !r.Operation.Valid || r.Head.Value.Branch != b.Name:
		keep("checked out; the state of the worktree is unknown; inspect it, then clean up again")
	case r.Operation.Value != domain.NoOperation:
		keep("checked out, " + operationName(r.Operation.Value) + " in progress; finish or abort it first")
	case st.InProgress != domain.NoOperation:
		// The fast-forward of the local default branch moves a ref that a
		// rebase or bisect in another worktree may use.
		c.Reason, c.RefDelete = Reason{st.InProgress.String(), operationName(st.InProgress) + " in progress; finish it first"}, false
	case r.Worktree.Value.HasTrackedChanges():
		keep("checked out with changes to tracked files; commit or stash them first")
	case i < 0:
		keep("checked out; there is no local branch " + local + " to switch to")
	case st.Branches[i].AliasOf != "":
		// The fast-forward would move the branch it points to, which another
		// worktree may have checked out.
		keep("checked out; " + local + " is an alias of " + aliasTarget(st.Branches[i].AliasOf))
	case !st.Branches[i].MergedDefault:
		keep("checked out; " + local + " has commits that " + def + " lacks")
	case st.Branches[i].Worktree != "":
		keep("checked out; " + local + " is checked out in " + st.Branches[i].Worktree)
	case !st.PartialClone.Valid:
		// The read tells a partial clone only where it expects a switch. A
		// state it did not read is not "no" (ADR 0006), so a rule added here
		// alone keeps the branch instead of switching in a partial clone.
		keep("checked out; whether this is a partial clone was not read; switch in the Git client")
	case st.PartialClone.Value:
		// The switch would fetch the objects it lacks from the promisor
		// remote, which only f, F, u, and U may contact (ADR 0012).
		keep("checked out in a partial clone; switch in the Git client")
	default:
		c.Switch = CleanupSwitch{Branch: local, From: st.Branches[i].CommitID, To: st.DefaultID}
		// After the switch, HEAD is at the default branch, so git branch -d
		// accepts a branch that the default branch contains by ancestry.
		c.RefDelete = !b.MergedDefault
	}
}

// reportedBranches returns the names of the branches of st that the detail
// panel reports as needing attention, selected by the branch policy of r
// from this read rather than from the last inspection (ADR 0091).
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

// aliasTarget is the name of the branch that a symbolic branch points to, or
// the full name of a ref that is no local branch.
func aliasTarget(ref string) string { return strings.TrimPrefix(ref, "refs/heads/") }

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
// plans them; its payload is the []CleanupCandidate of planCleanup. It is
// read-only, runs in the detail pool, and takes no lock.
func CleanupReadJob(client git.Interface, r domain.Repository, timeout time.Duration) jobs.Job {
	return detailJob(r, timeout, func(ctx context.Context) (any, error) {
		st, err := client.ReadBranchCleanup(ctx, r.Location, primaryRemoteName(r), nil)
		if err != nil {
			return nil, err
		}
		return planCleanup(r, st), nil
	})
}

func primaryRemoteName(r domain.Repository) string {
	if r.PrimaryRemote == nil {
		return ""
	}
	return r.PrimaryRemote.Name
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

func (c CleanupCandidate) job(a *Application, members []domain.RepositoryID) jobs.Job {
	return cleanupJob(a.Git, members, c, a.Config.Git.FetchTimeout)
}

// cleanupJob creates the job of the deletable branch c. It rechecks the
// branch while holding the store lock and deletes it as the recheck
// planned it (ADR 0093, 0094).
func cleanupJob(client git.Interface, members []domain.RepositoryID, c CleanupCandidate, timeout time.Duration) jobs.Job {
	return storeJob(jobs.KindUpdate, domain.OperationCleanup, c.Repository, members, timeout, func(ctx context.Context) (any, error) {
		fresh, err := recheckCleanup(ctx, client, c)
		if err != nil {
			return nil, err
		}
		return nil, applyCleanup(ctx, client, fresh)
	})
}

// recheckCleanup reads the branches of the planned candidate again and plans
// its branch with the fresh state. It returns a SkipError if the branch
// is gone, moved since the preview, or no longer deletable. The recheck
// checks the containment of this branch only, at the commit the preview
// found. A branch that the preview finishes has its worktree inspected again
// too.
func recheckCleanup(ctx context.Context, client git.Interface, planned CleanupCandidate) (CleanupCandidate, error) {
	r, name := planned.Repository, planned.Branch
	recheck := &git.Recheck{Branch: name, CommitID: planned.CommitID, ContainedIn: planned.ContainedIn}
	st, err := client.ReadBranchCleanup(ctx, r.Location, primaryRemoteName(r), recheck)
	if err != nil {
		return CleanupCandidate{}, fmt.Errorf("recheck failed: %w", err)
	}
	i := slices.IndexFunc(st.Branches, func(b git.CleanupBranch) bool { return b.Name == name })
	if i < 0 {
		return CleanupCandidate{}, &SkipError{Reason{labelBranchDeleted, "branch no longer exists"}}
	}
	if st.Branches[i].CommitID != planned.CommitID {
		return CleanupCandidate{}, &SkipError{Reason{labelBranchMoved, "branch moved since the preview; clean up again"}}
	}
	cur := r
	if planned.Finishes() {
		in, err := client.Inspect(ctx, r.Location, git.InspectOptions{Untracked: domain.UntrackedNo})
		if err != nil {
			return CleanupCandidate{}, fmt.Errorf("recheck failed: %w", err)
		}
		cur.ApplyInspection(cur.Inspected.Generation, in, nil, time.Now())
	}
	fresh := planCleanup(cur, st)
	j := slices.IndexFunc(fresh, func(c CleanupCandidate) bool { return c.Branch == name })
	switch {
	case j < 0:
		return CleanupCandidate{}, &SkipError{Reason{labelNotMerged, "branch is no longer merged"}}
	case !fresh[j].Deletable():
		return CleanupCandidate{}, &SkipError{fresh[j].Reason}
	case fresh[j].Finishes() && !planned.Finishes():
		// The worktree was not inspected again, because the preview did
		// not switch it.
		return CleanupCandidate{}, &SkipError{Reason{labelCheckedOut, "checked out since the preview; clean up again"}}
	}
	return fresh[j], nil
}

// applyCleanup deletes the branch of c, a candidate that recheckCleanup
// returned. A branch that c finishes is left first: applyCleanup
// fast-forwards the local default branch, switches the worktree to it, and
// then deletes the branch (ADR 0094).
func applyCleanup(ctx context.Context, client git.Interface, c CleanupCandidate) error {
	loc := c.Repository.Location
	if sw := c.Switch; sw.Branch != "" {
		if sw.From != sw.To {
			if err := client.FastForwardBranch(ctx, loc, sw.Branch, sw.From, sw.To); err != nil {
				return fmt.Errorf("fast-forward of %s failed: %w", sw.Branch, err)
			}
		}
		if err := client.SwitchBranch(ctx, loc, sw.Branch); err != nil {
			return fmt.Errorf("switch to %s failed: %w", sw.Branch, err)
		}
	}
	if c.RefDelete {
		return client.DeleteBranchRef(ctx, loc, c.Branch, c.CommitID)
	}
	return client.DeleteBranch(ctx, loc, c.Branch)
}
