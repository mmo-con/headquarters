package app

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
)

// reportSchema is the version of the status report. Adding fields keeps it;
// renaming, removing, or changing the meaning of a field increments it.
// 3: unpublished includes the checked-out branch, noupstream no longer
// matches a detached HEAD, and gone is null for a branch without commits.
const reportSchema = 3

// Report is the machine-readable status of the selected repositories. All
// text from repositories is sanitized and remote URLs are redacted; unknown
// state is null, never a clean or up-to-date value.
type Report struct {
	Schema       int                `json:"schema"`
	GeneratedAt  time.Time          `json:"generated_at"`
	Summary      Summary            `json:"summary"`
	Repositories []RepositoryReport `json:"repositories"`
}

// Summary counts the reported repositories in total, per state of
// StatusStates, and per health level.
type Summary struct {
	Total  int            `json:"total"`
	States map[string]int `json:"states"`
	Health map[string]int `json:"health"`
}

// RepositoryReport is the state of one repository.
type RepositoryReport struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// Store is the common Git directory of the repository store, and Linked
	// reports a linked worktree; both are null if the entry is unavailable.
	Store  *string `json:"store"`
	Linked *bool   `json:"linked"`
	// Family is null for the repositories without a family.
	Family       *string `json:"family"`
	Availability string  `json:"availability"`
	// Known reports whether the inspection determined the complete state.
	Known  bool   `json:"known"`
	Health string `json:"health"`
	// States lists the states of StatusStates that r is in, in that order;
	// it contains "unknown" exactly when Known is false.
	States []string `json:"states"`
	// Head is the checked-out branch and commit, null if unknown.
	Head *HeadReport `json:"head"`
	// Worktree is the state of the worktree, null if unknown.
	Worktree *WorktreeReport `json:"worktree"`
	// Stashes is the number of stash entries of the repository store, null
	// if unknown.
	Stashes *int `json:"stashes"`
	// Branches lists the other local branches that need attention, in the
	// order of the detail panel; null if their state is unknown or not read.
	Branches []BranchReport `json:"branches"`
	// Remote is the primary remote of Remotes, null without one.
	Remote *RemoteReport `json:"remote"`
	// Remotes lists every remote in the order of the configuration; null if
	// unknown.
	Remotes []RemoteReport `json:"remotes"`
	// ExpectedRemote is the remote that the configuration asserts, null if
	// it asserts none.
	ExpectedRemote *ExpectedRemoteReport `json:"expected_remote"`
	LastFetch      *time.Time            `json:"last_fetch"`
	// FetchResult is the result of the fetch of this run, null if the
	// repository was not fetched.
	FetchResult *FetchReport `json:"fetch_result"`
	// Error collects configuration and inspection errors; a fetch error is
	// only in FetchResult.
	Error *string `json:"error"`
}

// WorktreeReport is the operation in progress and the changed entries of a
// worktree. Operation is "none" or the operation in progress, null if
// unknown.
type WorktreeReport struct {
	Operation *string `json:"operation"`
	Staged    int     `json:"staged"`
	Modified  int     `json:"modified"`
	// SubmoduleCommits counts the modified entries that are submodules
	// whose only change is their commit.
	SubmoduleCommits int `json:"submodule_commits"`
	Deleted          int `json:"deleted"`
	Renamed          int `json:"renamed"`
	Conflicts        int `json:"conflicts"`
	// Untracked is null if untracked files are not checked, which
	// UntrackedMode "no" says.
	Untracked     *int   `json:"untracked"`
	UntrackedMode string `json:"untracked_mode"`
}

// HeadReport is the state of HEAD. State is "attached", "detached", or
// "unborn"; Branch is null if HEAD is detached, Commit is null if it is
// unborn, and Upstream is null if the upstream state is unknown.
type HeadReport struct {
	State    string          `json:"state"`
	Branch   *string         `json:"branch"`
	Commit   *CommitReport   `json:"commit"`
	Upstream *UpstreamReport `json:"upstream"`
}

// UpstreamReport is the upstream of a branch. Name is null if no upstream
// is configured. Ahead and Behind are null unless the upstream exists, so
// that 0 always means a known zero. For a branch without commits, which Git
// compares with nothing, Gone, Ahead, and Behind are null.
type UpstreamReport struct {
	Name   *string `json:"name"`
	Gone   *bool   `json:"gone"`
	Ahead  *int    `json:"ahead"`
	Behind *int    `json:"behind"`
}

func upstreamReport(name string, gone bool, ahead, behind int) *UpstreamReport {
	u := &UpstreamReport{Gone: ptr(gone)}
	if name != "" {
		u.Name = ptr(clean(name))
		if !gone {
			u.Ahead, u.Behind = ptr(ahead), ptr(behind)
		}
	}
	return u
}

