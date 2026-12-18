package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// StatusOptions select the repositories of a status collection.
type StatusOptions struct {
	Filter Filter
	// Fetch fetches the repositories that match Filter before the report,
	// like F in the dashboard.
	Fetch bool
}

// Status is the collected state of the selected repositories.
type Status struct {
	// Repositories are the entries that match the filter after any fetch,
	// in the configured sort order.
	Repositories []domain.Repository
	Warnings     []string
	// Fetched reports whether a fetch ran.
	Fetched bool
	ops     *Operations
	now     time.Time
}

// Health classifies r like the health column of the dashboard, including a
// failed fetch.
func (s *Status) Health(r *domain.Repository) Health { return s.ops.Health(r, s.now) }

// FetchResult returns the result of the fetch of r, if it was fetched.
func (s *Status) FetchResult(r *domain.Repository) (domain.OperationResult, bool) {
	return s.ops.LastResult(r.ID)
}

// StatusStates lists the states that a status check can test: the "is:"
// filter states, except marks.
func StatusStates() []string {
	var out []string
	for _, k := range StateKeywords {
		if k != "is:marked" {
			out = append(out, strings.TrimPrefix(k, "is:"))
		}
	}
	return out
}

// ValidateStatusStates reports the first name that is not one of
// StatusStates.
func ValidateStatusStates(names []string) error {
	valid := StatusStates()
	for _, n := range names {
		if !slices.Contains(valid, n) {
			return fmt.Errorf("unknown state %q; use one of %s", n, strings.Join(valid, ", "))
		}
	}
	return nil
}

// Known reports whether the inspection determined the complete state of r:
// the entry is available, its inspection finished without an error, and the
// time of its last fetch is known, which a linked worktree of the same store
// that cannot be read leaves open (ADR 0080).
func Known(r *domain.Repository) bool {
	return r.IsAvailable() && !r.Inspected.FinishedAt.IsZero() && r.Inspected.Err == nil &&
		r.Head.Valid && r.Operation.Valid && r.Worktree.Valid && r.Upstream.Valid && r.LastFetch.Valid
}

// Is reports whether r is in a state of StatusStates, which matches like its
// "is:" filter token, so "error" also matches a failed fetch. All states use
// the time of the status, like Health.
func (s *Status) Is(r *domain.Repository, state string) bool {
	return withLastResult(Filter{Text: "is:" + state, Now: s.now}, r, s.ops.LastResult).Matches(r, false)
}

// CollectStatus loads the inventory, inspects the available entries that
// can match the filter (see statusCandidates), and with opts.Fetch fetches
// the matching ones and inspects their stores again.
// It consumes the events of the scheduler until its batches are finished, so
// it must not run while another frontend of a consumes them. Cancelling ctx
// cancels the running jobs and returns the error of ctx with a Status that
// holds only the warnings, since every state it would report is incomplete.
// A "family:" token of the filter that no entry belongs to is an error,
// reported before any Git process runs; the Status then holds only the
// warnings of the inventory.
func (a *Application) CollectStatus(ctx context.Context, opts StatusOptions) (Status, error) {
	inv := a.LoadInventory(ctx)
	// A cancelled inventory can lack the family that the filter names.
	if err := ctx.Err(); err != nil {
		return Status{Warnings: inv.Warnings}, err
	}
	repos := inv.Repositories
	if err := checkFamilies(opts.Filter.Text, repos); err != nil {
		return Status{Warnings: inv.Warnings}, err
	}
	repos = statusCandidates(repos, opts.Filter)
	index := make(map[domain.RepositoryID]int, len(repos))
	for i, r := range repos {
		index[r.ID] = i
	}
	find := func(id domain.RepositoryID) *domain.Repository {
		if i, ok := index[id]; ok {
			return &repos[i]
		}
		return nil
	}

	d := newDriver(ctx, a.Scheduler)
	defer d.stop()

	var insp *Inspections
	insp = NewInspections(a, d.submit(func(ev jobs.Event) { insp.Handle(ev, find, time.Now()) }))
	inspect := func(rs []domain.Repository) {
		id := insp.Start(rs)
		d.wait(func() bool { return !insp.Running(id) })
		RefreshStoreFetchTimes(repos)
	}
	reinspect := map[domain.RepositoryID]bool{}
	var ops *Operations
	ops = NewOperations(a, d.submit(func(ev jobs.Event) {
		ids, _ := ops.Handle(ev)
		for _, id := range ids {
			reinspect[id] = true
		}
	}), time.Now)

	inspect(repos)
	if err := ctx.Err(); err != nil {
		return Status{Warnings: inv.Warnings}, err
	}
	st := Status{Warnings: inv.Warnings, ops: ops}
	if opts.Fetch {
		if _, ok := ops.Fetch(repos, selectRepos(repos, opts.Filter, ops.LastResult)); ok {
			st.Fetched = true
			d.wait(ops.Batch().Done)
			if err := ctx.Err(); err != nil {
				return Status{Warnings: inv.Warnings}, err
			}
			var ids []domain.RepositoryID
			for id := range reinspect {
				ids = append(ids, id)
			}
			inspect(lookup(repos, ids))
			if err := ctx.Err(); err != nil {
				return Status{Warnings: inv.Warnings}, err
			}
		}
	}

	st.now = time.Now()
	final := opts.Filter
	final.Now = st.now
	sel := selectRepos(repos, final, ops.LastResult)
	ptrs := make([]*domain.Repository, len(sel))
	for i := range sel {
		ptrs[i] = &sel[i]
	}
	key, _ := SortKeyNamed(a.Config.UI.Sort)
	Sort(ptrs, key, st.Health)
	for _, p := range ptrs {
		st.Repositories = append(st.Repositories, *p)
	}
	return st, nil
}

