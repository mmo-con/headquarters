package tui

import (
	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// outgoingCount returns the configured number of listed outgoing commits.
func (m *Model) outgoingCount() int { return m.app.Config.UI.OutgoingCommits }

// outgoingTarget returns the selected repository and its outgoing range for
// the detail panel. It reports false if the upstream state is unknown or no
// repository is selected; the update confirmation and the operations view
// list no outgoing commits.
func (m *Model) outgoingTarget() (*domain.Repository, app.OutgoingRange, bool) {
	if m.mode == modeUpdatePreview || m.mode == modeOperations || m.currentRow().count > 0 {
		return nil, app.OutgoingRange{}, false
	}
	r := m.current()
	if r == nil {
		return nil, app.OutgoingRange{}, false
	}
	rng, ok := app.OutgoingOf(r)
	return r, rng, ok
}

// requestOutgoing reads the outgoing commits of the selected repository in
// the background unless they are cached. Like the incoming commits, a
// request for another repository is cancelled, so moving through the list
// starts at most one such Git process at a time; it reads local objects
// only and never fetches.
func (m *Model) requestOutgoing() {
	n := m.outgoingCount()
	r, rng, ok := m.outgoingTarget()
	if !m.details || n < 1 || !ok || !rng.Listable() || !r.IsAvailable() {
		return
	}
	key := outgoingKey{repo: r.ID, rng: rng}
	if e, ok := m.outgoing[key]; ok && e.n == n {
		return
	}
	if p := m.outgoingPending; p != nil {
		if p.key == key && p.n == n {
			return
		}
		m.forget(p.batch)
	}
	job := app.OutgoingJob(m.app.Git, *r, rng, n, m.app.Config.Git.InspectionTimeout)
	m.outgoingPending = &outgoingRequest{batch: m.submit([]jobs.Job{job}, m.applyOutgoing), key: key, n: n}
}

// applyOutgoing stores the result of the pending outgoing request.
func (m *Model) applyOutgoing(ev jobs.Event, _ map[domain.RepositoryID]bool) {
	p := m.outgoingPending
	if p == nil || !ev.Result.Status.Final() {
		return
	}
	m.outgoingPending = nil
	delete(m.routes, ev.BatchID)
	payload, ok := ev.Payload.(app.OutgoingPayload)
	if !ok || payload.Range != p.key.rng {
		return
	}
	m.outgoing[p.key] = incomingEntry{n: p.n, commits: payload.Commits, err: ev.Result.Error}
}

// dropOutgoing forgets the pending request and the cached outgoing commits.
func (m *Model) dropOutgoing() {
	if p := m.outgoingPending; p != nil {
		m.forget(p.batch)
		m.outgoingPending = nil
	}
	m.outgoing = map[outgoingKey]incomingEntry{}
}

// outgoingStatus returns a line that replaces the list of a range with
// outgoing commits while it cannot be shown, or "" and the cached commits.
func (m *Model) outgoingStatus(id domain.RepositoryID, rng app.OutgoingRange) (string, []domain.CommitSummary) {
	e, ok := m.outgoing[outgoingKey{repo: id, rng: rng}]
	return m.listStatus(rng.Listable(), rng.Ahead, e, ok && e.n == m.outgoingCount())
}
