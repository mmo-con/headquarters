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

// Reason says why a repository or branch is not updated: a short label of
// at most MaxLabelWidth characters for a row, and the full text with refs,
// counts, and the remedy for the selected row.
type Reason struct {
	Label string
	Text  string
}

// MaxLabelWidth is the most characters a label takes.
const MaxLabelWidth = 16

// Verdict is the outcome of the safety check of the safe update: the
// repository is eligible, already up to date, or blocked for a reason.
type Verdict struct {
	kind   verdictKind
	reason Reason
}

type verdictKind int

const (
	verdictEligible verdictKind = iota
	verdictUpToDate
	verdictBlocked
)

// Blocked returns a verdict that keeps a repository from being updated.
func Blocked(label, text string) Verdict {
	return Verdict{kind: verdictBlocked, reason: Reason{Label: label, Text: text}}
}

var upToDate = Verdict{kind: verdictUpToDate, reason: Reason{Label: "up to date", Text: "already up to date"}}

// Eligible reports whether the repository can be fast-forwarded.
func (v Verdict) Eligible() bool { return v.kind == verdictEligible }

// UpToDate reports whether the repository needs no update.
func (v Verdict) UpToDate() bool { return v.kind == verdictUpToDate }

// Label is the short reason; it is empty for an eligible repository.
func (v Verdict) Label() string { return v.reason.Label }

// Text is the full reason; it is empty for an eligible repository.
func (v Verdict) Text() string { return v.reason.Text }

// Eligibility checks every safety condition of the safe update. activity
// names what keeps the store busy, as Operations.StoreActivity does, or is
// empty.
func Eligibility(r domain.Repository, activity string) Verdict {
	h, u := r.Head.Value, r.Upstream.Value
	switch {
	case !r.IsAvailable():
		text := "repository is unavailable: " + r.Availability.String()
		if r.EntryError != nil {
			text += ": " + r.EntryError.Error()
		}
		return Blocked("unavailable", text)
	case r.Inspected.Err != nil:
		return Blocked("state unknown", "state is unknown: "+r.Inspected.Err.Error())
	case !r.Head.Valid || !r.Worktree.Valid || !r.Upstream.Valid || !r.Operation.Valid:
		return Blocked("state unknown", "state is not fully known; press r to inspect again")
	case r.Operation.Value != domain.NoOperation:
		return Blocked(r.Operation.Value.String(), operationName(r.Operation.Value)+" in progress; finish or abort it first")
	case r.Worktree.Value.OnlySubmoduleCommits():
		n := r.Worktree.Value.SubmoduleCommits
		if n == 1 {
			return Blocked("submodules", "1 submodule is not at the commit that HEAD records; run git submodule update")
		}
		return Blocked("submodules", fmt.Sprintf("%d submodules are not at the commits that HEAD records; run git submodule update", n))
	case r.Worktree.Value.HasTrackedChanges():
		return Blocked("local changes", "local changes to tracked files: "+changeCounts(r.Worktree.Value)+"; commit or stash them first")
	case h.Detached:
		return Blocked("detached HEAD", "HEAD is detached at "+shortCommit(h.CommitID)+"; switch to a branch to update it")
	case h.Unborn:
		return Blocked("no commits", "branch "+h.Branch+" has no commits yet")
	case !u.Configured:
		return Blocked("no upstream", "branch "+h.Branch+" has no upstream; set one with git branch --set-upstream-to")
	case u.Gone:
		return Blocked("upstream gone", "upstream "+u.Ref+" no longer exists as of the last fetch")
	case u.Diverged():
		return Blocked("diverged", divergedText(u.Ref, u.Ahead, u.Behind))
	case u.Ahead > 0:
		return Blocked("ahead", fmt.Sprintf("ahead of %s by %s; nothing to fast-forward", u.Ref, plural(u.Ahead, "commit", "commits")))
	case u.Behind == 0:
		return upToDate
	case u.CommitID == "":
		return Blocked("upstream unknown", "the commit of "+u.Ref+" is unknown; fetch again")
	case activity != "":
		return busy(activity)
	}
	return Verdict{}
}

// busy is the verdict of a store that activity keeps busy.
func busy(activity string) Verdict {
	if !strings.HasPrefix(activity, "a ") && !strings.HasPrefix(activity, "an ") {
		article := "a "
		if strings.ContainsRune("aeiou", rune(activity[0])) {
			article = "an "
		}
		activity = article + activity
	}
	return Blocked("store busy", activity+" is active for this repository; press u again when it is done")
}

// divergedText describes a branch that has local commits besides the
// incoming ones.
func divergedText(upstream string, ahead, behind int) string {
	return fmt.Sprintf("diverged from %s: %d local and %d incoming commits; merge or rebase manually", upstream, ahead, behind)
}

