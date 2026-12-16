package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// cleanupPreview is the confirmation of deleting merged branches. It opens
// at once and reads the branches of every target store in the background; it
// can be confirmed only after every read is finished.
type cleanupPreview struct {
	// hidden counts the marked targets hidden from the list.
	hidden int
	// visible reports whether D opened the preview, for the visible
	// repositories.
	visible bool
	batch   uint64
	// read holds one target per store; plans holds their rows in the same
	// order once they are read.
	read    []domain.Repository
	plans   [][]app.CleanupCandidate
	done    []bool
	pending int
	blocked []app.CleanupCandidate
}

// key returns the batch key k, such as "f", with the same targets as the
// key that opened the preview: uppercase for the visible repositories.
func (p *cleanupPreview) key(k string) string {
	if p.visible {
		return strings.ToUpper(k)
	}
	return k
}

// rows lists the deletable branches first, then the skipped branches and
// repositories, each in target order.
func (p *cleanupPreview) rows() []app.CleanupCandidate {
	var del, skip []app.CleanupCandidate
	for _, plan := range p.plans {
		for _, c := range plan {
			if c.Deletable() {
				del = append(del, c)
			} else {
				skip = append(skip, c)
			}
		}
	}
	return append(append(del, skip...), p.blocked...)
}

// cleanupLoading reports whether the preview of deleting merged branches is
// still reading branches.
func (m *Model) cleanupLoading() bool { return m.cleanup != nil && m.cleanup.pending > 0 }

// openCleanupPreview opens the confirmation of deleting the merged branches
// of targets and starts reading their branches; visible states whether the
// targets are the visible repositories.
func (m *Model) openCleanupPreview(targets []domain.Repository, hidden int, visible bool) {
	read, blocked := app.CleanupTargets(m.repos, targets)
	p := &cleanupPreview{hidden: hidden, visible: visible, read: read, blocked: blocked,
		plans: make([][]app.CleanupCandidate, len(read)), done: make([]bool, len(read)), pending: len(read)}
	if len(read) > 0 {
		js := make([]jobs.Job, len(read))
		// The containment check runs a merge per commit it searches, which
		// can take longer than an inspection in a large store; the preview
		// gets the time the deletion has.
		for i, r := range read {
			js[i] = app.CleanupReadJob(m.app.Git, r, m.app.Config.Git.FetchTimeout)
		}
		p.batch = m.submit(js, m.applyCleanupRead)
	}
	m.cleanup = p
	m.mode, m.overlayIdx = modeCleanupPreview, 0
}

// applyCleanupRead plans the branches of one store of the open preview.
func (m *Model) applyCleanupRead(ev jobs.Event, _ map[domain.RepositoryID]bool) {
	p := m.cleanup
	if p == nil || ev.BatchID != p.batch || !ev.Result.Status.Final() || ev.JobID >= len(p.read) || p.done[ev.JobID] {
		return
	}
	r := p.read[ev.JobID]
	p.done[ev.JobID] = true
	p.pending--
	if plan, ok := ev.Payload.([]app.CleanupCandidate); ok && ev.Result.Error == nil {
		p.plans[ev.JobID] = plan
	} else {
		reason := "reading branches failed"
		if ev.Result.Error != nil {
			reason += ": " + firstLine(ev.Result.Error.Error())
		}
		p.plans[ev.JobID] = []app.CleanupCandidate{{Repository: r, Reason: reason}}
	}
	if p.pending == 0 {
		delete(m.routes, ev.BatchID)
	}
}

// closeCleanup closes the confirmation and stops reading branches.
func (m *Model) closeCleanup() {
	if m.cleanupLoading() {
		m.forget(m.cleanup.batch)
	}
	m.mode = m.focusReturn()
	m.cleanup = nil
}

// dropCleanup closes an open confirmation because a new inventory arrived:
// its plan holds the repositories of the previous one, such as their pinned
// branches. A quit confirmation in front of it stays open.
func (m *Model) dropCleanup() {
	if m.cleanup == nil {
		return
	}
	mode, key := m.mode, m.cleanup.key("d")
	m.closeCleanup()
	if mode == modeConfirmQuit {
		m.mode, m.quitReturn = modeConfirmQuit, m.focusReturn()
	}
	m.setMessage("branch cleanup closed because the inventory changed; press " + key + " again")
}

