package app

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mmo-con/headquarters/internal/config"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	"github.com/mmo-con/headquarters/internal/jobs"
	tu "github.com/mmo-con/headquarters/internal/testutil"
)

// offlineOperations returns operations whose batches never run; finish
// delivers their results.
func offlineOperations(t *testing.T) *Operations {
	t.Helper()
	a := New("", config.Default(), git.New("git"))
	t.Cleanup(a.Close)
	next := uint64(0)
	return NewOperations(a, func([]jobs.Job) uint64 { next++; return next }, time.Now)
}

// capturingOperations returns operations of a whose batches never run; the
// jobs of the latest batch are kept in the returned slice.
func capturingOperations(a *Application) (*Operations, *[]jobs.Job) {
	var submitted []jobs.Job
	next := uint64(0)
	o := NewOperations(a, func(js []jobs.Job) uint64 {
		submitted = js
		next++
		return next
	}, time.Now)
	return o, &submitted
}

func finish(o *Operations, i int, s domain.OperationStatus, err error) {
	b := o.Batch()
	o.Handle(jobs.Event{BatchID: b.ID, JobID: i, Result: domain.OperationResult{Status: s, Error: err}})
}

func TestConfirmedUpdateWaitsForFetchAndInspections(t *testing.T) {
	o := offlineOperations(t)
	repos := []domain.Repository{behindRepo()}
	if _, ok := o.ConfirmUpdate(repos, []domain.RepositoryID{"r"}); !ok || !o.FetchForUpdate() {
		t.Fatal("a confirmed update must fetch first")
	}
	if _, ok := o.Advance(repos, func(uint64) bool { return false }); ok {
		t.Fatal("the update must wait for its fetch")
	}
	finish(o, 0, domain.StatusSucceeded, nil)
	o.AwaitInspection(42)
	if _, ok := o.Advance(repos, func(id uint64) bool { return id == 42 }); ok || !o.UpdatePending() {
		t.Fatal("the update must wait for the inspections after its fetch")
	}
	if _, ok := o.Advance(repos, func(uint64) bool { return false }); !ok || o.UpdatePending() {
		t.Fatal("the update must start once the inspections are finished")
	}
	if b := o.Batch(); b.Op != domain.OperationUpdate || len(b.Rows) != 1 || b.Rows[0].Result.Status != domain.StatusQueued {
		t.Fatalf("batch = %+v", b)
	}
}

// TestUpdateWithoutTargetsSaysNothingIsLeft checks that an update whose
// targets all left the inventory during its fetch, such as after a reload,
// says so instead of counting zero repositories as up to date.
func TestUpdateWithoutTargetsSaysNothingIsLeft(t *testing.T) {
	o := offlineOperations(t)
	repos := []domain.Repository{behindRepo()}
	if _, ok := o.ConfirmUpdate(repos, []domain.RepositoryID{"r"}); !ok {
		t.Fatal("a confirmed update must fetch first")
	}
	finish(o, 0, domain.StatusSucceeded, nil)
	n, ok := o.Advance(nil, func(uint64) bool { return false })
	if ok || n.Text != "nothing left to update" {
		t.Fatalf("notice = %q, started = %v", n.Text, ok)
	}
}

// TestUpdateRowsKeepTheirPlannedIncomingRange checks that every update row,
// also a blocked one, keeps the range planned from the fetched state, so the
// operations view can list it after HEAD has moved.
func TestUpdateRowsKeepTheirPlannedIncomingRange(t *testing.T) {
	o := offlineOperations(t)
	dirty := behindRepo()
	dirty.ID, dirty.StoreID = "d", "d"
	dirty.Worktree.Value.Modified = 1
	repos := []domain.Repository{behindRepo(), dirty}
	o.ConfirmUpdate(repos, []domain.RepositoryID{"r", "d"})
	finish(o, 0, domain.StatusSucceeded, nil)
	finish(o, 1, domain.StatusSucceeded, nil)
	repos[0].Upstream.Value.CommitID, repos[0].Upstream.Value.Behind = "up2", 3
	if _, ok := o.Advance(repos, func(uint64) bool { return false }); !ok {
		t.Fatal("the update must start")
	}
	want := map[domain.RepositoryID]IncomingRange{
		"r": {Head: "abc", Upstream: "up2", Behind: 3},
		"d": {Head: "abc", Upstream: "up1", Behind: 2},
	}
	for _, row := range o.Batch().Rows {
		if got := row.Incoming; got != want[row.Job.RepositoryID] {
			t.Errorf("%s: incoming = %+v, want %+v", row.Job.RepositoryID, got, want[row.Job.RepositoryID])
		}
	}
	finish(o, 0, domain.StatusFailed, errors.New("merge failed"))
	if _, ok := o.Retry(); !ok {
		t.Fatal("the failed update must be retried")
	}
	if rows := o.Batch().Rows; len(rows) != 1 || rows[0].Incoming != want["r"] {
		t.Fatalf("a retried update row must keep its planned range: %+v", rows)
	}
}

