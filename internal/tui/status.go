package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/domain"
)

func loaded(r *domain.Repository) bool {
	return !r.Inspected.FinishedAt.IsZero()
}

// stateSegs describes what the count columns cannot show, as symbols in
// four slots, so that a finding stands in the same place in every row:
// a conflict or an operation in progress; no commits, a detached HEAD, or
// a missing or gone upstream; a remote mismatch; and a running, queued, or
// failed operation, or else a stale fetch. A slot whose data is unknown
// shows "?". The detail panel shows each symbol with its text. An
// unavailable entry has no slots but its reason, which the table lets run
// over the empty count columns.
func (m *Model) stateSegs(r *domain.Repository) []seg {
	t, ic := m.theme, m.icons
	if !r.IsAvailable() {
		return []seg{{ic.unavailable + " " + r.Availability.String(), t.err}}
	}
	var slots [4]seg
	unknown := seg{"?", t.warn}
	if loaded(r) {
		// An operation in progress is known even if the worktree is not.
		switch {
		case r.Worktree.Valid && r.Worktree.Value.Conflicts > 0:
			slots[0] = seg{ic.conflict, t.err}
		case r.Operation.Valid && r.Operation.Value != domain.NoOperation:
			slots[0] = seg{ic.operation, t.err.Bold(true)}
		case !r.Worktree.Valid:
			slots[0] = unknown
		}
		if s, ok := m.headSlot(r); ok {
			slots[1] = s
		}
		if r.RemoteMismatch() {
			slots[2] = seg{ic.mismatch, t.warn}
		}
	}
	slots[3] = m.fetchSlot(r)
	widths := stateSlotWidths(ic)
	var out []seg
	for i, s := range slots {
		if i > 0 {
			out = append(out, seg{" ", t.plain})
		}
		s.text += strings.Repeat(" ", max(widths[i]-runewidth.StringWidth(s.text), 0))
		out = append(out, s)
	}
	return out
}

// headSlot is the symbol of the HEAD and upstream slot: no commits, a
// detached HEAD, no upstream, a gone upstream, or "?" if HEAD or upstream
// are unknown; ok is false if there is nothing to report.
func (m *Model) headSlot(r *domain.Repository) (s seg, ok bool) {
	t, ic := m.theme, m.icons
	if !r.Head.Valid || !r.Upstream.Valid {
		return seg{"?", t.warn}, true
	}
	h, u := r.Head.Value, r.Upstream.Value
	switch {
	case h.Unborn:
		return seg{ic.noCommits, t.dim}, true
	case h.Detached:
		return seg{ic.detached, t.warn}, true
	case !u.Configured:
		return seg{ic.noUpstream, t.dim}, true
	case u.Gone:
		return seg{ic.gone, t.warn}, true
	}
	return seg{}, false
}

// fetchSlot is the symbol of the fetch slot: a running or queued operation,
// a failed fetch, the spinner while the repository loads, or a stale fetch.
func (m *Model) fetchSlot(r *domain.Repository) seg {
	if a, ok := m.repoActivity(r); ok {
		return seg{a.symbol, a.style}
	}
	switch {
	case !loaded(r):
		return seg{m.spinnerFrame(), m.theme.dim}
	case r.FetchStale(m.now()):
		return seg{m.icons.stale, m.theme.warn}
	}
	return seg{}
}

// activity is a running or queued operation or a failed fetch of a
// repository: the symbol that the fetch slot shows alone, the text that the
// detail panel adds to it, and the tier of its badge.
type activity struct {
	symbol, text string
	style        lipgloss.Style
	tier         badgeTier
}

// repoActivity returns the activity of r; ok is false if there is none.
func (m *Model) repoActivity(r *domain.Repository) (a activity, ok bool) {
	t, ic := m.theme, m.icons
	if op, status := m.runningOp(r); op != "" {
		if status == domain.StatusRunning {
			return activity{m.spinnerFrame(), runningVerbs[op], t.key, tierQuiet}, true
		}
		return activity{ic.queued, "queued", t.dim, tierQuiet}, true
	}
	if last := m.lastOp(r.ID); last != nil && last.Operation == domain.OperationFetch && last.Status == domain.StatusFailed {
		return activity{ic.failed, "fetch failed", t.err, tierSolid}, true
	}
	return activity{}, false
}

