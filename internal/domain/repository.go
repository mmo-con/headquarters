// Package domain contains the core models of headquarters. It does not depend
// on the TUI, on process execution, or on Git output formats.
package domain

import (
	"slices"
	"time"
)

// RepositoryID is the canonical worktree root of an entry.
type RepositoryID string

// StoreID is the canonical common Git directory shared by linked worktrees.
type StoreID string

// FamilyID names a group of repositories.
type FamilyID string

// UngroupedFamily is assigned to repositories without an explicit family.
const UngroupedFamily FamilyID = "Ungrouped"

// Known distinguishes "not determined" from a valid zero value.
type Known[T any] struct {
	Value T
	Valid bool
}

// KnownValue returns a valid Known.
func KnownValue[T any](v T) Known[T] { return Known[T]{Value: v, Valid: true} }

type InventorySource string

const (
	InventorySourceExplicit   InventorySource = "explicit"
	InventorySourceDiscovered InventorySource = "discovered"
)

type Availability int

const (
	Available Availability = iota
	Missing
	NotARepository
	NotWorktreeRoot
	BareRepository
	UntrustedOwner
	// ValidationFailed means that the validation did not finish: Git
	// crashed or timed out, or the path or its .git entry could not be read.
	ValidationFailed
)

func (a Availability) String() string {
	switch a {
	case Available:
		return "available"
	case Missing:
		return "missing"
	case NotARepository:
		return "not a repository"
	case NotWorktreeRoot:
		return "config error"
	case BareRepository:
		return "unsupported: bare repository"
	case UntrustedOwner:
		return "untrusted owner"
	case ValidationFailed:
		return "validation failed"
	}
	return "unknown"
}

type UntrackedMode string

const (
	UntrackedNormal UntrackedMode = "normal"
	UntrackedNo     UntrackedMode = "no"
)

// Location holds the paths resolved during inventory validation.
type Location struct {
	WorktreeRoot string
	GitDir       string
	CommonDir    string
	Markers      Markers
}

// Markers are resolved paths of files that indicate Git state.
type Markers struct {
	MergeHead      string
	RebaseMerge    string
	RebaseApply    string
	CherryPickHead string
	RevertHead     string
	BisectLog      string
	FetchHead      string
}

// ExpectedRemote is the remote that the configuration asserts. An empty Name
// means origin; an empty URL means that the remote only has to exist.
type ExpectedRemote struct {
	Name string
	URL  string
}

// RemoteName is the name of the remote that URL is expected for: the
// configured name, else origin.
func (e ExpectedRemote) RemoteName() string {
	if e.Name == "" {
		return "origin"
	}
	return e.Name
}

type Remote struct {
	Name string
	URL  string
}

type HeadState struct {
	Branch   string
	CommitID string
	Detached bool
	Unborn   bool
}

type OperationInProgress int

const (
	NoOperation OperationInProgress = iota
	Merging
	Rebasing
	CherryPicking
	Reverting
	Bisecting
)

func (o OperationInProgress) String() string {
	switch o {
	case Merging:
		return "merging"
	case Rebasing:
		return "rebasing"
	case CherryPicking:
		return "cherry-picking"
	case Reverting:
		return "reverting"
	case Bisecting:
		return "bisecting"
	}
	return ""
}

type WorktreeState struct {
	Staged    int
	Modified  int
	Deleted   int
	Renamed   int
	Conflicts int
	// SubmoduleCommits counts the submodules whose only change is that their
	// checked-out commit differs from the one recorded in HEAD, for example
	// after a fast-forward moved them; they are also counted as Modified.
	SubmoduleCommits int
	Untracked        int
	UntrackedChecked bool
}

// Clean reports whether the worktree has no entries at all. Untracked entries
// count as dirty.
func (w WorktreeState) Clean() bool {
	return !w.HasTrackedChanges() && w.Untracked == 0
}

// OnlySubmoduleCommits reports whether the only tracked changes are
// submodules checked out at another commit than the one recorded in HEAD.
func (w WorktreeState) OnlySubmoduleCommits() bool {
	return w.SubmoduleCommits > 0 && w.Modified == w.SubmoduleCommits &&
		w.Staged == 0 && w.Deleted == 0 && w.Renamed == 0 && w.Conflicts == 0
}

// HasTrackedChanges reports whether tracked files differ from HEAD.
func (w WorktreeState) HasTrackedChanges() bool {
	return w.Staged > 0 || w.Modified > 0 || w.Deleted > 0 || w.Renamed > 0 || w.Conflicts > 0
}

type UpstreamState struct {
	Configured bool
	Ref        string
	// CommitID is the commit the upstream points to, or "" if unknown.
	CommitID string
	Gone     bool
	Ahead    int
	Behind   int
}

func (u UpstreamState) Diverged() bool { return u.Ahead > 0 && u.Behind > 0 }

type CommitSummary struct {
	ID      string
	ShortID string
	Author  string
	Time    time.Time
	Subject string
	// Parents counts the parents of the commit; a merge has more than one.
	Parents int
}

