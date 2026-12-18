package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/domain"
)

// wideLayout is the minimum width for table and details side by side.
const wideLayout = 130

// maxDetailWidth limits the detail panel beside the table, which gets the
// remaining width for its columns.
const maxDetailWidth = 70

// railLayout is the minimum width for the rail of the repositories beside
// the focused detail panel and the box of its item.
const railLayout = 150

// railWidth is the width of the rail: room for the position among up to
// 999 repositories in its title and for names of about 20 cells.
const railWidth = 28

// maxFocusedDetailWidth limits the focused detail panel between the rail
// and the box, which gets the remaining width for diffs.
const maxFocusedDetailWidth = 60

func (m *Model) View() string {
	main := m.mainArea(m.mainHeight())
	if modal := m.modal(len(main)); modal != nil {
		main = m.overlay(main, modal)
	}
	lines := append([]string{m.headerLine()}, main...)
	lines = append(lines, m.footerLine())
	return strings.Join(lines, "\n")
}

// mainHeight is the height of the panels between header and footer, which
// are bands and need no blank line to set them apart.
func (m *Model) mainHeight() int { return max(m.height-2, 4) }

// panelGap is the blank line below the title of a panel of height h, which
// small panels leave out.
func panelGap(h int) int {
	if h >= 8 {
		return 1
	}
	return 0
}

// mainArea returns the panels for h lines, below the line that names the
// repository of the focused panel where the repositories are not shown.
func (m *Model) mainArea(h int) []string {
	if m.contextShown() {
		return append([]string{m.contextLine()}, m.panels(h-1)...)
	}
	return m.panels(h)
}

// contextShown reports whether a line above the panels names the
// repository of the focused panel: where neither the table nor the rail
// shows it, which is below railLayout columns and in the zoom.
func (m *Model) contextShown() bool { return m.focus != nil && !m.railShown() }

// panelsHeight is the height of the panels in the main area.
func (m *Model) panelsHeight() int {
	h := m.mainHeight()
	if m.contextShown() {
		h--
	}
	return h
}

// contextLine names the repository of the focused panel, its position
// among the repository rows, and the repositories that K and J lead to,
// which the rail shows on a wider terminal.
func (m *Model) contextLine() string {
	t := m.theme
	r := m.current()
	if r == nil {
		return t.paint(strings.Repeat(" ", m.width))
	}
	at, n := m.repoPosition()
	text := line(seg{domain.Printable(r.Name), t.bold}, seg{fmt.Sprintf("  %d of %d", at, n), t.dim})
	var pairs []string
	for _, step := range []struct {
		key string
		by  int
	}{{"K", -1}, {"J", 1}} {
		if i := m.focusableRow(m.cursor+step.by, step.by); i >= 0 {
			pairs = append(pairs, step.key, domain.Printable(m.repo(m.rows[i].id).Name))
		}
	}
	if len(pairs) > 0 {
		text += "   " + m.hints(pairs...)
	}
	return t.paint(" " + fitANSI(text, m.width-2) + " ")
}

// repoPosition is the position of the cursor among the repository rows,
// which are the rows that J and K step through, also in the tree, and
// their number.
func (m *Model) repoPosition() (at, n int) {
	for i, row := range m.rows {
		if row.count > 0 {
			continue
		}
		n++
		if i <= m.cursor {
			at = n
		}
	}
	return at, n
}

