package tui

import (
	"fmt"
	"time"

	"github.com/mattn/go-runewidth"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// Widths of the age and author columns of commit lines; "59 min" is the
// longest age. The author column narrows to commitAuthorNarrow once a
// subject beside a short ID of Git's default length would keep fewer than
// commitSubjectRoom cells (ADR 0052). A subject keeps commitSubjectMin
// cells on a narrow panel, whose edge then cuts off the age and the author.
const (
	commitAgeWidth     = 6
	commitShortIDWidth = 7
	commitAuthorWidth  = 12
	commitAuthorNarrow = 4
	commitSubjectRoom  = 30
	commitSubjectMin   = 10
)

// commitAuthorCells returns the width of the author column of commit lines
// in width cells. It ignores the short IDs, so that all lines of a width
// keep one column.
func commitAuthorCells(width int) int {
	if width-commitShortIDWidth-2-2-commitAuthorWidth-2-commitAgeWidth < commitSubjectRoom {
		return commitAuthorNarrow
	}
	return commitAuthorWidth
}

// incomingCount returns the configured number of listed incoming commits.
func (m *Model) incomingCount() int { return m.app.Config.UI.IncomingCommits }

// incomingTarget returns the repository and range whose incoming commits are
// shown: the selected row of the update confirmation with the state it
// confirms, the selected row of the operations view, or the selected
// repository. It reports false if the upstream state is unknown or nothing
// is selected.
func (m *Model) incomingTarget() (domain.RepositoryID, app.IncomingRange, bool) {
	switch m.mode {
	case modeUpdatePreview:
		if c := m.previewSelected(); c != nil {
			rng, ok := app.IncomingOf(&c.Repository)
			return c.Repository.ID, rng, ok
		}
		return "", app.IncomingRange{}, false
	case modeOperations:
		return m.opIncoming()
	}
	if m.currentRow().count > 0 {
		return "", app.IncomingRange{}, false
	}
	r := m.current()
	if r == nil {
		return "", app.IncomingRange{}, false
	}
	rng, ok := app.IncomingOf(r)
	return r.ID, rng, ok
}

// previewSelected returns the selected repository of the update
// confirmation; it is nil for a pinned branch.
func (m *Model) previewSelected() *app.UpdateCandidate {
	if m.preview == nil {
		return nil
	}
	if items := m.preview.items(); m.overlayIdx >= 0 && m.overlayIdx < len(items) {
		return items[m.overlayIdx].cand
	}
	return nil
}

// opIncoming returns the range of the selected batch row: the planned range
// of an update row, which stays fixed when the fast-forward moves HEAD, or
// the current range of the repository of a fetch row.
func (m *Model) opIncoming() (domain.RepositoryID, app.IncomingRange, bool) {
	b := m.ops.Batch()
	if b == nil || m.opSelected < 0 || m.opSelected >= len(b.Rows) {
		return "", app.IncomingRange{}, false
	}
	row := b.Rows[m.opSelected]
	if b.Op == domain.OperationUpdate {
		return row.Job.RepositoryID, row.Incoming, true
	}
	r := m.repo(row.Job.RepositoryID)
	if r == nil {
		return "", app.IncomingRange{}, false
	}
	rng, ok := app.IncomingOf(r)
	return r.ID, rng, ok
}

// requestIncoming reads the incoming commits of the incoming target in the
// background unless they are cached. Like the recent commits, a request for
// another target is cancelled, so moving through a list starts at most one
// Git process at a time; it reads local objects only and never fetches.
func (m *Model) requestIncoming() {
	n := m.incomingCount()
	id, rng, ok := m.incomingTarget()
	r := m.repo(id)
	if n < 1 || !ok || !rng.Listable() || r == nil || !r.IsAvailable() {
		return
	}
	key := incomingKey{repo: id, rng: rng}
	if e, ok := m.incoming[key]; ok && e.n == n {
		return
	}
	job := app.IncomingJob(m.app.Git, *r, rng, n, m.app.Config.Git.InspectionTimeout)
	m.incomingRead.start(m, incomingRequest{list: key, n: n}, job, m.applyIncoming)
}

// applyIncoming stores the result of the pending incoming request.
func (m *Model) applyIncoming(ev jobs.Event, _ map[domain.RepositoryID]bool) {
	p, done := m.incomingRead.finish(m, ev)
	if !done {
		return
	}
	payload, ok := ev.Payload.(app.IncomingPayload)
	if !ok || payload.Range != p.list.rng {
		return
	}
	m.incoming[p.list] = incomingEntry{n: p.n, commits: payload.Commits, err: ev.Result.Error}
}

// dropIncoming forgets the pending request and the cached incoming commits.
func (m *Model) dropIncoming() {
	m.incomingRead.end(m)
	m.incoming = map[incomingKey]incomingEntry{}
}

// cachedIncoming returns the cached incoming commits of a range for the
// configured count.
func (m *Model) cachedIncoming(id domain.RepositoryID, rng app.IncomingRange) (incomingEntry, bool) {
	e, ok := m.incoming[incomingKey{repo: id, rng: rng}]
	if !ok || e.n != m.incomingCount() {
		return incomingEntry{}, false
	}
	return e, true
}

// commitLine renders a recent, outgoing, or incoming commit in width cells:
// hash, subject, author, and age. The subject takes the room that the
// author and the age, columns at the right edge, leave, and is cut off
// before them.
func (m *Model) commitLine(now time.Time, c domain.CommitSummary, width int) string {
	t := m.theme
	age := runewidth.FillLeft(commitAge(now, c.Time), commitAgeWidth)
	aw := commitAuthorCells(width)
	author := runewidth.FillRight(runewidth.Truncate(domain.Printable(c.Author), aw, "…"), aw)
	sw := max(width-runewidth.StringWidth(c.ShortID)-2-2-aw-2-commitAgeWidth, commitSubjectMin)
	// A merge is marked before its subject, which gives up the cells, so
	// that it reads as the sum of the commits it brought in (#245).
	var mark []seg
	if c.IsMerge() {
		mark = []seg{{m.icons.merge + " ", t.family}}
		sw = max(sw-runewidth.StringWidth(m.icons.merge)-1, 1)
	}
	subject := runewidth.FillRight(runewidth.Truncate(domain.Printable(c.Subject), sw, "…"), sw)
	return line(append(append([]seg{{c.ShortID, t.warn}, {"  ", t.plain}}, mark...), seg{subject, t.plain}, seg{"  " + author + "  " + age, t.dim})...)
}

// incomingMore renders the line that stands for n commits that are not
// listed.
func (m *Model) incomingMore(n int) string {
	return line(seg{fmt.Sprintf("… and %d more", n), m.theme.dim})
}

// incomingStatus returns a line that replaces the list of a range with
// incoming commits while it cannot be shown, or "" if the commits are cached.
func (m *Model) incomingStatus(id domain.RepositoryID, rng app.IncomingRange) (string, []domain.CommitSummary) {
	e, ok := m.cachedIncoming(id, rng)
	return m.listStatus(rng.Listable(), rng.Behind, e, ok)
}

// listStatus returns a line that replaces a list of total incoming or
// outgoing commits while it cannot be shown, or "" and the commits of the
// cached entry e.
func (m *Model) listStatus(listable bool, total int, e incomingEntry, cached bool) (string, []domain.CommitSummary) {
	dim := m.theme.dim
	switch {
	case !listable:
		return line(seg{fmt.Sprintf("%d %s; the upstream commit is unknown, press r", total, plural(total, "commit", "commits")), dim}), nil
	case !cached:
		return line(seg{"loading…", dim}), nil
	case e.err != nil:
		return line(seg{"unavailable: " + firstLine(e.err.Error()), dim}), nil
	}
	return "", e.commits
}

// incomingLines lists the incoming commits of a range in at most limit lines
// of width cells for an overlay, ending with the number of commits not
// listed.
func (m *Model) incomingLines(now time.Time, id domain.RepositoryID, rng app.IncomingRange, limit, width int) []string {
	if limit < 1 {
		return nil
	}
	status, commits := m.incomingStatus(id, rng)
	if status != "" {
		return []string{status}
	}
	shown := len(commits)
	if rng.Behind > shown && shown >= limit || shown > limit {
		shown = limit - 1
	}
	var out []string
	for _, c := range commits[:shown] {
		out = append(out, m.commitLine(now, c, width))
	}
	if more := rng.Behind - shown; more > 0 {
		out = append(out, m.incomingMore(more))
	}
	return out
}
