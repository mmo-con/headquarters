package tui

import (
	"fmt"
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
	"github.com/mmo-con/headquarters/internal/launcher"
)

// detailFocus is the commit selected in the focused detail panel. The
// focus is tied to the commit ID, so it stays on the commit when the lists
// are read again; section and summary are those of its last listing.
type detailFocus struct {
	repo    domain.RepositoryID
	commit  string
	section detailKind
	summary domain.CommitSummary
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

// commitRequest is the commit job for the focused commit.
type commitRequest struct {
	batch uint64
	key   commitKey
}

// commitBoxFiles is the number of files the commit box keeps when the
// message needs the room.
const commitBoxFiles = 5

// panelCommits returns the commit lines of the detail panel of r in order.
func (m *Model) panelCommits(r *domain.Repository) []panelCommit {
	return m.commitSections(r).listed()
}

// focusCommits moves the focus into the detail panel, onto the first
// listed commit.
func (m *Model) focusCommits() {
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
		m.setFocus(r, listed[slices.IndexFunc(listed, func(pc panelCommit) bool { return pc.section == last })])
		m.mode = modeDetail
	}
}

// focusable returns the repository under the cursor and the commits of its
// detail panel; without commits it says why the focus stays in the table.
func (m *Model) focusable() (*domain.Repository, []panelCommit) {
	r := m.current()
	if r == nil || m.currentRow().count > 0 {
		m.setMessage("select a repository to inspect its commits")
		return nil, nil
	}
	listed := m.panelCommits(r)
	if len(listed) == 0 {
		m.setMessage("no commits to inspect")
	}
	return r, listed
}

func (m *Model) setFocus(r *domain.Repository, pc panelCommit) {
	m.focus = &detailFocus{repo: r.ID, commit: pc.commit.ID, section: pc.section, summary: pc.commit}
}