// panels returns the repository and detail panels for h lines. Beside the
// table, the detail panel takes 40 % of the width and at most
// maxDetailWidth columns; if the table needs less than the rest, the panel
// moves left to the table and takes the remaining width.
func (m *Model) panels(h int) []string {
	active := !m.confirmQuit && (m.mode == modeNormal || m.mode == modeFilter)
	if m.zoom && m.focus != nil {
		return m.itemBox(m.width, h)
	}
	t := m.measureTable()
	if m.railShown() {
		// The way into the depth leads to the right: the repositories, the
		// items of the selected one, and the focused item. One column of
		// the band, or a rule, separates the panels.
		bw, _, dw := m.layout(func() repoTable { return t }, h)
		beside := func(lines []string) []string {
			for i := range lines {
				lines[i] = m.panelSeparator() + lines[i]
			}
			return lines
		}
		return joinColumns(joinColumns(m.reposBox(t, railWidth, h, false), beside(m.detailsBox(dw-1, h))),
			beside(m.itemBox(bw, h)))
	}
	// Without room for the rail, the box of the focused item takes the
	// place of the table.
	left := func(w, h int) []string {
		if m.focus != nil {
			return m.itemBox(w, h)
		}
		return m.reposBox(t, w, h, active)
	}
	lw, lh, dw := m.layout(func() repoTable { return t }, h)
	if !m.detailsShown() {
		return left(lw, lh)
	}
	if m.width >= wideLayout {
		right := m.detailsBox(dw-1, h)
		for i := range right {
			right[i] = m.panelSeparator() + right[i]
		}
		return joinColumns(left(lw, lh), right)
	}
	return append(left(lw, lh), m.detailsBox(m.width, h-lh)...)
}

// panelSeparator is the column between two panels side by side: one
// column of the band, or a rule without surfaces, which would set the
// panels apart. The band, not the terminal background, separates them in
// every terminal: a terminal background unlike the surface would draw a
// bar, and one like it nothing. A surface without a band, which only a
// custom configuration has, keeps the terminal background.
func (m *Model) panelSeparator() string {
	if m.theme.surface == "" || m.theme.noColor {
		return m.theme.rule.Render("│")
	}
	if m.theme.band == "" {
		return " "
	}
	return lipgloss.NewStyle().Background(m.theme.band).Render(" ")
}

// railShown reports whether the main area shows the repositories as a rail
// beside the focused detail panel and the box of its item.
func (m *Model) railShown() bool { return m.focus != nil && !m.zoom && m.width >= railLayout }

// layout returns the width and height of the table, or of the box of the
// focused item, in a main area of height h, and the width of the detail
// panel beside it in the wide layout, including the column that separates
// it. Beside the rail, the box gives another column to its separator.
// table returns the measured table; only the wide layout calls it, since
// measuring reads every row.
func (m *Model) layout(table func() repoTable, h int) (w, lh, dw int) {
	switch {
	case m.railShown():
		dw = min(m.width*30/100, maxFocusedDetailWidth)
		return m.width - railWidth - dw - 1, h, dw
	case !m.detailsShown():
		// The table keeps its width and spread, as in the stacked layout,
		// so that hiding the panel does not rearrange it.
		return m.width, h, 0
	case m.width >= wideLayout:
		dw = min(m.width*40/100, maxDetailWidth)
		if need := m.tableNeed(table(), m.width-dw); need < m.width-dw {
			dw = m.width - need
		}
		return m.width - dw, h, dw
	}
	// On a very short terminal, the panel takes the whole height and
	// leaves the table or the box none.
	return m.width, h - min(m.stackedDetailsHeight(h, m.focus != nil), h), 0
}

// enterName names the program that Enter starts on the focused item.
func (m *Model) enterName() string {
	if m.focus.commitID() == "" {
		return m.app.GitClient.Name()
	}
	return m.app.CommitViewer.Name()
}

// boxCut reports whether the box of the focused item, not zoomed, has more
// lines than its place and scrolls.
func (m *Model) boxCut() bool {
	if m.focus == nil || m.zoom {
		return false
	}
	w, rows := m.boxSize()
	return len(m.boxLines(w-2)) > rows
}

// stackedDetailsHeight is the height of the detail panel below the table
// in h lines: at least 9 lines, or a third of a small terminal, and the
// lines that the table does not need for the rows of all repositories and
// families, so that filtering, the tree, and expanding families do not
// move the panels. While the panel has the focus, the commit box in place
// of the table and the panel share the height.
func (m *Model) stackedDetailsHeight(h int, focused bool) int {
	least := 9
	if h < 20 {
		least = max(h/3, 4)
	}
	if focused {
		return max(least, h/2)
	}
	families := map[domain.FamilyID]bool{}
	for i := range m.repos {
		families[m.repos[i].Family] = true
	}
	// At least one row, which may name an empty list, the title, the
	// column titles, and the blank line of a panel of at least eight lines.
	table := max(len(m.repos)+len(families), 1) + 2
	if table+1 >= 8 {
		table++
	}
	return max(least, h-table)
}

