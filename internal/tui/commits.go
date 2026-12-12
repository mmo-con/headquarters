package tui

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// detailFocus is the item selected in the focused detail panel: a change,
// a commit, or another branch. The focus is tied to the key of the item,
// so it stays on it when the lists are read again; section and item are
// those of its last listing.
type detailFocus struct {
	repo    domain.RepositoryID
	key     string
	section detailKind
	item    panelItem
	// want is the list that J or K kept the focus in, while the commit
	// lists of the repository are still being read; once they are, the
	// focus moves to its first item. wanted reports that it applies.
	want   detailKind
	wanted bool
}

// commitID returns the ID of the focused commit, or "" if the focus is on
// another item or there is none.
func (f *detailFocus) commitID() string {
	if f == nil || !f.item.isCommit() {
		return ""
	}
	return f.item.commit.ID
}

// change returns the focused changed file, or nil.
func (f *detailFocus) change() *domain.Change {
	if f == nil {
		return nil
	}
	return f.item.change
}

// title names the focused item in the title of a menu.
func (f *detailFocus) title() string {
	switch {
	case f.item.change != nil:
		return domain.Printable(f.item.change.Path)
	case f.item.branch != nil:
		return domain.Printable(f.item.branch.Name)
	}
	return f.item.commit.ShortID
}

// commitKey identifies the details of a commit; the commit ID fixes them,
// the store tells where they can be read.
type commitKey struct {
	store  domain.StoreID
	commit string
}

type commitEntry struct {
	details domain.CommitDetails
	err     error
}

// diffKey identifies the diff of a changed file: the repository, whose
// worktree it is, since linked worktrees of one store have changes of their
// own; the key of the item; and the generation of the inspection that
// listed it, so that a new inspection reads the diff again.
type diffKey struct {
	repo       domain.RepositoryID
	item       string
	generation uint64
}

type diffEntry struct {
	diff domain.FileDiff
	err  error
}

// diffRequest is the diff job for the focused change.
type diffRequest struct {
	batch uint64
	key   diffKey
}

// commitRequest is the commit job for the focused commit.
type commitRequest struct {
	batch uint64
	key   commitKey
}

// commitBoxFiles is the number of files the commit box keeps when the
// message needs the room.
const commitBoxFiles = 5

// focusItems moves the focus into the detail panel, onto the first item.
func (m *Model) focusItems() {
	if r, listed := m.focusable(); len(listed) > 0 {
		m.setFocus(r, listed[0])
		m.mode = modeDetail
	}
}

// focusLastSection moves the focus onto the first commit of the last
// section of the detail panel, the way back of Tab.
func (m *Model) focusLastSection() {
	if r, listed := m.focusable(); len(listed) > 0 {
		last := listed[len(listed)-1].section
		m.setFocus(r, listed[slices.IndexFunc(listed, func(it panelItem) bool { return it.section == last })])
		m.mode = modeDetail
	}
}

// focusable returns the repository under the cursor and the items of its
// detail panel; without items it says why the focus stays in the table.
func (m *Model) focusable() (*domain.Repository, []panelItem) {
	r := m.current()
	if r == nil || m.currentRow().count > 0 {
		m.setMessage("select a repository to inspect its details")
		return nil, nil
	}
	listed := m.panelItems(r)
	if len(listed) == 0 {
		m.setMessage("nothing to inspect")
	}
	return r, listed
}

func (m *Model) setFocus(r *domain.Repository, it panelItem) {
	if m.focus == nil || m.focus.key != it.key() || m.focus.repo != r.ID {
		m.zoomTop = 0
	}
	m.focus = &detailFocus{repo: r.ID, key: it.key(), section: it.section, item: it}
}

// focusRow focuses the repository of row i, in the list section, or on its
// first item until its commit lists are read; it reports false if the
// repository has no items to focus.
func (m *Model) focusRow(i int, section detailKind) bool {
	if i < 0 || i >= len(m.rows) || m.rows[i].count > 0 {
		return false
	}
	r := m.repo(m.rows[i].id)
	if r == nil {
		return false
	}
	items := m.panelItems(r)
	if len(items) == 0 {
		return false
	}
	m.moveRepoCursor(i)
	j := slices.IndexFunc(items, func(it panelItem) bool { return it.section == section })
	m.setFocus(r, items[max(j, 0)])
	if j < 0 {
		m.focus.want, m.focus.wanted = section, true
	}
	return true
}

// focusableRow returns the first row from start on in direction step (-1
// or 1) whose repository has items to focus, or -1.
func (m *Model) focusableRow(start, step int) int {
	for i := start; i >= 0 && i < len(m.rows); i += step {
		if r := m.repo(m.rows[i].id); m.rows[i].count == 0 && r != nil && len(m.panelItems(r)) > 0 {
			return i
		}
	}
	return -1
}