// leaveFocus returns the focus to the table, also from an overlay opened in
// the focused panel or from the quit dialog opened there.
func (m *Model) leaveFocus() {
	m.focus = nil
	if m.mode == modeDetail || m.mode == modeCopy || m.mode == modeHelp {
		m.mode = modeNormal
	}
	if m.quitReturn == modeDetail || m.quitReturn == modeCopy || m.quitReturn == modeHelp {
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

// syncFocus keeps the focus on its commit after the lists changed. A
// commit that is gone moves the focus to the top of its section, or to the
// first commit if the section is gone too; without commits, the focus
// returns to the table. While a list is being read, its commits are not
// gone yet, so the focus waits.
func (m *Model) syncFocus() {
	f := m.focus
	if f == nil {
		return
	}
	r := m.current()
	if r == nil || r.ID != f.repo {
		m.leaveFocus()
		return
	}
	if m.historyPending != nil || m.incomingPending != nil || m.outgoingPending != nil {
		return
	}
	listed := m.panelCommits(r)
	if len(listed) == 0 {
		m.leaveFocus()
		return
	}
	i := slices.IndexFunc(listed, func(pc panelCommit) bool { return pc.commit.ID == f.commit })
	if i < 0 {
		i = max(slices.IndexFunc(listed, func(pc panelCommit) bool { return pc.section == f.section }), 0)
	}
	m.setFocus(r, listed[i])
}

// requestCommit reads the details of the focused commit unless they are
// cached. Like the commit lists, a request for another commit is
// cancelled, so moving through the lines starts at most one Git process at
// a time.
func (m *Model) requestCommit() {
	f, r := m.focus, m.current()
	if f == nil || r == nil || !r.IsAvailable() {
		return
	}
	key := commitKey{store: r.StoreID, commit: f.commit}
	if _, ok := m.commits[key]; ok {
		return
	}
	if p := m.commitPending; p != nil {
		if p.key == key {
			return
		}
		m.forget(p.batch)
	}
	job := app.CommitJob(m.app.Git, *r, f.commit, m.app.Config.Git.InspectionTimeout)
	m.commitPending = &commitRequest{batch: m.submit([]jobs.Job{job}, m.applyCommit), key: key}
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
	listed := m.panelCommits(r)
	i := slices.IndexFunc(listed, func(pc panelCommit) bool { return pc.commit.ID == m.focus.commit })
	move := func(j int) {
		if len(listed) > 0 {
			m.setFocus(r, listed[min(max(j, 0), len(listed)-1)])
		}
	}
	// sectionStart returns the first line of the section of line j.
	sectionStart := func(j int) int {
		return slices.IndexFunc(listed, func(pc panelCommit) bool { return pc.section == listed[j].section })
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
	case "esc", "c", "q":
		m.leaveFocus()
	case "enter":
		return m.openCommitViewer(r)
	case "y":
		m.mode, m.overlayIdx = modeCopy, 0
	case "o":
		m.openCommitPage(r)
	case "?":
		m.mode, m.overlayIdx = modeHelp, 0
	}
	return nil
}

// openCommitViewer gives the terminal to the commit viewer.
func (m *Model) openCommitViewer(r *domain.Repository) tea.Cmd {
	if !r.IsAvailable() {
		m.setError(r.Name + " is " + r.Availability.String())
		return nil
	}
	cmd, err := m.app.CommitViewerCommand(*r, m.focus.commit)
	if err != nil {
		m.setError(err.Error())
		return nil
	}
	return m.handover(*r, m.app.CommitViewer.Name(), cmd, false)
}

// openCommitPage opens the web page of the focused commit.
func (m *Model) openCommitPage(r *domain.Repository) {
	if r.PrimaryRemote == nil {
		m.setError("no remote configured")
		return
	}
	u, ok := launcher.CommitURL(r.PrimaryRemote.URL, m.focus.commit)
	if !ok {
		m.setError("cannot derive an HTTPS URL from " + domain.RedactURL(r.PrimaryRemote.URL))
		return
	}
	if err := launcher.OpenBrowser(u); err != nil {
		m.setError(err.Error())
		return
	}
	m.setMessage("opened " + u)
}

// commitCopyItems returns the values of the focused commit that can be
// copied; the reference and the author once the details of the commit are
// read. The message is not offered, because the clipboard refuses line
// breaks (ADR 0010).
func (m *Model) commitCopyItems() []copyItem {
	c := m.focus.summary
	items := []copyItem{
		{title: "Commit ID", label: "commit ID", value: m.focus.commit},
		{title: "Short ID", label: "short commit ID", value: c.ShortID},
		{title: "Subject", label: "subject", value: c.Subject},
	}
	if r := m.current(); r != nil {
		if e, ok := m.commits[commitKey{store: r.StoreID, commit: m.focus.commit}]; ok && e.err == nil {
			d := e.details
			// The form of git log --format=reference. Git dates it in the
			// author's time zone, which %at does not keep; the local date is
			// the one the commit box shows.
			items = append(items, copyItem{title: "Reference", label: "commit reference",
				value: fmt.Sprintf("%s (%s, %s)", c.ShortID, c.Subject, d.AuthorTime.Local().Format(time.DateOnly))})
			if d.Author != "" && d.AuthorEmail != "" {
				items = append(items, copyItem{title: "Author", label: "author", value: d.Author + " <" + d.AuthorEmail + ">"})
			}
			if d.Author != "" {
				items = append(items, copyItem{title: "Author name", label: "author name", value: d.Author})
			}
			if d.AuthorEmail != "" {
				items = append(items, copyItem{title: "Author email", label: "author email", value: d.AuthorEmail})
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

// commitBox shows the focused commit in place of the table. Its title
// names the short ID, the list of the commit, and its position there.
func (m *Model) commitBox(w, h int) []string {
	f := m.focus
	r := m.current()
	if f == nil || r == nil {
		return m.panel("Commit", "", nil, w, h, false, nil)
	}
	lines, titles := m.commitBoxLines(r, w-2, h-1-panelGap(h))
	return m.panel("Commit "+f.summary.ShortID, m.theme.dim.Render(domain.Printable(m.focusPosition(r))), lines, w, h, false, m.bands(titles...))
}

// focusPosition names the list of the focused commit and its position in
// it, such as "incoming · 2 of 5".
func (m *Model) focusPosition(r *domain.Repository) string {
	name := map[detailKind]string{detailIncoming: "incoming", detailOutgoing: "outgoing", sectionRecent: "recent"}[m.focus.section]
	n, at := 0, 0
	for _, pc := range m.panelCommits(r) {
		if pc.section != m.focus.section {
			continue
		}
		n++
		if pc.commit.ID == m.focus.commit {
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
	e, ok := m.commits[commitKey{store: r.StoreID, commit: f.commit}]
	if !ok || e.err != nil {
		status := "loading…"
		if ok {
			status = "unavailable: " + firstLine(e.err.Error())
		}
		return []string{line(m.label("commit"), seg{f.commit, t.warn}), line(m.label("author"), seg{f.summary.Author, t.bold}), "", message,
			line(seg{f.summary.Subject, t.bold}), "", line(seg{status, t.dim})}, []int{3}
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
	lines, changes := parts.fit(rows, func(n int) string { return line(seg{fmt.Sprintf("… and %d more", n), t.dim}) },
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