// detailsShown reports whether the main area shows the detail panel: unless
// the user hid it, and always while it has the focus.
func (m *Model) detailsShown() bool { return !m.detailsHidden || m.focus != nil }

// tableRows is the number of repository rows that fit into the table. It
// ignores the focus, which shows the commit box in place of the table, so
// that leaving the focus finds the viewport of the table unchanged.
func (m *Model) tableRows() int {
	h := m.mainHeight()
	if m.width < wideLayout && !m.detailsHidden {
		h -= m.stackedDetailsHeight(h, false)
	}
	return max(h-2-panelGap(h), 1)
}

func (m *Model) pageSize() int { return max(m.tableRows()-1, 1) }

// quickFilter is a header counter that doubles as a filter shortcut; short
// is its label on a terminal too narrow for the others.
type quickFilter struct {
	key, token, label, short string
	style                    lipgloss.Style
}

func (m *Model) quickFilters() []quickFilter {
	t := m.theme
	return []quickFilter{
		{"1", "is:dirty", "dirty", "dirty", t.dirty},
		{"2", "is:behind", "behind", "behind", t.behind},
		{"3", "is:ahead", "ahead", "ahead", t.ahead},
		{"4", "is:diverged", "diverged", "div", t.err},
		{"5", "is:error", "errors", "err", t.err},
		{"6", "is:branches", "branches", "br", t.warn},
		{"7", "is:stashed", "stashed", "stash", t.warn},
		{"8", "is:stale", "stale", "stale", t.warn},
	}
}

// headerLine is a band with the application name and the quick filter
// counters. If they do not fit, the name gives way first and then the
// labels are shortened, so that every counter stays visible.
func (m *Model) headerLine() string {
	t := m.theme
	qs := m.quickFilters()
	counts := make([]int, len(qs))
	fs := make([]app.CompiledFilter, len(qs))
	for j, q := range qs {
		fs[j] = m.compile(app.Filter{Family: m.filter.Family, Text: q.token})
	}
	// One pass over the repositories, since the header is rendered on every
	// frame.
	for i := range m.repos {
		for j, f := range fs {
			if m.matches(f, &m.repos[i], false) {
				counts[j]++
			}
		}
	}
	var left string
	for _, v := range []struct{ name, short bool }{{true, false}, {false, false}, {false, true}} {
		left = m.header(qs, counts, v.name, v.short)
		if ansi.StringWidth(left) <= m.width {
			break
		}
	}
	return t.paintOn(fitANSI(left, m.width), t.band)
}

// header renders the header with the counts of the quick filters qs, with
// or without the application name and with their full or short labels.
func (m *Model) header(qs []quickFilter, counts []int, name, short bool) string {
	t := m.theme
	left := ""
	if name {
		left = " " + line(t.rounded(seg{" headquarters ", t.appName})...)
	}
	prevDim := false
	for j, q := range qs {
		if short {
			q.label = q.short
		}
		c := m.counter(q, counts[j], strings.TrimSpace(m.filter.Text) == q.token)
		// Dim counters are padded already; badges need a column between
		// their backgrounds.
		if dim := c.style.GetForeground() == t.dim.GetForeground() && !c.style.GetBold(); !dim || !prevDim {
			left += " "
		}
		prevDim = c.style.GetForeground() == t.dim.GetForeground() && !c.style.GetBold()
		// The key is set apart from the bold label and count.
		ss := t.rounded(c)
		mid := len(ss) / 2
		in := ss[mid].text
		k := strings.Index(in, q.key) + len(q.key) + 1
		ss = slices.Replace(ss, mid, mid+1, seg{in[:k], c.style.Bold(false)}, seg{in[k:], c.style})
		left += line(ss...)
	}
	return left
}

