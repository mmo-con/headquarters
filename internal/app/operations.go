package app

import (
	"fmt"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// Batch is a fetch or update batch. Repositories that the update excluded are
// kept as skipped rows that never run, so that the batch lists every
// repository that still needs attention.
type Batch struct {
	ID   uint64
	Op   domain.OperationType
	Rows []BatchRow
}

// BatchRow is one repository of a batch.
type BatchRow struct {
	Job    jobs.Job
	Result domain.OperationResult
	// RevisitedAt is the time the user returned from the Git client after opening
	// the repository from this row.
	RevisitedAt time.Time
	// Incoming is the range an update row was planned with, read after the
	// fetch; it stays fixed when the fast-forward moves HEAD.
	Incoming IncomingRange
	// Branch is the branch a cleanup row deletes or skips, or the pinned
	// branch an update row fast-forwards or skips; it is empty for the row of
	// a repository.
	Branch string
}

// Done reports whether every row has a final status.
func (b *Batch) Done() bool {
	for _, r := range b.Rows {
		if !r.Result.Status.Final() {
			return false
		}
	}
	return true
}

// Notice is a message for the user; an empty text means nothing to report.
type Notice struct {
	Text  string
	Error bool
}

func info(format string, args ...any) Notice {
	return Notice{Text: fmt.Sprintf(format, args...)}
}

func failure(format string, args ...any) Notice {
	return Notice{Text: fmt.Sprintf(format, args...), Error: true}
}

// pendingUpdate is a confirmed update whose targets are fetched first. The
// update is planned only after the fetch and the inspections that follow it,
// so that it applies the fetched upstream state.
type pendingUpdate struct {
	fetch       *Batch
	targets     []domain.RepositoryID
	inspections []uint64
}

// Operations runs the fetch and update batches of a session: at most one
// batch at a time, the safe update that fetches before it fast-forwards, the
// latest result per repository, and the stores locked by interactive
// handovers. It is not safe for concurrent use; the user interface calls it
// from its update loop, and repos is always its current list of entries.
type Operations struct {
	app *Application
	// submit starts the jobs of a batch; the caller delivers their events to
	// Handle.
	submit    func([]jobs.Job) uint64
	now       func() time.Time
	batch     *Batch
	update    *pendingUpdate
	last      map[domain.RepositoryID]domain.OperationResult
	handovers map[domain.StoreID]bool
}

// NewOperations returns the operations of a, which start their jobs with
// submit.
func NewOperations(a *Application, submit func([]jobs.Job) uint64, now func() time.Time) *Operations {
	return &Operations{
		app: a, submit: submit, now: now,
		last:      map[domain.RepositoryID]domain.OperationResult{},
		handovers: map[domain.StoreID]bool{},
	}
}

// Batch returns the current or latest batch, or nil.
func (o *Operations) Batch() *Batch { return o.batch }

// Running reports whether the current batch has unfinished jobs or a
// confirmed update still waits for its fetch.
func (o *Operations) Running() bool {
	return (o.batch != nil && !o.batch.Done()) || o.update != nil
}

// UpdatePending reports whether a confirmed update waits for its fetch.
func (o *Operations) UpdatePending() bool { return o.update != nil }

// FetchForUpdate reports whether the current batch is the fetch of a
// confirmed update.
func (o *Operations) FetchForUpdate() bool {
	return o.update != nil && o.batch != nil && o.update.fetch == o.batch
}

// LastResult returns the result of the latest operation of a repository.
func (o *Operations) LastResult(id domain.RepositoryID) (domain.OperationResult, bool) {
	r, ok := o.last[id]
	return r, ok
}

// Health classifies r with its latest operation result (see HealthOf).
func (o *Operations) Health(r *domain.Repository, now time.Time) Health {
	if last, ok := o.last[r.ID]; ok {
		return HealthOf(r, &last, now)
	}
	return HealthOf(r, nil, now)
}

// ForgetResults drops the latest results of ids, for example after the user
// fetched them in the terminal.
func (o *Operations) ForgetResults(ids []domain.RepositoryID) {
	for _, id := range ids {
		delete(o.last, id)
	}
}

// StoreBusy reports whether a mutating job or a handover is active or queued
// for the store.
func (o *Operations) StoreBusy(id domain.StoreID) bool { return o.StoreActivity(id) != "" }

// StoreActivity names the mutating job or handover that is active or queued
// for the store with its article, such as "a fetch" or "an interactive
// session", or returns "".
func (o *Operations) StoreActivity(id domain.StoreID) string {
	if o.handovers[id] {
		return "an interactive session"
	}
	if o.batch != nil {
		for _, row := range o.batch.Rows {
			if row.Job.StoreID == id && !row.Result.Status.Final() {
				return activityPhrase(row.Job.Operation)
			}
		}
	}
	return ""
}

// activityPhrase names an operation with its article, as StoreActivity
// does.
func activityPhrase(op domain.OperationType) string {
	switch op {
	case domain.OperationUpdate:
		return "an update"
	case "":
		return "an operation"
	}
	return "a " + string(op)
}

// BeginHandover locks the store for an interactive session. If the store is
// busy, it returns the activity that blocks it and false.
func (o *Operations) BeginHandover(id domain.StoreID) (string, bool) {
	if busy := o.StoreActivity(id); busy != "" {
		return busy, false
	}
	if !o.app.Scheduler.Locks.TryLock(id) {
		return "another operation", false
	}
	o.handovers[id] = true
	return "", true
}

// EndHandover releases the store of an interactive session.
func (o *Operations) EndHandover(id domain.StoreID) {
	o.app.Scheduler.Locks.Unlock(id)
	delete(o.handovers, id)
}

// Plan splits targets into eligible and skipped repositories with their
// current state.
func (o *Operations) Plan(targets []domain.Repository) (eligible, skipped []UpdateCandidate) {
	return PlanUpdate(targets, o.StoreActivity)
}

// PlanBranches lists the pinned branches of the stores of targets that the
// update fast-forwards or keeps, with their current state; repos is the
// current list of entries.
func (o *Operations) PlanBranches(repos, targets []domain.Repository) []BranchUpdate {
	return PlanBranches(repos, targets, o.StoreActivity)
}

// Fetch starts a fetch of targets. It reports whether a batch started.
func (o *Operations) Fetch(repos, targets []domain.Repository) (Notice, bool) {
	if o.Running() {
		return failure("another batch is still running"), false
	}
	js := o.fetchJobs(repos, targets)
	if len(js) == 0 {
		return failure("no available repositories to fetch"), false
	}
	return o.start(domain.OperationFetch, jobRows(js)), true
}

// ConfirmUpdate starts a confirmed update of targets: it fetches their stores
// first, and Advance plans and starts the update once the fetch and the
// following inspections are finished. It reports whether a batch started.
func (o *Operations) ConfirmUpdate(repos []domain.Repository, targets []domain.RepositoryID) (Notice, bool) {
	if o.Running() {
		return failure("another batch is still running"), false
	}
	o.update = &pendingUpdate{targets: targets}
	js := o.fetchJobs(repos, lookup(repos, targets))
	if len(js) == 0 {
		return o.runUpdate(repos, nil)
	}
	o.start(domain.OperationFetch, jobRows(js))
	o.update.fetch = o.batch
	return info("fetching %s before the update", plural(len(js), "repository store", "repository stores")), true
}

// ConfirmCleanup starts the deletion of the deletable branches of plan; the
// other rows of plan are listed as skipped. It reports whether a batch
// started.
func (o *Operations) ConfirmCleanup(repos []domain.Repository, plan []CleanupCandidate) (Notice, bool) {
	if o.Running() {
		return failure("another batch is still running"), false
	}
	var deletable []CleanupCandidate
	var skipped []newRow
	for _, c := range plan {
		if c.Deletable() {
			deletable = append(deletable, c)
		} else {
			skipped = append(skipped, skippedRow(c.Repository, c.Branch, Reason{Text: c.Reason}))
		}
	}
	if len(deletable) == 0 {
		return info("no merged branches to delete"), false
	}
	var rows []newRow
	// CleanupJobs creates one job per candidate, in their order.
	for i, j := range CleanupJobs(o.app.Git, repos, deletable, o.app.Config.Git.FetchTimeout) {
		rows = append(rows, newRow{job: j, branch: deletable[i].Branch})
	}
	o.start(domain.OperationCleanup, append(rows, skipped...))
	return info("deleting %s", plural(len(deletable), "merged branch", "merged branches")), true
}

// Handle records an event of the current batch. It returns the repositories
// that a finished job changed, which must be inspected again, and a summary
// once the batch is finished.
func (o *Operations) Handle(ev jobs.Event) (reinspect []domain.RepositoryID, summary Notice) {
	b := o.batch
	if b == nil || ev.BatchID != b.ID || ev.JobID >= len(b.Rows) {
		return nil, Notice{}
	}
	res := ev.Result
	b.Rows[ev.JobID].Result = res
	if !res.Status.Final() {
		return nil, Notice{}
	}
	// A branch deletion or the update of a branch that is not checked out
	// does not describe the state of the repository. A fetch describes every
	// worktree of its store, an update only the worktree it fast-forwarded;
	// all of them are inspected again.
	switch {
	case b.Op == domain.OperationCleanup || b.Rows[ev.JobID].Branch != "":
	case b.Op == domain.OperationUpdate:
		o.last[b.Rows[ev.JobID].Job.RepositoryID] = res
	default:
		for _, id := range ev.Repositories {
			o.last[id] = res
		}
	}
	if b.Done() {
		summary = b.summary()
	}
	return ev.Repositories, summary
}

// AwaitInspection makes a confirmed update wait for the inspection batch id,
// which inspects repositories changed by its fetch.
func (o *Operations) AwaitInspection(id uint64) {
	if o.FetchForUpdate() && id != 0 {
		o.update.inspections = append(o.update.inspections, id)
	}
}

// Advance starts a confirmed update once its fetch and the inspections that
// follow it are finished; inspecting reports whether an inspection batch is
// still running. It plans the update with the fetched state, so the update applies
// exactly the upstream commits read after the fetch. A cancelled fetch
// cancels the update. It reports whether a batch started.
func (o *Operations) Advance(repos []domain.Repository, inspecting func(batch uint64) bool) (Notice, bool) {
	u := o.update
	if u == nil || u.fetch == nil {
		return Notice{}, false
	}
	if u.fetch != o.batch {
		o.update = nil
		return Notice{}, false
	}
	if !u.fetch.Done() {
		return Notice{}, false
	}
	for _, id := range u.inspections {
		if inspecting(id) {
			return Notice{}, false
		}
	}
	failed := map[domain.StoreID]Reason{}
	for _, row := range u.fetch.Rows {
		switch row.Result.Status {
		case domain.StatusCancelled:
			o.update = nil
			return info("update cancelled during the fetch; update again"), false
		case domain.StatusFailed:
			reason := Reason{Label: labelFetchFailed, Text: "fetch failed"}
			if row.Result.Error != nil {
				reason.Text += ": " + row.Result.Error.Error()
			}
			failed[row.Job.StoreID] = reason
		}
	}
	return o.runUpdate(repos, failed)
}

// DropUpdate forgets a confirmed update that waits for its fetch, for
// example because the inventory was replaced.
func (o *Operations) DropUpdate() { o.update = nil }

// Cancel stops the current batch and a confirmed update that waits for it.
// It reports whether it dropped such an update and whether the batch was
// still running.
func (o *Operations) Cancel() (update, batch bool) {
	if o.update != nil {
		o.update = nil
		update = true
	}
	if o.batch != nil && !o.batch.Done() {
		o.app.Scheduler.Cancel(o.batch.ID)
		batch = true
	}
	return update, batch
}

// Retry starts the failed and cancelled jobs of the finished batch again. It
// reports whether a batch started.
func (o *Operations) Retry() (Notice, bool) {
	if o.batch == nil || o.Running() {
		return Notice{}, false
	}
	var rows []newRow
	for _, r := range o.batch.Rows {
		if r.Result.Status == domain.StatusFailed || r.Result.Status == domain.StatusCancelled {
			rows = append(rows, newRow{job: r.Job, branch: r.Branch, incoming: r.Incoming})
		}
	}
	if len(rows) == 0 {
		return info("nothing to retry"), false
	}
	return o.start(o.batch.Op, rows), true
}

// NotUpdated returns every repository of the finished update batch that has
// not been updated, for a new update preview.
func (o *Operations) NotUpdated(repos []domain.Repository) ([]domain.Repository, Notice) {
	b := o.batch
	if b == nil || b.Op != domain.OperationUpdate || !b.Done() {
		return nil, failure("continue is available for a finished update batch")
	}
	var ids []domain.RepositoryID
	seen := map[domain.RepositoryID]bool{}
	for _, row := range b.Rows {
		id := row.Job.RepositoryID
		if row.Result.Status != domain.StatusSucceeded && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	targets := lookup(repos, ids)
	if len(targets) == 0 {
		return nil, info("nothing left to update")
	}
	return targets, Notice{}
}

// runUpdate plans the update of the pending targets and of their pinned
// branches with their current state and starts it. Fetch failures take
// precedence over every other reason, because the state of these
// repositories is not fresh.
func (o *Operations) runUpdate(repos []domain.Repository, failed map[domain.StoreID]Reason) (Notice, bool) {
	targets := lookup(repos, o.update.targets)
	o.update = nil
	if len(targets) == 0 {
		// The targets left the inventory, such as after a reload during
		// the fetch.
		return info("nothing left to update"), false
	}
	ok, skip := o.Plan(targets)
	var eligible, blocked []UpdateCandidate
	for _, c := range append(ok, skip...) {
		if reason, bad := failed[c.Repository.StoreID]; bad {
			c.Verdict = Blocked(reason.Label, reason.Text)
			blocked = append(blocked, c)
		} else if c.Verdict.Eligible() {
			eligible = append(eligible, c)
		} else if !c.Verdict.UpToDate() {
			blocked = append(blocked, c)
		}
	}
	var branches, kept []BranchUpdate
	for _, b := range o.PlanBranches(repos, targets) {
		if reason, bad := failed[b.Repository.StoreID]; bad {
			b.Reason = reason
		}
		if b.Eligible() {
			branches = append(branches, b)
		} else {
			kept = append(kept, b)
		}
	}
	if len(eligible) == 0 && len(blocked) == 0 && len(branches) == 0 && len(kept) == 0 {
		if len(targets) == 1 {
			return info("1 repository is up to date"), false
		}
		return info("all %d repositories are up to date", len(targets)), false
	}
	timeout := o.app.Config.Git.FetchTimeout
	var rows, skipped []newRow
	// UpdateJobs and BranchUpdateJobs create one job per candidate, in
	// their order.
	for i, j := range UpdateJobs(o.app.Git, repos, eligible, timeout) {
		incoming, _ := IncomingOf(&eligible[i].Repository)
		rows = append(rows, newRow{job: j, incoming: incoming})
	}
	for i, j := range BranchUpdateJobs(o.app.Git, repos, branches, timeout) {
		rows = append(rows, newRow{job: j, branch: branches[i].Branch})
	}
	for _, c := range blocked {
		row := skippedRow(c.Repository, "", c.Verdict.Reason())
		row.incoming, _ = IncomingOf(&c.Repository)
		skipped = append(skipped, row)
	}
	for _, b := range kept {
		skipped = append(skipped, skippedRow(b.Repository, b.Branch, b.Reason))
	}
	return o.start(domain.OperationUpdate, append(rows, skipped...)), true
}

// newRow is a row of a new batch: a job that runs, or a row that the batch
// lists as skipped with a reason and never runs.
type newRow struct {
	job      jobs.Job
	branch   string
	incoming IncomingRange
	// skipped marks a row that does not run, for the reason skip, whose
	// label may be empty.
	skipped bool
	skip    Reason
}

func jobRows(js []jobs.Job) []newRow {
	rows := make([]newRow, len(js))
	for i, j := range js {
		rows[i] = newRow{job: j}
	}
	return rows
}

func skippedRow(r domain.Repository, branch string, reason Reason) newRow {
	return newRow{job: jobs.Job{RepositoryID: r.ID, StoreID: r.StoreID}, branch: branch, skipped: true, skip: reason}
}

// start makes rows the current batch and starts the jobs of the rows that
// are not skipped. The rows that run come first, in their order, because an
// event names its row by the index of its job.
func (o *Operations) start(op domain.OperationType, rows []newRow) Notice {
	b := &Batch{Op: op}
	var js []jobs.Job
	var run, skip counts
	now := o.now()
	for _, r := range rows {
		if r.skipped {
			continue
		}
		js = append(js, r.job)
		run.add(r.branch)
		b.Rows = append(b.Rows, BatchRow{Job: r.job, Branch: r.branch, Incoming: r.incoming, Result: domain.OperationResult{
			RepositoryID: r.job.RepositoryID, StoreID: r.job.StoreID, Operation: op, Status: domain.StatusQueued,
		}})
	}
	for _, r := range rows {
		if !r.skipped {
			continue
		}
		skip.add(r.branch)
		j := r.job
		j.Operation = op
		b.Rows = append(b.Rows, BatchRow{Job: j, Branch: r.branch, Incoming: r.incoming, Result: domain.OperationResult{
			RepositoryID: j.RepositoryID, StoreID: j.StoreID, Operation: op, Status: domain.StatusSkipped,
			FinishedAt: now, Error: &SkipError{Reason: r.skip},
		}})
	}
	o.batch = b
	if len(js) == 0 {
		return info("nothing to %s; %s listed", op, skip.text("blocked repository", "blocked repositories", "kept branch", "kept branches"))
	}
	b.ID = o.submit(js)
	branch, branches := "branch", "branches"
	if op == domain.OperationUpdate {
		branch, branches = "pinned branch", "pinned branches"
	}
	return info("%s started for %s", op, run.text("repository", "repositories", branch, branches))
}

// counts counts the repository and branch rows of a batch for a notice.
type counts struct{ repos, branches int }

func (c *counts) add(branch string) {
	if branch == "" {
		c.repos++
	} else {
		c.branches++
	}
}

// text names both counts with the singular or plural noun, or only the one
// that is not zero.
func (c counts) text(repo, repos, branch, branches string) string {
	r, b := plural(c.repos, repo, repos), plural(c.branches, branch, branches)
	switch {
	case c.branches == 0:
		return r
	case c.repos == 0:
		return b
	}
	return r + " and " + b
}

func (o *Operations) fetchJobs(repos, targets []domain.Repository) []jobs.Job {
	return FetchJobs(o.app.Git, repos, targets, o.app.FetchOptions(), o.app.Config.Git.FetchTimeout)
}

func (b *Batch) summary() Notice {
	counts := map[domain.OperationStatus]int{}
	for _, r := range b.Rows {
		counts[r.Result.Status]++
	}
	msg := fmt.Sprintf("%s finished: %d succeeded", b.Op, counts[domain.StatusSucceeded])
	for _, s := range []domain.OperationStatus{domain.StatusFailed, domain.StatusSkipped, domain.StatusCancelled} {
		if counts[s] > 0 {
			msg += fmt.Sprintf(", %d %s", counts[s], s)
		}
	}
	if counts[domain.StatusFailed] > 0 {
		return failure("%s (details in the operations view)", msg)
	}
	return Notice{Text: msg}
}

// lookup returns the entries of repos with the given IDs in the order of ids;
// IDs without an entry are left out.
func lookup(repos []domain.Repository, ids []domain.RepositoryID) []domain.Repository {
	index := make(map[domain.RepositoryID]int, len(repos))
	for i, r := range repos {
		index[r.ID] = i
	}
	var out []domain.Repository
	for _, id := range ids {
		if i, ok := index[id]; ok {
			out = append(out, repos[i])
		}
	}
	return out
}
