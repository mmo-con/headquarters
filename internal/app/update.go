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

// The vocabulary of labels. An operation in progress is labeled with its
// name, such as "rebasing".
const (
	labelUnavailable     = "unavailable"
	labelStateUnknown    = "state unknown"
	labelSubmodules      = "submodules"
	labelLocalChanges    = "local changes"
	labelDetached        = "detached HEAD"
	labelNoCommits       = "no commits"
	labelNoUpstream      = "no upstream"
	labelUpstreamGone    = "upstream gone"
	labelDiverged        = "diverged"
	labelAhead           = "ahead"
	labelUpToDate        = "up to date"
	labelUpstreamUnknown = "upstream unknown"
	labelStoreBusy       = "store busy"
	labelFetchFailed     = "fetch failed"
	labelLocalUpstream   = "local upstream"
	labelBranchChanged   = "branch changed"
	labelHeadMoved       = "HEAD moved"
	labelUpstreamChanged = "upstream changed"
	labelUpstreamMoved   = "upstream moved"
	labelBranchDeleted   = "branch deleted"
	labelCheckedOut      = "checked out"
	labelBranchMoved     = "branch moved"
	labelNotFastForward  = "not fast-forward"
	labelAlias           = "alias"
)

// labels lists the vocabulary, so that a test can check every label.
var labels = []string{labelUnavailable, labelStateUnknown, labelSubmodules, labelLocalChanges, labelDetached,
	labelNoCommits, labelNoUpstream, labelUpstreamGone, labelDiverged, labelAhead, labelUpToDate,
	labelUpstreamUnknown, labelStoreBusy, labelFetchFailed, labelLocalUpstream, labelBranchChanged,
	labelHeadMoved, labelUpstreamChanged, labelUpstreamMoved, labelBranchDeleted, labelCheckedOut,
	labelBranchMoved, labelNotFastForward, labelAlias}

// SkipError is the error of an update row that is not run or that its job
// skipped, with the reason and its label. It unwraps to a jobs.SkipError,
// so the scheduler reports the job as skipped.
type SkipError struct{ Reason Reason }

func (e *SkipError) Error() string { return e.Reason.Text }

func (e *SkipError) Unwrap() error { return &jobs.SkipError{Reason: e.Reason.Text} }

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

// blockedVerdict returns a verdict that keeps a repository from being updated.
func blockedVerdict(label, text string) Verdict {
	return Verdict{kind: verdictBlocked, reason: Reason{Label: label, Text: text}}
}

var upToDate = Verdict{kind: verdictUpToDate, reason: Reason{Label: labelUpToDate, Text: "already up to date"}}

// Eligible reports whether the repository can be fast-forwarded.
func (v Verdict) Eligible() bool { return v.kind == verdictEligible }

// UpToDate reports whether the repository needs no update.
func (v Verdict) UpToDate() bool { return v.kind == verdictUpToDate }

// Label is the short reason; it is empty for an eligible repository.
func (v Verdict) Label() string { return v.reason.Label }

// Text is the full reason; it is empty for an eligible repository.
func (v Verdict) Text() string { return v.reason.Text }