// counter is a header counter with its key, label, and count: a soft badge
// if it has matches, dim text otherwise, and a solid badge for the active
// quick filter. The key takes the place of a symbol, so that the counters
// still fit 120 columns.
func (m *Model) counter(q quickFilter, n int, active bool) seg {
	text := fmt.Sprintf("%s %s %d", q.key, q.label, n)
	switch {
	case active:
		return m.theme.badge(text, tierSolid, q.style)
	case n > 0:
		return m.theme.badge(text, tierSoft, q.style)
	}
	return seg{" " + text + " ", m.theme.dim}
}

// filterBadge names the active text filter: a solid badge in the accent
// color, since emphasis is reserved for the active filter, so that it is
// noticed at the right end of the title line of the repository panel;
// without colors, the word filter keeps it recognizable.
func (m *Model) filterBadge(text string) seg {
	return m.theme.badge("filter "+text, tierSolid, m.theme.accent)
}

// keycap renders a key as a keycap; without colors, brackets replace the
// padding, as for badges.
func (m *Model) keycap(key string) string {
	if m.theme.noColor {
		return "[" + key + "]"
	}
	return line(m.theme.rounded(seg{" " + key + " ", m.theme.keycap})...)
}

// hints renders key hints as keycaps followed by their description,
// separated by spacing.
func (m *Model) hints(pairs ...string) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, m.keycap(pairs[i])+" "+m.theme.dim.Render(pairs[i+1]))
	}
	return strings.Join(parts, "   ")
}

// activity describes what runs in the background: loading the inventory,
// a batch with its progress, or inspections.
func (m *Model) activity() string {
	t := m.theme
	switch {
	case m.loadingInventory:
		return t.key.Render(m.spinnerFrame()) + " loading inventory"
	case m.ops.Batch() != nil && !m.ops.Batch().Done() && (m.mode != modeOperations || m.confirmQuit):
		// The operations view shows the progress itself, unless the quit
		// confirmation covers it.
		b, done := m.ops.Batch(), 0
		counts := map[domain.OperationStatus]int{}
		for _, r := range b.Rows {
			counts[r.Result.Status]++
			if r.Result.Status.Final() {
				done++
			}
		}
		return t.key.Render(m.spinnerFrame()) + " " + string(b.Op) + " " +
			m.progressBar(counts, 12) + fmt.Sprintf(" %d/%d", done, len(b.Rows))
	case m.pendingInspect() > 0:
		return t.key.Render(m.spinnerFrame()) + fmt.Sprintf(" inspecting %d", m.pendingInspect())
	}
	return ""
}