// leaveFocus returns the focus to the table, also from an overlay opened in
// the focused panel or from the quit dialog opened there.
func (m *Model) leaveFocus() {
	m.focus = nil
	m.zoom, m.zoomTop = false, 0
	if m.mode == modeDetail || m.mode == modeCopy || m.mode == modeLaunchers || m.mode == modeHelp {
		m.mode = modeNormal
	}
	if m.quitReturn == modeDetail || m.quitReturn == modeCopy || m.quitReturn == modeLaunchers || m.quitReturn == modeHelp {
		m.quitReturn = modeNormal
	}
}

// focusReturn is the mode that closing an overlay returns to.
func (m *Model) focusReturn() mode {
	if m.focus != nil {
		return modeDetail
	}
	return modeNormal
}

// syncFocus keeps the focus on its item after the lists changed. An item
// that is gone moves the focus to the top of its section, or to the first
// item if the section is gone too; without items, the focus returns to the
// table. While a list is being read, its commits are not
// gone yet, so the focus waits.
func (m *Model) syncFocus() {
	f := m.focus
	if f == nil {
		return
	}
	r := m.current()
	if r == nil || r.ID != f.repo {
		m.moveOn(f)
		return
	}
	if m.historyPending != nil || m.incomingPending != nil || m.outgoingPending != nil {
		return
	}
	listed := m.panelItems(r)
	if len(listed) == 0 {
		m.leaveFocus()
		return
	}
	i := slices.IndexFunc(listed, func(it panelItem) bool { return it.key() == f.key })
	if f.wanted && (i < 0 || listed[i].section != f.want) {
		if j := slices.IndexFunc(listed, func(it panelItem) bool { return it.section == f.want }); j >= 0 {
			i = j
		}
	}
	if i < 0 {
		i = max(slices.IndexFunc(listed, func(it panelItem) bool { return it.section == f.section }), 0)
		// The zoomed box showed the item that is gone.
		m.zoom, m.zoomTop = false, 0
	}
	m.setFocus(r, listed[i])
}

// moveOn focuses the repository now selected, or the next one with items,
// after the repository of the focus f left the list, such as a dirty one
// after is:dirty once its changes are committed; the triage goes on in the
// same list. Without such a repository, the focus returns to the table.
func (m *Model) moveOn(f *detailFocus) {
	i := m.focusableRow(m.cursor, 1)
	if i < 0 {
		i = m.focusableRow(m.cursor-1, -1)
	}
	if !m.focusRow(i, f.section) {
		m.leaveFocus()
		return
	}
	if old := m.repo(f.repo); old != nil {
		m.setMessage(old.Name + " left the list; on to " + m.current().Name)
	}
}

// requestCommit reads the details of the focused commit unless they are
// cached. Like the commit lists, a request for another commit is
// cancelled, so moving through the lines starts at most one Git process at
// a time.
func (m *Model) requestCommit() {
	f, r := m.focus, m.current()
	if f.commitID() == "" || r == nil || !r.IsAvailable() {
		return
	}
	key := commitKey{store: r.StoreID, commit: f.commitID()}
	if _, ok := m.commits[key]; ok {
		return
	}
	if p := m.commitPending; p != nil {
		if p.key == key {
			return
		}
		m.forget(p.batch)
	}
	job := app.CommitJob(m.app.Git, *r, f.commitID(), m.app.Config.Git.InspectionTimeout)
	m.commitPending = &commitRequest{batch: m.submit([]jobs.Job{job}, m.applyCommit), key: key}
}

// diffKeyOf is the cache key of the diff of the change c of r.
func diffKeyOf(r *domain.Repository, c domain.Change) diffKey {
	return diffKey{repo: r.ID, item: changeKey(c), generation: r.Inspected.Generation}
}

// requestDiff reads the diff of the focused change unless it is cached.
// Like the commit details, a request for another file is cancelled, so
// moving through the files starts at most one Git process at a time.
func (m *Model) requestDiff() {
	f, r := m.focus, m.current()
	if f == nil || f.item.change == nil || r == nil || !r.IsAvailable() {
		return
	}
	key := diffKeyOf(r, *f.item.change)
	if _, ok := m.diffs[key]; ok {
		return
	}
	if p := m.diffPending; p != nil {
		if p.key == key {
			return
		}
		m.forget(p.batch)
	}
	unborn := r.Head.Valid && r.Head.Value.Unborn
	job := app.DiffJob(m.app.Git, *r, *f.item.change, unborn, m.app.Config.Git.InspectionTimeout)
	m.diffPending = &diffRequest{batch: m.submit([]jobs.Job{job}, m.applyDiff), key: key}
}

// applyDiff stores the result of the pending diff request and forgets the
// diffs of earlier inspections of the repository, so that the cache holds
// the diffs of one inspection per repository.
func (m *Model) applyDiff(ev jobs.Event, _ map[domain.RepositoryID]bool) {
	p := m.diffPending
	if p == nil || !ev.Result.Status.Final() {
		return
	}
	m.diffPending = nil
	delete(m.routes, ev.BatchID)
	payload, ok := ev.Payload.(app.DiffPayload)
	if !ok {
		return
	}
	for k := range m.diffs {
		if k.repo == p.key.repo && k.generation != p.key.generation {
			delete(m.diffs, k)
		}
	}
	m.diffs[p.key] = diffEntry{diff: payload.Diff, err: ev.Result.Error}
}