// IsMerge reports whether the commit has more than one parent.
func (c CommitSummary) IsMerge() bool { return c.Parents > 1 }

// CommitDetails is the full description of one commit: its message, its
// refs, and the files it changes against its first parent.
type CommitDetails struct {
	ID string
	// Author and Committer can differ, as after a cherry-pick or a merge on
	// a forge; AuthorTime and CommitTime also differ after a rebase.
	Author, AuthorEmail       string
	AuthorTime                time.Time
	Committer, CommitterEmail string
	CommitTime                time.Time
	// Refs lists the refs at the commit as Git decorates them, for example
	// "HEAD -> main, tag: v1.0".
	Refs    string
	Message string
	// Parents are the abbreviated IDs of the parents in Git's order; the
	// first is the one the changes are read against.
	Parents []string
	// Added and Deleted count the lines of all text files.
	Added, Deleted int
	Files          []FileChange
	// Unread is the reason why the statistic and the files were not read,
	// such as in a partial clone that lacks the objects; "" if they were.
	Unread string
}

// FileChange is a file that a commit changes, with its added and deleted
// lines; a binary file has no line counts.
type FileChange struct {
	Path string
	// Status is the status letter of the change, such as A, M, D, or R.
	Status         string
	Added, Deleted int
	Binary         bool
}

type InspectionInfo struct {
	Generation uint64
	FinishedAt time.Time
	Err        error
}

// Inspection is the result of inspecting one worktree.
type Inspection struct {
	Head       Known[HeadState]
	Operation  Known[OperationInProgress]
	Worktree   Known[WorktreeState]
	Upstream   Known[UpstreamState]
	Remotes    Known[[]Remote]
	LastCommit Known[*CommitSummary]
	FetchHead  Known[*time.Time]
	// FetchHeadEmpty reports an empty FETCH_HEAD: Git empties it when a
	// fetch starts and fills it only once refs were fetched.
	FetchHeadEmpty bool
	// Stashes is the number of stash entries of the repository store, which
	// all its worktrees share.
	Stashes Known[int]
	// Branches lists all local branches. It stays invalid if the inspection
	// did not read other branches.
	Branches Known[[]BranchState]
	// Changes lists the changed entries of the worktree. It is valid exactly
	// when Worktree is, and comes from the same git status run.
	Changes Known[ChangeList]
}

// MaxListedChanges is the number of changed entries that a ChangeList
// lists; the counts of WorktreeState stay exact beyond it.
const MaxListedChanges = 50

// ChangeList is the changed entries of a worktree, conflicts first, the
// others in the order of git status, at most MaxListedChanges of them.
type ChangeList struct {
	Entries []Change
	// More counts the entries that are not listed.
	More int
}

// A diff is cut at MaxDiffLines lines or MaxDiffBytes
// bytes, whichever comes first.
const (
	MaxDiffLines = 2000
	MaxDiffBytes = 1 << 20
)

// Diff is a diff as Git writes it, read for the box of a focused item: of
// a changed file against HEAD, or of a commit against its first parent.
// Lines are without color; they must pass through Printable before
// display.
type Diff struct {
	Lines []string
	// Truncated reports a diff cut at MaxDiffLines or MaxDiffBytes.
	Truncated bool
	// Binary reports a binary file, whose changes are not shown.
	Binary bool
	// Unread says why the diff was not read, such as for an untracked
	// directory; Lines is then empty.
	Unread string
}

// Change is a changed entry of a worktree as git status reports it. Path
// and OrigPath are kept as Git reports them, so that they can be passed
// back to Git; they must pass through Printable before display.
type Change struct {
	// Index and Worktree are the two status letters of git status --short,
	// with '.' for unchanged; an untracked entry has '?' in both.
	Index, Worktree byte
	Path            string
	// OrigPath is the path before a rename or copy.
	OrigPath  string
	Submodule bool
	Conflict  bool
}

// Repository is one dashboard entry.
type Repository struct {
	ID      RepositoryID
	StoreID StoreID
	Name    string
	Path    string
	Family  FamilyID
	// Workspace is the configured absolute directory for {workspace}; empty
	// means the worktree root.
	Workspace string
	Source    InventorySource
	// DiscoveryRoot is the root of the discovery that found a discovered
	// repository.
	DiscoveryRoot  string
	ExpectedRemote *ExpectedRemote
	Untracked      UntrackedMode
	BranchPolicy   BranchPolicy
	Availability   Availability
	EntryError     error
	Location       Location

	// Inspected describes the inspection that supplied the embedded state.
	Inspected InspectionInfo
	// Inspection is the state of the latest applied inspection. In a
	// Repository, Branches holds only the local branches other than HEAD
	// that need attention according to BranchPolicy; in a repository known
	// to have no remote, a missing upstream does not count.
	Inspection
	PrimaryRemote *Remote
	// LastFetch is the newest FetchHead among all entries of the same store.
	LastFetch Known[*time.Time]
	// LastFetchEmpty is FetchHeadEmpty of that entry.
	LastFetchEmpty bool
}