func (m *Model) footerLine() string {
	var pairs, dropOrder, kept []string
	switch {
	case m.confirmQuit:
		pairs = []string{"Enter/y", "quit", "Esc/n", "keep running"}
	case m.mode == modeFilter:
		// The prompt needs the whole line; a toast shows again afterward.
		return m.theme.paintOn(fitANSI(m.filterPrompt(), m.width), m.theme.band)
	case m.mode == modeFamily:
		pairs = []string{"↑/↓", "move", "Enter", "choose", "Ctrl+U", "erase search", "Esc", "cancel"}
	case m.mode == modeOperations:
		pairs = m.operationHints()
	case m.mode == modeUpdatePreview:
		pairs = []string{"Enter/y", "fetch and update", "j/k", "move", "Esc/n", "cancel"}
	case m.mode == modeCleanupPreview:
		if m.cleanupLoading() || slices.ContainsFunc(m.cleanup.rows(), app.CleanupCandidate.Deletable) {
			pairs = []string{"Enter/y", "delete", "j/k", "move", "Esc/n", "cancel"}
		} else {
			pairs = []string{"j/k", "move", "Esc/n", "close"}
		}
	case m.mode == modeSort:
		pairs = []string{"j/k", "move", "Enter", "choose", "n…h", "sort at once", "Esc", "close"}
	case m.mode == modeLaunchers || m.mode == modeCopy:
		pairs = []string{"j/k", "move", "Enter", "choose", "Esc", "close"}
	case m.mode == modeError:
		if m.dialogScrolls() {
			pairs = append(pairs, "j/k", "scroll")
		}
		if r := m.current(); r != nil && m.fetchFailed(r) {
			pairs = append(pairs, "t", "fetch in terminal")
		}
		pairs = append(pairs, "Esc", "close")
	case m.mode == modeHelp:
		if m.dialogScrolls() {
			pairs = append(pairs, "j/k", "scroll", "PgDn/PgUp", "page")
		}
		pages := m.helpPages()
		pairs = append(pairs, "Tab", pages[(m.helpPage+1)%len(pages)].name, "Esc", "close")
	case m.mode == modeDetail:
		if m.zoom {
			pairs = []string{"j/k", "scroll", "PgDn/PgUp", "page", "J/K", "repository", "Enter", m.enterName(), "i/Esc/q", "back"}
			dropOrder = []string{"PgDn/PgUp", "J/K"}
			break
		}
		pairs = []string{"j/k", "move", "[/]", "section", "J/K", "repository", "Enter", m.enterName()}
		if m.focus != nil && m.focus.commitID() != "" {
			pairs = append(pairs, "h/l", "file")
		}
		if m.boxCut() {
			pairs = append(pairs, "PgDn/PgUp", "scroll")
		}
		pairs = append(pairs, "f", "fetch", "u", "update", "y", "copy")
		if len(m.menuLaunchers()) > 0 {
			pairs = append(pairs, "o", "launch")
		}
		pairs, dropOrder = append(pairs, "Esc", "back"), detailHintDropOrder
	default:
		pairs, dropOrder = m.normalHints(), hintDropOrder
		kept = m.markHints()
	}
	right := ""
	if a := m.activity(); a != "" {
		right = a + " "
	}
	// The last hint, ? or the way out of a dialog, keeps its room beside
	// the activity and the message: a space before it and one column apart
	// from the activity. The message keeps at least minToast cells and
	// beyond them gives way to the keys of marks.
	if m.message != "" {
		room := m.width - ansi.StringWidth(right) - ansi.StringWidth(m.hints(pairs[len(pairs)-2:]...)) - 2
		want := room
		if len(kept) > 0 {
			want -= ansi.StringWidth(m.hints(kept...)) + 3
		}
		right += m.toast(room, want)
	}
	lw := max(m.width-ansi.StringWidth(right), 0)
	if lw == 0 {
		return m.theme.paintOn(fitANSI(right, m.width), m.theme.band)
	}
	if right != "" {
		// One column keeps the hints apart from the activity.
		lw = max(lw-1, 0)
		right = " " + right
	}
	left := " " + m.fitHints(pairs, dropOrder, lw-1)
	return m.theme.paintOn(fitANSI(left, lw)+right, m.theme.band)
}

// toast renders the message of the footer in want cells, but in at least
// minToast cells for the text and at most room cells and about half the
// width. It is empty if room leaves fewer than minToast cells for the text.
func (m *Model) toast(room, want int) string {
	style, icon := m.theme.success, m.icons.clean
	if m.messageErr {
		style, icon = m.theme.err, m.icons.failed
	}
	render := func(msg string) string {
		b := m.theme.badge(msg, tierSolid, style)
		// One column of space keeps the message off the edge, like the
		// filter in the header.
		return line(m.theme.rounded(b)...) + " "
	}
	frame := ansi.StringWidth(render(""))
	w := min(max(m.width/2, 20)-2, max(want-frame, minToast), room-frame)
	if w < minToast {
		return ""
	}
	msg := icon + " " + m.message
	if ansi.StringWidth(msg) > w {
		msg = ansi.Truncate(msg, w, "…")
	}
	return render(msg)
}

// minToast is the narrowest text of a message in the footer, as narrow as
// half of a narrow terminal made it before other hints kept their room.
const minToast = 18

// hintDropOrder lists the keys whose hints give way, in this order, when
// the footer is too narrow for all hints of the main view, so that the
// keys of marks, Enter, f, u, Esc, and ? stay visible. o and d go first, so
// that they never take the room of another hint.
var hintDropOrder = []string{"o", "d", "U", "F", "y", "c", "e", "/"}

// detailHintDropOrder lists the hints of the focused panel that give way
// first: f and u, which the table offers too, then the navigation within the
// panel before the copy menu, so that the keys that start a program stay
// visible.
var detailHintDropOrder = []string{"f", "u", "[/]", "J/K", "y"}