// applyCommit stores the result of the pending commit request.
func (m *Model) applyCommit(ev jobs.Event, _ map[domain.RepositoryID]bool) {
	p := m.commitPending
	if p == nil || !ev.Result.Status.Final() {
		return
	}
	m.commitPending = nil
	delete(m.routes, ev.BatchID)
	payload, ok := ev.Payload.(app.CommitPayload)
	if !ok || payload.Commit != p.key.commit {
		return
	}
	m.commits[p.key] = commitEntry{details: payload.Details, err: ev.Result.Error}
}

// dropCommits forgets the pending request and the cached details.
func (m *Model) dropCommits() {
	if p := m.commitPending; p != nil {
		m.forget(p.batch)
		m.commitPending = nil
	}
	m.commits = map[commitKey]commitEntry{}
	if p := m.diffPending; p != nil {
		m.forget(p.batch)
		m.diffPending = nil
	}
	m.diffs = map[diffKey]diffEntry{}
}

// detailRows is the number of lines inside the detail panel.
func (m *Model) detailRows() int {
	h := m.mainHeight()
	if m.width >= wideLayout {
		return h - 1 - panelGap(h)
	}
	dh := m.stackedDetailsHeight(h, m.focus != nil)
	return dh - 1 - panelGap(dh)
}

func (m *Model) keyDetail(key string) tea.Cmd {
	r := m.current()
	if m.focus == nil || r == nil {
		m.leaveFocus()
		return nil
	}
	if m.zoom && m.keyZoom(key) {
		return nil
	}
	listed := m.panelItems(r)
	i := slices.IndexFunc(listed, func(it panelItem) bool { return it.key() == m.focus.key })
	move := func(j int) {
		if len(listed) > 0 {
			m.setFocus(r, listed[min(max(j, 0), len(listed)-1)])
		}
	}
	// sectionStart returns the first line of the section of line j.
	sectionStart := func(j int) int {
		return slices.IndexFunc(listed, func(it panelItem) bool { return it.section == listed[j].section })
	}
	switch key {
	case "j", "down":
		move(i + 1)
	case "k", "up":
		move(max(i-1, 0))
	case "g", "home":
		move(0)
	case "G", "end":
		move(len(listed) - 1)
	case "pgdown":
		move(i + max(m.detailRows()-1, 1))
	case "pgup":
		move(i - max(m.detailRows()-1, 1))
	case "]", "tab":
		// ] stops in the last section; Tab goes on to the table, which
		// closes the ring of Tab and Shift+Tab.
		next := -1
		for j := i + 1; i >= 0 && j < len(listed); j++ {
			if listed[j].section != listed[i].section {
				next = j
				break
			}
		}
		switch {
		case next >= 0:
			move(next)
		case key == "tab":
			m.leaveFocus()
		}
	case "[", "shift+tab":
		switch {
		case i >= 0 && sectionStart(i) > 0:
			move(sectionStart(sectionStart(i) - 1))
		case key == "shift+tab":
			m.leaveFocus()
		}
	case "i":
		// As in the table, i hides the detail panel; the box takes its room
		// and scrolls, since the items it would move between are hidden.
		m.zoom, m.zoomTop = true, 0
	case "J":
		m.stepRepository(1)
	case "K":
		m.stepRepository(-1)
	case "r":
		m.refresh([]domain.RepositoryID{r.ID})
		m.setMessage("refreshing " + r.Name)
	case "esc", "c", "q":
		m.leaveFocus()
	case "enter":
		if m.focus.commitID() == "" {
			return m.openGitClient(r)
		}
		return m.openCommitViewer(r)
	case "y":
		m.mode, m.overlayIdx = modeCopy, 0
	case "o":
		m.openLaunchers()
	case "?":
		m.mode, m.overlayIdx = modeHelp, 0
	}
	return nil
}

// stepRepository selects the next repository row of the table in direction
// step (-1 or 1) and keeps the focus in the panel: on the first item of the
// same list, or of the first list with items. Family rows and repositories
// without items, such as unavailable ones, are skipped; at the ends of the
// table, the status line says so.
func (m *Model) stepRepository(step int) {
	section := m.focus.section
	if m.focus.wanted {
		section = m.focus.want
	}
	if m.focusRow(m.focusableRow(m.cursor+step, step), section) {
		return
	}
	if step > 0 {
		m.setMessage("last repository")
	} else {
		m.setMessage("first repository")
	}
}

// openCommitViewer gives the terminal to the commit viewer.
func (m *Model) openCommitViewer(r *domain.Repository) tea.Cmd {
	if !r.IsAvailable() {
		m.setError(r.Name + " is " + r.Availability.String())
		return nil
	}
	cmd, err := m.app.CommitViewerCommand(*r, m.focus.commitID())
	if err != nil {
		m.setError(err.Error())
		return nil
	}
	return m.handover(*r, m.app.CommitViewer.Name(), cmd, false, false)
}