// statusCandidates returns the filter candidates of ADR 0079: the entries
// of repos that can match f by their inventory data alone (see
// CompiledFilter.mayMatch), and every entry that shares a store with one of
// them: the last fetch time of an entry is the newest FETCH_HEAD of its
// store (RefreshStoreFetchTimes), and a fetch inspects every entry of the
// fetched stores again.
func statusCandidates(repos []domain.Repository, f Filter) []domain.Repository {
	c := f.Compile()
	may := make([]bool, len(repos))
	stores := map[domain.StoreID]bool{}
	for i := range repos {
		if may[i] = c.mayMatch(&repos[i]); may[i] && repos[i].StoreID != "" {
			stores[repos[i].StoreID] = true
		}
	}
	var out []domain.Repository
	for i, r := range repos {
		if may[i] || (r.StoreID != "" && stores[r.StoreID]) {
			out = append(out, r)
		}
	}
	return out
}

// selectRepos returns the repositories that pass f; last returns the latest
// operation result of a repository, which is:error takes into account.
func selectRepos(repos []domain.Repository, f Filter, last func(domain.RepositoryID) (domain.OperationResult, bool)) []domain.Repository {
	var out []domain.Repository
	for i := range repos {
		if withLastResult(f, &repos[i], last).Matches(&repos[i], false) {
			out = append(out, repos[i])
		}
	}
	return out
}

// withLastResult returns f with the latest operation result of r, if it has
// one.
func withLastResult(f Filter, r *domain.Repository, last func(domain.RepositoryID) (domain.OperationResult, bool)) Filter {
	if res, ok := last(r.ID); ok {
		f.LastResult = &res
	}
	return f
}

// driver delivers the scheduler events of the batches it started to their
// handlers on the calling goroutine, which owns the services that keep batch
// state. Cancelling its context cancels the running batches and every batch
// started afterward.
type driver struct {
	ctx       context.Context
	scheduler *jobs.Scheduler
	routes    map[uint64]func(jobs.Event)
	stop      func() bool
}

func newDriver(ctx context.Context, s *jobs.Scheduler) *driver {
	return &driver{ctx: ctx, scheduler: s, routes: map[uint64]func(jobs.Event){},
		stop: context.AfterFunc(ctx, s.CancelAll)}
}

// submit returns a function that starts a batch whose events go to h.
func (d *driver) submit(h func(jobs.Event)) func([]jobs.Job) uint64 {
	return func(js []jobs.Job) uint64 {
		id := d.scheduler.Submit(js)
		d.routes[id] = h
		// The context may be cancelled before AfterFunc has run CancelAll,
		// which cancels later batches itself.
		if d.ctx.Err() != nil {
			d.scheduler.Cancel(id)
		}
		return id
	}
}

// wait handles events until done reports true or the queue is closed.
func (d *driver) wait(done func() bool) {
	for !done() {
		evs := d.scheduler.Events.Next()
		if evs == nil {
			return
		}
		for _, ev := range evs {
			if h := d.routes[ev.BatchID]; h != nil {
				h(ev)
			}
		}
	}
}