// fitHints renders the hints of pairs in at most w cells. Hints give way
// whole: first those of the keys in dropOrder, then from the right, except
// the last one, which names ? or leaves a dialog and goes only when it does
// not fit alone.
func (m *Model) fitHints(pairs, dropOrder []string, w int) string {
	s := m.hints(pairs...)
	for _, k := range dropOrder {
		if ansi.StringWidth(s) <= w {
			break
		}
		for i := 0; i+1 < len(pairs); i += 2 {
			if pairs[i] == k {
				pairs = slices.Delete(slices.Clone(pairs), i, i+2)
				s = m.hints(pairs...)
				break
			}
		}
	}
	for ansi.StringWidth(s) > w && len(pairs) > 2 {
		pairs = slices.Delete(slices.Clone(pairs), len(pairs)-4, len(pairs)-2)
		s = m.hints(pairs...)
	}
	if ansi.StringWidth(s) > w {
		return ""
	}
	return s
}

// markHints lists the hints of the keys of marks, which lead the hints of
// the main view and keep their room beside a batch and a message.
func (m *Model) markHints() []string {
	if len(m.marks) == 0 {
		return nil
	}
	return []string{"f", "fetch marked", "u", "update marked", "A", "clear marks"}
}

// normalHints lists the most important actions for the current row and
// selection; all others are in the help view.
func (m *Model) normalHints() []string {
	var pairs []string
	// With marks, their keys lead, so that the key that clears them stays
	// visible beside the progress of a batch; d among them gives way first
	// and keeps no room beside a message.
	if marks := m.markHints(); len(marks) > 0 {
		pairs = append(pairs, marks[:4]...)
		pairs = append(pairs, "d", "delete merged")
		pairs = append(pairs, marks[4:]...)
	}
	if row := m.currentRow(); row.count > 0 {
		action := "expand"
		if m.isExpanded(row.family) {
			action = "collapse"
		}
		pairs = append(pairs, "Enter", action)
		if len(m.familyErrors(row.family)) > 0 {
			pairs = append(pairs, "e", "errors")
		}
	} else if r := m.current(); r != nil {
		pairs = append(pairs, "Enter", m.app.GitClient.Name(), "y", "copy")
		if len(m.menuLaunchers()) > 0 {
			pairs = append(pairs, "o", "launch")
		}
		if m.firstError(r) != "" {
			pairs = append(pairs, "e", "errors")
		}
		if len(m.panelItems(r)) > 0 {
			pairs = append(pairs, "c", "inspect")
		}
	}
	if len(m.marks) == 0 && len(m.rows) > 0 {
		// Rows without a visible repository are collapsed families.
		shown := len(m.visible) > 0
		pairs = append(pairs, "f", "fetch")
		if shown {
			pairs = append(pairs, "F", "fetch shown")
		}
		pairs = append(pairs, "u", "update")
		if shown {
			pairs = append(pairs, "U", "update shown")
		}
	}
	pairs = append(pairs, "/", "filter")
	if m.filter.Text != "" {
		pairs = append(pairs, "Esc", "clear filter")
	}
	return append(pairs, "?", "keys")
}

// operationHints lists the actions that apply to the batch and the selected
// row of the operations view.
func (m *Model) operationHints() []string {
	pairs := []string{"j/k", "move", "Enter", m.app.GitClient.Name()}
	if b := m.ops.Batch(); b != nil {
		failed := false
		for _, r := range b.Rows {
			failed = failed || r.Result.Status == domain.StatusFailed || r.Result.Status == domain.StatusCancelled
		}
		switch {
		case !b.Done() || m.ops.UpdatePending():
			pairs = append(pairs, "c", "cancel")
		case failed:
			pairs = append(pairs, "x", "retry failed")
		}
		if b.Done() && b.Op == domain.OperationUpdate {
			pairs = append(pairs, "u", "continue")
		}
		if m.opSelected < len(b.Rows) {
			if row := b.Rows[m.opSelected]; row.Job.Operation == domain.OperationFetch && row.Result.Status == domain.StatusFailed {
				pairs = append(pairs, "t", "retry in terminal")
			}
		}
	}
	return append(pairs, "Esc", "close")
}