// changeCounts lists the kinds of changes to tracked files with their counts.
func changeCounts(w domain.WorktreeState) string {
	var parts []string
	for _, c := range []struct {
		n    int
		kind string
	}{{w.Staged, "staged"}, {w.Modified, "modified"}, {w.Deleted, "deleted"}, {w.Renamed, "renamed"}, {w.Conflicts, "conflicted"}} {
		if c.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c.n, c.kind))
		}
	}
	return strings.Join(parts, ", ")
}

// shortCommit abbreviates a commit ID to seven characters.
func shortCommit(id string) string {
	if len(id) > 7 {
		return id[:7]
	}
	return id
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// UpdateCandidate is one row of the update preview.
type UpdateCandidate struct {
	Repository domain.Repository
	Verdict    Verdict
}

// PlanUpdate splits targets into eligible and skipped repositories.
func PlanUpdate(targets []domain.Repository, activity func(domain.StoreID) string) (eligible, skipped []UpdateCandidate) {
	for _, r := range targets {
		busy := ""
		if r.StoreID != "" {
			busy = activity(r.StoreID)
		}
		c := UpdateCandidate{Repository: r, Verdict: Eligibility(r, busy)}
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
				if v := Eligibility(fresh, ""); !v.Eligible() {
					return nil, &jobs.SkipError{Label: v.Label(), Reason: "update skipped: " + v.Text()}
				}
				if change := changedSincePreview(r, fresh); change != "" {
					return nil, &jobs.SkipError{Label: change, Reason: "update skipped: " + change + " since the update was planned; press u to try again"}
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
	Ahead       int
	Behind      int
	Reason      Reason
}

// Eligible reports whether the branch is fast-forwarded.
func (b BranchUpdate) Eligible() bool { return b.Reason == (Reason{}) }

// PlanBranches lists the pinned branches of the stores of targets that are
// behind their upstream, from the inspected state: eligible, or kept with
// the reason. A branch that misses nothing of its upstream is not listed, so
// that it does not come back with every update; a branch checked out in any
// worktree is left to the update of its row.
func PlanBranches(all, targets []domain.Repository, activity func(domain.StoreID) string) []BranchUpdate {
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
		activity := activity(r.StoreID)
		listed := map[string]bool{}
		for _, b := range st.branches {
			if b.Behind == 0 || b.Missing || listed[b.Name] || !slices.Contains(st.pinned, b.Name) {
				continue
			}
			listed[b.Name] = true
			u := BranchUpdate{Repository: r, Branch: b.Name, CommitID: b.CommitID, Upstream: b.Upstream,
				UpstreamRef: b.UpstreamRef, Ahead: b.Ahead, Behind: b.Behind}
			switch {
			case !strings.HasPrefix(b.UpstreamRef, "refs/remotes/"):
				u.Reason = Reason{"local upstream", "upstream " + b.Upstream +
					" is not a remote-tracking branch; only branches that track a remote branch are updated"}
			case b.Ahead > 0:
				u.Reason = Reason{"diverged", divergedText(b.Upstream, b.Ahead, b.Behind)}
			case st.op != domain.NoOperation:
				u.Reason = Reason{st.op.String(), operationName(st.op) + " in progress; finish or abort it first"}
			case activity != "":
				u.Reason = busy(activity).reason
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
				skip := func(label, reason string) error {
					return &jobs.SkipError{Label: label, Reason: "update skipped: " + reason}
				}
				switch {
				case tip.CommitID == "":
					return nil, skip("branch deleted", "branch no longer exists")
				case tip.Worktree != "":
					return nil, skip("checked out", "checked out in "+tip.Worktree)
				case tip.InProgress != domain.NoOperation:
					// While a rebase or bisect runs, the worktree's HEAD is
					// detached, so a branch can be in use without being
					// checked out.
					return nil, skip(tip.InProgress.String(), operationName(tip.InProgress)+" in progress; finish or abort it first")
				case tip.CommitID != b.CommitID:
					return nil, skip("branch moved", "branch moved since the update was planned; press u to try again")
				case tip.Upstream != b.UpstreamRef:
					return nil, skip("upstream changed", "upstream changed since the update was planned; press u to try again")
				case tip.UpstreamID == "":
					return nil, skip("upstream gone", "upstream "+b.Upstream+" gone")
				case tip.UpstreamID == tip.CommitID:
					return nil, skip("up to date", "already up to date")
				}
				err = client.FastForwardBranch(ctx, r.Location, b.Branch, tip.CommitID, tip.UpstreamID)
				switch {
				case err == nil:
					return nil, nil
				case errors.Is(err, git.ErrNotFastForward):
					return nil, skip("not fast-forward", "not a fast-forward of "+b.Upstream)
				case ctx.Err() != nil:
					return nil, err
				}
				// The compare-and-swap fails if another tool moved the
				// branch after the recheck; Git reports that only in its
				// message, so the branch is read again instead.
				if now, rerr := client.ReadBranchTip(ctx, r.Location, b.Branch, b.UpstreamRef); rerr == nil && now.CommitID != tip.CommitID {
					return nil, skip("branch moved", "branch moved since the update was planned; press u to try again")
				}
				return nil, err
			},
		})
	}
	return out
}