// BranchReport is a local branch other than the checked-out one that needs
// attention. State is a domain.BranchReason. Upstream and Commit are null
// for a missing pinned branch.
type BranchReport struct {
	Name     string          `json:"name"`
	State    string          `json:"state"`
	Pinned   bool            `json:"pinned"`
	Upstream *UpstreamReport `json:"upstream"`
	// Commit is the latest commit of the branch, like that of HEAD.
	Commit *CommitReport `json:"commit"`
}

func branchReport(b domain.BranchState) BranchReport {
	reason := b.Reason()
	br := BranchReport{Name: clean(b.Name), State: string(reason), Pinned: b.Pinned}
	if reason == domain.BranchMissing {
		return br
	}
	br.Upstream = upstreamReport(b.Upstream, b.Gone, b.Ahead, b.Behind)
	br.Commit = commitReport(domain.CommitSummary{ID: b.CommitID, ShortID: b.ShortID, Author: b.Author,
		Subject: b.Subject, Time: b.CommitTime})
	return br
}

type RemoteReport struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// ExpectedRemoteReport is the remote that the configuration asserts. URL is
// null if the remote only has to exist.
type ExpectedRemoteReport struct {
	Name string  `json:"name"`
	URL  *string `json:"url"`
}

// remoteReport is the report of rem. Its URL loses the user information of
// an HTTP(S) URL and the password of another one instead of a redaction
// marker, so that it stays usable (ADR 0080).
func remoteReport(rem domain.Remote) *RemoteReport {
	return &RemoteReport{Name: clean(rem.Name), URL: clean(domain.StripURLUserInfo(rem.URL))}
}

type CommitReport struct {
	Hash      string    `json:"hash"`
	ShortHash string    `json:"short_hash"`
	Author    string    `json:"author"`
	Subject   string    `json:"subject"`
	Time      time.Time `json:"time"`
}

func commitReport(c domain.CommitSummary) *CommitReport {
	return &CommitReport{Hash: c.ID, ShortHash: c.ShortID, Author: clean(c.Author), Subject: clean(c.Subject), Time: reportTime(c.Time)}
}

type FetchReport struct {
	Status string  `json:"status"`
	Error  *string `json:"error"`
}

// NewReport builds the report of s.
func NewReport(s *Status, now time.Time) Report {
	rep := Report{
		Schema:       reportSchema,
		GeneratedAt:  reportTime(now),
		Summary:      Summary{States: map[string]int{}, Health: map[string]int{}},
		Repositories: []RepositoryReport{},
	}
	for _, name := range StatusStates() {
		rep.Summary.States[name] = 0
	}
	for h := HealthUnknown; h <= HealthOK; h++ {
		rep.Summary.Health[h.String()] = 0
	}
	for i := range s.Repositories {
		r := &s.Repositories[i]
		rep.Summary.Total++
		rr := repositoryReport(s, r)
		for _, name := range rr.States {
			rep.Summary.States[name]++
		}
		rep.Summary.Health[rr.Health]++
		rep.Repositories = append(rep.Repositories, rr)
	}
	return rep
}

