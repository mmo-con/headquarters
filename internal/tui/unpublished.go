package tui

import (
	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// unpublishedTarget returns the selected repository and the commit its
// unpublished commits start at, "" if it has none to list. It reports false
// if that is unknown or no repository is selected; like the outgoing
// commits, they are listed only in the detail panel.
func (m *Model) unpublishedTarget() (*domain.Repository, string, bool) {
	if m.mode == modeUpdatePreview || m.mode == modeOperations || m.currentRow().count > 0 {
		return nil, "", false
	}
	r := m.current()
	if r == nil {
		return nil, "", false
	}
	head, ok := app.UnpublishedOf(r)
	return r, head, ok
}

// requestUnpublished reads the unpublished commits of the selected
// repository in the background unless they are cached and not stale. Like
// the other commit lists, a request for another repository is cancelled,
// and so is a pending one when the repository needs none; it reads local
// refs only and never fetches.
func (m *Model) requestUnpublished() {
	n := m.outgoingCount()
	r, head, ok := m.unpublishedTarget()
	if n < 1 || !ok || head == "" {
		m.unpublishedRead.end(m)
		return
	}
	key := unpublishedKey{repo: r.ID, head: head}
	if e, ok := m.unpublished[key]; ok && e.n == n && !e.stale {
		m.unpublishedRead.end(m)
		return
	}
	job := app.UnpublishedJob(m.app.Git, *r, head, n, m.app.Config.Git.InspectionTimeout)
	m.unpublishedRead.start(m, unpublishedRequest{list: key, n: n}, job, m.applyUnpublished)
}

// applyUnpublished stores the result of the pending unpublished request.
func (m *Model) applyUnpublished(ev jobs.Event, _ map[domain.RepositoryID]bool) {
	p, done := m.unpublishedRead.finish(m, ev)
	if !done {
		return
	}
	payload, ok := ev.Payload.(app.UnpublishedPayload)
	if !ok || payload.Head != p.list.head {
		return
	}
	e := unpublishedEntry{
		incomingEntry: incomingEntry{n: p.n, commits: payload.Commits, err: ev.Result.Error},
		total:         payload.Total,
	}
	if payload.Total < 0 && len(payload.Commits) > 0 {
		// Only the count failed: the commits stay, with the reason.
		e.err, e.countErr = nil, ev.Result.Error
	}
	m.unpublished[p.list] = e
}

// dropUnpublished forgets the pending request and the cached unpublished
// commits.
func (m *Model) dropUnpublished() {
	m.unpublishedRead.end(m)
	m.unpublished = map[unpublishedKey]unpublishedEntry{}
}

// unpublishedStatus returns a line that replaces the unpublished commits
// from head while they cannot be shown, or "" and the cached entry. Stale
// commits are shown until they are read again.
func (m *Model) unpublishedStatus(id domain.RepositoryID, head string) (string, unpublishedEntry) {
	e, ok := m.unpublished[unpublishedKey{repo: id, head: head}]
	status, commits := m.listStatus(true, 0, e.incomingEntry, ok && e.n == m.outgoingCount())
	e.commits = commits
	return status, e
}