// commitCopyItems returns the values of the focused commit that can be
// copied; the reference and the author once the details of the commit are
// read. The message is not offered, because the clipboard refuses line
// breaks (ADR 0010).
func (m *Model) commitCopyItems() []copyItem {
	c := m.focus.item.commit
	items := []copyItem{
		{key: "c", title: "Commit ID", label: "commit ID", value: c.ID},
		{key: "s", title: "Short ID", label: "short commit ID", value: c.ShortID},
		{key: "t", title: "Subject", label: "subject", value: c.Subject},
	}
	if r := m.current(); r != nil {
		if e, ok := m.commits[commitKey{store: r.StoreID, commit: c.ID}]; ok && e.err == nil {
			d := e.details
			// The form of git log --format=reference. Git dates it in the
			// author's time zone, which %at does not keep; the local date is
			// the one the commit box shows.
			items = append(items, copyItem{key: "r", title: "Reference", label: "commit reference",
				value: fmt.Sprintf("%s (%s, %s)", c.ShortID, c.Subject, d.AuthorTime.Local().Format(time.DateOnly))})
			if d.Author != "" && d.AuthorEmail != "" {
				items = append(items, copyItem{key: "a", title: "Author", label: "author", value: d.Author + " <" + d.AuthorEmail + ">"})
			}
			if d.Author != "" {
				items = append(items, copyItem{key: "n", title: "Author name", label: "author name", value: d.Author})
			}
			if d.AuthorEmail != "" {
				items = append(items, copyItem{key: "e", title: "Author email", label: "author email", value: d.AuthorEmail})
			}
		}
	}
	return checkCopyItems(items)
}

// emailSeg shows an email address in angle brackets after a name, or
// nothing if it is empty.
func emailSeg(email string, style lipgloss.Style) []seg {
	if email == "" {
		return nil
	}
	return []seg{{" <" + email + ">", style}}
}

// keyZoom scrolls the zoomed box; i, Esc, and q return to the panel. It
// reports whether it handled key; other keys act as in the panel.
func (m *Model) keyZoom(key string) bool {
	page := max(m.zoomRows()-1, 1)
	switch key {
	case "j", "down":
		m.zoomTop++
	case "k", "up":
		m.zoomTop--
	case "pgdown", " ":
		m.zoomTop += page
	case "pgup":
		m.zoomTop -= page
	case "g", "home":
		m.zoomTop = 0
	case "G", "end":
		m.zoomTop = math.MaxInt / 2
	case "i", "esc", "q":
		m.zoom, m.zoomTop = false, 0
		return true
	default:
		return false
	}
	lines, _ := m.itemLines(m.width-2, m.zoomRows())
	m.zoomTop = min(max(m.zoomTop, 0), max(len(lines)-m.zoomRows(), 0))
	return true
}

// zoomRows is the number of lines inside the zoomed box.
func (m *Model) zoomRows() int {
	h := m.mainHeight()
	return max(h-1-panelGap(h), 1)
}

// itemBox shows the focused item in place of the table, or zoomed in the
// whole main area. Its title names the item, its list, and its position
// there.
func (m *Model) itemBox(w, h int) []string {
	f := m.focus
	r := m.current()
	if f == nil || r == nil {
		return m.panel("Details", "", nil, w, h, false, nil)
	}
	info := m.theme.dim.Render(domain.Printable(m.focusPosition(r)))
	rows := h - 1 - panelGap(h)
	lines, titles := m.itemLines(w-2, rows)
	if m.zoom {
		top := min(m.zoomTop, max(len(lines)-rows, 0))
		lines = lines[top:]
		var shifted []int
		for _, i := range titles {
			if i >= top {
				shifted = append(shifted, i-top)
			}
		}
		titles = shifted
	} else if len(lines) > rows && rows > 0 {
		// The last line says what is left out and how to see it.
		keep := rows - 1
		hint := fmt.Sprintf("… %d more lines · i shows all", len(lines)-keep)
		lines = append(lines[:keep:keep], line(seg{hint, m.theme.dim}))
		titles = slices.DeleteFunc(titles, func(i int) bool { return i >= keep })
	}
	title := "Commit " + f.item.commit.ShortID
	switch {
	case f.item.change != nil:
		// The path stays visible while the zoomed box scrolls.
		title = "File " + shortenPath(domain.Printable(f.item.change.Path), max(w-ansi.StringWidth(info)-12, 10))
	case f.item.branch != nil:
		title = "Branch " + domain.Printable(f.item.branch.Name)
	}
	return m.panel(title, info, lines, w, h, false, m.bands(titles...))
}

// itemLines returns the lines of the box of the focused item for a content
// width of iw cells, and the indexes of its section titles; a commit box
// fits rows lines unless the box is zoomed, which shows all its lines.
func (m *Model) itemLines(iw, rows int) ([]string, []int) {
	f, r := m.focus, m.current()
	switch {
	case f == nil || r == nil:
		return nil, nil
	case f.item.change != nil:
		return m.changeBoxLines(r, *f.item.change, iw), nil
	case f.item.branch != nil:
		return m.branchBoxLines(*f.item.branch, iw), nil
	}
	if m.zoom {
		rows = math.MaxInt / 2
	}
	return m.commitBoxLines(r, iw, rows)
}