func repositoryReport(s *Status, r *domain.Repository) RepositoryReport {
	rr := RepositoryReport{
		Name:         clean(r.Name),
		Path:         clean(r.Path),
		Availability: availabilityValue(r.Availability),
		Known:        known(r),
		Health:       s.Health(r).String(),
		States:       []string{},
	}
	if r.IsAvailable() && r.StoreID != "" {
		rr.Store = ptr(clean(string(r.StoreID)))
		rr.Linked = ptr(r.Location.GitDir != r.Location.CommonDir)
	}
	if r.Family != domain.UngroupedFamily {
		rr.Family = ptr(clean(string(r.Family)))
	}
	for _, name := range StatusStates() {
		if s.Is(r, name) {
			rr.States = append(rr.States, name)
		}
	}
	if r.Head.Valid {
		h := r.Head.Value
		kind := "attached"
		switch {
		case h.Detached:
			kind = "detached"
		case h.Unborn:
			kind = "unborn"
		}
		hr := &HeadReport{State: kind}
		if !h.Detached && h.Branch != "" {
			hr.Branch = ptr(clean(h.Branch))
		}
		if r.LastCommit.Valid && r.LastCommit.Value != nil {
			c := r.LastCommit.Value
			hr.Commit = commitReport(*c)
		}
		if r.Upstream.Valid {
			u := r.Upstream.Value
			ref := ""
			if u.Configured {
				ref = u.Ref
			}
			hr.Upstream = upstreamReport(ref, u.Gone, u.Ahead, u.Behind)
			if h.Unborn {
				hr.Upstream.Gone, hr.Upstream.Ahead, hr.Upstream.Behind = nil, nil, nil
			}
		}
		rr.Head = hr
	}
	if r.Worktree.Valid {
		w := r.Worktree.Value
		wr := &WorktreeReport{Staged: w.Staged, Modified: w.Modified, SubmoduleCommits: w.SubmoduleCommits,
			Deleted: w.Deleted, Renamed: w.Renamed, Conflicts: w.Conflicts}
		if r.Operation.Valid {
			wr.Operation = ptr(operationValue(r.Operation.Value))
		}
		wr.UntrackedMode = string(domain.UntrackedNo)
		if w.UntrackedChecked {
			wr.Untracked, wr.UntrackedMode = ptr(w.Untracked), string(domain.UntrackedNormal)
		}
		rr.Worktree = wr
	}
	if r.Stashes.Valid {
		rr.Stashes = ptr(r.Stashes.Value)
	}
	if r.Branches.Valid {
		rr.Branches = make([]BranchReport, 0, len(r.Branches.Value))
		for _, b := range r.Branches.Value {
			rr.Branches = append(rr.Branches, branchReport(b))
		}
	}
	if p := r.PrimaryRemote; p != nil {
		rr.Remote = remoteReport(*p)
	}
	if e := r.ExpectedRemote; e != nil {
		rem := remoteReport(domain.Remote{Name: e.RemoteName(), URL: e.URL})
		rr.ExpectedRemote = &ExpectedRemoteReport{Name: rem.Name}
		if e.URL != "" {
			rr.ExpectedRemote.URL = &rem.URL
		}
	}
	if r.Remotes.Valid {
		rr.Remotes = make([]RemoteReport, 0, len(r.Remotes.Value))
		for _, rem := range r.Remotes.Value {
			rr.Remotes = append(rr.Remotes, *remoteReport(rem))
		}
	}
	if r.LastFetch.Valid && r.LastFetch.Value != nil {
		rr.LastFetch = ptr(reportTime(*r.LastFetch.Value))
	}
	var errs []string
	for _, err := range []error{r.EntryError, r.Inspected.Err} {
		if err != nil {
			errs = append(errs, clean(err.Error()))
		}
	}
	if res, ok := s.FetchResult(r); ok {
		f := &FetchReport{Status: string(res.Status)}
		if res.Error != nil {
			f.Error = ptr(clean(res.Error.Error()))
		}
		rr.FetchResult = f
	}
	if len(errs) > 0 {
		rr.Error = ptr(strings.Join(errs, "; "))
	}
	return rr
}

// Match returns those of states that r is in, in the order of r.States, and
// the error behind an error, unknown, or unavailable state among them, if
// there is one. Like every text of the report, the reason is a single line
// that is safe to print.
func (r *RepositoryReport) Match(states []string) (matched []string, reason string) {
	for _, s := range r.States {
		if slices.Contains(states, s) {
			matched = append(matched, s)
		}
	}
	isError := slices.Contains(matched, "error")
	var reasons []string
	if r.Error != nil && (isError || slices.Contains(matched, "unknown") || slices.Contains(matched, "unavailable")) {
		reasons = append(reasons, *r.Error)
	}
	// A failed fetch is an error, but leaves the inspected state known.
	if f := r.FetchResult; isError && f != nil && f.Status == string(domain.StatusFailed) {
		text := "fetch failed"
		if f.Error != nil {
			text += ": " + *f.Error
		}
		reasons = append(reasons, text)
	}
	return matched, strings.Join(reasons, "; ")
}

// availabilityValue is the report value of a. The report has its own
// values, so that changing the text of the user interface keeps the format.
func availabilityValue(a domain.Availability) string {
	switch a {
	case domain.Available:
		return "available"
	case domain.Missing:
		return "missing"
	case domain.NotARepository:
		return "not_a_repository"
	case domain.NotWorktreeRoot:
		return "not_worktree_root"
	case domain.BareRepository:
		return "bare"
	case domain.UntrustedOwner:
		return "untrusted_owner"
	case domain.ValidationFailed:
		return "validation_failed"
	}
	return "unknown"
}

// operationValue is the report value of o: "none" or the operation in
// progress in snake_case.
func operationValue(o domain.OperationInProgress) string {
	if o == domain.NoOperation {
		return "none"
	}
	return strings.ReplaceAll(o.String(), "-", "_")
}

// reportTime is t in UTC with whole seconds, the precision of commit times,
// so that all times of the report have the same form.
func reportTime(t time.Time) time.Time { return t.UTC().Truncate(time.Second) }

func ptr[T any](v T) *T { return &v }

var urlPattern = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s'"]+`)

// clean makes text from a repository safe to print and redacts the user
// information of URLs within it.
func clean(s string) string {
	return domain.Printable(urlPattern.ReplaceAllStringFunc(s, domain.RedactURL))
}
