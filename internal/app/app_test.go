package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/mmo-con/headquarters/internal/config"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	"github.com/mmo-con/headquarters/internal/jobs"
	"github.com/mmo-con/headquarters/internal/launcher"
	tu "github.com/mmo-con/headquarters/internal/testutil"
)

func behindRepo() domain.Repository {
	fetched := time.Now()
	return domain.Repository{
		ID: "r", StoreID: "s", Name: "r", Availability: domain.Available,
		Inspected: domain.InspectionInfo{FinishedAt: time.Now()},
		LastFetch: domain.KnownValue(&fetched),
		Inspection: domain.Inspection{
			Head:      domain.KnownValue(domain.HeadState{Branch: "main", CommitID: "abc"}),
			Operation: domain.KnownValue(domain.NoOperation),
			Worktree:  domain.KnownValue(domain.WorktreeState{Untracked: 3, UntrackedChecked: true}),
			Upstream:  domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main", CommitID: "up1", Behind: 2}),
		},
	}
}

func TestEligibility(t *testing.T) {
	const stash = "; commit or stash them first"
	tests := []struct {
		name     string
		mutate   func(r *domain.Repository)
		activity string
		label    string
		text     string
	}{
		{"eligible with untracked files", func(*domain.Repository) {}, "", "", ""},
		{"unavailable", func(r *domain.Repository) { r.Availability = domain.Missing }, "",
			"unavailable", "repository is unavailable: missing"},
		{"unavailable with an entry error", func(r *domain.Repository) {
			r.Availability, r.EntryError = domain.ValidationFailed, errors.New("git rev-parse failed")
		}, "", "unavailable", "repository is unavailable: validation failed: git rev-parse failed"},
		{"unknown", func(r *domain.Repository) { r.Upstream = domain.Known[domain.UpstreamState]{} }, "",
			"state unknown", "state is not fully known; inspect it again"},
		{"inspection error", func(r *domain.Repository) { r.Inspected.Err = errors.New("inspection failed: index corrupt") }, "",
			"state unknown", "state is unknown: inspection failed: index corrupt"},
		{"rebase", func(r *domain.Repository) { r.Operation.Value = domain.Rebasing }, "",
			"rebasing", "rebase in progress; finish or abort it first"},
		{"cherry-pick", func(r *domain.Repository) { r.Operation.Value = domain.CherryPicking }, "",
			"cherry-picking", "cherry-picking in progress; finish or abort it first"},
		{"dirty", func(r *domain.Repository) { r.Worktree.Value.Modified = 1 }, "",
			"local changes", "local changes to tracked files: 1 modified" + stash},
		{"staged", func(r *domain.Repository) { r.Worktree.Value.Staged = 1 }, "",
			"local changes", "local changes to tracked files: 1 staged" + stash},
		{"every kind of change", func(r *domain.Repository) {
			r.Worktree.Value = domain.WorktreeState{Staged: 3, Modified: 1, Deleted: 1, Renamed: 1, Conflicts: 2}
		}, "", "local changes", "local changes to tracked files: 3 staged, 1 modified, 1 deleted, 1 renamed, 2 conflicted" + stash},
		{"submodule behind", func(r *domain.Repository) { r.Worktree.Value.Modified, r.Worktree.Value.SubmoduleCommits = 1, 1 }, "",
			"submodules", "1 submodule is not at the commit that HEAD records; run git submodule update"},
		{"submodules behind", func(r *domain.Repository) { r.Worktree.Value.Modified, r.Worktree.Value.SubmoduleCommits = 2, 2 }, "",
			"submodules", "2 submodules are not at the commits that HEAD records; run git submodule update"},
		{"submodule and file", func(r *domain.Repository) { r.Worktree.Value.Modified, r.Worktree.Value.SubmoduleCommits = 2, 1 }, "",
			"local changes", "local changes to tracked files: 2 modified" + stash},
		{"submodule and staged file", func(r *domain.Repository) {
			r.Worktree.Value.Modified, r.Worktree.Value.SubmoduleCommits, r.Worktree.Value.Staged = 1, 1, 1
		}, "", "local changes", "local changes to tracked files: 1 staged, 1 modified" + stash},
		{"detached", func(r *domain.Repository) { r.Head.Value.Detached, r.Head.Value.CommitID = true, "0123456789abcdef" }, "",
			"detached HEAD", "HEAD is detached at 0123456; switch to a branch to update it"},
		{"detached without a commit", func(r *domain.Repository) { r.Head.Value.Detached, r.Head.Value.CommitID = true, "" }, "",
			"detached HEAD", "HEAD is detached at an unknown commit; switch to a branch to update it"},
		{"unborn", func(r *domain.Repository) { r.Head.Value.Unborn = true }, "",
			"no commits", "branch main has no commits yet"},
		{"no upstream", func(r *domain.Repository) { r.Upstream.Value.Configured = false }, "",
			"no upstream", "branch main has no upstream; set one with git branch --set-upstream-to"},
		{"gone", func(r *domain.Repository) { r.Upstream.Value.Gone = true }, "",
			"upstream gone", "upstream origin/main no longer exists as of the last fetch"},
		{"diverged", func(r *domain.Repository) { r.Upstream.Value.Ahead = 1 }, "",
			"diverged", "diverged from origin/main: 1 local and 2 incoming commits; merge or rebase manually"},
		{"diverged by one incoming commit", func(r *domain.Repository) { r.Upstream.Value.Ahead, r.Upstream.Value.Behind = 2, 1 }, "",
			"diverged", "diverged from origin/main: 2 local and 1 incoming commit; merge or rebase manually"},
		{"ahead", func(r *domain.Repository) { r.Upstream.Value.Ahead, r.Upstream.Value.Behind = 1, 0 }, "",
			"ahead", "ahead of origin/main by 1 commit; nothing to fast-forward"},
		{"ahead by several commits", func(r *domain.Repository) { r.Upstream.Value.Ahead, r.Upstream.Value.Behind = 3, 0 }, "",
			"ahead", "ahead of origin/main by 3 commits; nothing to fast-forward"},
		{"up to date", func(r *domain.Repository) { r.Upstream.Value.Behind = 0 }, "",
			"up to date", "already up to date"},
		{"upstream commit unknown", func(r *domain.Repository) { r.Upstream.Value.CommitID = "" }, "",
			"upstream unknown", "the commit of origin/main is unknown; fetch again"},
		{"fetch running", func(*domain.Repository) {}, "a fetch",
			"store busy", "a fetch is active for this repository; update again when it is done"},
		{"update running", func(*domain.Repository) {}, "an update",
			"store busy", "an update is active for this repository; update again when it is done"},
		{"interactive session", func(*domain.Repository) {}, "an interactive session",
			"store busy", "an interactive session is active for this repository; update again when it is done"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := behindRepo()
			tc.mutate(&r)
			v := Eligibility(r, tc.activity)
			if v.Label() != tc.label || v.Text() != tc.text {
				t.Fatalf("got %q / %q, want %q / %q", v.Label(), v.Text(), tc.label, tc.text)
			}
			checkLabel(t, v.Label())
			if v.Eligible() != (tc.label == "") || v.UpToDate() != (tc.name == "up to date") {
				t.Fatalf("eligible=%v upToDate=%v", v.Eligible(), v.UpToDate())
			}
		})
	}
}

// checkLabel fails if label is longer than the rows of the update leave
// room for.
func checkLabel(t *testing.T, label string) {
	t.Helper()
	if n := utf8.RuneCountInString(label); n > MaxLabelWidth {
		t.Errorf("label %q has %d characters, at most %d fit", label, n, MaxLabelWidth)
	}
}

// skipLabel returns the label of a skipped job, or "" without one.
func skipLabel(err error) string {
	var skip *SkipError
	if !errors.As(err, &skip) {
		return ""
	}
	return skip.Reason.Label
}

// vocabulary returns every label of the vocabulary and every operation in
// progress, which is its own label.
func vocabulary() []string {
	all := slices.Clone(labels)
	for _, op := range []domain.OperationInProgress{domain.Merging, domain.Rebasing, domain.CherryPicking,
		domain.Reverting, domain.Bisecting} {
		all = append(all, op.String())
	}
	return all
}

// checkVocabulary fails if label is not a label of the vocabulary, which
// TestLabelsFitTheLimit checks against the limit.
func checkVocabulary(t *testing.T, label string) {
	t.Helper()
	if !slices.Contains(vocabulary(), label) {
		t.Errorf("label %q is not in the vocabulary", label)
	}
}

func TestLabelsFitTheLimit(t *testing.T) {
	for _, l := range vocabulary() {
		if l == "" {
			t.Error("empty label")
		}
		checkLabel(t, l)
	}
}

// fakeGit is called concurrently by scheduler workers.
type fakeGit struct {
	git.Interface
	mu         sync.Mutex
	inspection domain.Inspection
	merged     int
	target     string
	cleanup    git.BranchCleanup
	rechecks   []git.Recheck
	deleted    []string
	deleteErr  error
	// tips are returned by ReadBranchTip one after another; the last one
	// repeats. ffErr fails FastForwardBranch, which records its calls in ff.
	tips  []git.BranchTip
	ffErr error
	ff    []string
	// switched records the calls of SwitchBranch, which switchErr fails.
	switched  []string
	switchErr error
}

func (f *fakeGit) ReadBranchTip(context.Context, domain.Location, string, string) (git.BranchTip, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	tip := f.tips[0]
	if len(f.tips) > 1 {
		f.tips = f.tips[1:]
	}
	return tip, nil
}

func (f *fakeGit) FastForwardBranch(_ context.Context, _ domain.Location, name, from, to string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ff = append(f.ff, name+":"+from+".."+to)
	return f.ffErr
}

func (f *fakeGit) ReadBranchCleanup(_ context.Context, _ domain.Location, _ string, recheck *git.Recheck) (git.BranchCleanup, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if recheck != nil {
		f.rechecks = append(f.rechecks, *recheck)
	}
	return f.cleanup, nil
}

func (f *fakeGit) DeleteBranchRef(_ context.Context, _ domain.Location, name, commit string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, name+"@"+commit)
	return nil
}

func (f *fakeGit) SwitchBranch(_ context.Context, _ domain.Location, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.switchErr != nil {
		return f.switchErr
	}
	f.switched = append(f.switched, name)
	return nil
}

func (f *fakeGit) DeleteBranch(_ context.Context, _ domain.Location, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, name)
	return nil
}

func (f *fakeGit) Inspect(context.Context, domain.Location, git.InspectOptions) (domain.Inspection, error) {
	return f.inspection, nil
}

func (f *fakeGit) MergeFastForwardOnly(_ context.Context, _ domain.Location, target string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.merged++
	f.target = target
	return nil
}

func (f *fakeGit) RecentCommits(context.Context, domain.Location, string, int) ([]domain.CommitSummary, error) {
	return nil, nil
}

func (f *fakeGit) CommitDetails(context.Context, domain.Location, string) (domain.CommitDetails, error) {
	return domain.CommitDetails{}, nil
}

func (f *fakeGit) IncomingCommits(context.Context, domain.Location, string, string, int) ([]domain.CommitSummary, error) {
	return nil, nil
}

func (f *fakeGit) OutgoingCommits(context.Context, domain.Location, string, string, int) ([]domain.CommitSummary, error) {
	return nil, nil
}

func (f *fakeGit) UnpublishedCommits(context.Context, domain.Location, string, int) ([]domain.CommitSummary, int, error) {
	return nil, 0, nil
}