// stateSlotWidths returns the widths of the four state slots: the widest
// symbol that each slot can show in the icon set.
func stateSlotWidths(ic icons) [4]int {
	widest := func(ss ...string) int {
		w := 1
		for _, s := range ss {
			w = max(w, runewidth.StringWidth(s))
		}
		return w
	}
	return [4]int{
		widest(ic.conflict, ic.operation),
		widest(ic.noCommits, ic.detached, ic.noUpstream, ic.gone),
		widest(ic.mismatch),
		widest(append([]string{ic.queued, ic.failed, ic.stale}, ic.spinner...)...),
	}
}

// stateWidth is the width of the State column: its slots and their gaps.
func stateWidth(ic icons) int {
	w := 0
	for _, s := range stateSlotWidths(ic) {
		w += s
	}
	return w + 3
}

// countSegs returns the cells of the count columns: staged, modified
// (including deletions in the worktree), untracked, stash entries, other
// branches, ahead, and behind; local work comes before the relation to the
// upstream. "–" is a known zero and "?" an unknown value. A cell stays empty
// while the repository loads and where the count does not apply, such as
// ahead and behind without an upstream; the state column names the reason.
func (m *Model) countSegs(r *domain.Repository) [][]seg {
	t := m.theme
	out := make([][]seg, colBehind-colStaged+1)
	if !r.IsAvailable() || !loaded(r) {
		return out
	}
	num := func(n int, style lipgloss.Style) []seg {
		if n == 0 {
			return []seg{{"–", t.faint}}
		}
		return []seg{{strconv.Itoa(n), style}}
	}
	unknown := []seg{{"?", t.warn}}
	out[3] = unknown
	if r.Stashes.Valid {
		out[3] = num(r.Stashes.Value, t.warn)
	}
	// With [branches] enabled = false, other branches are not read; the cell
	// stays empty rather than marking every row as unknown.
	switch {
	case r.Branches.Valid:
		style := t.behind
		if r.UnpublishedBranches() > 0 {
			style = t.warn
		}
		out[4] = num(len(r.Branches.Value), style)
	case r.BranchPolicy.Enabled:
		out[4] = unknown
	}
	if r.Worktree.Valid {
		w := r.Worktree.Value
		out[0] = num(w.Staged, t.ahead)
		out[1] = num(w.Modified+w.Deleted, t.dirty)
		out[2] = num(w.Untracked, t.dim)
		if !w.UntrackedChecked {
			out[2] = []seg{{"off", t.dim}}
		}
	} else {
		out[0], out[1], out[2] = unknown, unknown, unknown
	}
	if !r.Head.Valid || !r.Upstream.Valid {
		out[5], out[6] = unknown, unknown
		return out
	}
	h, u := r.Head.Value, r.Upstream.Value
	if h.Unborn || h.Detached || !u.Configured || u.Gone {
		return out
	}
	ahead, behind := t.ahead, t.behind
	if u.Diverged() {
		ahead, behind = t.err, t.err
	}
	out[5], out[6] = num(u.Ahead, ahead), num(u.Behind, behind)
	return out
}

// runningVerbs names a running operation in the state of a row.
var runningVerbs = map[domain.OperationType]string{
	domain.OperationFetch:   "fetching",
	domain.OperationUpdate:  "updating",
	domain.OperationCleanup: "deleting",
}

// storeOp is the first queued or running row of a store in the current
// batch.
type storeOp struct {
	op     domain.OperationType
	status domain.OperationStatus
}

// storeOps returns the first queued or running row of every store in the
// current batch.
func (m *Model) storeOps() map[domain.StoreID]storeOp {
	out := map[domain.StoreID]storeOp{}
	if b := m.ops.Batch(); b != nil {
		for _, row := range b.Rows {
			if _, ok := out[row.Job.StoreID]; !ok && row.Job.StoreID != "" && !row.Result.Status.Final() {
				out[row.Job.StoreID] = storeOp{row.Job.Operation, row.Result.Status}
			}
		}
	}
	return out
}