func (m *Model) keyCleanupPreview(key string) tea.Cmd {
	if m.moveOverlay(key, len(m.cleanup.rows())) {
		return nil
	}
	switch key {
	case "enter", "y":
		if m.cleanupLoading() {
			m.setMessage("still reading branches")
			return nil
		}
		n, started := m.ops.ConfirmCleanup(m.repos, m.cleanup.rows())
		m.notify(n)
		if n.Error {
			return nil
		}
		m.closeCleanup()
		if started {
			m.showBatch(true)
		}
	case "esc", "n", "q":
		m.closeCleanup()
	}
	return nil
}

// Widths of the branch cleanup rows: the name and branch columns of rows
// with server, merge, and age columns, and the width of the longest short
// reason that follows them.
const (
	cleanupNameWidth   = 18
	cleanupBranchWidth = 22
	cleanupMinReason   = 14
)

// cleanupColumns reports whether the rows of the preview have room for the
// server, merge, and age columns.
func cleanupColumns(iw int) bool {
	return iw >= runewidth.StringWidth(cleanupColumnsText("", "", "", "", ""))+cleanupMinReason
}

// cleanupColumnsText lays out the header or a row with the server, merge,
// and age columns, followed by the reason.
func cleanupColumnsText(name, branch, server, merge, age string) string {
	return fmt.Sprintf("%s %s  %-6s  %-10s  %-6s  ",
		runewidth.FillRight(runewidth.Truncate(name, cleanupNameWidth, "…"), cleanupNameWidth),
		runewidth.FillRight(runewidth.Truncate(branch, cleanupBranchWidth, "…"), cleanupBranchWidth),
		server, merge, age)
}

func cleanupServerLabel(s app.CleanupServer) string {
	switch s {
	case app.ServerExists:
		return "exists"
	case app.ServerGone:
		return "gone"
	}
	return "none"
}

func cleanupMergeLabel(k app.CleanupMerge) string {
	switch k {
	case app.MergedByAncestry:
		return "merged"
	case app.MergedByContent:
		return "by content"
	case app.MergeUnchecked:
		return "unchecked"
	}
	return "not merged"
}

// cleanupKeepLabel is the short reason to keep a branch in a row with
// columns; the detail block shows the full reason.
func cleanupKeepLabel(k app.CleanupKeep) string {
	switch k {
	case app.KeepCheckedOut:
		return "checked out"
	case app.KeepPinned:
		return "pinned"
	case app.KeepUnchecked:
		return "needs Git 2.38"
	case app.KeepChangesLeft:
		return "changes left"
	case app.KeepRebase:
		return "rebase running"
	case app.KeepBisect:
		return "bisect running"
	case app.KeepUnpushed:
		return "unpushed"
	case app.KeepOnServer:
		return "on server"
	case app.KeepNoOwnCommits:
		return "no own commits"
	case app.KeepUpdateFirst:
		return "update first"
	case app.KeepSearchLimit:
		return "search limit"
	case app.KeepPartialClone:
		return "partial clone"
	case app.KeepNotMerged:
		return "not merged"
	case app.KeepAlias:
		return "alias"
	}
	return ""
}

// cleanupRow renders a row of the preview like a row of the table: the
// repository in the text color, the branch in its color, the server, merge,
// and age dim, and the short reason of a kept branch as a warning. Without
// room for the columns, the full reason follows the branch.
func (m *Model) cleanupRow(c app.CleanupCandidate, columns, selected bool, iw int) string {
	t := m.theme
	name, branch := domain.Printable(c.Repository.Name), domain.Printable(c.Branch)
	if columns && c.Branch != "" {
		age := ""
		if !c.CommitTime.IsZero() {
			age = commitAge(m.now(), c.CommitTime)
		}
		cells := cleanupColumnsText(name, branch, cleanupServerLabel(c.Server), cleanupMergeLabel(c.Merge), age)
		// The cells are split at their known widths, so each gets its style.
		w := []int{cleanupNameWidth + 1, cleanupBranchWidth + 2}
		nameCell := ansi.Cut(cells, 0, w[0])
		branchCell := ansi.Cut(cells, w[0], w[0]+w[1])
		rest := ansi.Cut(cells, w[0]+w[1], ansi.StringWidth(cells))
		ss := []seg{{nameCell, t.plain}, {branchCell, t.branch}, {rest, t.dim}, {cleanupKeepLabel(c.Keep), t.warn}}
		if c.Finishes() {
			ss[3] = seg{"after switch", t.key}
		}
		return m.listRow(trimSegs(ss), selected, iw)
	}
	if columns {
		// A repository that cannot be planned has its reason in the
		// branch column.
		cell := runewidth.FillRight(runewidth.Truncate(name, cleanupNameWidth, "…"), cleanupNameWidth) + " "
		return m.listRow(trimSegs([]seg{{cell, t.plain}, {c.Reason, t.warn}}), selected, iw)
	}
	ss := []seg{{runewidth.FillRight(runewidth.Truncate(name, 24, "…"), 24) + " ", t.plain},
		{runewidth.Truncate(branch, 32, "…"), t.branch}}
	switch {
	case c.Finishes():
		ss = append(ss, seg{"  after switching to " + domain.Printable(c.Switch.Branch), t.key})
	case !c.Deletable():
		if branch != "" {
			ss = append(ss, seg{"  ", t.plain})
		}
		ss = append(ss, seg{c.Reason, t.warn})
	}
	return m.listRow(trimSegs(ss), selected, iw)
}