// changeStates names the status letters of a side of a change.
var changeStates = map[byte]string{'M': "modified", 'T': "type changed", 'A': "added", 'D': "deleted", 'R': "renamed",
	'C': "copied"}

// conflictStates names the status letters of a conflict, as git status
// does.
var conflictStates = map[string]string{"DD": "both deleted", "AU": "added by us", "UD": "deleted by them",
	"UA": "added by them", "DU": "deleted by us", "AA": "both added", "UU": "both modified"}

// changeBoxLines shows a focused change: its full path, the original path
// of a rename, and the state of the index and the worktree in words.
func (m *Model) changeBoxLines(r *domain.Repository, c domain.Change, iw int) []string {
	t := m.theme
	var out []string
	labeled := func(label, value string, style lipgloss.Style) {
		for i, l := range strings.Split(ansi.Hardwrap(domain.Printable(value), max(iw-detailLabelWidth, 10), true), "\n") {
			if i > 0 {
				label = ""
			}
			out = append(out, line(m.label(label), seg{l, style}))
		}
	}
	labeled("path", c.Path, t.bold)
	if c.OrigPath != "" {
		labeled("from", c.OrigPath, t.dim)
	}
	xy := string([]byte{c.Index, c.Worktree})
	switch {
	case c.Conflict:
		state := conflictStates[xy]
		if state == "" {
			state = xy
		}
		labeled("conflict", state, t.err)
	case c.Index == '?':
		labeled("worktree", "untracked", t.dim)
	default:
		if s, ok := changeStates[c.Index]; ok {
			labeled("staged", s, t.ahead)
		}
		if s, ok := changeStates[c.Worktree]; ok {
			labeled("worktree", s, t.dirty)
		}
		if c.Index != '.' && c.Worktree != '.' {
			out = append(out, "", line(seg{"partially staged: the index and the worktree differ", t.dim}))
		}
	}
	if c.Submodule {
		labeled("kind", "submodule", t.dim)
	}
	if r.Location.WorktreeRoot != "" {
		out = append(out, "", line(m.label("in"), seg{shortenHome(r.Location.WorktreeRoot), t.dim}))
	}
	return append(append(out, ""), m.diffLines(r, c, iw)...)
}

// diffLines shows the diff of the change c of r, read without color and
// colored here by the first character of each line, so that no escape
// sequence of the file reaches the terminal. Tabs are expanded, and long
// lines are cut at the edge.
func (m *Model) diffLines(r *domain.Repository, c domain.Change, iw int) []string {
	t := m.theme
	e, ok := m.diffs[diffKeyOf(r, c)]
	switch {
	case !ok:
		return []string{line(seg{"loading diff…", t.dim})}
	case e.err != nil:
		return []string{line(seg{"diff unavailable: " + firstLine(e.err.Error()), t.warn})}
	case e.diff.Unread != "":
		return []string{line(seg{e.diff.Unread, t.dim})}
	case e.diff.Binary:
		return []string{line(seg{"binary file; its changes are not shown", t.dim})}
	case len(e.diff.Lines) == 0:
		// Such as a staged file that is gone from the worktree again.
		return []string{line(seg{"no difference to HEAD in the worktree", t.dim})}
	}
	var out []string
	var oldMode, newMode string
	header := true
	// next is the number of the next line in the new file, 0 before the
	// first hunk; numbers are gw cells wide.
	next, gw := 0, numberWidth(e.diff.Lines)
	for _, l := range e.diff.Lines {
		if header && isDiffHeader(l) {
			// The box names the file, its state, and a rename already.
			if v, ok := strings.CutPrefix(l, "old mode "); ok {
				oldMode = v
			} else if v, ok := strings.CutPrefix(l, "new mode "); ok {
				newMode = v
			}
			continue
		}
		header = false
		if g := hunkPattern.FindStringSubmatch(l); g != nil {
			out = append(out, m.hunkRule(g[3], iw))
			next, _ = strconv.Atoi(g[1])
			continue
		}
		// A line of the new file gets its number; a removed line, which the
		// new file lacks, and a note such as "\ No newline at end of file"
		// get blanks.
		number := ""
		if next > 0 {
			number = strings.Repeat(" ", gw+1)
			if l != "" && (l[0] == '+' || l[0] == ' ') {
				number = fmt.Sprintf("%*d ", gw, next)
				next++
			}
		}
		style, body, changed := t.dim, l, false
		switch {
		case strings.HasPrefix(l, "+"):
			style, changed = t.added, true
		case strings.HasPrefix(l, "-"):
			style, changed = t.removed, true
		case strings.HasPrefix(l, " "):
			style = t.plain
		}
		// The tint tells added and removed lines apart, so the markers give
		// way; without it, they are the only sign.
		if t.tinted && (changed || strings.HasPrefix(l, " ")) {
			body = l[1:]
		}
		w := max(iw-runewidth.StringWidth(number), 1)
		text := runewidth.Truncate(domain.Printable(expandTabs(body)), w, "…")
		if t.tinted && changed {
			text = runewidth.FillRight(text, w)
		}
		out = append(out, line(seg{number, t.dim}, seg{text, style}))
	}
	if oldMode != "" && newMode != "" {
		out = append([]string{line(seg{domain.Printable("mode " + oldMode + " → " + newMode), t.plain})}, out...)
	}
	if len(out) == 0 {
		// Such as a rename without changes to the content.
		out = append(out, line(seg{"no changes to the content", t.dim}))
	}
	if e.diff.Truncated {
		out = append(out, line(seg{fmt.Sprintf("… diff cut at %d lines or 1 MiB; the Git client shows all of it",
			domain.MaxDiffLines), t.dim}))
	}
	return out
}