// runningOp returns the operation that is queued or running for r's store.
// While the table is measured, it uses the rows collected once for all
// repositories instead of searching the batch for each of them.
func (m *Model) runningOp(r *domain.Repository) (domain.OperationType, domain.OperationStatus) {
	if r.StoreID == "" {
		return "", ""
	}
	ops := m.tableOps
	if ops == nil {
		ops = m.storeOps()
	}
	o := ops[r.StoreID]
	return o.op, o.status
}

// relationSeg is the relation of the checked-out branch to its upstream as
// a badge whose tier follows the urgency, or as plain text while the
// repository is unavailable or loading.
func (m *Model) relationSeg(r *domain.Repository) seg {
	s, tier, badge := m.relation(r)
	if !badge {
		return s
	}
	return m.theme.badge(s.text, tier, s.style)
}

// relation describes the relation of the checked-out branch to its
// upstream.
func (m *Model) relation(r *domain.Repository) (s seg, tier badgeTier, badge bool) {
	t, ic := m.theme, m.icons
	if !r.IsAvailable() {
		return seg{"–", t.dim}, tierQuiet, false
	}
	if !loaded(r) {
		return seg{m.spinnerFrame(), t.dim}, tierQuiet, false
	}
	if !r.Head.Valid || !r.Upstream.Valid {
		return seg{"? unknown", t.warn}, tierSoft, true
	}
	h, u := r.Head.Value, r.Upstream.Value
	switch {
	case h.Unborn:
		return seg{ic.noCommits + " no commits", t.dim}, tierQuiet, true
	case h.Detached:
		return seg{ic.detached + " detached", t.warn}, tierSoft, true
	case !u.Configured:
		return seg{ic.noUpstream + " no upstream", t.dim}, tierQuiet, true
	case u.Gone:
		return seg{ic.gone + " upstream gone", t.warn}, tierSoft, true
	case u.Diverged():
		return seg{fmt.Sprintf("%s%d %s%d diverged", ic.ahead, u.Ahead, ic.behind, u.Behind), t.err}, tierSoft, true
	case u.Behind > 0:
		return seg{fmt.Sprintf("%s%d behind", ic.behind, u.Behind), t.behind}, tierSoft, true
	case u.Ahead > 0:
		return seg{fmt.Sprintf("%s%d ahead", ic.ahead, u.Ahead), t.ahead}, tierSoft, true
	}
	return seg{ic.upToDate + " up to date", t.clean}, tierQuiet, true
}

// healthLevel is the health classification of the application (see
// app.HealthOf).
type healthLevel = app.Health

const (
	healthUnknown   = app.HealthUnknown
	healthError     = app.HealthError
	healthCritical  = app.HealthCritical
	healthDirty     = app.HealthDirty
	healthBehind    = app.HealthBehind
	healthAhead     = app.HealthAhead
	healthAttention = app.HealthAttention
	healthOK        = app.HealthOK
)

func (m *Model) healthOf(r *domain.Repository) healthLevel { return m.ops.Health(r, m.now()) }

func stashed(r *domain.Repository) bool { return r.Stashes.Valid && r.Stashes.Value > 0 }

// healthSeg returns the symbol of a health level, and its label for family
// summaries. Other attention is highlighted as a warning only if it involves
// unpublished work (including stash entries), a remote mismatch, a detached
// HEAD, a gone upstream, or a stale fetch.
func (m *Model) healthSeg(l healthLevel, warn bool) (s seg, label string) {
	t, ic := m.theme, m.icons
	switch l {
	case healthError:
		return seg{ic.failed, t.err}, "error"
	case healthCritical:
		return seg{ic.critical, t.err}, "critical"
	case healthDirty:
		return seg{ic.modified, t.dirty}, "dirty"
	case healthBehind:
		return seg{ic.behind, t.behind}, "behind"
	case healthAhead:
		return seg{ic.ahead, t.ahead}, "ahead"
	case healthAttention:
		if warn {
			return seg{ic.attention, t.warn}, "attention"
		}
		return seg{ic.attention, t.behind}, "attention"
	case healthOK:
		return seg{ic.clean, t.clean}, "healthy"
	}
	return seg{"", t.dim}, ""
}

