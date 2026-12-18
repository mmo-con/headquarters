package tui

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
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
	// stale marks details read before their store was refreshed: the refs
	// at a commit move without the commit changing. They are shown until
	// they are read again.
	stale bool
}

// focusItems moves the focus into the detail panel, onto the first item.
func (m *Model) focusItems() {
	if r, listed := m.focusable(); len(listed) > 0 {
		m.setFocus(r, listed[0])
		m.mode = modeDetail
	}
}

// focusLastSection moves the focus onto the first item of the last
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
		m.boxTop, m.boxFile, m.boxAnchored = 0, 0, false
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
	m.zoom, m.boxTop, m.boxFile, m.boxAnchored = false, 0, 0, false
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
	if m.historyRead.pending != nil || m.incomingRead.pending != nil || m.outgoingRead.pending != nil {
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
		m.zoom, m.boxTop = false, 0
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
// cancelled, and so is a pending one when the focus needs none, so moving
// through the lines starts at most one Git process at a time.
func (m *Model) requestCommit() {
	f, r := m.focus, m.current()
	if f.commitID() == "" || r == nil || !r.IsAvailable() {
		m.commitRead.end(m)
		return
	}
	key := commitKey{store: r.StoreID, commit: f.commitID()}
	if e, ok := m.commits[key]; ok && !e.stale {
		m.commitRead.end(m)
		return
	}
	job := app.CommitJob(m.app.Git, *r, f.commitID(), m.app.Config.Git.InspectionTimeout)
	m.commitRead.start(m, key, job, m.applyCommit)
}

// applyCommit stores the result of the pending commit request.
func (m *Model) applyCommit(ev jobs.Event, _ map[domain.RepositoryID]bool) {
	key, done := m.commitRead.finish(m, ev)
	if !done {
		return
	}
	payload, ok := ev.Payload.(app.CommitPayload)
	if !ok || payload.Commit != key.commit {
		return
	}
	m.commits[key] = commitEntry{details: payload.Details, err: ev.Result.Error}
}

// dropCommits forgets the pending request and the cached details.
func (m *Model) dropCommits() {
	m.commitRead.end(m)
	m.commits = map[commitKey]commitEntry{}
	m.diffRead.end(m)
	m.diffs = map[diffKey]diffEntry{}
	m.rendererRead.end(m)
	m.rendererOut, m.rendererView = rendererOutput{}, renderedDiff{}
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
	case "pgdown", "pgup", "ctrl+d", "ctrl+u":
		// The box scrolls beside the panel, whose items j and k move
		// between.
		m.scrollBox(key)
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
		// As in the table, i hides the detail panel; the box takes its room,
		// and j and k scroll it too, since the items they would move
		// between are hidden. The box stays at the place being read.
		m.zoom = true
		m.clampBox()
	case "l", "right":
		m.stepFile(r, 1)
	case "h", "left":
		m.stepFile(r, -1)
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
		m.openMenu(modeCopy)
	case "o":
		m.openLaunchers()
	case "e":
		// The panel names e for an error, also while it has the focus.
		m.openMenu(modeError)
	case "f", "u", "d", "b":
		return m.keyBatchInPanel(r, key)
	case "?":
		m.openHelp()
	}
	return nil
}