func TestFetchOutcomeDecidesUpdate(t *testing.T) {
	upToDate := behindRepo()
	upToDate.Upstream.Value.Behind = 0
	tests := []struct {
		name    string
		repo    domain.Repository
		fetch   domain.OperationStatus
		err     error
		started bool
		notice  string
		skip    string
	}{
		{"failed fetch blocks the update", behindRepo(), domain.StatusFailed, errors.New("remote unavailable\ndetails"),
			true, "nothing to update; 1 blocked repository listed", "fetch failed: remote unavailable\ndetails"},
		{"failed fetch outweighs an up-to-date state", upToDate, domain.StatusFailed, nil,
			true, "nothing to update; 1 blocked repository listed", "fetch failed"},
		{"cancelled fetch cancels the update", behindRepo(), domain.StatusCancelled, nil,
			false, "update cancelled during the fetch; update again", ""},
		{"up to date after the fetch", upToDate, domain.StatusSucceeded, nil,
			false, "1 repository is up to date", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := offlineOperations(t)
			repos := []domain.Repository{tc.repo}
			o.ConfirmUpdate(repos, []domain.RepositoryID{tc.repo.ID})
			finish(o, 0, tc.fetch, tc.err)
			n, started := o.Advance(repos, func(uint64) bool { return false })
			if started != tc.started || n.Text != tc.notice || o.UpdatePending() {
				t.Fatalf("started=%v notice=%q pending=%v", started, n.Text, o.UpdatePending())
			}
			if tc.skip == "" {
				return
			}
			b := o.Batch()
			if b.Op != domain.OperationUpdate || len(b.Rows) != 1 || b.Rows[0].Result.Status != domain.StatusSkipped ||
				b.Rows[0].Result.Error.Error() != tc.skip || skipLabel(b.Rows[0].Result.Error) != "fetch failed" {
				t.Fatalf("rows = %+v", b.Rows)
			}
		})
	}
}

// TestUpdateResultBelongsToItsWorktree checks that the result of updating
// one worktree is not recorded for the other worktrees of its store, which
// are still inspected again.
func TestUpdateResultBelongsToItsWorktree(t *testing.T) {
	o := offlineOperations(t)
	a, b, c := behindRepo(), behindRepo(), behindRepo()
	a.ID, b.ID, c.ID = "a", "b", "c"
	repos := []domain.Repository{a, b, c}
	o.ConfirmUpdate(repos, []domain.RepositoryID{"a", "b"})
	finish(o, 0, domain.StatusSucceeded, nil)
	if _, ok := o.Advance(repos, func(uint64) bool { return false }); !ok {
		t.Fatal("the update must start")
	}
	batch := o.Batch()
	members := []domain.RepositoryID{"a", "b", "c"}
	for i, s := range []domain.OperationStatus{domain.StatusFailed, domain.StatusSucceeded} {
		id := batch.Rows[i].Job.RepositoryID
		reinspect, _ := o.Handle(jobs.Event{BatchID: batch.ID, JobID: i, Repositories: members,
			Result: domain.OperationResult{RepositoryID: id, StoreID: "s", Operation: domain.OperationUpdate, Status: s}})
		if len(reinspect) != len(members) {
			t.Fatalf("reinspect = %v, want every member of the store", reinspect)
		}
	}
	for id, want := range map[domain.RepositoryID]domain.OperationStatus{"a": domain.StatusFailed, "b": domain.StatusSucceeded} {
		if got, ok := o.LastResult(id); !ok || got.Status != want {
			t.Errorf("%s: last = %v, want %v", id, got.Status, want)
		}
	}
	if got, ok := o.LastResult("c"); ok {
		t.Errorf("c was not updated, but its last result is %v", got.Status)
	}
}