// health returns the symbol of the health column; healthy is true for an
// available, inspected repository without findings.
func (m *Model) health(r *domain.Repository) (s seg, healthy bool) {
	l := m.healthOf(r)
	warn := r.UnpublishedBranches() > 0 || r.RemoteMismatch() || stashed(r) || r.FetchStale(m.now()) ||
		(r.Head.Valid && r.Head.Value.Detached) || (r.Upstream.Valid && r.Upstream.Value.Gone)
	s, _ = m.healthSeg(l, warn)
	return s, l == healthOK
}

// familyHealth returns the health levels of the repositories that match the
// filter, by family.
func (m *Model) familyHealth() map[domain.FamilyID][]healthLevel {
	out := map[domain.FamilyID][]healthLevel{}
	f := m.rowFilter()
	for i := range m.repos {
		r := &m.repos[i]
		if m.matches(f, r, m.marks[r.ID]) {
			out[r.Family] = append(out[r.Family], m.healthOf(r))
		}
	}
	return out
}

// familySummary counts the repositories of a family by health level and
// lists the levels that need attention, most important first. A healthy
// family shows only the healthy symbol.
func (m *Model) familySummary(levels []healthLevel) []seg {
	counts := map[healthLevel]int{}
	for _, l := range levels {
		counts[l]++
	}
	var out []seg
	for l := healthError; l < healthOK; l++ {
		if counts[l] == 0 {
			continue
		}
		s, label := m.healthSeg(l, true)
		if len(out) > 0 {
			out = append(out, seg{"  ", m.theme.plain})
		}
		// Only symbol and count carry the state color, so that the summary
		// stays calm next to the states of the repositories.
		s.text = fmt.Sprintf("%s%d", s.text, counts[l])
		s.style = s.style.Bold(false)
		out = append(out, s, seg{" " + label, m.theme.dim})
	}
	if len(out) == 0 && counts[healthOK] == len(levels) && len(levels) > 0 {
		s, _ := m.healthSeg(healthOK, false)
		out = append(out, s)
	}
	return out
}

// maxBranchLines limits the other branches listed in the detail panel.
const maxBranchLines = 10

// otherBranchLines lists the other local branches that need attention, one
// line per branch; the detail panel limits how many are shown.
func (m *Model) otherBranchLines(r *domain.Repository) []string {
	t, ic := m.theme, m.icons
	now := m.now()
	var out []string
	for _, b := range r.Branches.Value {
		var state seg
		switch b.Reason() {
		case domain.BranchMissing:
			state = seg{ic.unavailable + " missing", t.warn}
		case domain.BranchNoUpstream:
			state = seg{ic.noUpstream + " no upstream", t.warn}
		case domain.BranchGone:
			state = seg{ic.gone + " upstream gone", t.warn}
		case domain.BranchDiverged:
			state = seg{fmt.Sprintf("%s%d %s%d diverged", ic.ahead, b.Ahead, ic.behind, b.Behind), t.err}
		case domain.BranchAhead:
			state = seg{fmt.Sprintf("%s%d", ic.ahead, b.Ahead), t.ahead}
		default:
			state = seg{fmt.Sprintf("%s%d", ic.behind, b.Behind), t.behind}
		}
		l := []seg{{ic.branch + b.Name + "  ", t.branch}, state}
		if !b.Missing {
			l = append(l, seg{" · " + ago(now, b.CommitTime), t.dim})
		}
		out = append(out, line(l...))
	}
	return out
}