// TestDetailJobsDoNotWaitForInspections checks that the reads for the
// selected repository run while inspections fill their pool, as they do
// after the start or a refresh of many repositories.
func TestDetailJobsDoNotWaitForInspections(t *testing.T) {
	cfg := config.Default()
	cfg.Git.InspectionParallelism = 1
	a := New("", cfg, git.New("git"))
	t.Cleanup(a.Close)
	t.Cleanup(a.Scheduler.Events.Close)
	release := make(chan struct{})
	defer close(release)
	a.Scheduler.Submit([]jobs.Job{{Kind: jobs.KindInspect, Run: func(ctx context.Context) (any, error) {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil, nil
	}}})
	deadline := time.Now().Add(30 * time.Second)
	for running := false; !running; {
		for _, e := range tu.Next(t, deadline, "the running inspection", a.Scheduler.Events.Next) {
			running = running || e.Result.Status == domain.StatusRunning
		}
	}

	r, f := behindRepo(), &fakeGit{}
	rng := IncomingRange{Head: "abc", Upstream: "up1", Behind: 2}
	for name, job := range map[string]jobs.Job{
		"history":  HistoryJob(f, r, 3, time.Second),
		"incoming": IncomingJob(f, r, rng, 3, time.Second),
		"outgoing": OutgoingJob(f, r, OutgoingRange{Head: "abc", Upstream: "up1", Ahead: 1}, 3, time.Second),
		"cleanup":  CleanupReadJob(f, r, time.Second),
	} {
		id := a.Scheduler.Submit([]jobs.Job{job})
		deadline := time.After(2 * time.Second)
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				evs := a.Scheduler.Events.Next()
				if evs == nil {
					return
				}
				for _, e := range evs {
					if e.BatchID == id && e.Result.Status.Final() {
						return
					}
				}
			}
		}()
		select {
		case <-done:
		case <-deadline:
			t.Fatalf("the %s job waits for the inspections", name)
		}
	}
}

func runJobs(t *testing.T, js []jobs.Job) []jobs.Event {
	t.Helper()
	s := jobs.NewScheduler(map[jobs.Kind]int{jobs.KindFetch: 2, jobs.KindUpdate: 2})
	s.Submit(js)
	var final []jobs.Event
	deadline := time.Now().Add(30 * time.Second)
	for len(final) < len(js) {
		for _, e := range tu.Next(t, deadline, "the jobs", s.Events.Next) {
			if e.Result.Status.Final() {
				final = append(final, e)
			}
		}
	}
	return final
}

// jobsOf creates the job of each candidate in the store of r with job, in
// their order.
func jobsOf[C any](job func(git.Interface, []domain.RepositoryID, C, time.Duration) jobs.Job,
	client git.Interface, r domain.Repository, cs []C, timeout time.Duration) []jobs.Job {
	members := storeMembers([]domain.Repository{r}, r)
	var out []jobs.Job
	for _, c := range cs {
		out = append(out, job(client, members, c, timeout))
	}
	return out
}

func TestUpdateJobRechecksBeforeMerge(t *testing.T) {
	r := behindRepo()
	f := &fakeGit{inspection: domain.Inspection{
		Head: r.Head, Operation: r.Operation, Upstream: r.Upstream,
		Worktree: domain.KnownValue(domain.WorktreeState{Modified: 1}),
	}}
	ev := runJobs(t, jobsOf(updateJob, f, r, []UpdateCandidate{{Repository: r}}, time.Second))
	if ev[0].Result.Status != domain.StatusSkipped || f.merged != 0 || skipLabel(ev[0].Result.Error) != "local changes" ||
		ev[0].Result.Error.Error() != "local changes to tracked files: 1 modified; commit or stash them first" {
		t.Fatalf("changed repository must be skipped: %+v merged=%d", ev[0].Result, f.merged)
	}

	f.inspection.Worktree = r.Worktree
	ev = runJobs(t, jobsOf(updateJob, f, r, []UpdateCandidate{{Repository: r}}, time.Second))
	if ev[0].Result.Status != domain.StatusSucceeded || f.merged != 1 || f.target != "up1" {
		t.Fatalf("eligible repository must be merged to the previewed upstream commit: %+v merged=%d target=%q", ev[0].Result, f.merged, f.target)
	}
}

func TestUpdateJobSkipsStateChangedSincePlanning(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(in *domain.Inspection)
		want   string
	}{
		{"upstream moved", func(in *domain.Inspection) { in.Upstream.Value.CommitID, in.Upstream.Value.Behind = "up2", 3 }, "upstream moved"},
		{"upstream rewritten with the same distance", func(in *domain.Inspection) { in.Upstream.Value.CommitID = "up2" }, "upstream moved"},
		{"branch switched", func(in *domain.Inspection) { in.Head.Value.Branch = "release" }, "branch changed"},
		{"HEAD moved", func(in *domain.Inspection) { in.Head.Value.CommitID = "def" }, "HEAD moved"},
		{"upstream changed", func(in *domain.Inspection) { in.Upstream.Value.Ref = "fork/main" }, "upstream changed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := behindRepo()
			f := &fakeGit{inspection: domain.Inspection{Head: r.Head, Operation: r.Operation, Upstream: r.Upstream, Worktree: r.Worktree}}
			tc.mutate(&f.inspection)
			ev := runJobs(t, jobsOf(updateJob, f, r, []UpdateCandidate{{Repository: r}}, time.Second))
			if ev[0].Result.Status != domain.StatusSkipped || f.merged != 0 || skipLabel(ev[0].Result.Error) != tc.want ||
				!strings.HasPrefix(ev[0].Result.Error.Error(), tc.want+" since the update was planned; update again") {
				t.Fatalf("%+v merged=%d", ev[0].Result, f.merged)
			}
		})
	}
}

func TestFetchJobsDeduplicateStores(t *testing.T) {
	all := []domain.Repository{
		{ID: "main", StoreID: "s1", Availability: domain.Available, Location: domain.Location{WorktreeRoot: "/main"}},
		{ID: "wt", StoreID: "s1", Availability: domain.Available, Location: domain.Location{WorktreeRoot: "/wt"}},
		{ID: "other", StoreID: "s2", Availability: domain.Available, Location: domain.Location{WorktreeRoot: "/other"}},
		{ID: "missing", Availability: domain.Missing},
	}
	a := New("", config.Default(), git.New("git"))
	t.Cleanup(a.Close)
	o, submitted := capturingOperations(a)
	if n, ok := o.Fetch(all, []domain.Repository{all[1], all[0], all[2], all[3]}); !ok {
		t.Fatal(n.Text)
	}
	js := *submitted
	if len(js) != 2 || js[0].RepositoryID != "wt" || js[1].RepositoryID != "other" {
		t.Fatalf("jobs = %+v, want one per store, for its first target", js)
	}
	if !slices.Equal(js[0].Repositories, []domain.RepositoryID{"main", "wt"}) || !js[0].Mutating {
		t.Fatalf("job must cover every worktree of the store: %+v", js[0].Repositories)
	}
}

func TestRefreshStoreFetchTimes(t *testing.T) {
	old, recent := time.Unix(100, 0), time.Unix(200, 0)
	repos := []domain.Repository{
		{StoreID: "s", Inspection: domain.Inspection{FetchHead: domain.KnownValue(&old)}},
		{StoreID: "s", Inspection: domain.Inspection{FetchHead: domain.KnownValue(&recent)}},
		{StoreID: "t", Inspection: domain.Inspection{FetchHead: domain.KnownValue[*time.Time](nil)}},
		{StoreID: "u"},
	}
	RefreshStoreFetchTimes(repos)
	if !repos[0].LastFetch.Value.Equal(recent) || !repos[1].LastFetch.Value.Equal(recent) {
		t.Fatal("newest FETCH_HEAD of the store must win")
	}
	if !repos[2].LastFetch.Valid || repos[2].LastFetch.Value != nil {
		t.Fatal("never fetched")
	}
	if repos[3].LastFetch.Valid {
		t.Fatal("unknown must stay unknown")
	}
}

// TestRefreshStoreFetchTimesWithAnUnknownTime checks that a fetch time that
// could not be read leaves "never fetched" unknown, since it may hold a
// fetch, while a known time is kept as the newest that is known (ADR 0080).
func TestRefreshStoreFetchTimesWithAnUnknownTime(t *testing.T) {
	at := time.Unix(100, 0)
	repos := []domain.Repository{
		{StoreID: "never", Inspection: domain.Inspection{FetchHead: domain.KnownValue[*time.Time](nil)}},
		{StoreID: "never"},
		{StoreID: "fetched", Inspection: domain.Inspection{FetchHead: domain.KnownValue(&at)}},
		{StoreID: "fetched"},
	}
	RefreshStoreFetchTimes(repos)
	if repos[0].LastFetch.Valid || repos[1].LastFetch.Valid {
		t.Errorf("never fetched with an unknown time: %+v %+v; want unknown", repos[0].LastFetch, repos[1].LastFetch)
	}
	for _, r := range repos[2:] {
		if !r.LastFetch.Valid || r.LastFetch.Value == nil || !r.LastFetch.Value.Equal(at) {
			t.Errorf("fetched with an unknown time: %+v; want %v", r.LastFetch, at)
		}
	}
}

// TestRefreshStoreFetchTimesTellsAnIncompleteFetch checks that the newest
// fetch of a store decides whether the last one was incomplete.
func TestRefreshStoreFetchTimesTellsAnIncompleteFetch(t *testing.T) {
	old, recent := time.Unix(100, 0), time.Unix(200, 0)
	entry := func(store domain.StoreID, at time.Time, empty bool) domain.Repository {
		return domain.Repository{StoreID: store, Inspection: domain.Inspection{FetchHead: domain.KnownValue(&at), FetchHeadEmpty: empty}}
	}
	repos := []domain.Repository{entry("failed later", old, false), entry("failed later", recent, true),
		entry("failed earlier", old, true), entry("failed earlier", recent, false)}
	for range 2 { // a later refresh must be able to clear it
		RefreshStoreFetchTimes(repos)
	}
	for i, want := range []bool{true, true, false, false} {
		if repos[i].LastFetchEmpty != want {
			t.Errorf("entry %d of %q: empty = %v, want %v", i, repos[i].StoreID, !want, want)
		}
	}
}

func TestStateTokens(t *testing.T) {
	up := func(u domain.UpstreamState) *domain.Repository {
		return &domain.Repository{Availability: domain.Available, Inspection: domain.Inspection{
			Head:     domain.KnownValue(domain.HeadState{Branch: "main", CommitID: "c1"}),
			Upstream: domain.KnownValue(u), Worktree: domain.KnownValue(domain.WorktreeState{})}}
	}
	// fetched returns a repository fetched at t (nil: never), with or
	// without a remote.
	fetched := func(t *time.Time, remote bool) *domain.Repository {
		r := &domain.Repository{Availability: domain.Available, LastFetch: domain.KnownValue(t)}
		r.Remotes = domain.KnownValue([]domain.Remote{})
		if remote {
			r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@a:b.git"}})
		}
		return r
	}
	stale, recent := time.Now().Add(-8*24*time.Hour), time.Now().Add(-time.Hour)
	cases := []struct {
		token string
		match *domain.Repository
		miss  *domain.Repository
	}{
		{"is:clean", up(domain.UpstreamState{}), &domain.Repository{Inspection: domain.Inspection{Worktree: domain.KnownValue(domain.WorktreeState{Untracked: 1})}}},
		{"is:ahead", up(domain.UpstreamState{Configured: true, Ahead: 1}), up(domain.UpstreamState{Configured: true, Behind: 1})},
		{"is:diverged", up(domain.UpstreamState{Configured: true, Ahead: 1, Behind: 1}), up(domain.UpstreamState{Configured: true, Ahead: 1})},
		{"is:noupstream", up(domain.UpstreamState{Configured: true, Gone: true}), up(domain.UpstreamState{Configured: true})},
		{"is:error", &domain.Repository{Inspected: domain.InspectionInfo{Err: errors.New("x")}}, up(domain.UpstreamState{})},
		{"is:mismatch", &domain.Repository{ExpectedRemote: &domain.ExpectedRemote{URL: "a"},
			Inspection: domain.Inspection{Remotes: domain.KnownValue([]domain.Remote{{Name: "origin", URL: "b"}})}}, up(domain.UpstreamState{})},
		{"is:stashed", &domain.Repository{Inspection: domain.Inspection{Stashes: domain.KnownValue(1)}},
			&domain.Repository{Inspection: domain.Inspection{Stashes: domain.KnownValue(0)}}},
		{"is:stale", fetched(nil, true), fetched(nil, false)},
		{"is:stale", fetched(&stale, true), fetched(&recent, true)},
		{"is:noremote", fetched(nil, false), fetched(nil, true)},
		{"is:noremote", nil, &domain.Repository{Availability: domain.Available}},
		{"is:unknown-token", nil, up(domain.UpstreamState{})},
	}
	for _, tc := range cases {
		f := Filter{Text: tc.token}
		if tc.match != nil && !f.Matches(tc.match, false) {
			t.Errorf("%s must match", tc.token)
		}
		if f.Matches(tc.miss, false) {
			t.Errorf("%s must not match", tc.token)
		}
	}
	if (Filter{Text: "is:behind"}).Matches(&domain.Repository{}, false) {
		t.Error("unknown state must not match a state token")
	}
}