// viewCleanupPreview confirms deleting merged branches. The branches to
// delete and to keep are groups, like the rows of the operations view.
func (m *Model) viewCleanupPreview(iw, rows int) (string, []string) {
	t, p := m.theme, m.cleanup
	columns := cleanupColumns(iw)
	all := p.rows()
	deletable, finishing, repos := 0, 0, map[domain.RepositoryID]string{}
	for _, c := range all {
		if c.Deletable() {
			deletable++
			repos[c.Repository.ID] = c.Repository.Name
		}
		if c.Finishes() {
			finishing++
		}
	}
	groups := []listGroup{{title: "Delete", style: t.key}, {title: "Keep", style: t.warn}}
	for i, c := range all {
		g := &groups[1]
		if c.Deletable() {
			g = &groups[0]
		}
		g.rows = append(g.rows, m.cleanupRow(c, columns, i == m.overlayIdx, iw))
		g.indices = append(g.indices, i)
	}
	list, group, selLine := m.groupedList(groups, m.overlayIdx, iw)
	var head []string
	switch {
	case p.pending > 0:
		head = append(head, t.bold.Render(fmt.Sprintf("%s Reading the branches of %d %s…",
			m.spinnerFrame(), len(p.read), plural(len(p.read), "repository", "repositories"))))
	case deletable == 0:
		head = append(head, t.bold.Render("No merged branches to delete."))
	default:
		// A single repository is named, so that d in the focused panel is
		// not taken for deleting the focused item.
		where := fmt.Sprintf("%d repositories", len(repos))
		if len(repos) == 1 {
			for _, name := range repos {
				where = domain.Printable(name)
			}
		}
		head = append(head, t.bold.Render(fmt.Sprintf("Delete %d merged %s in %s?",
			deletable, plural(deletable, "branch", "branches"), where)))
		if finishing > 0 {
			head = append(head, t.bold.Render(fmt.Sprintf("%d of them after switching %s to the default branch.",
				finishing, plural(finishing, "its worktree", "their worktrees"))))
		}
	}
	head = append(head, m.dimLines("Deletes merged local branches, also after squash and rebase merges; remote branches stay.", iw)...)
	if n := notFetchedSince(p.read, m.started); n > 0 {
		head = append(head,
			t.warn.Render(fmt.Sprintf("%d %s not fetched since start; press %s first to find", n,
				plural(n, "repository was", "repositories were"), p.key("f"))),
			t.warn.Render("branches deleted on the server."))
	}
	if p.hidden > 0 {
		head = append(head, t.warn.Render(m.hiddenMarksNotice(p.hidden)))
	}
	if len(list) > 0 {
		head = append(head, "")
		if columns {
			head = append(head, t.dim.Render(strings.TrimRight(cleanupColumnsText("Repository", "Branch", "Server", "Merge", "Age")+"Reason", " ")))
		}
	}
	// While there are rows, the list leaves room for the detail block, so
	// the dialog keeps its height while the selection moves.
	reserve := 0
	if p.pending == 0 && len(all) > 0 {
		reserve = cleanupDetailHeight
	}
	body := append(head, groupWindow(list, group, selLine, min(len(list), max(rows-len(head)-reserve, minListLines)))...)
	if reserve > 0 && rows-len(body) >= reserve && m.overlayIdx < len(all) {
		body = append(body, m.cleanupDetail(all[m.overlayIdx], iw)...)
	}
	return "Delete merged branches", body
}

// cleanupDetailHeight is the height of the detail block: a blank line, the
// title, and four lines.
const cleanupDetailHeight = 6