// branchSegs names the checked-out branch, or the commit of a detached HEAD.
// The table column is titled, so only the detail panel adds the branch
// symbol. An unavailable entry has no branch and a loading one none yet,
// so the cell stays empty; an unknown HEAD is "?".
func (m *Model) branchSegs(r *domain.Repository, symbol bool) []seg {
	switch {
	case !r.IsAvailable() || !loaded(r):
		return nil
	case !r.Head.Valid:
		return []seg{{"?", m.theme.warn}}
	}
	prefix := ""
	if symbol {
		prefix = m.icons.branch
	}
	h := r.Head.Value
	if h.Detached {
		id := "detached"
		if len(h.CommitID) >= 7 {
			id = h.CommitID[:7]
		}
		return []seg{{prefix + "(" + id + ")", m.theme.warn}}
	}
	return []seg{{prefix + h.Branch, m.theme.branch}}
}

func (m *Model) stateText(r *domain.Repository) string { return plain(m.stateSegs(r)) }
func (m *Model) upstreamText(r *domain.Repository) string {
	s, _, _ := m.relation(r)
	return s.text
}

func (m *Model) spinnerFrame() string {
	f := m.icons.spinner
	return f[m.frame%len(f)]
}

func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%d d ago", int(d.Hours()/24))
	}
	return t.Format("2006-01-02")
}

// commitAge is the age of a commit in the table and commit lists: "now", minutes, hours up to
// two days, days up to two months, then months and years.
func commitAge(now, t time.Time) string {
	d := now.Sub(t)
	days := int(d.Hours() / 24)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	case days < 60:
		return fmt.Sprintf("%d d", days)
	case days < 730:
		return fmt.Sprintf("%d mo", days/30)
	}
	return fmt.Sprintf("%d y", days/365)
}

// followUp describes the current state of a row of a finished update batch
// that was not updated. A row that became eligible or up to date is always
// reported; a row that is still blocked only after the repository was
// inspected again following a Git client session opened from the row.
func (m *Model) followUp(row app.BatchRow) (text string, resolved bool) {
	// The follow-up describes the checked-out branch, not a pinned branch.
	if b := m.ops.Batch(); b == nil || b.Op != domain.OperationUpdate || !b.Done() ||
		row.Result.Status == domain.StatusSucceeded || row.Branch != "" {
		return "", false
	}
	r := m.repo(row.Job.RepositoryID)
	if r == nil || !r.Inspected.FinishedAt.After(row.Result.FinishedAt) {
		return "", false
	}
	switch v := app.Eligibility(*r, m.ops.StoreActivity(r.StoreID)); {
	case v.Eligible():
		return "now eligible", true
	case v.UpToDate():
		return "now up to date", true
	case !row.RevisitedAt.IsZero() && r.Inspected.FinishedAt.After(row.RevisitedAt):
		return "still blocked: " + v.Label(), false
	}
	return "", false
}

// fetchSegs is the fetch line of the detail panel, which explains the fetch
// slot of the State column: a running, queued, or failed operation as a
// badge, or the age of the last fetch, with the stale symbol if it is stale.
func (m *Model) fetchSegs(now time.Time, r *domain.Repository) []seg {
	t := m.theme
	if a, ok := m.repoActivity(r); ok {
		return t.rounded(t.badge(a.symbol+" "+a.text, a.tier, a.style))
	}
	age := m.fetchAge(now, r)
	if r.FetchStale(now) {
		age.text = m.icons.stale + " " + age.text
	}
	return []seg{age}
}

// fetchAge is the age of the last fetch for the labeled detail line; old or
// missing fetches are highlighted. A repository without a remote cannot be
// fetched, so a missing fetch is no warning there.
func (m *Model) fetchAge(now time.Time, r *domain.Repository) seg {
	switch {
	case r.NoRemote():
		return seg{"no remote", m.theme.dim}
	case !r.LastFetch.Valid:
		return seg{"unknown", m.theme.dim}
	case r.LastFetch.Value == nil:
		return seg{"never", m.theme.warn}
	case r.FetchIncomplete():
		// Git touches FETCH_HEAD also for a fetch that fails or still runs,
		// so its age alone would present it as a recent one.
		return seg{"not completed, " + ago(now, *r.LastFetch.Value), m.theme.warn}
	case now.Sub(*r.LastFetch.Value) > domain.StaleFetchAge:
		return seg{ago(now, *r.LastFetch.Value), m.theme.warn}
	}
	return seg{ago(now, *r.LastFetch.Value), m.theme.dim}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