// diffHeaders are the starts of the lines that git diff writes before the
// first hunk of a file.
var diffHeaders = []string{"diff --git ", "index ", "--- ", "+++ ", "old mode ", "new mode ", "new file mode ",
	"deleted file mode ", "similarity index ", "dissimilarity index ", "rename from ", "rename to ", "copy from ", "copy to "}

// isDiffHeader reports whether l is a line of the header of a file diff.
func isDiffHeader(l string) bool {
	return slices.ContainsFunc(diffHeaders, func(p string) bool { return strings.HasPrefix(l, p) })
}

// hunkPattern matches a hunk header and captures the first line in the new
// file, the number of its lines there, and the context, such as the
// enclosing function.
var hunkPattern = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@ ?(.*)$`)

// numberWidth returns the width of the largest line number of the new file
// in the hunks of a diff.
func numberWidth(lines []string) int {
	most := 0
	for _, l := range lines {
		if g := hunkPattern.FindStringSubmatch(l); g != nil {
			start, _ := strconv.Atoi(g[1])
			n := 1
			if g[2] != "" {
				n, _ = strconv.Atoi(g[2])
			}
			most = max(most, start, start+n-1)
		}
	}
	return len(strconv.Itoa(most))
}

// hunkRule shows a hunk header as a rule over w cells with the context of
// the hunk; the line numbers stand beside the lines.
func (m *Model) hunkRule(context string, w int) string {
	t := m.theme
	ctx := strings.TrimSpace(domain.Printable(expandTabs(context)))
	if ctx == "" || w < 8 {
		return line(seg{strings.Repeat("─", w), t.dim})
	}
	ctx = runewidth.Truncate(ctx, w-4, "…")
	rest := max(w-4-runewidth.StringWidth(ctx), 0)
	return line(seg{"── ", t.dim}, seg{ctx, t.heading}, seg{" " + strings.Repeat("─", rest), t.dim})
}

// tabWidth is the distance of the tab stops in a diff.
const tabWidth = 4

// expandTabs replaces tabs with spaces up to the next tab stop.
func expandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	col := 0
	for _, r := range s {
		if r == '\t' {
			n := tabWidth - col%tabWidth
			b.WriteString(strings.Repeat(" ", n))
			col += n
			continue
		}
		b.WriteRune(r)
		col++
	}
	return b.String()
}

// branchBoxLines shows a focused other branch: its upstream, its latest
// commit, and why it is listed.
func (m *Model) branchBoxLines(b domain.BranchState, iw int) []string {
	t := m.theme
	now := m.now()
	name := []seg{m.label("branch"), {m.icons.branch + b.Name, t.branch}}
	if b.Pinned {
		name = append(name, seg{"  pinned", t.dim})
	}
	out := []string{line(name...)}
	if b.Upstream != "" {
		out = append(out, line(m.label("upstream"), seg{b.Upstream, t.dim}))
	} else {
		out = append(out, line(m.label("upstream"), seg{"none", t.dim}))
	}
	out = append(out, line(m.label("state"), seg{branchReasonText(b), t.warn}))
	if !b.Missing {
		out = append(out, "", m.commitLine(now, domain.CommitSummary{ID: b.CommitID, ShortID: b.ShortID, Author: b.Author,
			Time: b.CommitTime, Subject: b.Subject}, iw))
	}
	return out
}

// branchReasonText states why another branch is listed.
func branchReasonText(b domain.BranchState) string {
	commits := func(n int) string { return fmt.Sprintf("%d %s", n, plural(n, "commit", "commits")) }
	switch b.Reason() {
	case domain.BranchMissing:
		return "the pinned branch does not exist"
	case domain.BranchNoUpstream:
		return "no upstream: its commits are only local"
	case domain.BranchGone:
		return "its upstream was deleted on the server"
	case domain.BranchDiverged:
		return fmt.Sprintf("%s ahead of and %s behind its upstream", commits(b.Ahead), commits(b.Behind))
	case domain.BranchAhead:
		return commits(b.Ahead) + " ahead of its upstream, not pushed"
	case domain.BranchBehind:
		return commits(b.Behind) + " behind its upstream"
	}
	return "up to date"
}

// focusPosition names the list of the focused commit and its position in
// it, such as "incoming · 2 of 5".
func (m *Model) focusPosition(r *domain.Repository) string {
	name := map[detailKind]string{detailChange: "changes", detailOutgoing: "outgoing", detailBranch: "branches",
		detailIncoming: "incoming", sectionRecent: "recent"}[m.focus.section]
	n, at := 0, 0
	for _, it := range m.panelItems(r) {
		if it.section != m.focus.section {
			continue
		}
		n++
		if it.key() == m.focus.key {
			at = n
		}
	}
	if name == "" || at == 0 {
		return name
	}
	return fmt.Sprintf("%s · %d of %d", name, at, n)
}

// commitBoxLines lists the focused commit for a content width of iw cells
// in at most rows lines: its header, the full message wrapped, and the
// statistic with the changed files. If the box is too small, the files are
// shortened to commitBoxFiles, then the message is cut off. titles are the
// indices of the section titles.
func (m *Model) commitBoxLines(r *domain.Repository, iw, rows int) (lines []string, titles []int) {
	t, f := m.theme, m.focus
	now := m.now()
	message := t.section("Message", t.heading, iw)
	e, ok := m.commits[commitKey{store: r.StoreID, commit: f.commitID()}]
	if !ok || e.err != nil {
		status := "loading…"
		if ok {
			status = "unavailable: " + firstLine(e.err.Error())
		}
		return []string{line(m.label("commit"), seg{f.commitID(), t.warn}), line(m.label("author"), seg{f.item.commit.Author, t.bold}), "", message,
			line(seg{f.item.commit.Subject, t.bold}), "", line(seg{status, t.dim})}, []int{3}
	}
	d := e.details
	when := func(label string, at time.Time) string {
		return line(m.label(label), seg{commitAge(now, at), t.plain}, seg{"   " + at.Local().Format("Mon 2006-01-02 15:04 -0700"), t.dim})
	}
	head := []string{
		line(m.label("commit"), seg{d.ID, t.warn}),
		line(append([]seg{m.label("author"), {d.Author, t.bold}}, emailSeg(d.AuthorEmail, t.dim)...)...),
		when("authored", d.AuthorTime),
	}
	// The committer and the commit time are shown only where they differ,
	// as after a rebase, a cherry-pick, or a merge on a forge; a small box
	// leaves them out first.
	var spare []int
	if (d.Committer != "" || d.CommitterEmail != "") && (d.Committer != d.Author || d.CommitterEmail != d.AuthorEmail) {
		spare = append(spare, len(head))
		head = append(head, line(append([]seg{m.label("committer"), {d.Committer, t.plain}}, emailSeg(d.CommitterEmail, t.dim)...)...))
	}
	if !d.CommitTime.Equal(d.AuthorTime) {
		spare = append(spare, len(head))
		head = append(head, when("committed", d.CommitTime))
	}
	if d.Refs != "" {
		refs := []seg{m.label("refs")}
		for i, ref := range strings.Split(d.Refs, ", ") {
			style := t.branch
			if strings.HasPrefix(ref, "tag: ") {
				style = t.warn
			}
			if i > 0 {
				refs = append(refs, seg{" ", t.plain})
			}
			refs = append(refs, t.rounded(t.badge(ref, tierQuiet, style))...)
		}
		head = append(head, line(refs...))
	}
	if d.Parents > 1 {
		merge := t.rounded(t.badge(fmt.Sprintf("merge · %d parents", d.Parents), tierSoft, t.title))
		head = append(head, line(append(append([]seg{m.label("merge")}, merge...), seg{"  changes against the first parent", t.dim})...))
	}
	head = append(head, "", message)

	var msg []string
	for i, l := range strings.Split(d.Message, "\n") {
		style := t.plain
		if i == 0 {
			style = t.bold
		}
		for _, w := range strings.Split(ansi.Wrap(domain.Printable(l), max(iw, 1), ""), "\n") {
			msg = append(msg, style.Render(w))
		}
	}

	noun := "files"
	if len(d.Files) == 1 {
		noun = "file"
	}
	stat := line(seg{fmt.Sprintf("+%d", d.Added), t.success}, seg{" ", t.plain}, seg{fmt.Sprintf("−%d", d.Deleted), t.err},
		seg{fmt.Sprintf(" · %d %s  ", len(d.Files), noun), t.dim}) + m.changeBar(d.Added, d.Deleted, d.Added+d.Deleted, 12)
	files := m.fileLines(d.Files)
	if d.Unread != "" {
		stat, files = line(seg{d.Unread, t.dim}), nil
	}

	parts := commitBoxParts{head: head, msg: msg, changes: t.section("Changes", t.heading, iw), stat: stat, files: files, spare: spare}
	more := "… and %d more"
	if !m.zoom {
		more += " · i shows all"
	}
	lines, changes := parts.fit(rows, func(n int) string { return line(seg{fmt.Sprintf(more, n), t.dim}) },
		line(seg{"…", t.dim}))
	return lines, []int{slices.Index(lines, message), changes}
}

// changeBar draws added and deleted lines as a bar of w cells, scaled to
// most lines: added in the success color, deleted in the error color, the
// rest faint.
func (m *Model) changeBar(added, deleted, most, w int) string {
	if most <= 0 {
		return m.barTrack(w)
	}
	filled := min((added+deleted)*w/most, w)
	if added+deleted > 0 {
		filled = max(filled, 1)
	}
	plus := 0
	if added+deleted > 0 {
		plus = (filled*added + (added+deleted)/2) / (added + deleted)
	}
	return m.theme.success.Render(strings.Repeat(m.icons.barFull, plus)) +
		m.theme.err.Render(strings.Repeat(m.icons.barFull, filled-plus)) +
		m.barTrack(w-filled)
}

// commitBoxParts are the lines of the commit box: the header, the wrapped
// message, the statistic after a blank line and the title of the changes,
// and the changed files.
type commitBoxParts struct {
	head, msg     []string
	changes, stat string
	files         []string
	// spare are the indices of header lines that give way, the latest
	// first, before the subject would.
	spare []int
}

// fit returns the lines of the box for at most rows lines. If they do not
// fit, the files are shortened to commitBoxFiles, ending with more(n) for n
// files not shown, then the message is cut off down to its subject, ending
// with cut, then the files are shortened further. The spare header lines
// give way before the subject would; only a header that is still taller
// than the box is left to the box to cut. changes is the index of the title
// of the changes.
func (p commitBoxParts) fit(rows int, more func(n int) string, cut string) (lines []string, changes int) {
	head, msg, files := p.head, p.msg, p.files
	// The subject, the blank line, the title of the changes, and the
	// statistic follow the header.
	for j := len(p.spare) - 1; j >= 0 && len(head)+4 > rows && len(msg) > 0; j-- {
		head = slices.Delete(slices.Clone(head), p.spare[j], p.spare[j]+1)
	}
	room := rows - len(head) - 3 // the blank line, the title of the changes, and the statistic
	if len(msg)+len(files) > room {
		fileRoom := max(room-len(msg), min(len(files), commitBoxFiles))
		fileRoom = max(min(fileRoom, room-min(len(msg), 1)), 0)
		if fileRoom < len(files) {
			if fileRoom == 0 {
				// The statistic still counts the files.
				files = nil
			} else {
				n := len(files) - (fileRoom - 1)
				files = append(slices.Clone(files[:fileRoom-1]), more(n))
			}
		}
		if keep := room - len(files); keep < len(msg) {
			switch {
			case keep <= 0:
				msg = nil
			case keep == 1:
				msg = msg[:1]
			default:
				msg = append(slices.Clone(msg[:keep-1]), cut)
			}
		}
	}
	return slices.Concat(head, msg, []string{"", p.changes, p.stat}, files), len(head) + len(msg) + 1
}

// fileLines lists changed files with their line counts aligned, a bar
// scaled to the largest change, and the directory dimmed.
func (m *Model) fileLines(files []domain.FileChange) []string {
	t := m.theme
	added, deleted := make([]string, len(files)), make([]string, len(files))
	aw, dw, most := 0, 0, 0
	for i, f := range files {
		if !f.Binary {
			added[i], deleted[i] = fmt.Sprintf("+%d", f.Added), fmt.Sprintf("−%d", f.Deleted)
			most = max(most, f.Added+f.Deleted)
		}
		aw, dw = max(aw, runewidth.StringWidth(added[i])), max(dw, runewidth.StringWidth(deleted[i]))
	}
	out := make([]string, len(files))
	for i, f := range files {
		dir, name := "", f.Path
		if j := strings.LastIndex(f.Path, "/"); j >= 0 {
			dir, name = f.Path[:j+1], f.Path[j+1:]
		}
		path := line(seg{"  " + dir, t.dim}, seg{name, t.plain})
		status := m.fileStatus(f.Status)
		if f.Binary {
			out[i] = status + line(seg{runewidth.FillRight("bin", aw+dw+1+2+fileBarWidth), t.dim}) + path
			continue
		}
		out[i] = status + line(seg{runewidth.FillLeft(added[i], aw), t.success}, seg{" " + runewidth.FillLeft(deleted[i], dw), t.err},
			seg{"  ", t.plain}) + m.changeBar(f.Added, f.Deleted, most, fileBarWidth) + path
	}
	return out
}

// fileStatus renders the status letter of a changed file in its color,
// followed by two spaces; an unknown status leaves the room
// empty.
func (m *Model) fileStatus(s string) string {
	t := m.theme
	style := map[string]lipgloss.Style{"A": t.success, "M": t.dirty, "D": t.err, "R": t.key, "C": t.key}[s]
	if s == "" {
		s = " "
	}
	return line(seg{s[:1], style.Bold(true)}, seg{"  ", t.plain})
}

// fileBarWidth is the width of the change bar of a file.
const fileBarWidth = 6