// Reason is the label and the text.
func (v Verdict) Reason() Reason { return v.reason }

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
		return blockedVerdict(labelUnavailable, text)
	case r.Inspected.Err != nil:
		return blockedVerdict(labelStateUnknown, "state is unknown: "+r.Inspected.Err.Error())
	case !r.Head.Valid || !r.Worktree.Valid || !r.Upstream.Valid || !r.Operation.Valid:
		return blockedVerdict(labelStateUnknown, "state is not fully known; inspect it again")
	case r.Operation.Value != domain.NoOperation:
		return blockedVerdict(r.Operation.Value.String(), operationName(r.Operation.Value)+" in progress; finish or abort it first")
	case r.Worktree.Value.OnlySubmoduleCommits():
		n := r.Worktree.Value.SubmoduleCommits
		if n == 1 {
			return blockedVerdict(labelSubmodules, "1 submodule is not at the commit that HEAD records; run git submodule update")
		}
		return blockedVerdict(labelSubmodules, fmt.Sprintf("%d submodules are not at the commits that HEAD records; run git submodule update", n))
	case r.Worktree.Value.HasTrackedChanges():
		return blockedVerdict(labelLocalChanges, "local changes to tracked files: "+changeCounts(r.Worktree.Value)+"; commit or stash them first")
	case h.Detached:
		return blockedVerdict(labelDetached, "HEAD is detached at "+shortCommit(h.CommitID)+"; switch to a branch to update it")
	case h.Unborn:
		return blockedVerdict(labelNoCommits, "branch "+h.Branch+" has no commits yet")
	case !u.Configured:
		return blockedVerdict(labelNoUpstream, "branch "+h.Branch+" has no upstream; set one with git branch --set-upstream-to")
	case u.Gone:
		return blockedVerdict(labelUpstreamGone, "upstream "+u.Ref+" no longer exists as of the last fetch")
	case u.Diverged():
		return blockedVerdict(labelDiverged, divergedText(u.Ref, u.Ahead, u.Behind))
	case u.Ahead > 0:
		return blockedVerdict(labelAhead, fmt.Sprintf("ahead of %s by %s; nothing to fast-forward", u.Ref, plural(u.Ahead, "commit", "commits")))
	case u.Behind == 0:
		return upToDate
	case u.CommitID == "":
		return blockedVerdict(labelUpstreamUnknown, "the commit of "+u.Ref+" is unknown; fetch again")
	case activity != "":
		return busy(activity)
	}
	return Verdict{}
}

// busy is the verdict of a store that activity, a phrase such as "a fetch",
// keeps busy.
func busy(activity string) Verdict {
	return blockedVerdict(labelStoreBusy, activity+" is active for this repository; update again when it is done")
}

// divergedText describes a branch that has local commits besides the
// incoming ones.
func divergedText(upstream string, ahead, behind int) string {
	return fmt.Sprintf("diverged from %s: %d local and %s; merge or rebase manually", upstream, ahead,
		plural(behind, "incoming commit", "incoming commits"))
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
	if id == "" {
		return "an unknown commit"
	}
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

// updateJobs creates fast-forward jobs. Each job inspects the repository again
// while holding the store lock and skips it if any condition no longer holds
// or if the state differs from the preview the user confirmed.
func updateJobs(client git.Interface, all []domain.Repository, eligible []UpdateCandidate, timeout time.Duration) []jobs.Job {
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
					return nil, &SkipError{v.Reason()}
				}
				if change := changedSincePreview(r, fresh); change != "" {
					return nil, &SkipError{Reason{change, change + " since the update was planned; update again"}}
				}
				return nil, client.MergeFastForwardOnly(ctx, r.Location, r.Upstream.Value.CommitID)
			},
		})
	}
	return out
}

