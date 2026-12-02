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
	batch  uint64
	// read holds one target per store; plans holds their rows in the same
	// order once they are read.
	read    []domain.Repository
	plans   [][]app.CleanupCandidate
	done    []bool
	pending int
	blocked []app.CleanupCandidate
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
// of targets and starts reading their branches.
func (m *Model) openCleanupPreview(targets []domain.Repository, hidden int) {
	if len(targets) == 0 {
		m.setMessage("no repository selected")
		return
	}
	read, blocked := app.CleanupTargets(m.repos, targets)
	p := &cleanupPreview{hidden: hidden, read: read, blocked: blocked,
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
	m.mode = modeNormal
	m.cleanup = nil
}

// dropCleanup closes an open confirmation because a new inventory arrived:
// its plan holds the repositories of the previous one, such as their pinned
// branches. A quit confirmation in front of it stays open.
func (m *Model) dropCleanup() {
	if m.cleanup == nil {
		return
	}
	mode := m.mode
	m.closeCleanup()
	if mode == modeConfirmQuit {
		m.mode, m.quitReturn = modeConfirmQuit, modeNormal
	}
	m.setMessage("branch cleanup closed because the inventory changed; press d again")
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
	return iw >= runewidth.StringWidth(cleanupColumnsText("", "", "", "", "", ""))+cleanupMinReason
}

// cleanupColumnsText lays out a row with the server, merge, and age
// columns, followed by the reason.
func cleanupColumnsText(action, name, branch, server, merge, age string) string {
	return fmt.Sprintf("%s%s %s  %-6s  %-10s  %-6s  ", runewidth.FillRight(action, 10),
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
	}
	return ""
}

// cleanupRowText is the text of a row of the preview: with the server,
// merge, and age columns and the short reason if columns is set and the
// row names a branch, otherwise with the full reason.
func (m *Model) cleanupRowText(c app.CleanupCandidate, columns bool) string {
	action := m.icons.failed + " delete"
	if !c.Deletable() {
		action = "– keep"
	}
	name, branch := domain.Printable(c.Repository.Name), domain.Printable(c.Branch)
	if columns && c.Branch != "" {
		age := ""
		if !c.CommitTime.IsZero() {
			age = commitAge(m.now(), c.CommitTime)
		}
		return strings.TrimRight(cleanupColumnsText(action, name, branch, cleanupServerLabel(c.Server),
			cleanupMergeLabel(c.Merge), age)+cleanupKeepLabel(c.Keep), " ")
	}
	name = runewidth.FillRight(runewidth.Truncate(name, 24, "…"), 24)
	branch = runewidth.Truncate(branch, 32, "…")
	action = runewidth.FillRight(action, 10)
	if c.Deletable() {
		return action + name + " " + branch
	}
	if branch != "" {
		branch += "  "
	}
	return action + name + " " + branch + c.Reason
}

// viewCleanupPreview confirms deleting merged branches.
func (m *Model) viewCleanupPreview(iw, rows int) (string, []string) {
	t, p := m.theme, m.cleanup
	columns := cleanupColumns(iw)
	var list []string
	deletable, repos := 0, map[domain.RepositoryID]bool{}
	for i, c := range p.rows() {
		style := t.warn
		if c.Deletable() {
			deletable++
			repos[c.Repository.ID] = true
			style = t.key
		}
		list = append(list, m.selectable(m.cleanupRowText(c, columns), i == m.overlayIdx, iw, style))
	}
	var head []string
	switch {
	case p.pending > 0:
		head = append(head, t.bold.Render(fmt.Sprintf("%s Reading the branches of %d repositories…",
			m.spinnerFrame(), len(p.read))))
	case deletable == 0:
		head = append(head, t.bold.Render("No merged branches to delete."))
	default:
		head = append(head, t.bold.Render(fmt.Sprintf("Delete %d merged %s in %d %s?",
			deletable, plural(deletable, "branch", "branches"), len(repos), plural(len(repos), "repository", "repositories"))))
	}
	head = append(head,
		t.dim.Render("Deletes local branches whose changes are all in the default branch,"),
		t.dim.Render("also after squash and rebase merges; remote branches stay untouched."),
		t.dim.Render("Branches that are kept are listed with the reason."),
	)
	if n := notFetchedSince(p.read, m.started); n > 0 {
		head = append(head,
			t.warn.Render(fmt.Sprintf("%d %s not fetched since start; press f first to find", n,
				plural(n, "repository was", "repositories were"))),
			t.warn.Render("branches deleted on the server."))
	}
	if p.hidden > 0 {
		head = append(head, t.warn.Render(m.hiddenMarksNotice(p.hidden)))
	}
	if len(list) > 0 {
		head = append(head, "")
		if columns {
			head = append(head, t.dim.Render(strings.TrimRight(cleanupColumnsText("", "", "", "Server", "Merge", "Age")+"Reason", " ")))
		}
	}
	// While there are rows, the list leaves room for the detail block, so
	// the dialog keeps its height while the selection moves.
	reserve := 0
	all := p.rows()
	if p.pending == 0 && len(all) > 0 {
		reserve = cleanupDetailHeight
	}
	body := append(head, window(list, m.overlayIdx, min(len(list), max(rows-len(head)-reserve, 3)))...)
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
		return t.dim.Render(runewidth.FillRight(name, 13)) + strings.Join(value, "")
	}
	decision := "keep: " + c.Reason
	switch {
	case c.Deletable() && c.RefDelete:
		decision = "delete: compare-and-delete at " + shortID(c.CommitID)
	case c.Deletable():
		decision = "delete: git branch -d"
	}
	var lines []string
	if c.Branch == "" {
		remote := "none"
		if r.PrimaryRemote != nil {
			remote = domain.Printable(r.PrimaryRemote.Name)
		}
		fetch := m.fetchAge(now, &r)
		lines = []string{
			t.panelTitle.Render(domain.Printable(r.Name)),
			label("Remote", remote),
			label("Fetched", fetch.style.Render(fetch.text)),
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
		commit += shortID(c.CommitID) + " " + domain.Printable(c.Subject)
		lines = []string{
			t.panelTitle.Render(domain.Printable(c.Branch) + " in " + domain.Printable(r.Name)),
			label("Upstream", upstream),
			label("Default", cleanupDefaultText(c)),
			label("Last commit", commit),
		}
	}
	// The decision gets the lines left below the blank line and the others.
	wrapped := strings.Split(ansi.Wrap(domain.Printable(decision), max(iw-13, 8), ""), "\n")
	if free := cleanupDetailHeight - 1 - len(lines); len(wrapped) > free {
		wrapped = wrapped[:free]
		wrapped[free-1] = ansi.Truncate(wrapped[free-1]+" …", max(iw-13, 8), "…")
	}
	lines = append(lines, label("Decision", wrapped[0]))
	for _, l := range wrapped[1:] {
		lines = append(lines, strings.Repeat(" ", 13)+l)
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
func cleanupDefaultText(c app.CleanupCandidate) string {
	def := domain.Printable(c.Default)
	switch c.Merge {
	case app.MergedByAncestry:
		return def + " contains the branch"
	case app.MergedByContent:
		return def + " had all its changes at " + shortID(c.ContainedIn) + ", by content (squash or rebase merge)"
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
		if f := r.LastFetch.Value; f == nil || f.Before(start) {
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