// keyBatchInPanel acts with f, u, or d on r, the repository that the panel
// shows, and opens the operations view with b. In the panel, every key
// concerns what is displayed, so marks are ignored and kept; the keys for
// all visible repositories and for marks stay keys of the table.
func (m *Model) keyBatchInPanel(r *domain.Repository, key string) tea.Cmd {
	targets := []domain.Repository{*r}
	switch key {
	case "f":
		m.startFetch(targets, 0)
	case "u":
		m.openUpdatePreview(targets, 0, modeDetail)
	case "d":
		if m.loadingInventory {
			m.setMessage("the inventory is still loading")
			return nil
		}
		m.openCleanupPreview(targets, 0, false)
	case "b":
		m.openOperations()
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
	cmd, err := m.app.CommitViewerCommand(*r, m.focus.commitID(), m.fullscreenRun())
	if err != nil {
		m.setError(err.Error())
		return nil
	}
	return m.handover(*r, m.app.CommitViewer.Name(), cmd, false, false)
}

// commitCopyItems returns the values of the focused commit that can be
// copied; the reference, the message, and the author once the details of
// the commit are read, and the diff once it is read.
func (m *Model) commitCopyItems() []copyItem {
	c := m.focus.item.commit
	items := []copyItem{
		{key: "c", title: "Commit ID", label: "commit ID", value: c.ID},
		{key: "s", title: "Short ID", label: "short commit ID", value: c.ShortID},
		{key: "t", title: "Subject", label: "subject", value: c.Subject},
	}
	if r := m.current(); r != nil {
		web := copyItem{key: "w", title: "Web URL", label: "commit web URL"}
		web.value, web.reason = commitURL(r, c.ID)
		items = append(items, web)
		if e, ok := m.commits[commitKey{store: r.StoreID, commit: c.ID}]; ok && e.err == nil {
			d := e.details
			// The form of git log --format=reference. Git dates it in the
			// author's time zone, which %at does not keep; the local date is
			// the one the commit box shows.
			items = append(items, copyItem{key: "r", title: "Reference", label: "commit reference",
				value: fmt.Sprintf("%s (%s, %s)", c.ShortID, c.Subject, d.AuthorTime.Local().Format(time.DateOnly))})
			body := copyItem{key: "b", title: "Body", label: "message body", value: messageBody(d.Message), lines: true}
			if body.value == "" {
				body.reason = "the commit has no body"
			}
			items = append(items, copyItem{key: "m", title: "Message", label: "message", value: d.Message, lines: true}, body)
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
	if r := m.current(); r != nil {
		// The keys of a changed file, p and a, would collide with the author.
		if p, ok := m.selectedFile(r); ok {
			items = append(items, copyItem{key: "p", title: "Path", label: "path", value: p},
				copyItem{key: "f", title: "Absolute path", label: "absolute path", value: filepath.Join(r.Location.WorktreeRoot, p)})
		}
	}
	return checkCopyItems(append(items, m.diffCopyItems()...))
}

// messageBody returns the body of a commit message as Git divides it: what
// follows the first paragraph, the subject, and the blank lines after it.
func messageBody(message string) string {
	lines := strings.Split(message, "\n")
	blank := func(l string) bool { return strings.TrimSpace(l) == "" }
	skip := func(while func(string) bool) {
		for len(lines) > 0 && while(lines[0]) {
			lines = lines[1:]
		}
	}
	skip(blank)
	skip(func(l string) bool { return !blank(l) })
	skip(blank)
	return strings.Join(lines, "\n")
}

// parentLine names the parents of a commit in Git's order, as git show
// does, or says that a root commit has none, which is why its changes are
// all its files. A merge is marked there, with the note that its diff
// against the first parent is all it brought in, so that it is not taken
// for a change of its own beside the commits it merged (#245).
func (m *Model) parentLine(parents []string) string {
	t := m.theme
	switch len(parents) {
	case 0:
		return line(m.label("parent"), seg{"none (root commit)", t.dim})
	case 1:
		return line(m.label("parent"), seg{parents[0], t.warn})
	}
	ss := []seg{m.label("parents")}
	for i, p := range parents {
		if i > 0 {
			ss = append(ss, seg{" · ", t.dim})
		}
		ss = append(ss, seg{p, t.warn})
	}
	ss = append(append(append(ss, seg{"  ", t.plain}), t.rounded(t.badge("merge", tierSoft, t.family))...),
		seg{" shows all it brought in", t.dim})
	return line(ss...)
}

// emailSeg shows an email address in angle brackets after a name, or
// nothing if it is empty.
func emailSeg(email string, style lipgloss.Style) []seg {
	if email == "" {
		return nil
	}
	return []seg{{" <" + email + ">", style}}
}

// stepFile selects the next (1) or the previous (-1) file of the focused
// commit of r, whose diff the box then shows alone; before the first file,
// the box shows the diff of the whole commit again.
//
// The box of a commit that does not fit its place moves to the list of the
// files, so that the selected file and its diff are read together, and
// stays there whatever the length of the diff of a file: a box that moved
// up for every short diff would move the list at every step. The box of a
// commit that fits is not scrolled. Whether it fits is judged by the lines
// of the diff as Git wrote them, which do not depend on the selected file
// or on a renderer.
func (m *Model) stepFile(r *domain.Repository, step int) {
	files := m.commitFiles(r)
	next := min(max(m.boxFile+step, 0), len(files))
	if next == m.boxFile {
		return
	}
	m.boxFile = next
	w, rows := m.boxSize()
	_, titles := m.commitBoxLines(r, w-2)
	m.boxTop, m.boxAnchored = 0, false
	if len(titles) > 1 {
		// Above the diff stand the lines up to the title of the list, the
		// statistic, the files, and a blank line.
		head := titles[1] + 2 + len(files) + 1
		if m.boxAnchored = head+len(m.diffs[commitDiffKey(r, m.focus.commitID())].diff.Lines) > rows; m.boxAnchored {
			m.boxTop = titles[1]
		}
	}
	m.clampBox()
}

// boxLimit is the most lines that the box of the focused item, which has
// lines with titles, is scrolled down in rows lines: to its end, and to
// the list of the files of a commit while stepFile keeps the box there.
func (m *Model) boxLimit(lines []string, titles []int, rows int) int {
	limit := max(len(lines)-rows, 0)
	if m.boxAnchored && m.boxFile > 0 && len(titles) > 1 {
		limit = max(limit, titles[1])
	}
	return limit
}

// commitFiles returns the files of the focused commit of r as its box
// lists them, or none while its changes are not read.
func (m *Model) commitFiles(r *domain.Repository) []domain.FileChange {
	f := m.focus
	if f == nil || f.commitID() == "" {
		return nil
	}
	e, ok := m.commits[commitKey{store: r.StoreID, commit: f.commitID()}]
	if !ok || e.err != nil || e.details.Unread != "" {
		return nil
	}
	return e.details.Files
}

// selectedFile returns the path of the file of the focused commit of r
// that stepFile selected.
func (m *Model) selectedFile(r *domain.Repository) (string, bool) {
	files := m.commitFiles(r)
	if m.boxFile < 1 || m.boxFile > len(files) {
		return "", false
	}
	return files[m.boxFile-1].Path, true
}

// keyZoom scrolls the zoomed box; i, Esc, and q return to the panel. It
// reports whether it handled key; other keys act as in the panel.
func (m *Model) keyZoom(key string) bool {
	// A box that became shorter since it was scrolled, such as after a
	// refresh, shows its end; the keys scroll from there.
	m.clampBox()
	switch key {
	case "j", "down":
		m.boxTop++
	case "k", "up":
		m.boxTop--
	case " ":
		return m.keyZoom("pgdown")
	case "pgdown", "pgup", "ctrl+d", "ctrl+u":
		m.scrollBox(key)
		return true
	case "g", "home":
		m.boxTop = 0
	case "G", "end":
		m.boxTop = math.MaxInt / 2
	case "i", "esc", "q":
		m.zoom = false
	default:
		return false
	}
	m.clampBox()
	return true
}

// scrollBox scrolls the box of the focused item by a page with PgDn and
// PgUp and by half a page with Ctrl+D and Ctrl+U.
func (m *Model) scrollBox(key string) {
	_, rows := m.boxSize()
	step := max(rows-1, 1)
	if key == "ctrl+d" || key == "ctrl+u" {
		step = max(rows/2, 1)
	}
	if key == "pgup" || key == "ctrl+u" {
		step = -step
	}
	// A box that became shorter since it was scrolled, or whose place
	// became taller, shows its end; the keys scroll from there.
	m.clampBox()
	m.boxTop += step
	m.clampBox()
}

// clampBox keeps the scroll position within the lines of the box.
func (m *Model) clampBox() {
	w, rows := m.boxSize()
	lines, titles := m.itemLines(w - 2)
	m.boxTop = min(max(m.boxTop, 0), m.boxLimit(lines, titles, rows))
}

// boxSize is the width of the box of the focused item and the number of
// lines inside it: the whole main area if zoomed, else the place of the
// table.
func (m *Model) boxSize() (w, rows int) {
	w, h := m.width, m.panelsHeight()
	if !m.zoom {
		w, h, _ = m.layout(m.measureTable(), h)
	}
	return w, max(h-1-panelGap(h), 1)
}

// boxLines returns the lines of the box of the focused item for a content
// width of iw cells.
func (m *Model) boxLines(iw int) []string {
	lines, _ := m.itemLines(iw)
	return lines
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
	lines, titles := m.itemLines(w - 2)
	// The position is kept within the lines by the keys that scroll; a
	// box that became shorter since, such as after a refresh, is limited
	// here.
	top := min(m.boxTop, m.boxLimit(lines, titles, rows))
	lines = lines[top:]
	var shifted []int
	for _, i := range titles {
		if i >= top {
			shifted = append(shifted, i-top)
		}
	}
	titles = shifted
	if !m.zoom && len(lines) > rows && rows > 0 {
		// The last line says what is left out and how to see it.
		keep := rows - 1
		hint := fmt.Sprintf("… %d more lines · PgDn scrolls", len(lines)-keep)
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

// itemLines returns all lines of the box of the focused item for a content
// width of iw cells, and the indexes of its section titles.
func (m *Model) itemLines(iw int) ([]string, []int) {
	f, r := m.focus, m.current()
	switch {
	case f == nil || r == nil:
		return nil, nil
	case f.item.change != nil:
		return m.changeBoxLines(r, *f.item.change, iw), nil
	case f.item.branch != nil:
		return m.branchBoxLines(*f.item.branch, iw), nil
	}
	return m.commitBoxLines(r, iw)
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
		c := domain.CommitSummary{ID: b.CommitID, ShortID: b.ShortID, Author: b.Author,
			Time: b.CommitTime, Subject: b.Subject, Parents: b.Parents}
		// The latest commit of another branch has no box of its own, so
		// this box names its author, which the commit line leaves out.
		out = append(out, "", m.commitLine(now, c, shortIDWidth([]domain.CommitSummary{c}), iw),
			line(m.label("author"), seg{b.Author, t.plain}))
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

// commitBoxLines lists the focused commit for a content width of iw cells:
// its header, the full message wrapped, and the statistic with the changed
// files. titles are the indices of the section titles.
func (m *Model) commitBoxLines(r *domain.Repository, iw int) (lines []string, titles []int) {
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
		m.parentLine(d.Parents),
		line(append([]seg{m.label("author"), {d.Author, t.bold}}, emailSeg(d.AuthorEmail, t.dim)...)...),
		when("authored", d.AuthorTime),
	}
	// The committer and the commit time are shown only where they differ,
	// as after a rebase, a cherry-pick, or a merge on a forge.
	if (d.Committer != "" || d.CommitterEmail != "") && (d.Committer != d.Author || d.CommitterEmail != d.AuthorEmail) {
		head = append(head, line(append([]seg{m.label("committer"), {d.Committer, t.plain}}, emailSeg(d.CommitterEmail, t.dim)...)...))
	}
	if !d.CommitTime.Equal(d.AuthorTime) {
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
	files := m.fileLines(d.Files, m.boxFile-1)
	if d.Unread != "" {
		stat, files = line(seg{d.Unread, t.dim}), nil
	}

	lines = slices.Concat(head, msg, []string{"", t.section("Changes", t.heading, iw), stat}, files)
	titles = []int{len(head) - 1, len(head) + len(msg) + 1}
	if d.Unread != "" {
		// The line above says why the changes were not read.
		return lines, titles
	}
	// The diff follows the list of its files (ADR 0104).
	diff, fileTitles := m.commitDiffLines(r, f.commitID(), len(d.Parents), iw)
	lines = append(lines, "")
	for _, i := range fileTitles {
		titles = append(titles, len(lines)+i)
	}
	return append(lines, diff...), titles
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

// fileLines lists changed files with their line counts aligned, a bar
// scaled to the largest change, and the directory dimmed. The file at
// selected, if any, is marked as the one whose diff is shown.
func (m *Model) fileLines(files []domain.FileChange, selected int) []string {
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
		if i == selected {
			path = "  " + t.selection(domain.Printable(f.Path))
		}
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