// changedSincePreview names the part of the state that differs between the
// confirmed preview and a fresh inspection with its label, or returns "".
func changedSincePreview(preview, fresh domain.Repository) string {
	ph, fh := preview.Head.Value, fresh.Head.Value
	pu, fu := preview.Upstream.Value, fresh.Upstream.Value
	switch {
	case ph.Branch != fh.Branch:
		return labelBranchChanged
	case ph.CommitID != fh.CommitID:
		return labelHeadMoved
	case pu.Ref != fu.Ref:
		return labelUpstreamChanged
	case pu.CommitID != fu.CommitID:
		return labelUpstreamMoved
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

// planBranches lists the pinned branches of the stores of targets that are
// behind their upstream, from the inspected state: eligible, or kept with
// the reason. A branch that misses nothing of its upstream is not listed, so
// that it does not come back with every update; a branch checked out in any
// worktree is left to the update of its row.
func planBranches(all, targets []domain.Repository, activity func(domain.StoreID) string) []BranchUpdate {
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
		busyWith := activity(r.StoreID)
		listed := map[string]bool{}
		for _, b := range st.branches {
			if b.Behind == 0 || b.Missing || listed[b.Name] || !slices.Contains(st.pinned, b.Name) {
				continue
			}
			listed[b.Name] = true
			u := BranchUpdate{Repository: r, Branch: b.Name, CommitID: b.CommitID, Upstream: b.Upstream,
				UpstreamRef: b.UpstreamRef, Ahead: b.Ahead, Behind: b.Behind}
			switch {
			case b.AliasOf != "":
				u.Reason = aliasReason(b.AliasOf)
			case !strings.HasPrefix(b.UpstreamRef, "refs/remotes/"):
				u.Reason = Reason{labelLocalUpstream, "upstream " + b.Upstream +
					" is not a remote-tracking branch; only branches that track a remote branch are updated"}
			case b.Ahead > 0:
				u.Reason = Reason{labelDiverged, divergedText(b.Upstream, b.Ahead, b.Behind)}
			case st.op != domain.NoOperation:
				u.Reason = Reason{st.op.String(), operationName(st.op) + " in progress; finish or abort it first"}
			case busyWith != "":
				u.Reason = busy(busyWith).reason
			}
			out = append(out, u)
		}
	}
	return out
}

// aliasReason keeps a symbolic branch that points to ref: the fast-forward
// would move ref, also if a worktree has it checked out.
func aliasReason(ref string) Reason {
	return Reason{labelAlias, "alias of " + aliasTarget(ref) + "; update that branch instead"}
}

// branchUpdateJobs creates one fast-forward job per eligible branch. Each
// job reads the branch again while holding the store lock and skips it if
// it is checked out, an alias, used by a rebase or bisect, or differs from
// the plan.
func branchUpdateJobs(client git.Interface, all []domain.Repository, eligible []BranchUpdate, timeout time.Duration) []jobs.Job {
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
					return &SkipError{Reason{label, reason}}
				}
				switch {
				case tip.CommitID == "":
					return nil, skip(labelBranchDeleted, "branch no longer exists")
				case tip.AliasOf != "":
					return nil, &SkipError{aliasReason(tip.AliasOf)}
				case tip.Worktree != "":
					return nil, skip(labelCheckedOut, "checked out in "+tip.Worktree)
				case tip.InProgress != domain.NoOperation:
					// While a rebase or bisect runs, the worktree's HEAD is
					// detached, so a branch can be in use without being
					// checked out.
					return nil, skip(tip.InProgress.String(), operationName(tip.InProgress)+" in progress; finish or abort it first")
				case tip.CommitID != b.CommitID:
					return nil, skip(labelBranchMoved, "branch moved since the update was planned; update again")
				case tip.Upstream != b.UpstreamRef:
					return nil, skip(labelUpstreamChanged, "upstream changed since the update was planned; update again")
				case tip.UpstreamID == "":
					return nil, skip(labelUpstreamGone, "upstream "+b.Upstream+" gone")
				case tip.UpstreamID == tip.CommitID:
					return nil, skip(labelUpToDate, "already up to date")
				}
				err = client.FastForwardBranch(ctx, r.Location, b.Branch, tip.CommitID, tip.UpstreamID)
				switch {
				case err == nil:
					return nil, nil
				case errors.Is(err, git.ErrNotFastForward):
					return nil, skip(labelNotFastForward, "not a fast-forward of "+b.Upstream)
				case ctx.Err() != nil:
					return nil, err
				}
				// The compare-and-swap fails if another tool moved the
				// branch after the recheck; Git reports that only in its
				// message, so the branch is read again instead.
				if now, rerr := client.ReadBranchTip(ctx, r.Location, b.Branch, b.UpstreamRef); rerr == nil && now.CommitID != tip.CommitID {
					return nil, skip(labelBranchMoved, "branch moved since the update was planned; update again")
				}
				return nil, err
			},
		})
	}
	return out
}