// healthyRepo returns a completely inspected repository whose health is ok,
// changed by mutate unless it is nil.
func healthyRepo(mutate func(r *domain.Repository)) *domain.Repository {
	r := behindRepo()
	r.Worktree.Value, r.Upstream.Value.Behind = domain.WorktreeState{UntrackedChecked: true}, 0
	if mutate != nil {
		mutate(&r)
	}
	return &r
}

func matchesToken(tok string, r *domain.Repository) bool {
	return Filter{Text: tok}.Matches(r, false)
}

func TestConflictState(t *testing.T) {
	conflict := healthyRepo(func(r *domain.Repository) { r.Worktree.Value.Conflicts = 1 })
	if !matchesToken("is:conflict", conflict) {
		t.Error("is:conflict must match a conflict")
	}
	if !matchesToken("is:dirty", conflict) {
		t.Error("is:dirty must still match a conflict")
	}
	if matchesToken("is:conflict", healthyRepo(func(r *domain.Repository) { r.Worktree.Value.Modified = 1 })) {
		t.Error("is:conflict must not match a changed file without a conflict")
	}
}

func TestOperationState(t *testing.T) {
	for _, op := range []domain.OperationInProgress{domain.Merging, domain.Rebasing, domain.CherryPicking, domain.Reverting, domain.Bisecting} {
		if !matchesToken("is:operation", healthyRepo(func(r *domain.Repository) { r.Operation = domain.KnownValue(op) })) {
			t.Errorf("is:operation must match %s", op)
		}
	}
	if matchesToken("is:operation", healthyRepo(nil)) {
		t.Error("is:operation must not match without an operation in progress")
	}
}

func TestDetachedState(t *testing.T) {
	detached := healthyRepo(func(r *domain.Repository) {
		r.Head = domain.KnownValue(domain.HeadState{CommitID: "c1", Detached: true})
		r.Upstream = domain.KnownValue(domain.UpstreamState{})
	})
	if !matchesToken("is:detached", detached) {
		t.Error("is:detached must match a detached HEAD")
	}
	if matchesToken("is:noupstream", detached) {
		t.Error("is:noupstream must not match a detached HEAD, which has no branch")
	}
	if matchesToken("is:detached", healthyRepo(nil)) {
		t.Error("is:detached must not match a checked-out branch")
	}
	if matchesToken("is:detached", healthyRepo(func(r *domain.Repository) {
		r.Head = domain.KnownValue(domain.HeadState{Branch: "main", Unborn: true})
	})) {
		t.Error("is:detached must not match an unborn HEAD")
	}
}

// withOrigin gives r a known remote.
func withOrigin(r *domain.Repository) {
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@a:b.git"}})
}