// drain hands the events of the scheduler to o until its batch is finished.
func drain(t *testing.T, o *Operations) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !o.Batch().Done() {
		for _, e := range tu.Next(t, deadline, "the batch to finish", o.app.Scheduler.Events.Next) {
			o.Handle(e)
		}
	}
}

// TestRetryBuildsJobsFromTheCurrentConfiguration checks that a retry after
// a reload runs with the reloaded configuration, such as a raised fetch
// timeout, and not with the one its batch started with.
func TestRetryBuildsJobsFromTheCurrentConfiguration(t *testing.T) {
	notBehind := pinnedRepo(behindMain())
	notBehind.Upstream.Value.Behind = 0
	merged := cleanupRepo()
	tests := []struct {
		name  string
		start func(o *Operations)
	}{
		{"fetch", func(o *Operations) {
			repos := []domain.Repository{behindRepo()}
			o.Fetch(repos, repos)
		}},
		{"update", func(o *Operations) {
			repos := []domain.Repository{behindRepo()}
			o.ConfirmUpdate(repos, []domain.RepositoryID{"r"})
			finish(o, 0, domain.StatusSucceeded, nil)
			o.Advance(repos, func(uint64) bool { return false })
		}},
		{"pinned branch", func(o *Operations) {
			repos := []domain.Repository{notBehind}
			o.ConfirmUpdate(repos, []domain.RepositoryID{notBehind.ID})
			finish(o, 0, domain.StatusSucceeded, nil)
			o.Advance(repos, func(uint64) bool { return false })
		}},
		{"cleanup", func(o *Operations) {
			plan := planCleanup(merged, cleanupState(git.CleanupBranch{Name: "a", CommitID: "c1", MergedDefault: true, MergedHead: true}))
			o.ConfirmCleanup([]domain.Repository{merged}, plan)
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := New("", config.Default(), git.New("git"))
			t.Cleanup(a.Close)
			o, submitted := capturingOperations(a)
			tc.start(o)
			if len(*submitted) != 1 {
				t.Fatalf("submitted %d jobs, want 1", len(*submitted))
			}
			finish(o, 0, domain.StatusFailed, errors.New("timed out"))
			cfg := config.Default()
			cfg.Git.FetchTimeout = 3*a.Config.Git.FetchTimeout + time.Second
			a.Activate(&Loaded{Config: cfg, Git: git.New("git")})
			if _, ok := o.Retry(); !ok {
				t.Fatal("the failed row must be retried")
			}
			if js := *submitted; len(js) != 1 || js[0].Timeout != cfg.Git.FetchTimeout {
				t.Fatalf("retried jobs = %+v, want the timeout %s", js, cfg.Git.FetchTimeout)
			}
		})
	}
}

// TestRetryFetchesWithTheCurrentOptions checks that a retried fetch takes
// the fetch options of a reloaded configuration: with fetch_prune turned on
// since the first run, it removes a remote-tracking branch whose branch is
// gone.
func TestRetryFetchesWithTheCurrentOptions(t *testing.T) {
	tu.IsolateGit(t)
	ctx := context.Background()
	dir := tu.Canonical(t, t.TempDir())
	up := filepath.Join(dir, "up.git")
	tu.Git(t, "", "init", "-q", "--bare", up)
	clone := filepath.Join(dir, "clone")
	tu.Git(t, "", "clone", "-q", up, clone)
	tu.Commit(t, clone, "a", "a\n", "init")
	tu.Git(t, clone, "push", "-q", "origin", "HEAD:main", "HEAD:gone")
	tu.Git(t, up, "branch", "-D", "gone")
	const gone = "refs/remotes/origin/gone"
	if out, _ := tu.TryGit(clone, "rev-parse", "--verify", "-q", gone); out == "" {
		t.Fatal("the clone must track the branch before the fetch")
	}

	c := git.New("git")
	val := c.Validate(ctx, clone)
	r := domain.Repository{ID: domain.RepositoryID(clone), StoreID: domain.StoreID(val.Location.CommonDir),
		Availability: val.Availability, Location: val.Location}
	cfg := config.Default()
	cfg.Git.FetchPrune = false
	a := New("", cfg, c)
	t.Cleanup(a.Close)
	o, submitted := capturingOperations(a)
	if n, ok := o.Fetch([]domain.Repository{r}, []domain.Repository{r}); !ok {
		t.Fatal(n.Text)
	}
	finish(o, 0, domain.StatusFailed, errors.New("network down"))
	reloaded := config.Default()
	reloaded.Git.FetchPrune = true
	a.Activate(&Loaded{Config: reloaded, Git: git.New("git")})
	if _, ok := o.Retry(); !ok {
		t.Fatal("the failed fetch must be retried")
	}
	if _, err := (*submitted)[0].Run(ctx); err != nil {
		t.Fatal(err)
	}
	if out, _ := tu.TryGit(clone, "rev-parse", "--verify", "-q", gone); out != "" {
		t.Fatal("the retried fetch must prune the gone branch")
	}
}