// cleanupDetail describes the selected row of the preview in
// cleanupDetailHeight lines: the upstream, the default branch, the last
// commit, and the decision of a branch, or the remote, the last fetch, and
// the reason of a repository that cannot be planned. The decision wraps
// into the lines left free, so a reason with its remedy is shown in full.
func (m *Model) cleanupDetail(c app.CleanupCandidate, iw int) []string {
	t, now := m.theme, m.now()
	r := c.Repository
	label := func(name string, value ...string) string {
		return line(m.label(name)) + strings.Join(value, "")
	}
	decision := "keep: " + domain.Printable(c.Reason)
	switch {
	case c.Deletable() && c.RefDelete:
		decision = "delete: compare-and-delete at " + t.warn.Render(shortID(c.CommitID))
	case c.Deletable():
		decision = "delete: git branch -d"
	}
	if sw := c.Switch; c.Finishes() {
		ff := ""
		if sw.From != sw.To {
			ff = ", fast-forwarded to " + t.warn.Render(shortID(sw.To))
		}
		decision = "switch to " + domain.Printable(sw.Branch) + ff + ", then " + decision
	}
	var lines []string
	if c.Branch == "" {
		remote := "none"
		if r.PrimaryRemote != nil {
			remote = domain.Printable(r.PrimaryRemote.Name)
		}
		fetch := m.fetchAge(now, &r)
		lines = []string{
			t.section(r.Name, t.heading, iw),
			label("remote", remote),
			label("fetched", fetch.style.Render(fetch.text)),
		}
	} else {
		upstream := "none"
		if c.Upstream != "" {
			state := "exists"
			if c.Server == app.ServerGone {
				state = "gone"
			}
			fetch := m.fetchAge(now, &r)
			// The fetch age comes first, so a long upstream name cannot
			// truncate it.
			upstream = state + " as of the last fetch " +
				fetch.style.Render("("+cleanupFetchText(&r, fetch.text)+")") + ": " + domain.Printable(c.Upstream)
		}
		commit := ""
		if !c.CommitTime.IsZero() {
			commit = commitAge(now, c.CommitTime) + " · "
		}
		commit += t.warn.Render(shortID(c.CommitID)) + " " + domain.Printable(c.Subject)
		lines = []string{
			t.section(c.Branch+" in "+r.Name, t.heading, iw),
			label("upstream", upstream),
			label("default", m.cleanupDefaultText(c)),
			label("commit", commit),
		}
	}
	// The decision gets the lines left below the blank line and the others.
	wrapped := strings.Split(ansi.Wrap(decision, max(iw-detailLabelWidth, 8), ""), "\n")
	if free := cleanupDetailHeight - 1 - len(lines); len(wrapped) > free {
		wrapped = wrapped[:free]
		wrapped[free-1] = ansi.Truncate(wrapped[free-1]+" …", max(iw-detailLabelWidth, 8), "…")
	}
	lines = append(lines, label("decision", wrapped[0]))
	for _, l := range wrapped[1:] {
		lines = append(lines, strings.Repeat(" ", detailLabelWidth)+l)
	}
	lines = append([]string{""}, lines...)
	for len(lines) < cleanupDetailHeight {
		lines = append(lines, "")
	}
	return lines
}

// cleanupFetchText is the age of the last fetch in the detail block.
func cleanupFetchText(r *domain.Repository, age string) string {
	switch {
	case !r.LastFetch.Valid:
		return "fetch time unknown"
	case r.LastFetch.Value == nil:
		return "never fetched"
	}
	return age
}

// cleanupDefaultText tells how the default branch contains the branch.
func (m *Model) cleanupDefaultText(c app.CleanupCandidate) string {
	def := domain.Printable(c.Default)
	switch c.Merge {
	case app.MergedByAncestry:
		return def + " contains the branch"
	case app.MergedByContent:
		return def + " had all its changes at " + m.theme.warn.Render(shortID(c.ContainedIn)) + ", by content (squash or rebase merge)"
	case app.MergeUnchecked:
		if c.Keep == app.KeepPartialClone {
			return def + " does not contain it by ancestry; the squash check could not run in this partial clone"
		}
		return def + " does not contain it by ancestry; the squash check needs Git 2.38"
	}
	return def + " lacks changes of the branch"
}

// notFetchedSince counts the repositories with remotes whose store was not
// fetched since start. The preview reads local refs only, so a branch
// deleted on the server counts as gone only after a fetch with --prune.
func notFetchedSince(repos []domain.Repository, start time.Time) int {
	n := 0
	for _, r := range repos {
		if !r.Remotes.Valid || len(r.Remotes.Value) == 0 || !r.LastFetch.Valid {
			continue
		}
		if f := r.LastFetch.Value; f == nil || f.Before(start) || r.FetchIncomplete() {
			n++
		}
	}
	return n
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// shortID abbreviates a commit ID to seven characters.
func shortID(id string) string {
	if len(id) > 7 {
		return id[:7]
	}
	return id
}