// ApplyInspection stores an inspection result unless a newer generation has
// already been applied.
func (r *Repository) ApplyInspection(gen uint64, in Inspection, err error, at time.Time) bool {
	if gen < r.Inspected.Generation {
		return false
	}
	r.Inspected = InspectionInfo{Generation: gen, FinishedAt: at, Err: err}
	if in.Branches.Valid {
		sel := r.BranchPolicy.Select(in.Branches.Value, at)
		if in.Remotes.Valid && len(in.Remotes.Value) == 0 {
			// Without a remote, a branch has nowhere to be published.
			sel = slices.DeleteFunc(sel, func(b BranchState) bool { return b.Reason() == BranchNoUpstream })
		}
		in.Branches = KnownValue(sel)
	}
	r.Inspection = in
	name := ""
	if r.ExpectedRemote != nil {
		name = r.ExpectedRemote.Name
	}
	r.PrimaryRemote = SelectPrimaryRemote(in.Remotes, name)
	return true
}

// SelectPrimaryRemote picks the configured remote, otherwise origin, otherwise
// the alphabetically first remote.
func SelectPrimaryRemote(remotes Known[[]Remote], configured string) *Remote {
	if !remotes.Valid || len(remotes.Value) == 0 {
		return nil
	}
	find := func(name string) *Remote {
		for i := range remotes.Value {
			if remotes.Value[i].Name == name {
				r := remotes.Value[i]
				return &r
			}
		}
		return nil
	}
	if configured != "" {
		if r := find(configured); r != nil {
			return r
		}
	}
	if r := find("origin"); r != nil {
		return r
	}
	first := remotes.Value[0]
	for _, r := range remotes.Value[1:] {
		if r.Name < first.Name {
			first = r
		}
	}
	return &first
}

// StaleFetchAge is the age after which the last fetch is stale.
const StaleFetchAge = 7 * 24 * time.Hour

// FetchIncomplete reports whether the last fetch brought no refs: it failed
// or is still running. A fetch from a remote without commits looks the same,
// so a repository without commits is left out.
func (r *Repository) FetchIncomplete() bool {
	return r.LastFetchEmpty && !(r.Head.Valid && r.Head.Value.Unborn)
}

// FetchStale reports whether a repository with remotes was never fetched,
// not within StaleFetchAge before now, or incompletely the last time, so its
// upstream state may be outdated.
// It returns false if the fetch time or the remotes are unknown.
func (r *Repository) FetchStale(now time.Time) bool {
	if !r.LastFetch.Valid || !r.Remotes.Valid || len(r.Remotes.Value) == 0 {
		return false
	}
	return r.LastFetch.Value == nil || r.FetchIncomplete() || now.Sub(*r.LastFetch.Value) > StaleFetchAge
}

// HasRemote reports whether r is known to have at least one remote.
func (r *Repository) HasRemote() bool { return r.Remotes.Valid && len(r.Remotes.Value) > 0 }

// NoRemote reports whether r is known to have no remote; unknown remotes
// are neither.
func (r *Repository) NoRemote() bool { return r.Remotes.Valid && len(r.Remotes.Value) == 0 }

// RemoteMismatch reports whether the expected remote does not exist or has
// another URL than the expected one. It returns false if no assertion is configured or the state is unknown.
func (r *Repository) RemoteMismatch() bool {
	if r.ExpectedRemote == nil || !r.Remotes.Valid {
		return false
	}
	name := r.ExpectedRemote.RemoteName()
	for _, rem := range r.Remotes.Value {
		if rem.Name == name {
			url := r.ExpectedRemote.URL
			return url != "" && normalizeRemoteURL(rem.URL) != normalizeRemoteURL(url)
		}
	}
	return true
}

// CheckedOutUnpublished reports whether the checked-out branch holds work
// that exists only locally, by the rule of BranchState.Unpublished: no
// upstream, a gone upstream, or commits ahead of it. A branch without
// upstream counts only in a repository known to have a remote, since a
// local-only repository has nowhere to publish to. An unborn HEAD has no
// commits, a detached HEAD no branch, and unknown state never counts.
func (r *Repository) CheckedOutUnpublished() bool {
	if !r.Head.Valid || !r.Upstream.Valid || r.Head.Value.Detached || r.Head.Value.Unborn {
		return false
	}
	u := r.Upstream.Value
	switch {
	case !u.Configured:
		return r.HasRemote()
	case u.Gone:
		return true
	}
	return u.Ahead > 0
}

// UnpublishedBranches counts the reported branches other than HEAD that hold
// unpublished work or are missing.
func (r *Repository) UnpublishedBranches() int {
	n := 0
	for _, b := range r.Branches.Value {
		if b.Missing || b.Unpublished() {
			n++
		}
	}
	return n
}

// IsAvailable reports whether the entry is a usable worktree.
func (r *Repository) IsAvailable() bool { return r.Availability == Available }

// WorkspaceDir returns the directory that replaces {workspace} in launchers.
func (r *Repository) WorkspaceDir() string {
	if r.Workspace != "" {
		return r.Workspace
	}
	return r.Location.WorktreeRoot
}