// fixedPlan is a rowPlan that builds the same job with every configuration.
type fixedPlan jobs.Job

func (p fixedPlan) job(*Application, []domain.RepositoryID) jobs.Job { return jobs.Job(p) }

func TestRetryAndCancelBatch(t *testing.T) {
	a := New("", config.Default(), git.New("git"))
	t.Cleanup(a.Close)
	o := NewOperations(a, a.Scheduler.Submit, time.Now)
	var calls atomic.Int32
	release := make(chan struct{})
	job := jobs.Job{Kind: jobs.KindFetch, Operation: domain.OperationFetch, RepositoryID: "r", StoreID: "s",
		Repositories: []domain.RepositoryID{"r"},
		Run: func(ctx context.Context) (any, error) {
			if calls.Add(1) == 1 {
				return nil, errors.New("network down")
			}
			select {
			case <-release:
				return nil, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}}

	if _, ok := o.Retry(); ok {
		t.Fatal("nothing to retry without a batch")
	}
	o.start(domain.OperationFetch, []newRow{{plan: fixedPlan(job)}})
	if _, ok := o.Retry(); ok {
		t.Fatal("retry must wait until the batch is finished")
	}
	drain(t, o)
	if s := o.Batch().Rows[0].Result.Status; s != domain.StatusFailed {
		t.Fatalf("first run: %s", s)
	}
	if r, ok := o.LastResult("r"); !ok || r.Status != domain.StatusFailed {
		t.Fatal("the latest result must be kept per repository")
	}
	first := o.Batch()
	if _, ok := o.Retry(); !ok || o.Batch() == first || len(o.Batch().Rows) != 1 {
		t.Fatal("retry must start a new batch with the failed jobs")
	}
	if update, batch := o.Cancel(); update || !batch {
		t.Fatalf("cancel: update=%v batch=%v", update, batch)
	}
	drain(t, o)
	if s := o.Batch().Rows[0].Result.Status; s != domain.StatusCancelled {
		t.Fatalf("cancelled batch: %s", s)
	}
	close(release)

	o.Retry()
	drain(t, o)
	if s := o.Batch().Rows[0].Result.Status; s != domain.StatusSucceeded {
		t.Fatalf("cancelled jobs must be retried too: %s", s)
	}
	if n, ok := o.Retry(); ok || n.Text != "nothing to retry" {
		t.Fatalf("notice = %q", n.Text)
	}
}

func TestHandoverLocksStore(t *testing.T) {
	o := offlineOperations(t)
	if _, ok := o.BeginHandover("s"); !ok {
		t.Fatal("a free store must be handed over")
	}
	if busy, ok := o.BeginHandover("s"); ok || busy != "an interactive session" || o.StoreActivity("s") == "" {
		t.Fatalf("a second handover must be refused: %q", busy)
	}
	o.EndHandover("s")
	if o.StoreActivity("s") != "" || !o.app.Scheduler.Locks.TryLock("s") {
		t.Fatal("the end of a handover must release the store")
	}
}

func TestConfirmCleanupListsEveryBranch(t *testing.T) {
	o := offlineOperations(t)
	r := cleanupRepo()
	plan := []CleanupCandidate{
		{Repository: r, Branch: "a", CommitID: "c1"},
		{Repository: r, Branch: "b", CommitID: "c2"},
		{Repository: r, Branch: "p", CommitID: "c3", Reason: Reason{"pinned", "pinned"}},
	}
	n, ok := o.ConfirmCleanup([]domain.Repository{r}, plan)
	if !ok || n.Error {
		t.Fatalf("cleanup must start: %+v", n)
	}
	b := o.Batch()
	if b.Op != domain.OperationCleanup || len(b.Rows) != 3 {
		t.Fatalf("batch = %+v", b)
	}
	for i, want := range []struct {
		branch string
		status domain.OperationStatus
	}{{"a", domain.StatusQueued}, {"b", domain.StatusQueued}, {"p", domain.StatusSkipped}} {
		if row := b.Rows[i]; row.Branch != want.branch || row.Result.Status != want.status {
			t.Fatalf("row %d = %q %v", i, row.Branch, row.Result.Status)
		}
	}
	// A kept branch has the label of the preview.
	if got := skipLabel(b.Rows[2].Result.Error); got != "pinned" {
		t.Fatalf("label of the kept branch = %q, want pinned", got)
	}
	if _, ok := o.ConfirmCleanup([]domain.Repository{r}, plan); ok {
		t.Fatal("a second batch must not start while one is running")
	}
	finish(o, 0, domain.StatusFailed, errors.New("not fully merged"))
	if _, ok := o.LastResult(r.ID); ok {
		t.Fatal("a branch deletion must not change the latest result of the repository")
	}

	o = offlineOperations(t)
	if n, ok := o.ConfirmCleanup([]domain.Repository{r}, plan[2:]); ok || n.Text == "" {
		t.Fatalf("without deletable branches nothing starts: %+v", n)
	}
}

// TestUpdateAlsoFastForwardsPinnedBranches checks that a confirmed update
// plans the checked-out branch and the pinned branches from the fetched
// state in one batch, and that a failed fetch skips both.
func TestUpdateAlsoFastForwardsPinnedBranches(t *testing.T) {
	o := offlineOperations(t)
	dirty := pinnedRepo(behindMain())
	dirty.Worktree.Value.Modified = 1
	repos := []domain.Repository{dirty}
	o.ConfirmUpdate(repos, []domain.RepositoryID{dirty.ID})
	finish(o, 0, domain.StatusSucceeded, nil)
	if n, ok := o.Advance(repos, func(uint64) bool { return false }); !ok ||
		n.Text != "update started for 1 pinned branch" {
		t.Fatalf("the update must start: %q", n.Text)
	}
	rows := o.Batch().Rows
	if len(rows) != 2 || rows[0].Branch != "main" || rows[0].Result.Status != domain.StatusQueued ||
		rows[1].Branch != "" || rows[1].Result.Status != domain.StatusSkipped {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].Incoming != (IncomingRange{}) || rows[1].Incoming == (IncomingRange{}) {
		t.Fatalf("only the row of the checked-out branch has incoming commits: %+v", rows)
	}

	o = offlineOperations(t)
	o.ConfirmUpdate(repos, []domain.RepositoryID{dirty.ID})
	finish(o, 0, domain.StatusFailed, errors.New("remote unavailable"))
	o.Advance(repos, func(uint64) bool { return false })
	rows = o.Batch().Rows
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	for _, row := range rows {
		if row.Result.Status != domain.StatusSkipped || row.Result.Error.Error() != "fetch failed: remote unavailable" ||
			skipLabel(row.Result.Error) != "fetch failed" {
			t.Fatalf("row %q = %v %v", row.Branch, row.Result.Status, row.Result.Error)
		}
	}
}

func TestUpdateIsUpToDateOnlyWithoutBehindPinnedBranches(t *testing.T) {
	r := pinnedRepo(behindMain())
	r.Upstream.Value.Behind = 0
	o := offlineOperations(t)
	o.ConfirmUpdate([]domain.Repository{r}, []domain.RepositoryID{r.ID})
	finish(o, 0, domain.StatusSucceeded, nil)
	if n, ok := o.Advance([]domain.Repository{r}, func(uint64) bool { return false }); !ok || len(o.Batch().Rows) != 1 {
		t.Fatalf("a behind pinned branch must be updated: %q %v", n.Text, ok)
	}
}

func TestBranchRowsKeepHealthAndContinueTheUpdate(t *testing.T) {
	r := pinnedRepo(behindMain())
	r.Upstream.Value.Behind = 0
	repos := []domain.Repository{r}
	o := offlineOperations(t)
	o.ConfirmUpdate(repos, []domain.RepositoryID{r.ID})
	finish(o, 0, domain.StatusSucceeded, nil)
	o.Advance(repos, func(uint64) bool { return false })
	finish(o, 0, domain.StatusFailed, errors.New("cannot lock ref"))
	if _, ok := o.LastResult(r.ID); ok {
		t.Fatal("a branch row must not change the latest result of the repository")
	}
	if targets, n := o.NotUpdated(repos); len(targets) != 1 || targets[0].ID != r.ID {
		t.Fatalf("continue must target the repository of a failed branch: %+v %q", targets, n.Text)
	}
	if n, ok := o.Retry(); !ok || n.Text != "update started for 1 pinned branch" {
		t.Fatalf("the failed branch must be retried: %q", n.Text)
	}
	if rows := o.Batch().Rows; len(rows) != 1 || rows[0].Branch != "main" || rows[0].Incoming != (IncomingRange{}) {
		t.Fatalf("a retried branch row keeps its branch: %+v", rows)
	}
}

// TestContinueEndsWithBranchesThatMissNothing checks that a pinned branch
// with commits of its own does not keep the update worklist open.
func TestContinueEndsWithBranchesThatMissNothing(t *testing.T) {
	ahead := behindMain()
	ahead.Ahead, ahead.Behind = 1, 0
	r := pinnedRepo(ahead)
	repos := []domain.Repository{r}
	o := offlineOperations(t)
	o.ConfirmUpdate(repos, []domain.RepositoryID{r.ID})
	finish(o, 0, domain.StatusSucceeded, nil)
	o.Advance(repos, func(uint64) bool { return false })
	finish(o, 0, domain.StatusSucceeded, nil)
	if targets, n := o.NotUpdated(repos); len(targets) != 0 || n.Text != "nothing left to update" {
		t.Fatalf("targets = %+v, notice = %q", targets, n.Text)
	}
}

func TestUpdateWithOnlyKeptBranchesNamesThem(t *testing.T) {
	diverged := behindMain()
	diverged.Ahead = 1
	r := pinnedRepo(diverged)
	r.Upstream.Value.Behind = 0
	repos := []domain.Repository{r}
	o := offlineOperations(t)
	o.ConfirmUpdate(repos, []domain.RepositoryID{r.ID})
	finish(o, 0, domain.StatusSucceeded, nil)
	if n, ok := o.Advance(repos, func(uint64) bool { return false }); !ok || n.Text != "nothing to update; 1 kept branch listed" {
		t.Fatalf("notice = %q", n.Text)
	}
	if rows := o.Batch().Rows; len(rows) != 1 || rows[0].Branch != "main" || rows[0].Result.Status != domain.StatusSkipped ||
		skipLabel(rows[0].Result.Error) != "diverged" ||
		rows[0].Result.Error.Error() != "diverged from origin/main: 1 local and 2 incoming commits; merge or rebase manually" {
		t.Fatalf("rows = %+v", rows)
	}
}

// TestBlockedUpdateRowsCarryTheLabel checks that a repository blocked at
// planning is listed in the batch with the label and the full text.
func TestBlockedUpdateRowsCarryTheLabel(t *testing.T) {
	r := behindRepo()
	r.Head.Value.Detached = true
	repos := []domain.Repository{r}
	o := offlineOperations(t)
	o.ConfirmUpdate(repos, []domain.RepositoryID{r.ID})
	finish(o, 0, domain.StatusSucceeded, nil)
	o.Advance(repos, func(uint64) bool { return false })
	rows := o.Batch().Rows
	if len(rows) != 1 || rows[0].Result.Status != domain.StatusSkipped || skipLabel(rows[0].Result.Error) != "detached HEAD" ||
		rows[0].Result.Error.Error() != "HEAD is detached at abc; switch to a branch to update it" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestActivityPhraseNamesEveryOperation(t *testing.T) {
	for op, want := range map[domain.OperationType]string{domain.OperationFetch: "a fetch",
		domain.OperationUpdate: "an update", domain.OperationCleanup: "a branch cleanup"} {
		if got := activityPhrase(op); got != want {
			t.Errorf("%s: got %q, want %q", op, got, want)
		}
	}
}

// TestPlanNamesTheStoreActivity checks that a busy store names what keeps
// it busy.
func TestPlanNamesTheStoreActivity(t *testing.T) {
	o := offlineOperations(t)
	r := pinnedRepo(behindMain())
	if _, ok := o.BeginHandover(r.StoreID); !ok {
		t.Fatal("handover must start")
	}
	defer o.EndHandover(r.StoreID)
	const want = "an interactive session is active for this repository; update again when it is done"
	_, skip := o.Plan([]domain.Repository{r})
	if len(skip) != 1 || skip[0].Verdict.Label() != "store busy" || skip[0].Verdict.Text() != want {
		t.Fatalf("skip = %+v", skip)
	}
	if b := o.PlanBranches([]domain.Repository{r}, []domain.Repository{r}); len(b) != 1 || b[0].Reason.Text != want {
		t.Fatalf("branches = %+v", b)
	}
}