// TestUnpublishedIncludesTheCheckedOutBranch checks that is:unpublished
// matches work that exists only locally on any branch, the checked-out one
// included, by one rule: no upstream, a gone upstream, or commits ahead.
func TestUnpublishedIncludesTheCheckedOutBranch(t *testing.T) {
	noUpstream := func(r *domain.Repository) { r.Upstream = domain.KnownValue(domain.UpstreamState{}) }
	for _, c := range []struct {
		name   string
		mutate func(r *domain.Repository)
		want   bool
	}{
		{"no upstream", func(r *domain.Repository) { withOrigin(r); noUpstream(r) }, true},
		{"gone upstream", func(r *domain.Repository) { withOrigin(r); r.Upstream.Value.Gone = true }, true},
		{"ahead", func(r *domain.Repository) { withOrigin(r); r.Upstream.Value.Ahead = 1 }, true},
		{"another branch", func(r *domain.Repository) {
			withOrigin(r)
			r.Branches = domain.KnownValue([]domain.BranchState{{Name: "spike"}})
		}, true},
		{"up to date", withOrigin, false},
		{"no upstream without a remote", func(r *domain.Repository) {
			r.Remotes = domain.KnownValue([]domain.Remote{})
			noUpstream(r)
		}, false},
		{"unborn", func(r *domain.Repository) {
			withOrigin(r)
			noUpstream(r)
			r.Head = domain.KnownValue(domain.HeadState{Branch: "main", Unborn: true})
		}, false},
		{"detached", func(r *domain.Repository) {
			withOrigin(r)
			noUpstream(r)
			r.Head = domain.KnownValue(domain.HeadState{CommitID: "c1", Detached: true})
		}, false},
		{"unknown HEAD", func(r *domain.Repository) {
			withOrigin(r)
			noUpstream(r)
			r.Head = domain.Known[domain.HeadState]{}
		}, false},
		{"unknown upstream", func(r *domain.Repository) {
			withOrigin(r)
			r.Upstream = domain.Known[domain.UpstreamState]{Value: domain.UpstreamState{Ahead: 1, Configured: true}}
		}, false},
	} {
		if got := matchesToken("is:unpublished", healthyRepo(c.mutate)); got != c.want {
			t.Errorf("%s: is:unpublished = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestUnpublishedOf checks when the detail panel lists the commits that no
// remote has: for a checked-out branch without an existing upstream in a
// repository with a remote, from its HEAD; for no other state, and as
// unknown, never as none, when a state it depends on is unknown.
func TestUnpublishedOf(t *testing.T) {
	noUpstream := func(r *domain.Repository) { r.Upstream = domain.KnownValue(domain.UpstreamState{}) }
	for _, c := range []struct {
		name   string
		mutate func(r *domain.Repository)
		head   string
		ok     bool
	}{
		{"no upstream", func(r *domain.Repository) { withOrigin(r); noUpstream(r) }, "abc", true},
		{"gone upstream", func(r *domain.Repository) { withOrigin(r); r.Upstream.Value.Gone = true }, "abc", true},

		{"existing upstream", func(r *domain.Repository) { withOrigin(r); r.Upstream.Value.Ahead = 1 }, "", true},
		{"no remote", func(r *domain.Repository) {
			r.Remotes = domain.KnownValue([]domain.Remote{})
			noUpstream(r)
		}, "", true},
		{"gone upstream without a remote", func(r *domain.Repository) {
			r.Remotes = domain.KnownValue([]domain.Remote{})
			r.Upstream.Value.Gone = true
		}, "", true},
		{"detached", func(r *domain.Repository) {
			withOrigin(r)
			noUpstream(r)
			r.Head = domain.KnownValue(domain.HeadState{CommitID: "c1", Detached: true})
		}, "", true},
		{"unborn", func(r *domain.Repository) {
			withOrigin(r)
			noUpstream(r)
			r.Head = domain.KnownValue(domain.HeadState{Branch: "main", Unborn: true})
		}, "", true},

		{"unknown HEAD", func(r *domain.Repository) {
			withOrigin(r)
			noUpstream(r)
			r.Head = domain.Known[domain.HeadState]{}
		}, "", false},
		{"unknown upstream", func(r *domain.Repository) {
			withOrigin(r)
			r.Upstream = domain.Known[domain.UpstreamState]{}
		}, "", false},
		{"unknown remotes", func(r *domain.Repository) { noUpstream(r) }, "", false},
		{"unknown commit of HEAD", func(r *domain.Repository) {
			withOrigin(r)
			noUpstream(r)
			r.Head.Value.CommitID = ""
		}, "", false},
		{"unavailable entry", func(r *domain.Repository) {
			withOrigin(r)
			noUpstream(r)
			r.Availability = domain.Missing
		}, "", false},
	} {
		head, ok := UnpublishedOf(healthyRepo(c.mutate))
		if head != c.head || ok != c.ok {
			t.Errorf("%s: UnpublishedOf = %q, %v; want %q, %v", c.name, head, ok, c.head, c.ok)
		}
	}
}

// TestNoUpstreamNeedsABranch checks that is:noupstream matches a branch
// without a usable upstream, but no detached HEAD, which has no branch.
func TestNoUpstreamNeedsABranch(t *testing.T) {
	for _, c := range []struct {
		name string
		head domain.Known[domain.HeadState]
		up   domain.UpstreamState
		want bool
	}{
		{"no upstream", domain.KnownValue(domain.HeadState{Branch: "main", CommitID: "c1"}), domain.UpstreamState{}, true},
		{"gone", domain.KnownValue(domain.HeadState{Branch: "main", CommitID: "c1"}), domain.UpstreamState{Configured: true, Gone: true}, true},
		{"unborn", domain.KnownValue(domain.HeadState{Branch: "main", Unborn: true}), domain.UpstreamState{}, true},
		{"detached", domain.KnownValue(domain.HeadState{CommitID: "c1", Detached: true}), domain.UpstreamState{}, false},
		{"unknown HEAD", domain.Known[domain.HeadState]{}, domain.UpstreamState{}, false},
	} {
		r := healthyRepo(func(r *domain.Repository) { r.Head, r.Upstream = c.head, domain.KnownValue(c.up) })
		if got := matchesToken("is:noupstream", r); got != c.want {
			t.Errorf("%s: is:noupstream = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestUnknownState(t *testing.T) {
	for name, mutate := range map[string]func(r *domain.Repository){
		"not inspected yet": func(r *domain.Repository) { r.Inspected, r.Inspection = domain.InspectionInfo{}, domain.Inspection{} },
		"failed inspection": func(r *domain.Repository) { r.Inspected.Err = errors.New("x") },
		"unavailable entry": func(r *domain.Repository) { r.Availability = domain.Missing },
		"unknown operation": func(r *domain.Repository) { r.Operation = domain.Known[domain.OperationInProgress]{} },
		"unknown worktree":  func(r *domain.Repository) { r.Worktree = domain.Known[domain.WorktreeState]{} },
	} {
		r := healthyRepo(mutate)
		if !matchesToken("is:unknown", r) {
			t.Errorf("%s: is:unknown must match", name)
		}
		if known(r) {
			t.Errorf("%s: is:unknown and Known must agree", name)
		}
	}
	if matchesToken("is:unknown", healthyRepo(nil)) {
		t.Error("is:unknown must not match a completely inspected repository")
	}
}

// TestUnreadableStateMatchesNoOtherState checks that values that are not
// known count neither as a conflict, an operation, or a detached HEAD, even
// if a stale value is still stored (ADR 0006).
func TestUnreadableStateMatchesNoOtherState(t *testing.T) {
	r := healthyRepo(func(r *domain.Repository) {
		r.Worktree = domain.Known[domain.WorktreeState]{Value: domain.WorktreeState{Conflicts: 1}}
		r.Operation = domain.Known[domain.OperationInProgress]{Value: domain.Merging}
		r.Head = domain.Known[domain.HeadState]{Value: domain.HeadState{Detached: true}}
	})
	for _, tok := range []string{"is:conflict", "is:operation", "is:detached"} {
		if matchesToken(tok, r) {
			t.Errorf("%s must not match an unknown value", tok)
		}
	}
}

// TestEveryUnhealthyStateCanBeSelected checks that filters select each state
// behind the health column: a token matches it, but not a healthy
// repository. A new cause in healthOf needs a case here.
func TestEveryUnhealthyStateCanBeSelected(t *testing.T) {
	now := time.Now()
	old := now.Add(-2 * domain.StaleFetchAge)
	origin := domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@a:b.git"}})
	failed := &domain.OperationResult{Operation: domain.OperationFetch, Status: domain.StatusFailed}
	if h := healthOf(healthyRepo(nil), nil, now); h != HealthOK {
		t.Fatalf("health of the unchanged repository = %s, want ok", h)
	}
	for _, tc := range []struct {
		token  string
		want   Health
		last   *domain.OperationResult
		mutate func(r *domain.Repository)
	}{
		{"is:unavailable", HealthError, nil, func(r *domain.Repository) { r.Availability = domain.Missing }},
		{"is:error", HealthError, nil, func(r *domain.Repository) { r.EntryError = errors.New("x") }},
		{"is:error", HealthError, nil, func(r *domain.Repository) { r.Inspected.Err = errors.New("x") }},
		{"is:error", HealthError, failed, func(*domain.Repository) {}},
		{"is:unknown", HealthUnknown, nil, func(r *domain.Repository) { r.Inspected = domain.InspectionInfo{} }},
		{"is:unknown", HealthUnknown, nil, func(r *domain.Repository) { r.Upstream = domain.Known[domain.UpstreamState]{} }},
		{"is:conflict", HealthCritical, nil, func(r *domain.Repository) { r.Worktree.Value.Conflicts = 1 }},
		{"is:operation", HealthCritical, nil, func(r *domain.Repository) { r.Operation = domain.KnownValue(domain.Bisecting) }},
		{"is:diverged", HealthCritical, nil, func(r *domain.Repository) { r.Upstream.Value.Ahead, r.Upstream.Value.Behind = 1, 1 }},
		{"is:dirty", HealthDirty, nil, func(r *domain.Repository) { r.Worktree.Value.Modified = 1 }},
		{"is:behind", HealthBehind, nil, func(r *domain.Repository) { r.Upstream.Value.Behind = 1 }},
		{"is:ahead", HealthAhead, nil, func(r *domain.Repository) { r.Upstream.Value.Ahead = 1 }},
		{"is:branches", HealthAttention, nil, func(r *domain.Repository) {
			r.Branches = domain.KnownValue([]domain.BranchState{{Name: "x"}})
		}},
		{"is:mismatch", HealthAttention, nil, func(r *domain.Repository) {
			r.Remotes, r.ExpectedRemote = origin, &domain.ExpectedRemote{URL: "other"}
		}},
		{"is:detached", HealthAttention, nil, func(r *domain.Repository) {
			r.Head = domain.KnownValue(domain.HeadState{CommitID: "c1", Detached: true})
		}},
		{"is:noupstream", HealthAttention, nil, func(r *domain.Repository) { r.Upstream.Value.Gone = true }},
		{"is:noupstream", HealthAttention, nil, func(r *domain.Repository) {
			r.Remotes, r.Upstream.Value = origin, domain.UpstreamState{}
		}},
		{"is:stashed", HealthAttention, nil, func(r *domain.Repository) { r.Stashes = domain.KnownValue(1) }},
		{"is:stale", HealthAttention, nil, func(r *domain.Repository) {
			r.Remotes, r.LastFetch = origin, domain.KnownValue(&old)
		}},
	} {
		r := healthyRepo(tc.mutate)
		if h := healthOf(r, tc.last, now); h != tc.want {
			t.Errorf("%s: health = %s, want %s", tc.token, h, tc.want)
		}
		f := Filter{Text: tc.token, Now: now, LastResult: tc.last}
		if !f.Matches(r, false) {
			t.Errorf("%s must match a repository with health %s", tc.token, tc.want)
		}
		f.LastResult = nil
		if f.Matches(healthyRepo(nil), false) {
			t.Errorf("%s must not match a healthy repository", tc.token)
		}
	}
}

// TestEveryStateTellsRepositoriesApart checks that the predicate of every
// state matches a repository in that state and not one outside it. A state
// without an example fails, so a new state cannot be valid for the filter
// and for --fail-on without a predicate that is checked here.
func TestEveryStateTellsRepositoriesApart(t *testing.T) {
	now := time.Now()
	old := now.Add(-2 * domain.StaleFetchAge)
	origin := domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@a:b.git"}})
	healthy := func(*domain.Repository) {}
	type example struct {
		in, out func(r *domain.Repository) // changes of a healthy repository
		marked  bool
	}
	examples := map[string]example{
		"is:dirty":       {in: func(r *domain.Repository) { r.Worktree.Value.Modified = 1 }, out: healthy},
		"is:clean":       {in: healthy, out: func(r *domain.Repository) { r.Worktree.Value.Modified = 1 }},
		"is:behind":      {in: func(r *domain.Repository) { r.Upstream.Value.Behind = 1 }, out: healthy},
		"is:ahead":       {in: func(r *domain.Repository) { r.Upstream.Value.Ahead = 1 }, out: healthy},
		"is:diverged":    {in: func(r *domain.Repository) { r.Upstream.Value.Ahead, r.Upstream.Value.Behind = 1, 1 }, out: healthy},
		"is:noupstream":  {in: func(r *domain.Repository) { r.Upstream.Value.Gone = true }, out: healthy},
		"is:noremote":    {in: func(r *domain.Repository) { r.Remotes = domain.KnownValue([]domain.Remote{}) }, out: healthy},
		"is:error":       {in: func(r *domain.Repository) { r.EntryError = errors.New("x") }, out: healthy},
		"is:unavailable": {in: func(r *domain.Repository) { r.Availability = domain.Missing }, out: healthy},
		"is:mismatch": {in: func(r *domain.Repository) {
			r.Remotes, r.ExpectedRemote = origin, &domain.ExpectedRemote{URL: "other"}
		}, out: healthy},
		"is:marked": {in: healthy, out: healthy, marked: true},
		"is:branches": {in: func(r *domain.Repository) {
			r.Branches = domain.KnownValue([]domain.BranchState{{Name: "x"}})
		}, out: healthy},
		"is:unpublished": {in: func(r *domain.Repository) { r.Upstream.Value.Ahead = 1 }, out: healthy},
		"is:stashed":     {in: func(r *domain.Repository) { r.Stashes = domain.KnownValue(1) }, out: healthy},
		"is:stale": {in: func(r *domain.Repository) {
			r.Remotes, r.LastFetch = origin, domain.KnownValue(&old)
		}, out: healthy},
		"is:conflict":  {in: func(r *domain.Repository) { r.Worktree.Value.Conflicts = 1 }, out: healthy},
		"is:operation": {in: func(r *domain.Repository) { r.Operation = domain.KnownValue(domain.Bisecting) }, out: healthy},
		"is:detached": {in: func(r *domain.Repository) {
			r.Head = domain.KnownValue(domain.HeadState{CommitID: "c1", Detached: true})
		}, out: healthy},
		"is:unknown": {in: func(r *domain.Repository) { r.Inspected = domain.InspectionInfo{} }, out: healthy},
	}
	for _, tok := range StateKeywords {
		ex, ok := examples[tok]
		if !ok {
			t.Errorf("%s has no example; add one that its predicate tells apart", tok)
			continue
		}
		delete(examples, tok)
		f := Filter{Text: tok, Now: now}
		if !f.Matches(healthyRepo(ex.in), ex.marked) {
			t.Errorf("%s must match a repository in that state", tok)
		}
		if f.Matches(healthyRepo(ex.out), false) {
			t.Errorf("%s must not match a repository outside that state", tok)
		}
	}
	for tok := range examples {
		t.Errorf("%s has an example but is no state", tok)
	}
}

// TestStatusStatesAreTheFilterStatesWithoutMarks checks that a status check
// tests the states of the filter in their order, except marks, which only
// the interactive view has.
func TestStatusStatesAreTheFilterStatesWithoutMarks(t *testing.T) {
	var want []string
	for _, k := range StateKeywords {
		if k != "is:marked" {
			want = append(want, strings.TrimPrefix(k, "is:"))
		}
	}
	if got := StatusStates(); !slices.Equal(got, want) || len(got) != len(StateKeywords)-1 {
		t.Fatalf("StatusStates = %v, want %v", got, want)
	}
	if err := ValidateStatusStates(StatusStates()); err != nil {
		t.Fatalf("every state must be valid for a status check: %v", err)
	}
	if err := ValidateStatusStates([]string{"marked"}); err == nil {
		t.Fatal("marked must not be valid for a status check")
	}
}

func TestErrorFilterIncludesFailedLastResult(t *testing.T) {
	r := &domain.Repository{}
	failed := domain.OperationResult{Status: domain.StatusFailed}
	if !(Filter{Text: "is:error", LastResult: &failed}).Matches(r, false) {
		t.Fatal("is:error must match a failed latest operation")
	}
	succeeded := domain.OperationResult{Status: domain.StatusSucceeded}
	if (Filter{Text: "is:error", LastResult: &succeeded}).Matches(r, false) {
		t.Fatal("is:error must not match a successful latest operation")
	}
}

// TestSelectReposMatchesFailedLastResult checks that the status command
// selects a repository whose fetch failed with is:error, like --fail-on
// error and the dashboard, also when its inspection succeeds again.
func TestSelectReposMatchesFailedLastResult(t *testing.T) {
	repos := []domain.Repository{{ID: "a"}, {ID: "b"}}
	last := func(id domain.RepositoryID) (domain.OperationResult, bool) {
		if id == "a" {
			return domain.OperationResult{Status: domain.StatusFailed}, true
		}
		return domain.OperationResult{}, false
	}
	sel := selectRepos(repos, Filter{Text: "is:error"}, last)
	if len(sel) != 1 || sel[0].ID != "a" {
		t.Fatalf("selected %v, want the repository with the failed fetch", sel)
	}
}

func TestValidateFilter(t *testing.T) {
	for _, text := range []string{"", "api is:dirty", "family:Work is:stale", "is:marked", "branch:feature/ is:dirty"} {
		if err := ValidateFilter(text, true); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
	for _, text := range []string{"is:dirt", "family:", "api family: is:dirty", "branch:", "api branch: is:dirty", "path:", "api path: is:dirty"} {
		if err := ValidateFilter(text, true); err == nil {
			t.Errorf("%q must be rejected", text)
		}
	}
	if err := ValidateFilter("is:marked", false); err == nil {
		t.Error("is:marked must be rejected without marks")
	}
}

func TestCheckFamiliesAcceptsAFamilyOfARepository(t *testing.T) {
	repos := []domain.Repository{
		{Family: "Work", Availability: domain.Available},
		{Family: "Archive", Availability: domain.Missing},
	}
	for _, text := range []string{"", "api is:dirty", "family:work", "FAMILY:Work", "family:archive is:unavailable"} {
		if err := checkFamilies(text, repos); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestCheckFamiliesRejectsAFamilyWithoutRepositories(t *testing.T) {
	repos := []domain.Repository{{Family: "My Work"}, {Family: "Other"}, {Family: "My Work"}}
	err := checkFamilies("is:dirty family:My Work", repos)
	if err == nil {
		t.Fatal("family:my must be rejected")
	}
	if want := `family:my: no repository in family "my"; use one of "My Work", "Other"`; err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
	if err := checkFamilies("family:work", nil); err == nil || err.Error() != `family:work: no repository in family "work"` {
		t.Errorf("without repositories: %v", err)
	}
}

// TestCheckFamiliesAgreesWithMatches checks that a family token passes the
// check exactly when the filter selects a repository, also for a name whose
// lowercase form folds differently, so that no accepted filter selects
// nothing.
func TestCheckFamiliesAgreesWithMatches(t *testing.T) {
	for _, family := range []domain.FamilyID{"Work", "İstanbul", "Ärger"} {
		repos := []domain.Repository{{Family: family}}
		text := "family:" + string(family)
		selects := (Filter{Text: text}).Matches(&repos[0], false)
		if accepted := checkFamilies(text, repos) == nil; accepted != selects {
			t.Errorf("%s: accepted=%v, selects=%v", text, accepted, selects)
		}
	}
}

// TestMayMatchNeverRejectsAMatch checks the pre-filter of the status
// command, which drops entries before they are inspected: it rejects an
// entry only if Matches rejects it in every state, and it rejects by the
// name, family, and path tokens alone.
func TestMayMatchNeverRejectsAMatch(t *testing.T) {
	inspections := []domain.Inspection{
		{},
		{Head: domain.KnownValue(domain.HeadState{Branch: "main", CommitID: "a"}),
			Worktree: domain.KnownValue(domain.WorktreeState{}), Stashes: domain.KnownValue(0)},
		{Head: domain.KnownValue(domain.HeadState{Branch: "feature/x", CommitID: "b"}),
			Worktree: domain.KnownValue(domain.WorktreeState{Modified: 1}), Stashes: domain.KnownValue(2),
			Upstream: domain.KnownValue(domain.UpstreamState{Configured: true, Ahead: 1, Behind: 1})},
	}
	var repos []*domain.Repository
	for _, e := range []struct{ name, family, path string }{
		{"api", "Work", "/w/work/api"},
		{"notes", "Personal", "/w/personal/notes"},
	} {
		for _, in := range inspections {
			repos = append(repos, &domain.Repository{Name: e.name, Family: domain.FamilyID(e.family),
				Path: e.path, Availability: domain.Available, Inspection: in})
		}
		repos = append(repos, &domain.Repository{Name: e.name, Family: domain.FamilyID(e.family), Path: e.path})
	}
	for _, text := range []string{
		"", "api", "family:work", "path:/personal/", "is:dirty", "is:unavailable", "branch:main",
		"is:dirty branch:feature", "family:work is:clean api", "family:personal is:stashed", "zzz",
	} {
		c := (Filter{Text: text}).Compile()
		for _, r := range repos {
			for _, marked := range []bool{false, true} {
				for _, failed := range []bool{false, true} {
					if c.Matches(r, marked, failed) && !c.mayMatch(r) {
						t.Errorf("%q: mayMatch rejects %s (%s), which matches", text, r.Name, r.Path)
					}
				}
			}
		}
	}

	for text, want := range map[string]string{
		"":                         "api notes",
		"is:dirty branch:x":        "api notes",
		"family:work":              "api",
		"API":                      "api",
		"path:/personal/":          "notes",
		"family:personal is:clean": "notes",
		"family:work notes":        "",
	} {
		c := (Filter{Text: text}).Compile()
		var got []string
		for _, r := range repos {
			if c.mayMatch(r) && !slices.Contains(got, r.Name) {
				got = append(got, r.Name)
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q: mayMatch accepts %q, want %q", text, got, want)
		}
	}
}

func TestFilterBranch(t *testing.T) {
	repo := func(name string, head domain.Known[domain.HeadState], modified int) *domain.Repository {
		return &domain.Repository{Name: name, Path: "/w/" + name, Availability: domain.Available,
			Inspection: domain.Inspection{
				Head:     head,
				Worktree: domain.KnownValue(domain.WorktreeState{Modified: modified})}}
	}
	repos := []*domain.Repository{
		repo("login", domain.KnownValue(domain.HeadState{Branch: "feature/login", CommitID: "a"}), 1),
		repo("upper", domain.KnownValue(domain.HeadState{Branch: "Feature/Upper", CommitID: "b"}), 0),
		repo("trunk", domain.KnownValue(domain.HeadState{Branch: "main", CommitID: "c"}), 0),
		repo("detached", domain.KnownValue(domain.HeadState{CommitID: "feature"}), 0),
		repo("unknown", domain.Known[domain.HeadState]{}, 0),
		repo("fresh", domain.KnownValue(domain.HeadState{Branch: "feature/new", Unborn: true}), 0),
	}
	for text, want := range map[string]string{
		"branch:feat":          "login upper fresh",
		"branch:FEATURE/":      "login upper fresh",
		"branch:feat is:dirty": "login",
		"branch:feat up":       "upper",
		"branch:main":          "trunk",
		"branch:release/":      "",
		"branch:":              "",
	} {
		var got []string
		for _, r := range repos {
			if (Filter{Text: text}).Matches(r, false) {
				got = append(got, r.Name)
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q: got %q, want %q", text, strings.Join(got, " "), want)
		}
	}
}

// TestFilterPath checks that plain tokens match only the name, and that
// path:<text> matches part of the path, ignoring case, with ~ for the home
// directory at the start of the path.
func TestFilterPath(t *testing.T) {
	t.Setenv("HOME", "/Home/U")
	repos := []*domain.Repository{
		{Name: "api", Path: "/Work/Projects/api"},
		{Name: "projects", Path: "/p/projects"},
		{Name: "web", Path: "/Home/U/Code/web"},
		{Name: "other", Path: "/Home/U2/x"},
		{Name: "backup", Path: "/mnt/Home/U/Code/old"},
	}
	checkFilters(t, repos, map[string]string{
		"api":               "api",
		"proj":              "projects",
		"work":              "",
		"path:work/":        "api",
		"path:PROJECTS":     "api projects",
		"path:work/ api":    "api",
		"path:~/code":       "web",
		"path:~":            "web",
		"path:/home/u/code": "web backup",
		"path:":             "",
	})
}

// TestFilterPathWithoutAHome checks that a home directory of / is no home
// directory, as in the detail panel, so that ~ matches nothing instead of
// every path.
func TestFilterPathWithoutAHome(t *testing.T) {
	t.Setenv("HOME", "/")
	repos := []*domain.Repository{{Name: "web", Path: "/work/web"}}
	checkFilters(t, repos, map[string]string{"path:~": "", "path:~/work": ""})
}

// TestFilterPathResolvesASymlinkedHome checks that ~ matches the canonical
// paths of the inventory when the home directory is a symbolic link.
func TestFilterPathResolvesASymlinkedHome(t *testing.T) {
	real := tu.Canonical(t, t.TempDir())
	link := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", link)
	repos := []*domain.Repository{{Name: "web", Path: filepath.Join(real, "code", "web")}}
	checkFilters(t, repos, map[string]string{"path:~/code": "web"})
}

// checkFilters checks which of repos each filter text selects.
func checkFilters(t *testing.T, repos []*domain.Repository, want map[string]string) {
	t.Helper()
	for text, w := range want {
		var got []string
		for _, r := range repos {
			if (Filter{Text: text}).Matches(r, false) {
				got = append(got, r.Name)
			}
		}
		if strings.Join(got, " ") != w {
			t.Errorf("%q: got %q, want %q", text, strings.Join(got, " "), w)
		}
	}
}

func TestHealthNames(t *testing.T) {
	want := "unknown error critical dirty behind ahead attention ok"
	var got []string
	for h := HealthUnknown; h <= HealthOK; h++ {
		got = append(got, h.String())
	}
	if strings.Join(got, " ") != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFilterAndSort(t *testing.T) {
	now := time.Now()
	older := now.Add(-time.Hour)
	repos := []*domain.Repository{
		{Name: "beta", Path: "/w/beta", Family: "Work", Availability: domain.Available,
			Inspection: domain.Inspection{
				Worktree:   domain.KnownValue(domain.WorktreeState{Modified: 1}),
				Upstream:   domain.KnownValue(domain.UpstreamState{Configured: true}),
				LastCommit: domain.KnownValue(&domain.CommitSummary{Time: older})}},
		{Name: "Alpha", Path: "/p/alpha", Family: "Personal", Availability: domain.Available,
			Inspection: domain.Inspection{
				Worktree:   domain.KnownValue(domain.WorktreeState{}),
				Upstream:   domain.KnownValue(domain.UpstreamState{Configured: true, Behind: 2}),
				LastCommit: domain.KnownValue(&domain.CommitSummary{Time: now})}},
		{Name: "gamma", Path: "/w/gamma", Family: "Work", Availability: domain.Missing},
	}
	match := func(f Filter) []string {
		var out []string
		for _, r := range repos {
			if f.Matches(r, r.Name == "gamma") {
				out = append(out, r.Name)
			}
		}
		return out
	}
	cases := []struct {
		filter Filter
		want   string
	}{
		{Filter{Text: "is:dirty"}, "beta"},
		{Filter{Text: "is:behind"}, "Alpha"},
		{Filter{Text: "is:unavailable"}, "gamma"},
		{Filter{Family: "Work"}, "beta gamma"},
		{Filter{Text: "A"}, "beta Alpha gamma"},
		{Filter{Text: "alp"}, "Alpha"},
		{Filter{Text: "path:/w/ is:dirty"}, "beta"},
		{Filter{Text: "is:marked"}, "gamma"},
		{Filter{Text: "is:clean is:dirty"}, ""},
		{Filter{Text: "family:work"}, "beta gamma"},
		{Filter{Text: "family:WORK is:dirty"}, "beta"},
		{Filter{Text: "family:wor"}, ""},
		{Filter{Text: "family:"}, ""},
	}
	for _, tc := range cases {
		if got := strings.Join(match(tc.filter), " "); got != tc.want {
			t.Errorf("%+v: got %q, want %q", tc.filter, got, tc.want)
		}
	}

	order := func(k SortKey) string {
		list := append([]*domain.Repository{}, repos...)
		Sort(list, k, nil)
		s := ""
		for _, r := range list {
			s += r.Name + " "
		}
		return s
	}
	for k, want := range map[SortKey]string{
		SortName:       "Alpha beta gamma ",
		SortFamily:     "Alpha beta gamma ",
		SortCommitTime: "Alpha beta gamma ",
		SortWorktree:   "gamma beta Alpha ",
		SortUpstream:   "gamma Alpha beta ",
	} {
		if got := order(k); got != want {
			t.Errorf("sort %s: got %q, want %q", k, got, want)
		}
	}
}

func TestSortByHealth(t *testing.T) {
	now := time.Now()
	healthy := func(name, path string, mutate func(r *domain.Repository)) *domain.Repository {
		r := behindRepo()
		r.ID, r.Name, r.Path = domain.RepositoryID(path), name, path
		r.Worktree.Value, r.Upstream.Value.Behind = domain.WorktreeState{UntrackedChecked: true}, 0
		if mutate != nil {
			mutate(&r)
		}
		return &r
	}
	fetchFailed := healthy("fetchfailed", "/f", nil)
	repos := []*domain.Repository{
		healthy("ok", "/ok", nil),
		healthy("attention", "/at", func(r *domain.Repository) { r.Stashes = domain.KnownValue(1) }),
		healthy("noupstream", "/n", func(r *domain.Repository) {
			r.Upstream.Value = domain.UpstreamState{}
			r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@a:b.git"}})
		}),
		healthy("unknown", "/u", func(r *domain.Repository) { r.Upstream = domain.Known[domain.UpstreamState]{} }),
		healthy("pending", "/p", func(r *domain.Repository) { r.Inspected = domain.InspectionInfo{} }),
		healthy("ahead", "/a", func(r *domain.Repository) { r.Upstream.Value.Ahead = 1 }),
		healthy("behind", "/b", func(r *domain.Repository) { r.Upstream.Value.Behind = 1 }),
		healthy("dirty", "/d2", func(r *domain.Repository) { r.Worktree.Value.Modified = 1 }),
		healthy("Dirty", "/d1", func(r *domain.Repository) { r.Worktree.Value.Modified = 1 }),
		healthy("critical", "/c", func(r *domain.Repository) { r.Upstream.Value.Ahead, r.Upstream.Value.Behind = 1, 1 }),
		fetchFailed,
		healthy("missing", "/m", func(r *domain.Repository) { r.Availability = domain.Missing }),
	}
	last := map[domain.RepositoryID]*domain.OperationResult{
		fetchFailed.ID: {Operation: domain.OperationFetch, Status: domain.StatusFailed, Error: errors.New("x")},
	}
	Sort(repos, SortHealth, func(r *domain.Repository) Health { return healthOf(r, last[r.ID], now) })
	var got []string
	for _, r := range repos {
		got = append(got, r.Path)
	}
	want := "/f /m /c /d1 /d2 /b /a /at /n /p /u /ok"
	if strings.Join(got, " ") != want {
		t.Fatalf("got %v, want %s", got, want)
	}
}

func TestHealthOfCheckedOutBranchWithoutUpstream(t *testing.T) {
	now := time.Now()
	origin := domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@a:b.git"}})
	for _, tc := range []struct {
		name   string
		mutate func(r *domain.Repository)
		want   Health
	}{
		{"with a remote", func(r *domain.Repository) { r.Remotes = origin }, HealthAttention},
		{"without a remote", func(r *domain.Repository) { r.Remotes = domain.KnownValue([]domain.Remote{}) }, HealthOK},
		{"with unknown remotes", func(r *domain.Repository) { r.Remotes = domain.Known[[]domain.Remote]{} }, HealthOK},
		{"unborn with a remote", func(r *domain.Repository) {
			r.Remotes = origin
			r.Head = domain.KnownValue(domain.HeadState{Branch: "main", Unborn: true})
		}, HealthOK},
		{"with an upstream and a remote", func(r *domain.Repository) {
			r.Remotes = origin
			r.Upstream.Value = domain.UpstreamState{Configured: true, Ref: "origin/main", CommitID: "up1"}
		}, HealthOK},
	} {
		r := behindRepo()
		r.Worktree.Value = domain.WorktreeState{UntrackedChecked: true}
		r.Upstream.Value = domain.UpstreamState{}
		tc.mutate(&r)
		if got := healthOf(&r, nil, now); got != tc.want {
			t.Errorf("%s: health %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestHealthOfUnknownOperationIsUnknown(t *testing.T) {
	r := behindRepo()
	r.Operation = domain.Known[domain.OperationInProgress]{}
	if got := healthOf(&r, nil, time.Now()); got != HealthUnknown {
		t.Errorf("health %s, want %s", got, HealthUnknown)
	}
}

func TestHealthCountsOnlyFailedOperationsAsErrors(t *testing.T) {
	now := time.Now()
	r := behindRepo()
	r.Upstream.Value.Behind = 0
	r.Worktree.Value = domain.WorktreeState{UntrackedChecked: true}
	for _, tc := range []struct {
		op     domain.OperationType
		status domain.OperationStatus
		want   Health
	}{
		{domain.OperationFetch, domain.StatusCancelled, HealthOK},
		{domain.OperationUpdate, domain.StatusSkipped, HealthOK},
		{domain.OperationFetch, domain.StatusFailed, HealthError},
	} {
		last := &domain.OperationResult{Operation: tc.op, Status: tc.status, Error: errors.New("reason")}
		if got := healthOf(&r, last, now); got != tc.want {
			t.Errorf("%s %s: health %s, want %s", tc.op, tc.status, got, tc.want)
		}
	}
}

func TestSortKeyNames(t *testing.T) {
	if len(config.SortOrders) != len(SortKeys) {
		t.Fatalf("config.SortOrders %v and SortKeys differ", config.SortOrders)
	}
	for i, name := range config.SortOrders {
		if k, ok := SortKeyNamed(name); !ok || k != SortKeys[i] {
			t.Errorf("%q must name %s", name, SortKeys[i])
		}
	}
	if _, ok := SortKeyNamed("size"); ok {
		t.Error("an unknown name must be rejected")
	}
}

func TestStatusDriverCancelsBatchesStartedAfterCancellation(t *testing.T) {
	s := jobs.NewScheduler(map[jobs.Kind]int{jobs.KindInspect: 1})
	defer s.CancelAll()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	d := newDriver(ctx, s)
	var status domain.OperationStatus
	d.submit(func(ev jobs.Event) { status = ev.Result.Status })([]jobs.Job{{Kind: jobs.KindInspect,
		Run: func(ctx context.Context) (any, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(5 * time.Second):
				return nil, nil
			}
		}}})
	d.wait(func() bool { return status.Final() })
	if status != domain.StatusCancelled {
		t.Fatalf("status = %s, want cancelled", status)
	}
}

// inspectionLog returns a Git executable that records the arguments of each
// process and then runs the real Git, and a function that returns, sorted,
// the directories in which a git status ran since its last call; only the
// inspection runs git status.
func inspectionLog(t *testing.T) (exe string, inspected func() []string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	exe = filepath.Join(dir, "git")
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$*\" >> '%s'\nexec '%s' \"$@\"\n", log, real)
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe, func() []string {
		data, _ := os.ReadFile(log)
		os.Remove(log)
		var dirs []string
		for _, line := range strings.Split(string(data), "\n") {
			args := strings.Fields(line)
			if i := slices.Index(args, "-C"); i >= 0 && i+1 < len(args) && slices.Contains(args, "status") {
				dirs = append(dirs, args[i+1])
			}
		}
		slices.Sort(dirs)
		return slices.Compact(dirs)
	}
}

func TestCollectStatusInspectsOnlyCandidates(t *testing.T) {
	tu.IsolateGit(t)
	exe, inspected := inspectionLog(t)
	base := tu.Canonical(t, t.TempDir())
	api := tu.InitRepo(t, filepath.Join(base, "work", "api"))
	web := tu.InitRepo(t, filepath.Join(base, "work", "web"))
	notes := tu.InitRepo(t, filepath.Join(base, "personal", "notes"))
	cfg := config.Default()
	cfg.Repositories = []config.Repository{
		{Path: api, Family: "Work", Enabled: true},
		{Path: web, Family: "Work", Enabled: true},
		{Path: notes, Family: "Personal", Enabled: true},
	}
	a := New("", cfg, git.New(exe))
	t.Cleanup(a.Close)
	all := []string{notes, api, web}
	slices.Sort(all)
	for filter, want := range map[string][]string{
		"family:work":          {api, web},
		"api":                  {api},
		"path:/personal/":      {notes},
		"family:work is:clean": {api, web},
		"is:clean":             all,
		"":                     all,
	} {
		inspected()
		if _, err := a.CollectStatus(context.Background(), StatusOptions{Filter: Filter{Text: filter}}); err != nil {
			t.Fatalf("%q: %v", filter, err)
		}
		if got := inspected(); !slices.Equal(got, want) {
			t.Errorf("%q inspected %q, want %q", filter, got, want)
		}
	}
}

// TestCollectStatusInspectsStoreMembersOfCandidates checks that a linked
// worktree outside the filter is still inspected, because the last fetch
// time of an entry is the newest FETCH_HEAD of its store.
func TestCollectStatusInspectsStoreMembersOfCandidates(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	main := tu.InitRepo(t, filepath.Join(base, "main"))
	linked := filepath.Join(base, "linked")
	tu.Git(t, main, "worktree", "add", "-q", linked)
	fetched := func(dir string, at time.Time) {
		path := filepath.Join(tu.Git(t, dir, "rev-parse", "--absolute-git-dir"), "FETCH_HEAD")
		tu.WriteFile(t, path, "")
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	recent := time.Now().Add(-time.Hour).Truncate(time.Second)
	fetched(main, recent.Add(-48*time.Hour))
	fetched(linked, recent)
	cfg := config.Default()
	cfg.Repositories = []config.Repository{
		{Path: main, Family: "Main", Enabled: true},
		{Path: linked, Family: "Other", Enabled: true},
	}
	a := New("", cfg, git.New("git"))
	t.Cleanup(a.Close)
	st, err := a.CollectStatus(context.Background(), StatusOptions{Filter: Filter{Text: "family:main"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Repositories) != 1 || st.Repositories[0].Path != main {
		t.Fatalf("reported %+v, want only %s", st.Repositories, main)
	}
	if lf := st.Repositories[0].LastFetch; !lf.Valid || lf.Value == nil || !lf.Value.Equal(recent) {
		t.Errorf("last fetch = %+v, want the FETCH_HEAD of the linked worktree, %v", lf, recent)
	}
}

func TestBranchReportSanitizesNames(t *testing.T) {
	// Git refuses control characters in branch names, so the names are
	// constructed here; the report must not print them either way.
	b := branchReport(domain.BranchState{Name: "evil\x1b[2J", Upstream: "origin/\x07x", Behind: 1, CommitTime: time.Now()})
	if b.Name != "evil�[2J" || b.Upstream == nil || b.Upstream.Name == nil || *b.Upstream.Name != "origin/�x" {
		t.Errorf("name=%q upstream=%v", b.Name, b.Upstream)
	}
}

// pinnedRepo returns an entry on feature whose pinned branch main is the
// given reported branch.
func pinnedRepo(branches ...domain.BranchState) domain.Repository {
	r := behindRepo()
	r.Head.Value.Branch = "feature"
	r.BranchPolicy = domain.BranchPolicy{Enabled: true, Pinned: []string{"main", "master"}}
	r.Branches = domain.KnownValue(branches)
	return r
}

func behindMain() domain.BranchState {
	return domain.BranchState{Name: "main", CommitID: "m1", Upstream: "origin/main",
		UpstreamRef: "refs/remotes/origin/main", Behind: 2, Pinned: true}
}

func branchReasons(rows []BranchUpdate) map[string]Reason {
	got := map[string]Reason{}
	for _, b := range rows {
		got[b.Branch] = b.Reason
	}
	return got
}

func notBusy(domain.StoreID) string { return "" }

func TestPlanBranches(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(b *domain.BranchState)
		want   Reason
		listed bool
	}{
		{"behind", func(*domain.BranchState) {}, Reason{}, true},
		{"local upstream", func(b *domain.BranchState) { b.Upstream, b.UpstreamRef = "develop", "refs/heads/develop" },
			Reason{"local upstream", "upstream develop is not a remote-tracking branch; only branches that track a remote branch are updated"}, true},
		{"diverged", func(b *domain.BranchState) { b.Ahead = 1 },
			Reason{"diverged", "diverged from origin/main: 1 local and 2 incoming commits; merge or rebase manually"}, true},
		{"alias", func(b *domain.BranchState) { b.AliasOf = "refs/heads/trunk" },
			Reason{"alias", "alias of trunk; update that branch instead"}, true},
		// A branch that misses nothing of its upstream is not listed, so
		// that it does not come back with every update.
		{"no upstream", func(b *domain.BranchState) { *b = domain.BranchState{Name: "main", CommitID: "m1", Pinned: true} }, Reason{}, false},
		{"gone", func(b *domain.BranchState) { b.Gone, b.Behind = true, 0 }, Reason{}, false},
		{"ahead", func(b *domain.BranchState) { b.Ahead, b.Behind = 1, 0 }, Reason{}, false},
		{"up to date", func(b *domain.BranchState) { b.Behind = 0 }, Reason{}, false},
		{"missing", func(b *domain.BranchState) { *b = domain.BranchState{Name: "main", Pinned: true, Missing: true} }, Reason{}, false},
		{"not pinned", func(b *domain.BranchState) { b.Name, b.Pinned = "old", false }, Reason{}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := behindMain()
			tc.mutate(&b)
			r := pinnedRepo(b)
			rows := planBranches([]domain.Repository{r}, []domain.Repository{r}, notBusy)
			if !tc.listed {
				if len(rows) != 0 {
					t.Fatalf("rows = %+v", rows)
				}
				return
			}
			if len(rows) != 1 || rows[0].Branch != b.Name || rows[0].Reason != tc.want || rows[0].Repository.ID != r.ID {
				t.Fatalf("rows = %+v", rows)
			}
			checkLabel(t, rows[0].Reason.Label)
			if rows[0].Ahead != b.Ahead {
				t.Fatalf("ahead = %d, want %d", rows[0].Ahead, b.Ahead)
			}
			if tc.want == (Reason{}) && (rows[0].CommitID != "m1" || rows[0].UpstreamRef != "refs/remotes/origin/main" || rows[0].Behind != 2) {
				t.Fatalf("planned state = %+v", rows[0])
			}
		})
	}
}

// TestPlanBranchesReadsEachStoreOnce checks that a store with several
// entries is planned once, with the pinned branches of all its entries.
func TestPlanBranchesReadsEachStoreOnce(t *testing.T) {
	keep := behindMain()
	keep.Name, keep.Pinned = "release", false
	a := pinnedRepo(behindMain(), keep)
	linked := pinnedRepo(behindMain())
	linked.ID, linked.BranchPolicy.Pinned = "linked", []string{"release"}
	rows := planBranches([]domain.Repository{a, linked}, []domain.Repository{linked, a}, notBusy)
	got := branchReasons(rows)
	if len(rows) != 2 || got["main"] != (Reason{}) || got["release"] != (Reason{}) || rows[0].Repository.ID != "linked" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestPlanBranchesKeepsBranchesOfUnusableStores(t *testing.T) {
	rebasing := pinnedRepo(behindMain())
	rebasing.Operation.Value = domain.Rebasing
	if got := branchReasons(planBranches([]domain.Repository{rebasing}, []domain.Repository{rebasing}, notBusy)); got["main"] !=
		(Reason{"rebasing", "rebase in progress; finish or abort it first"}) {
		t.Fatalf("rebasing = %+v", got["main"])
	}
	r := pinnedRepo(behindMain())
	busy := func(domain.StoreID) string { return "a fetch" }
	if got := branchReasons(planBranches([]domain.Repository{r}, []domain.Repository{r}, busy)); got["main"] !=
		(Reason{"store busy", "a fetch is active for this repository; update again when it is done"}) {
		t.Fatalf("busy = %+v", got["main"])
	}
	missing := pinnedRepo(behindMain())
	missing.Availability = domain.Missing
	disabled := pinnedRepo()
	disabled.ID, disabled.StoreID, disabled.BranchPolicy.Enabled = "off", "off", false
	disabled.Branches = domain.Known[[]domain.BranchState]{}
	if rows := planBranches([]domain.Repository{missing, disabled}, []domain.Repository{missing, disabled}, notBusy); len(rows) != 0 {
		t.Fatalf("rows = %+v", rows)
	}
}

// branchUpdateFixture returns an entry on feature, with a dirty worktree,
// whose pinned branch main is behind origin/main, planned for an update.
func branchUpdateFixture(t *testing.T) (*git.Client, domain.Repository, BranchUpdate) {
	t.Helper()
	tu.IsolateGit(t)
	dir := tu.Canonical(t, t.TempDir())
	up := filepath.Join(dir, "up.git")
	tu.Git(t, "", "init", "-q", "--bare", up)
	clone := filepath.Join(dir, "clone")
	tu.Git(t, "", "clone", "-q", up, clone)
	tu.Commit(t, clone, "a", "a\n", "init")
	tu.Git(t, clone, "push", "-q", "-u", "origin", "main")
	tu.Git(t, clone, "switch", "-q", "-c", "feature")
	other := filepath.Join(dir, "other")
	tu.Git(t, "", "clone", "-q", up, other)
	tu.Commit(t, other, "b", "b\n", "upstream change")
	tu.Git(t, other, "push", "-q", "origin", "main")
	tu.Git(t, clone, "fetch", "-q")
	tu.WriteFile(t, filepath.Join(clone, "a"), "local change\n")

	c := git.New("git")
	v := c.Validate(context.Background(), clone)
	r := domain.Repository{ID: domain.RepositoryID(clone), StoreID: domain.StoreID(v.Location.CommonDir), Name: "clone",
		Availability: v.Availability, Location: v.Location,
		BranchPolicy: domain.BranchPolicy{Enabled: true, Pinned: []string{"main"}}}
	in, err := c.Inspect(context.Background(), r.Location, git.InspectOptions{Branches: true})
	if err != nil {
		t.Fatal(err)
	}
	r.ApplyInspection(1, in, nil, time.Now())
	rows := planBranches([]domain.Repository{r}, []domain.Repository{r}, notBusy)
	if len(rows) != 1 || !rows[0].Eligible() {
		t.Fatalf("plan = %+v", rows)
	}
	return c, r, rows[0]
}

func runBranchUpdate(t *testing.T, c *git.Client, r domain.Repository, b BranchUpdate) domain.OperationResult {
	t.Helper()
	js := jobsOf(branchUpdateJob, c, r, []BranchUpdate{b}, 5*time.Second)
	if len(js) != 1 || !js[0].Mutating || js[0].StoreID != r.StoreID || js[0].Operation != domain.OperationUpdate {
		t.Fatalf("jobs = %+v", js)
	}
	return runJobs(t, js)[0].Result
}

func TestBranchUpdateFastForwardsPinnedBranch(t *testing.T) {
	c, r, b := branchUpdateFixture(t)
	clone := r.Location.WorktreeRoot
	before := tu.Git(t, clone, "status", "--porcelain=v2", "--branch")
	if res := runBranchUpdate(t, c, r, b); res.Status != domain.StatusSucceeded {
		t.Fatalf("result = %v %v", res.Status, res.Error)
	}
	if main, up := tu.Git(t, clone, "rev-parse", "main"), tu.Git(t, clone, "rev-parse", "origin/main"); main != up {
		t.Fatalf("main = %s, want %s", main, up)
	}
	if after := tu.Git(t, clone, "status", "--porcelain=v2", "--branch"); after != before {
		t.Fatalf("worktree changed:\n%s\n---\n%s", before, after)
	}
}

func TestBranchUpdateSkipsBranchChangedSincePlanning(t *testing.T) {
	tests := []struct {
		name   string
		change func(t *testing.T, clone string)
		want   string
		label  string
	}{
		{"checked out in a linked worktree", func(t *testing.T, clone string) {
			tu.Git(t, clone, "worktree", "add", "-q", filepath.Join(filepath.Dir(clone), "wt"), "main")
		}, "checked out in ", "checked out"},
		{"replaced by an alias", func(t *testing.T, clone string) {
			tu.Git(t, clone, "branch", "--no-track", "trunk", "main")
			tu.Git(t, clone, "symbolic-ref", "refs/heads/main", "refs/heads/trunk")
		}, "alias of trunk; update that branch instead", "alias"},
		{"rebase in progress", func(t *testing.T, clone string) {
			tu.Git(t, clone, "stash", "-q")
			tu.Commit(t, clone, "f", "f\n", "feature work")
			if out, err := tu.TryGit(clone, "rebase", "-x", "false", "HEAD~1"); err == nil {
				t.Fatalf("the rebase must stop: %s", out)
			}
		}, "rebase in progress; finish or abort it first", "rebasing"},
		{"moved", func(t *testing.T, clone string) {
			tu.Git(t, clone, "commit", "-q", "--allow-empty", "-m", "x")
			tu.Git(t, clone, "branch", "-f", "main", "HEAD")
		}, "branch moved since the update was planned; update again", "branch moved"},
		{"ahead meanwhile", func(t *testing.T, clone string) {
			wt := filepath.Join(filepath.Dir(clone), "wt")
			tu.Git(t, clone, "worktree", "add", "-q", wt, "main")
			tu.Commit(t, wt, "m", "m\n", "local main work")
			tu.Git(t, clone, "worktree", "remove", wt)
		}, "branch moved since the update was planned; update again", "branch moved"},
		{"upstream changed", func(t *testing.T, clone string) {
			tu.Git(t, clone, "branch", "--set-upstream-to=feature", "main")
		}, "upstream changed since the update was planned; update again", "upstream changed"},
		{"deleted", func(t *testing.T, clone string) { tu.Git(t, clone, "branch", "-D", "main") }, "branch no longer exists", "branch deleted"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, r, b := branchUpdateFixture(t)
			clone := r.Location.WorktreeRoot
			tc.change(t, clone)
			before, _ := tu.TryGit(clone, "rev-parse", "--verify", "-q", "refs/heads/main")
			res := runBranchUpdate(t, c, r, b)
			if res.Status != domain.StatusSkipped || res.Error == nil || !strings.HasPrefix(res.Error.Error(), tc.want) ||
				skipLabel(res.Error) != tc.label {
				t.Fatalf("result = %v %v (label %q)", res.Status, res.Error, skipLabel(res.Error))
			}
			checkLabel(t, tc.label)
			if after, _ := tu.TryGit(clone, "rev-parse", "--verify", "-q", "refs/heads/main"); after != before {
				t.Fatal("main must not move")
			}
		})
	}
}

// TestBranchUpdateSkipsDivergedBranch checks that a branch that is not an
// ancestor of its upstream is never moved, also if only the upstream was
// rewritten since the plan.
func TestBranchUpdateSkipsDivergedBranch(t *testing.T) {
	c, r, b := branchUpdateFixture(t)
	clone := r.Location.WorktreeRoot
	tu.Git(t, clone, "update-ref", "refs/remotes/origin/main", tu.Git(t, clone, "commit-tree", "-m", "rewritten", "HEAD^{tree}"))
	res := runBranchUpdate(t, c, r, b)
	if res.Status != domain.StatusSkipped || res.Error == nil || !strings.HasPrefix(res.Error.Error(), "not a fast-forward") ||
		skipLabel(res.Error) != "not fast-forward" {
		t.Fatalf("result = %v %v", res.Status, res.Error)
	}
	if got := tu.Git(t, clone, "rev-parse", "main"); got != b.CommitID {
		t.Fatal("main must not move")
	}
}

// TestBranchUpdateSkipsBranchMovedDuringTheUpdate checks that a failed
// compare-and-swap is a skip if another tool moved the branch after the
// recheck, and a failure otherwise.
func TestBranchUpdateSkipsBranchMovedDuringTheUpdate(t *testing.T) {
	r := pinnedRepo(behindMain())
	b := BranchUpdate{Repository: r, Branch: "main", CommitID: "m1", Upstream: "origin/main", UpstreamRef: "refs/remotes/origin/main"}
	read := git.BranchTip{CommitID: "m1", Upstream: "refs/remotes/origin/main", UpstreamID: "u1"}
	moved := read
	moved.CommitID = "m2"
	tests := []struct {
		name   string
		after  git.BranchTip
		status domain.OperationStatus
		reason string
	}{
		{"moved by another tool", moved, domain.StatusSkipped, "branch moved since the update was planned; update again"},
		{"not moved", read, domain.StatusFailed, "cannot lock ref"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeGit{tips: []git.BranchTip{read, tc.after}, ffErr: errors.New("cannot lock ref 'refs/heads/main'")}
			ev := runJobs(t, jobsOf(branchUpdateJob, f, r, []BranchUpdate{b}, time.Second))[0].Result
			if ev.Status != tc.status || ev.Error == nil || !strings.Contains(ev.Error.Error(), tc.reason) {
				t.Fatalf("result = %v %v", ev.Status, ev.Error)
			}
			if len(f.ff) != 1 || f.ff[0] != "main:m1..u1" {
				t.Fatalf("fast-forwards = %v", f.ff)
			}
		})
	}
}

func TestExpandedFamilyWarnings(t *testing.T) {
	cfg := config.Default()
	cfg.UI.ExpandedFamilies = []string{"Work", "Ungrouped", "Wrok", "work"}
	a := New("/none", cfg, git.New("git"))
	t.Cleanup(a.Close)
	repos := []domain.Repository{{ID: "a", Family: "Work"}, {ID: "b", Family: domain.UngroupedFamily}}
	got := a.ExpandedFamilyWarnings(repos)
	want := []string{`[ui].expanded_families: no family "Wrok"`, `[ui].expanded_families: no family "work"`}
	if !slices.Equal(got, want) {
		t.Fatalf("warnings = %q, want %q", got, want)
	}

	// The scan replaces the configured families on purpose.
	a.SetScanRoot("/scan")
	if got := a.ExpandedFamilyWarnings(repos); len(got) != 0 {
		t.Fatalf("scan mode must not warn: %q", got)
	}
}

// TestCommitViewerKeepsShortCommitsOpen checks the environment of the
// commit viewer: Git sets LESS=FRX for less if LESS is not set, and -F would
// quit at once for a commit that fits on one screen, before the user
// interface redraws over it. LESS=RX keeps it open for every less that Git
// starts, from PAGER or GIT_PAGER; a LESS of the user is kept.
func TestCommitViewerKeepsShortCommitsOpen(t *testing.T) {
	r := domain.Repository{Location: domain.Location{WorktreeRoot: t.TempDir()}}
	commit := strings.Repeat("a", 40)
	cfg := config.Default()
	cfg.CommitViewer = []string{"true", "{commit}"}
	for name, a := range map[string]*Application{"default": New("", config.Default(), git.New("git")), "configured": New("", cfg, git.New("git"))} {
		t.Setenv("LESS", "")
		os.Unsetenv("LESS")
		cmd, err := a.CommitViewerCommand(r, commit, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(cmd.Env, "LESS=RX") {
			t.Errorf("%s viewer without LESS: environment lacks LESS=RX", name)
		}
		t.Setenv("LESS", "FR")
		if cmd, _ = a.CommitViewerCommand(r, commit, nil); slices.Contains(cmd.Env, "LESS=RX") || !slices.Contains(cmd.Env, "LESS=FR") {
			t.Errorf("%s viewer must keep the LESS of the user", name)
		}
	}
}

// viewerOutput returns what the commit viewer cmd shows. Git starts a pager
// only in a terminal, which script provides.
func viewerOutput(t *testing.T, cmd *exec.Cmd) string {
	t.Helper()
	if _, err := exec.LookPath("script"); err != nil {
		t.Skip("needs script for a terminal")
	}
	words := make([]string, len(cmd.Args))
	for i, a := range cmd.Args {
		words[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	run := filepath.Join(t.TempDir(), "run")
	if err := os.WriteFile(run, []byte("#!/bin/sh\nexec "+strings.Join(words, " ")+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	args := []string{"-q", "-e", "-c", run, "/dev/null"}
	if runtime.GOOS != "linux" {
		args = []string{"-q", "/dev/null", run}
	}
	p := exec.Command("script", args...)
	p.Dir, p.Env = cmd.Dir, cmd.Env
	out, err := p.CombinedOutput()
	if err != nil {
		t.Fatalf("%q: %v\n%s", cmd.Args, err, out)
	}
	return strings.ReplaceAll(string(out), "\r", "")
}

// TestCommitViewerDrawsWithTheDiffRenderer checks that the default viewer
// passes the commit, without color, through the configured renderer to the
// pager of PAGER, also with a GIT_PAGER in the environment and a repository
// configuration that turns the pager off, and that the renderer starts
// outside the repository, whose configuration it would read otherwise. In a
// linked worktree, Git names the repository to its pager with GIT_DIR.
func TestCommitViewerDrawsWithTheDiffRenderer(t *testing.T) {
	tu.IsolateGit(t)
	dir := tu.Canonical(t, t.TempDir())
	repo := tu.InitRepo(t, filepath.Join(dir, "repo"))
	tu.Commit(t, repo, "a.txt", "a\n", "change a")
	tu.Git(t, repo, "config", "color.diff", "always")
	tu.Git(t, repo, "config", "pager.show", "false")
	worktree := filepath.Join(dir, "worktree")
	tu.Git(t, repo, "worktree", "add", "-q", "-b", "side", worktree)
	renderer := filepath.Join(dir, "renderer")
	if err := os.WriteFile(renderer, []byte("#!/bin/sh\necho \"in $(pwd -P) with $*, GIT_DIR ${GIT_DIR:-unset}\"\nsed 's/^/drawn: /'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PAGER", "sed 's/^/paged: /'")
	t.Setenv("GIT_PAGER", "echo not this one")
	cfg := config.Default()
	cfg.DiffRenderer = config.DiffRenderer{Command: []string{renderer, "--width={width}"}, FullscreenArgs: []string{"--side-by-side"}}
	a := New("", cfg, git.New("git"))
	t.Cleanup(a.Close)
	r := domain.Repository{Location: domain.Location{WorktreeRoot: worktree}}
	cmd, err := a.CommitViewerCommand(r, tu.Git(t, repo, "rev-parse", "HEAD"), &launcher.DiffRendererRun{Width: 120, Fullscreen: true})
	if err != nil {
		t.Fatal(err)
	}
	out := viewerOutput(t, cmd)
	for _, want := range []string{"paged: in / with --width=120 --side-by-side, GIT_DIR unset\n", "paged: drawn:     change a\n", "paged: drawn: +a\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("the viewer lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b") {
		t.Errorf("the renderer must get the commit without color: %q", out)
	}
}

// TestCommitViewerWithoutTheDiffRenderer checks when the renderer does not
// draw the commit: when the caller does not ask for it, as without colors,
// when it cannot start, and when another viewer is configured.
func TestCommitViewerWithoutTheDiffRenderer(t *testing.T) {
	r := domain.Repository{Location: domain.Location{WorktreeRoot: t.TempDir()}}
	commit := strings.Repeat("a", 40)
	t.Setenv("PAGER", "my-pager")
	t.Setenv("GIT_PAGER", "")
	os.Unsetenv("GIT_PAGER")
	run := &launcher.DiffRendererRun{Width: 120, Fullscreen: true}
	missing := filepath.Join(t.TempDir(), "nope")
	for name, c := range map[string]struct {
		renderer string
		viewer   []string
		run      *launcher.DiffRendererRun
		want     string
	}{
		"not asked for":  {"sh", nil, nil, "pager.show=my-pager"},
		"cannot start":   {missing, nil, run, "pager.show=my-pager"},
		"another viewer": {"sh", []string{"true", "{commit}"}, run, "true " + commit},
	} {
		cfg := config.Default()
		cfg.DiffRenderer = config.DiffRenderer{Command: []string{c.renderer}}
		cfg.CommitViewer = c.viewer
		a := New("", cfg, git.New("git"))
		t.Cleanup(a.Close)
		cmd, err := a.CommitViewerCommand(r, commit, c.run)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if args := strings.Join(cmd.Args, " "); !strings.Contains(args, c.want) || strings.Contains(args, "--color") {
			t.Errorf("%s: arguments %q, want %q and no renderer", name, args, c.want)
		}
		if slices.ContainsFunc(cmd.Env, func(kv string) bool { return strings.HasPrefix(kv, "GIT_PAGER=") }) {
			t.Errorf("%s: the renderer must not become the pager", name)
		}
	}
}

// TestActivateDerivesEveryService checks that a loaded configuration, as R
// reloads it, replaces every service derived from the configuration, not
// only the configuration itself.
func TestActivateDerivesEveryService(t *testing.T) {
	a := New("", config.Default(), git.New("git"))
	t.Cleanup(a.Close)
	cfg := config.Default()
	cfg.Git.InspectionParallelism, cfg.Git.FetchParallelism = 3, 2
	cfg.GitClient = config.GitClient{Command: []string{"tig"}}
	cfg.CommitViewer = []string{"tig", "show", "{commit}"}
	cfg.DiffRenderer = config.DiffRenderer{Command: []string{"delta"}}
	cfg.Launchers = []config.Launcher{{Name: "Shell", Command: []string{"sh"}}}
	client := git.New("/opt/git/bin/git")
	a.Activate(&Loaded{Config: cfg, Git: client})

	if a.Config != cfg || a.Git != client {
		t.Error("the configuration and the Git client must be the loaded ones")
	}
	for kind, want := range map[jobs.Kind]int{jobs.KindInspect: 3, jobs.KindDetail: 3, jobs.KindFetch: 2, jobs.KindUpdate: 2} {
		if got := a.Scheduler.Limit(kind); got != want {
			t.Errorf("limit of %v = %d, want %d", kind, got, want)
		}
	}
	for name, c := range map[string]struct{ got, want any }{
		"git client":    {a.GitClient, launcher.NewGitClient(cfg.GitClient, cfg.File)},
		"commit viewer": {a.CommitViewer, launcher.NewCommitViewer(cfg.CommitViewer)},
		"diff renderer": {a.DiffRenderer, launcher.NewDiffRenderer(cfg.DiffRenderer)},
		"launchers":     {a.Launchers, launcher.NewCustom(cfg.Launchers)},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s = %+v, want %+v", name, c.got, c.want)
		}
	}
}

// hangingGit returns a Git executable that runs the real Git, except for a
// process with the argument hang: that one creates the file marker and
// sleeps until it is killed.
func hangingGit(t *testing.T, hang string) (exe, marker string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	marker = filepath.Join(dir, "started")
	exe = filepath.Join(dir, "git")
	script := fmt.Sprintf("#!/bin/sh\nfor a in \"$@\"; do\n\tif [ \"$a\" = '%s' ]; then : > '%s'; exec sleep 30; fi\ndone\nexec '%s' \"$@\"\n", hang, marker, real)
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe, marker
}

// TestCollectStatusReturnsTheErrorOfACancellation checks that a cancelled
// status is not reported as complete, whichever phase the cancellation hits.
func TestCollectStatusReturnsTheErrorOfACancellation(t *testing.T) {
	for _, phase := range []string{"start", "status", "fetch"} {
		t.Run(phase, func(t *testing.T) {
			tu.IsolateGit(t)
			exe, marker := hangingGit(t, phase)
			base := tu.Canonical(t, t.TempDir())
			remote := filepath.Join(base, "remote.git")
			tu.Git(t, "", "init", "-q", "--bare", remote)
			repo := tu.InitRepo(t, filepath.Join(base, "repo"))
			tu.Git(t, repo, "remote", "add", "origin", remote)
			cfg := config.Default()
			cfg.Repositories = []config.Repository{{Path: repo, Family: "Work", Enabled: true}}
			a := New("", cfg, git.New(exe))
			t.Cleanup(a.Close)

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if phase == "start" {
				cancel()
			} else {
				go func() {
					for range 1000 {
						if _, err := os.Stat(marker); err == nil {
							break
						}
						time.Sleep(10 * time.Millisecond)
					}
					cancel()
				}()
			}
			st, err := a.CollectStatus(ctx, StatusOptions{Fetch: true})
			if !errors.Is(err, context.Canceled) || len(st.Repositories) != 0 {
				t.Fatalf("err = %v, repositories = %d", err, len(st.Repositories))
			}
			if phase != "start" {
				if _, err := os.Stat(marker); err != nil {
					t.Fatalf("the cancellation did not hit %s: %v", phase, err)
				}
			}
		})
	}
}
