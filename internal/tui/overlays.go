package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/config"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/launcher"
)

// modal returns the dialog for the current mode, or nil.
func (m *Model) modal(h int) []string {
	mw, rows, title, lines, ok := m.dialog(h)
	if !ok {
		return nil
	}
	footer := ""
	scrolls := !m.confirmQuit && (m.mode == modeHelp || m.mode == modeError)
	if !m.confirmQuit && m.mode == modeHelp {
		footer = "headquarters " + m.version
	}
	if scrolls {
		// A resized terminal can leave the offset past the end.
		start := min(m.overlayIdx, max(len(lines)-rows, 0))
		if len(lines) > rows {
			pos := fmt.Sprintf("lines %d–%d of %d", start+1, start+rows, len(lines))
			// The position leads, so that a narrow frame shortens the
			// version instead.
			footer = strings.TrimSuffix(pos+" · "+footer, " · ")
		}
		lines = lines[start:]
	}
	if len(lines) > rows {
		lines = lines[:rows]
	}
	padded := make([]string, len(lines))
	for i, l := range lines {
		padded[i] = " " + fitANSI(l, mw-4) + " "
	}
	return m.dialogFrame(title, footer, padded, mw, len(padded)+2)
}

// dialog returns the width, the rows for lines, the title, and all lines of
// the dialog for the current mode, or of the quit confirmation, which takes
// the place of the dialog it covers, in h lines of the main area; ok is
// false without a dialog.
func (m *Model) dialog(h int) (mw, rows int, title string, lines []string, ok bool) {
	type spec struct {
		width int
		build func(iw, rows int) (string, []string)
	}
	specs := map[mode]spec{
		modeHelp:           {0, m.viewHelp}, // width set below
		modeError:          {100, m.viewError},
		modeSort:           {40, m.viewSort},
		modeFamily:         {50, m.viewFamily},
		modeOperations:     {100, m.viewOperations},
		modeUpdatePreview:  {100, m.viewUpdatePreview},
		modeCleanupPreview: {100, m.viewCleanupPreview},
		modeLaunchers:      {70, m.viewLaunchers},
		modeCopy:           {70, m.viewCopy},
	}
	s, ok := specs[m.mode]
	if m.confirmQuit {
		s, ok = spec{72, m.viewConfirmQuit}, true
	}
	if !ok {
		return 0, 0, "", nil, false
	}
	if !m.confirmQuit && m.mode == modeHelp {
		s.width = m.helpWidth()
	}
	mw = min(s.width, m.width-4)
	rows = max(h-4, 3)
	title, lines = s.build(mw-4, rows)
	return mw, rows, title, lines, true
}

// dialogScrolls reports whether the dialog has more lines than room.
func (m *Model) dialogScrolls() bool {
	_, rows, _, lines, _ := m.dialog(m.mainHeight())
	return len(lines) > rows
}

// scrollDialog moves the scroll offset of the dialog by a key that scrolls
// and reports whether key scrolls. The offset stays within the lines, so
// that scrolling back takes effect at once.
func (m *Model) scrollDialog(key string) bool {
	_, rows, _, lines, _ := m.dialog(m.mainHeight())
	last := max(len(lines)-rows, 0)
	// A wider terminal can have left the offset past the end.
	m.overlayIdx = min(m.overlayIdx, last)
	switch key {
	case "j", "down":
		m.overlayIdx++
	case "k", "up":
		m.overlayIdx--
	case "pgdown", " ":
		m.overlayIdx += rows
	case "pgup":
		m.overlayIdx -= rows
	case "g", "home":
		m.overlayIdx = 0
	case "G", "end":
		m.overlayIdx = last
	default:
		return false
	}
	m.overlayIdx = min(max(m.overlayIdx, 0), last)
	return true
}

// dialogFrame draws the rounded frame of a dialog of size w×h with a title
// embedded in the top border and optional info in the bottom border. Panels
// have no frame; only dialogs, drawn over the dimmed view, need an edge.
// A dialog has the focus, so its frame has the active-border color.
func (m *Model) dialogFrame(title, footer string, lines []string, w, h int) []string {
	if w < 4 || h < 2 {
		return nil
	}
	border := m.theme.focus
	titleStyle := border.Bold(true)
	inner := w - 2
	out := make([]string, 0, h)

	top := ""
	if title != "" {
		t := ansi.Truncate(" "+domain.Printable(title)+" ", inner-2, "…")
		top = border.Render("╭─") + titleStyle.Render(ansi.Strip(t))
		top += border.Render(strings.Repeat("─", max(inner-1-ansi.StringWidth(t), 0)) + "╮")
	} else {
		top = border.Render("╭" + strings.Repeat("─", inner) + "╮")
	}
	out = append(out, top)

	for i := 0; i < h-2; i++ {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		out = append(out, border.Render("│")+fitANSI(line, inner)+border.Render("│"))
	}

	bottom := ""
	if footer != "" {
		f := ansi.Truncate(" "+domain.Printable(footer)+" ", inner-2, "…")
		bottom = border.Render("╰"+strings.Repeat("─", max(inner-1-ansi.StringWidth(f), 0))) +
			m.theme.dim.Render(ansi.Strip(f)) + border.Render("─╯")
	} else {
		bottom = border.Render("╰" + strings.Repeat("─", inner) + "╯")
	}
	return append(out, bottom)
}

// window returns at most rows lines around the selected index.
func window(lines []string, selected, rows int) []string {
	if len(lines) <= rows || rows <= 0 {
		return lines
	}
	start := windowStart(len(lines), selected, rows)
	return lines[start : start+rows]
}

// windowStart is the first of rows lines out of n that keep selected near
// the middle; n must be greater than rows.
func windowStart(n, selected, rows int) int {
	return min(max(selected-rows/2, 0), n-rows)
}

// selectable renders a plain text line of a list, highlighted if selected.
func (m *Model) selectable(text string, selected bool, iw int, style lipgloss.Style) string {
	text = domain.Printable(text)
	if selected {
		return m.theme.selection(fitANSI(text, iw))
	}
	return style.Render(text)
}

// menuLine renders an entry of a menu (ADR 0084): lead, such as the mark of
// the current sort order, then, if the menu has keys, the entry's key as a
// keycap or blank cells as wide as one, and text. The selected entry is
// highlighted across the line; its keycap keeps its colors, as in the
// footer.
func (m *Model) menuLine(lead, key string, keyed bool, text string, selected bool, iw int, style lipgloss.Style) string {
	lead, text = domain.Printable(lead), domain.Printable(text)
	keyCol := ""
	if keyed {
		keyCol = strings.Repeat(" ", ansi.StringWidth(m.keycap("x")))
		if key != "" {
			keyCol = m.keycap(key)
		}
		text = " " + text
	}
	if !selected {
		return style.Render(lead) + keyCol + style.Render(text)
	}
	rest := max(iw-ansi.StringWidth(lead)-ansi.StringWidth(keyCol), 0)
	return m.theme.selection(lead) + keyCol + m.theme.selection(fitANSI(text, rest))
}

// helpColumn is a column of the help view. Keys are aligned to the widest
// key of the column; actions that do not fit are wrapped below themselves.
type helpColumn struct {
	groups  []BindingGroup
	keyW    int // width of the widest key
	natural int // width that shows every title and action on one line
}

// minHelpAction is the narrowest action text that still allows two columns.
const minHelpAction = 24

func newHelpColumn(groups []BindingGroup) helpColumn {
	c := helpColumn{groups: groups}
	for _, g := range groups {
		for _, b := range g.Bindings {
			c.keyW = max(c.keyW, ansi.StringWidth(b.Keys))
		}
	}
	for _, g := range groups {
		c.natural = max(c.natural, ansi.StringWidth(g.Title))
		for _, b := range g.Bindings {
			c.natural = max(c.natural, c.indent()+ansi.StringWidth(b.Action))
		}
	}
	return c
}

// indent is the width of the key column with its margins; keycaps add a
// cell of padding on each side.
func (c helpColumn) indent() int { return 2 + 1 + c.keyW + 1 + 2 }

func (c helpColumn) render(m *Model, w int) []string {
	var out []string
	for _, g := range c.groups {
		for _, l := range strings.Split(ansi.Wrap(g.Title, max(w, 1), ""), "\n") {
			out = append(out, m.theme.section(l, m.theme.heading, w))
		}
		for _, b := range g.Bindings {
			lines := strings.Split(ansi.Wrap(b.Action, max(w-c.indent(), 8), ""), "\n")
			// Keys are keycaps as in the footer; symbols of a legend are not
			// keys and keep their place without a cap.
			key := m.theme.key.Render(" " + b.Keys + " ")
			if !g.Legend {
				key = m.keycap(b.Keys)
			}
			pad := strings.Repeat(" ", max(c.keyW-ansi.StringWidth(b.Keys), 0))
			out = append(out, "  "+key+pad+"  "+lines[0])
			for _, l := range lines[1:] {
				out = append(out, strings.Repeat(" ", c.indent())+l)
			}
		}
		out = append(out, "")
	}
	// The blank line separates groups; after the last one it would only
	// make the page a line longer than its content.
	return out[:max(len(out)-1, 0)]
}

// helpPage is a page of the help view: left beside right in the wide help,
// single in the narrow one.
type helpPage struct {
	name                string
	left, right, single helpColumn
}

// newHelpPage shares groups between two columns of about the same height:
// the left column takes groups, in their order, while the middle of a
// group lies in the first half of the lines.
func newHelpPage(name string, groups []BindingGroup) helpPage {
	height := func(g BindingGroup) int { return len(g.Bindings) + 2 }
	total := 0
	for _, g := range groups {
		total += height(g)
	}
	n, left := 0, 0
	for ; n < len(groups) && 2*left+height(groups[n]) <= total; n++ {
		left += height(groups[n])
	}
	return helpPage{name, newHelpColumn(groups[:n]), newHelpColumn(groups[n:]), newHelpColumn(groups)}
}

// helpPages returns the pages of the help view in the order of Tab. The
// first lists the keys of the part of the main view that has the focus, so
// that the keys that act now are read without scrolling. The symbols have
// a page of their own: they answer another question than the keys.
func (m *Model) helpPages() []helpPage {
	context, name := contextTable, "table"
	if m.focusReturn() == modeDetail {
		context, name = contextDetail, "detail panel"
	}
	var here []BindingGroup
	for _, g := range bindings {
		if g.Context == context {
			here = append(here, g)
		}
	}
	return []helpPage{
		newHelpPage(name, here),
		newHelpPage("all keys", bindings),
		newHelpPage("symbols", []BindingGroup{
			{Title: "Health column (most important state only)", Legend: true, Bindings: m.icons.healthLegend()},
			{Title: "Symbols", Legend: true, Bindings: m.icons.legend()},
		}),
	}
}

// openHelp opens the help view on its first page.
func (m *Model) openHelp() {
	m.mode, m.overlayIdx, m.helpPage = modeHelp, 0, 0
}

// turnHelpPage shows the page that is by pages after the current one, in a
// circle, from its top.
func (m *Model) turnHelpPage(by int) {
	n := len(m.helpPages())
	m.helpPage, m.overlayIdx = ((m.helpPage+by)%n+n)%n, 0
}

// helpWidth is the width of the help dialog that shows every entry of every
// page on one line, so that the frame keeps its place between the pages.
func (m *Model) helpWidth() int {
	w := 0
	for _, p := range m.helpPages() {
		w = max(w, p.left.natural+2+p.right.natural+4)
	}
	return w
}

func (m *Model) viewHelp(iw, _ int) (string, []string) {
	pages := m.helpPages()
	p := pages[min(m.helpPage, len(pages)-1)]
	title := "Help ─ " + p.name
	left, right := p.left, p.right
	if iw < left.indent()+minHelpAction+2+right.indent()+minHelpAction {
		return title, p.single.render(m, iw)
	}
	// Share the width in proportion to the natural widths.
	lw := left.natural
	if lw+2+right.natural > iw {
		lw = (iw - 2) * left.natural / (left.natural + right.natural)
	}
	lw = max(lw, left.indent()+minHelpAction)
	l, r := left.render(m, lw), right.render(m, iw-2-lw)
	out := make([]string, max(len(l), len(r)))
	for i := range out {
		a, b := "", ""
		if i < len(l) {
			a = l[i]
		}
		if i < len(r) {
			b = r[i]
		}
		out[i] = fitANSI(a, lw) + "  " + b
	}
	return title, out
}

// renderLines splits external multi-line text, such as Git error output, into
// printable lines of at most w cells with a prefix; a line that is too wide
// is wrapped behind the indent of the prefix, so that nothing is cut off.
func renderLines(style lipgloss.Style, prefix, text string, w int) []string {
	indent := strings.Repeat(" ", ansi.StringWidth(prefix))
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		wrapped := ansi.Wrap(domain.Printable(l), max(w-len(indent), 1), "")
		for i, part := range strings.Split(wrapped, "\n") {
			p := prefix
			if i > 0 {
				p = indent
			}
			out = append(out, style.Render(p+part))
		}
	}
	return out
}

// viewError shows the errors of the selected repository, or of each
// repository that the selected family row counts as an error.
func (m *Model) viewError(iw, rows int) (string, []string) {
	t := m.theme
	var body []string
	title := "Errors and warnings"
	if row := m.currentRow(); row.count > 0 {
		title = string(row.family) + " ─ errors and warnings"
		for _, r := range m.familyErrors(row.family) {
			if len(body) > 0 {
				body = append(body, "")
			}
			body = append(body, t.section(r.Name, t.heading, iw))
			body = append(body, m.errorLines(r, iw)...)
		}
	} else if r := m.current(); r != nil {
		title = r.Name + " ─ errors and warnings"
		body = m.errorLines(r, iw)
	}
	if len(body) == 0 {
		body = append(body, t.success.Render(m.icons.clean+" no errors"))
	}
	warnings := m.warnings
	if m.reloadErr != "" {
		warnings = append(slices.Clone(warnings), m.reloadErr)
	}
	if len(warnings) > 0 {
		body = append(body, "", t.section("Warnings", t.warn, iw))
		for _, w := range warnings {
			body = append(body, renderLines(t.warn, "  ", w, iw)...)
		}
	}
	return title, body
}

// errorLines renders the errors and the latest operation of r, or nothing
// if it has neither.
func (m *Model) errorLines(r *domain.Repository, iw int) []string {
	t := m.theme
	var out []string
	if r.EntryError != nil {
		out = append(out, renderLines(t.err, "", "entry: "+r.Availability.String()+": "+r.EntryError.Error(), iw)...)
	}
	if r.Inspected.Err != nil {
		out = append(out, renderLines(t.err, "", "inspection: "+r.Inspected.Err.Error(), iw)...)
	}
	if last := m.lastOp(r.ID); last != nil {
		l := fmt.Sprintf("last %s: %s", last.Operation, last.Status)
		if last.ExitCode != nil {
			l += fmt.Sprintf(" (exit status %d)", *last.ExitCode)
		}
		if last.Error != nil {
			l += ": " + firstLine(last.Error.Error())
		}
		out = append(out, renderLines(t.statusStyle(last.Status), "", l, iw)...)
		if s := strings.TrimSpace(last.Stderr); s != "" {
			out = append(out, renderLines(t.dim, "  ", s, iw)...)
		}
	}
	return out
}

func (m *Model) viewSort(iw, rows int) (string, []string) {
	var body []string
	for i, k := range app.SortKeys {
		mark := " "
		if k == m.sortKey {
			mark = m.icons.clean
		}
		// The first letter of the configuration name selects the order.
		body = append(body, m.menuLine(mark+" ", config.SortOrders[i][:1], true, k.String(), i == m.overlayIdx, iw, m.theme.plain))
	}
	return "Sort by", body
}

func (m *Model) viewFamily(iw, rows int) (string, []string) {
	head := "Search: " + domain.Printable(m.familyQuery) + m.theme.key.Render("█")
	var body []string
	for i, choice := range m.familyChoices() {
		prefix := "  "
		if choice == m.familyIdx {
			prefix = m.icons.clean + " "
		}
		body = append(body, m.selectable(prefix+m.familyLabel(choice), i == m.overlayIdx, iw, m.theme.plain))
	}
	if len(body) == 0 {
		body = append(body, m.theme.dim.Render("No matching families"))
	}
	return "Choose family", append([]string{head}, window(body, m.overlayIdx, rows-1)...)
}

// opGroups orders the rows of the operations view by status: rows that need
// attention first, completed rows last.
var opGroups = []struct {
	title  string
	status domain.OperationStatus
}{
	{"running", domain.StatusRunning},
	{"failed", domain.StatusFailed},
	{"cancelled", domain.StatusCancelled},
	{"skipped", domain.StatusSkipped},
	{"queued", domain.StatusQueued},
	{"completed", domain.StatusSucceeded},
}

// opOrder returns the indexes of the batch rows in display order.
func (m *Model) opOrder() []int {
	b := m.ops.Batch()
	if b == nil {
		return nil
	}
	var order []int
	for _, g := range opGroups {
		for i, row := range b.Rows {
			if row.Result.Status == g.status {
				order = append(order, i)
			}
		}
	}
	return order
}

func (m *Model) firstOpRow() int {
	if order := m.opOrder(); len(order) > 0 {
		return order[0]
	}
	return 0
}

func (m *Model) viewOperations(iw, rows int) (string, []string) {
	b := m.ops.Batch()
	if b == nil {
		return "Operations", []string{"no operations"}
	}
	t := m.theme
	counts := map[domain.OperationStatus]int{}
	for _, r := range b.Rows {
		counts[r.Result.Status]++
	}
	total := len(b.Rows)
	done := counts[domain.StatusSucceeded] + counts[domain.StatusFailed] + counts[domain.StatusSkipped] + counts[domain.StatusCancelled]
	// The group titles count the rows by status; the head counts the
	// finished rows.
	summary := fmt.Sprintf("  %d/%d · %d%%", done, total, done*100/max(total, 1))
	bar := m.progressBar(counts, max(iw-ansi.StringWidth(summary), 10))
	head := []string{bar + summary}
	op := string(b.Op)
	if m.ops.FetchForUpdate() {
		op = "update: fetch"
		head = append(head, t.dim.Render("Fetching first; the update starts when the fetch is finished."))
	}

	// A cleanup lists a branch in every row, an update in the rows of pinned
	// branches that are not checked out.
	branchColumn := b.Op == domain.OperationCleanup
	for _, row := range b.Rows {
		branchColumn = branchColumn || row.Branch != ""
	}
	var list []string
	// group holds for every line the index of its group title; the blank
	// line before a title belongs to the title.
	var group []int
	selLine := 0
	for _, g := range opGroups {
		if counts[g.status] == 0 {
			continue
		}
		icon, style := m.icons.queued, t.dim
		switch g.status {
		case domain.StatusRunning:
			icon, style = m.spinnerFrame(), t.key
		case domain.StatusSucceeded:
			icon, style = m.icons.clean, t.success
		case domain.StatusFailed:
			icon, style = m.icons.failed, t.err
		case domain.StatusSkipped:
			icon, style = "–", t.warn
		case domain.StatusCancelled:
			icon = "–"
		}
		title := len(list) + 1
		list = append(list, "", t.section(fmt.Sprintf("%s %s %d", icon, capitalize(g.title), counts[g.status]), style, iw))
		group = append(group, title, title)
		for i, row := range b.Rows {
			if row.Result.Status != g.status {
				continue
			}
			group = append(group, title)
			name := string(row.Job.RepositoryID)
			if r := m.repo(row.Job.RepositoryID); r != nil {
				name = r.Name
			}
			text := fmt.Sprintf(" %s %s", icon, runewidth.FillRight(runewidth.Truncate(domain.Printable(name), 24, "…"), 24))
			if branchColumn {
				text += " " + runewidth.FillRight(runewidth.Truncate(domain.Printable(row.Branch), 24, "…"), 24)
			}
			fu, resolved := m.followUp(row)
			if fu != "" {
				fu = "  → " + fu
			}
			if row.Result.Status.Final() && row.Result.Error != nil {
				// A label fits; the first line of an error without one is
				// shortened, and the selected row shows it in full.
				w := max(app.MaxLabelWidth, iw-runewidth.StringWidth(text)-1-ansi.StringWidth(fu))
				if cause := causeLine(row.Result); cause != "" {
					text += " " + truncateStart(cause, w)
				} else {
					text += " " + runewidth.Truncate(domain.Printable(rowReason(row.Result.Error)), min(opReasonWidth, w), "…")
				}
			}
			selected := i == m.opSelected
			if selected {
				selLine = len(list)
			}
			if fu != "" {
				fuStyle := t.warn
				if resolved {
					fuStyle = t.success
				}
				if selected {
					list = append(list, m.selectable(text+fu, true, iw, style))
				} else {
					list = append(list, style.Render(domain.Printable(text))+fuStyle.Render(fu))
				}
				continue
			}
			list = append(list, m.selectable(text, selected, iw, style))
		}
	}

	// While any row has a reason, the list leaves room for the reason of
	// the selected row, so its height does not change while the selection
	// moves.
	var reason []string
	for _, row := range b.Rows {
		if opReasonPrefix(row.Result) != "" {
			reason = m.opReason(iw)
			break
		}
	}
	var detail []string
	if m.opSelected < total {
		res := b.Rows[m.opSelected].Result
		if s := strings.TrimSpace(res.Stderr); s != "" && res.Status == domain.StatusFailed {
			detail = append(detail, "", t.section("stderr", t.heading, iw))
			detail = append(detail, renderLines(t.dim, "  ", s, iw)...)
			if len(detail) > 8 {
				detail = append(detail[:8], t.dim.Render("  …"))
			}
		}
	}
	state := "running"
	if !m.ops.Running() {
		state = "finished"
	}
	var incoming []string
	id, rng, known := m.opIncoming()
	if known && rng.Behind > 0 && m.incomingCount() > 0 {
		title := "Incoming commits as of the last fetch"
		if b.Op == domain.OperationUpdate {
			title = "Commits of this update"
		}
		incoming = []string{"", t.section(title, t.heading, iw)}
	}
	avail := rows - len(head) - len(reason) - len(detail)
	if len(incoming) > 0 {
		// The list keeps a few rows; the incoming commits take the rest up to
		// the configured count and the line of omitted commits.
		want := len(incoming) + min(m.incomingCount(), rng.Behind) + 1
		listRows := min(len(list), max(avail-want, min(len(list), 4)))
		if lines := m.incomingLines(m.now(), id, rng, avail-listRows-len(incoming), iw); len(lines) > 0 {
			incoming = append(incoming, lines...)
			avail = listRows
		} else {
			incoming = nil
		}
	}
	body := append(head, groupWindow(list, group, selLine, avail)...)
	body = append(body, reason...)
	body = append(body, incoming...)
	return fmt.Sprintf("%s ─ %s ─ %s", op, rowCount(b.Rows, ""), state), append(body, detail...)
}

// causeLine is the first line of the stderr of a failed operation, where Git
// and SSH name the cause, or "" without one.
func causeLine(res domain.OperationResult) string {
	if res.Status != domain.StatusFailed {
		return ""
	}
	return domain.Printable(firstLine(strings.TrimSpace(res.Stderr)))
}

// truncateStart cuts the start of s if it is wider than w cells: a message
// of Git names the cause at its end, after the URL of the remote.
func truncateStart(s string, w int) string {
	over := ansi.StringWidth(s) - w
	if over <= 0 {
		return s
	}
	return "…" + ansi.TruncateLeft(s, over+1, "")
}

// opReasonWidth is the most that the first line of an error takes in a batch
// row if it has neither a label nor stderr.
const opReasonWidth = 32

// opReasonPrefix introduces the full reason of a finished row that was
// skipped or failed with an error; it is "" for other rows.
func opReasonPrefix(res domain.OperationResult) string {
	switch {
	case res.Error == nil:
		return ""
	case res.Status == domain.StatusSkipped:
		return "Skipped:"
	case res.Status == domain.StatusFailed:
		return "Failed:"
	}
	return ""
}

// opReason shows the full reason of the selected batch row in
// previewReasonLines lines; they stay blank for a row without one.
func (m *Model) opReason(iw int) []string {
	out := make([]string, previewReasonLines)
	b := m.ops.Batch()
	if m.opSelected < 0 || m.opSelected >= len(b.Rows) {
		return out
	}
	res := b.Rows[m.opSelected].Result
	prefix := opReasonPrefix(res)
	if prefix == "" {
		return out
	}
	return append(out[:1], m.reasonLines(prefix, opReasonText(res), iw, previewReasonLines-1, opReasonIndent)...)
}

// opReasonText is the full reason of a row. The error of a failed Git
// process contains its stderr, which the stderr block of a failed row
// lists, so the reason refers to it instead of repeating it.
func opReasonText(res domain.OperationResult) string {
	text := res.Error.Error()
	stderr := strings.TrimSpace(res.Stderr)
	if res.Status != domain.StatusFailed || stderr == "" || !strings.Contains(text, stderr) {
		return text
	}
	text = strings.TrimRight(strings.Replace(text, stderr, "", 1), ": ")
	if text == "" {
		text = "git failed"
		if res.ExitCode != nil {
			text = fmt.Sprintf("git exited with status %d", *res.ExitCode)
		}
	}
	return text + "; see stderr below"
}

// rowReason is the reason of a batch row: the label of a skipped job that
// has one, otherwise the first line of the error.
func rowReason(err error) string {
	var skip *app.SkipError
	if errors.As(err, &skip) && skip.Reason.Label != "" {
		return skip.Reason.Label
	}
	return firstLine(err.Error())
}

// groupWindow returns at most rows lines of a grouped list around the
// selected line; group holds the line of the title of each line. If the
// title of the first shown group is scrolled off, it is kept as the first
// line, because the rows carry their status only through their group.
func groupWindow(list []string, group []int, selected, rows int) []string {
	if len(list) <= rows || rows < 2 {
		return window(list, selected, rows)
	}
	start := windowStart(len(list), selected, rows)
	if group[start] >= start {
		return list[start : start+rows]
	}
	start = windowStart(len(list), selected, rows-1)
	if group[start] >= start {
		return list[start:min(start+rows, len(list))]
	}
	return append([]string{list[group[start]]}, list[start:start+rows-1]...)
}

func (m *Model) viewConfirmQuit(iw, rows int) (string, []string) {
	t := m.theme
	b := m.ops.Batch()
	var open []app.BatchRow
	for _, r := range b.Rows {
		if !r.Result.Status.Final() {
			open = append(open, r)
		}
	}
	head := fmt.Sprintf("The %s batch has %s.", b.Op, rowCount(open, "unfinished "))
	if len(open) == 0 && m.ops.UpdatePending() {
		head = "The update has not started yet; its fetch is being checked."
	}
	return "Quit", []string{
		t.bold.Render(head),
		"",
		"Quitting cancels them. Running fetches are asked to stop, so that",
		"they can remove their lock files; a fast-forward or branch deletion",
		"that has started finishes first.",
		"",
		m.hints("Enter/y", "quit", "Esc/n", "keep running"),
	}
}

// Columns of the update confirmation: the repository, the branch if pinned
// branches are listed, the counts, the age of the last fetch, and the label
// of a row that is not updated. The name and branch columns narrow so that
// a label still fits.
const (
	previewNameWidth   = 24
	previewNarrowWidth = 16
	previewCountsWidth = 9
	previewFetchWidth  = 9
)

// previewReasonLines is the height of the reason of the selected row: a
// blank line and two lines of text.
const previewReasonLines = 3

// opReasonIndent is the width of the prefix of a reason in the operations
// view, such as "Skipped:"; the update confirmation labels its reason like
// the detail panel.
const opReasonIndent = 9

// previewColumns returns the widths of the name and branch columns for the
// content width iw; branch is 0 without a branch column.
func previewColumns(iw int, branches bool) (name, branch int) {
	name = previewNameWidth
	if branches {
		branch = previewNameWidth
	}
	full := name + 1 + previewCountsWidth + 1 + previewFetchWidth + 1 + app.MaxLabelWidth
	if branches {
		full += branch + 1
	}
	if full > iw {
		name = previewNarrowWidth
		if branches {
			branch = previewNarrowWidth
		}
	}
	return name, branch
}

// viewUpdatePreview confirms an update. The list shows the state before the
// fetch, grouped by what the update does with a row; which repositories are
// fast-forwarded is decided after the fetch.
func (m *Model) viewUpdatePreview(iw, rows int) (string, []string) {
	t, p := m.theme, m.preview
	now := m.now()
	nameW, branchW := previewColumns(iw, len(p.branches) > 0)
	cell := func(text string, w int, style lipgloss.Style) seg {
		return seg{runewidth.FillRight(runewidth.Truncate(domain.Printable(text), w, "…"), w) + " ", style}
	}
	items := p.items()
	groups := []listGroup{{title: "Update", count: "to update", style: t.behind}, {title: "Blocked", count: "blocked", style: t.warn},
		{title: "Up to date", count: "up to date", style: t.clean}}
	most := 0
	for i, it := range items {
		ss := []seg{cell(it.name(), nameW, t.plain)}
		if branchW > 0 {
			ss = append(ss, cell(it.branchName(), branchW, t.branch))
		}
		ahead, behind, fetch, label := 0, "", seg{}, ""
		if c := it.cand; c != nil {
			r := &c.Repository
			// The fetch age does not apply to an entry that is unavailable
			// or has no remote; the reason names why.
			if r.IsAvailable() && !r.NoRemote() {
				fetch = m.fetchAge(now, r)
				if r.FetchIncomplete() {
					fetch.text = "no result" // the column has no room for the age
				}
			}
			switch it.group {
			case groupUpdate:
				behind = fmt.Sprintf("%s%d", m.icons.behind, r.Upstream.Value.Behind)
			case groupBlocked:
				if r.Upstream.Valid {
					ahead = r.Upstream.Value.Ahead
				}
				behind, label = m.incomingCountText(r), c.Verdict.Label()
			}
			if rng, ok := app.IncomingOf(r); ok {
				most = max(most, rng.Behind)
			}
		} else {
			b := it.branch
			behind = fmt.Sprintf("%s%d", m.icons.behind, b.Behind)
			if !b.Eligible() {
				ahead, label = b.Ahead, b.Reason.Label
			}
		}
		ss = append(ss, m.relationSegs(ahead, behind, previewCountsWidth+1)...)
		ss = append(ss, cell(fetch.text, previewFetchWidth, fetch.style), seg{label, t.warn})
		g := &groups[it.group]
		g.rows = append(g.rows, m.listRow(trimSegs(ss), i == m.overlayIdx, iw))
		g.indices = append(g.indices, i)
	}
	list, group, selLine := m.groupedList(groups, m.overlayIdx, iw)

	columns := runewidth.FillRight("Repository", nameW) + " "
	if branchW > 0 {
		columns += runewidth.FillRight("Branch", branchW) + " "
	}
	columns += runewidth.FillRight("Commits", previewCountsWidth) + " " + runewidth.FillRight("Fetched", previewFetchWidth) + " Reason"
	n := len(p.ok) + len(p.skip)
	question := fmt.Sprintf("Fetch and update %d %s", n, plural(n, "repository", "repositories"))
	if b := len(p.branches); b > 0 {
		// The counts of the groups include the branches.
		question += fmt.Sprintf(" and %d pinned %s", b, plural(b, "branch", "branches"))
	}
	head := []string{t.bold.Render(question + "?")}
	if counts := m.groupCounts(groups); len(counts) > 0 {
		head = append(head, line(counts...))
	}
	head = append(head, m.dimLines("Fetches first, then only fast-forwards; local changes stay untouched.", iw)...)
	if len(p.branches) > 0 {
		// The rows of branches need a word, as they are not the checked-out branch.
		head = append(head, m.dimLines("Pinned branches that are not checked out are fast-forwarded as well.", iw)...)
	}
	if p.hidden > 0 {
		head = append(head, t.warn.Render(m.hiddenMarksNotice(p.hidden)))
	}
	head = append(head, "", t.dim.Render(columns))

	reasonLines := 0
	if len(groups[groupBlocked].rows) > 0 {
		reasonLines = previewReasonLines
	}
	// The incoming commits of the selected row take the same room for
	// every row, so the dialog keeps its height while the selection moves:
	// a blank line, the title, and the commits of the row with the most,
	// up to the configured number and a line for the rest. If the list does
	// not fit beside it, the room shrinks first, down to minCommitLines.
	avail := rows - len(head) - reasonLines
	block := 0
	if m.incomingCount() > 0 && most > 0 {
		commits := min(most, m.incomingCount()+1)
		block = 2 + max(min(commits, avail-len(list)-2), min(commits, minCommitLines))
	}
	body := append(head, groupWindow(list, group, selLine, min(len(list), max(avail-block, minListLines)))...)
	if reasonLines > 0 {
		body = append(body, m.previewReason(iw)...)
	}
	if block = min(block, rows-len(body)); block >= 3 {
		var lines []string
		if c := m.previewSelected(); c != nil {
			r := c.Repository
			if rng, ok := app.IncomingOf(&r); ok && rng.Behind > 0 {
				lines = append([]string{"", t.section("Incoming to "+r.Name+" as of the last fetch", t.heading, iw)},
					m.incomingLines(now, r.ID, rng, block-2, iw)...)
			}
		}
		body = append(body, lines...)
		body = append(body, make([]string, block-len(lines))...)
	}
	return "Confirm update", body
}

// previewReason shows the full reason of the selected row in
// previewReasonLines lines; they stay blank for a row that is updated.
func (m *Model) previewReason(iw int) []string {
	text := ""
	if items := m.preview.items(); m.overlayIdx >= 0 && m.overlayIdx < len(items) {
		switch it := items[m.overlayIdx]; {
		case it.group != groupBlocked:
		case it.cand != nil:
			text = it.cand.Verdict.Text()
		default:
			text = it.branch.Reason.Text
		}
	}
	out := make([]string, previewReasonLines)
	if text == "" {
		return out
	}
	return append(out[:1], m.reasonLines("reason", text, iw, previewReasonLines-1, detailLabelWidth)...)
}

// previewGroup is the group of a row of the update confirmation.
type previewGroup int

const (
	groupUpdate previewGroup = iota
	groupBlocked
	groupCurrent
)

// previewItem is a row of the update confirmation: a repository or a
// pinned branch, and its group.
type previewItem struct {
	cand   *app.UpdateCandidate
	branch *app.BranchUpdate
	group  previewGroup
}

func (it previewItem) name() string {
	if it.cand != nil {
		return it.cand.Repository.Name
	}
	return it.branch.Repository.Name
}

func (it previewItem) branchName() string {
	if it.branch != nil {
		return it.branch.Branch
	}
	return ""
}

// items lists the rows of the confirmation in the shown order: the rows
// that are updated, the blocked rows, and those up to date, each with the
// repositories before the pinned branches.
func (p *updatePreview) items() []previewItem {
	var groups [3][]previewItem
	for i := range p.ok {
		groups[groupUpdate] = append(groups[groupUpdate], previewItem{cand: &p.ok[i], group: groupUpdate})
	}
	for i := range p.skip {
		g := groupBlocked
		if p.skip[i].Verdict.UpToDate() {
			g = groupCurrent
		}
		groups[g] = append(groups[g], previewItem{cand: &p.skip[i], group: g})
	}
	for i := range p.branches {
		g := groupUpdate
		if !p.branches[i].Eligible() {
			g = groupBlocked
		}
		groups[g] = append(groups[g], previewItem{branch: &p.branches[i], group: g})
	}
	return slices.Concat(groups[:]...)
}

// minListLines is the least height of a grouped dialog list: three rows,
// also when they span two groups, whose titles and the blank line between
// them take three more lines.
const minListLines = 6

// minCommitLines is the number of lines for incoming commits that the
// update confirmation keeps beside a long list.
const minCommitLines = 3

// listGroup is a group of rows of a dialog list: a band with the title and
// the number of rows, then the rows; indices are the selection indices of
// the rows. count names the group after a number, for groupCounts.
type listGroup struct {
	title   string
	count   string
	style   lipgloss.Style
	rows    []string
	indices []int
}

// groupedList joins the groups that have rows, with a blank line between
// them, and returns the line of the title of each line, for groupWindow,
// and the line of the selected row.
func (m *Model) groupedList(groups []listGroup, selected, iw int) (lines []string, group []int, selLine int) {
	for _, g := range groups {
		if len(g.rows) == 0 {
			continue
		}
		if len(lines) > 0 {
			lines = append(lines, "")
			group = append(group, len(lines))
		}
		title := len(lines)
		lines = append(lines, m.theme.section(fmt.Sprintf("%s %d", g.title, len(g.rows)), g.style, iw))
		group = append(group, title)
		for i, r := range g.rows {
			if g.indices[i] == selected {
				selLine = len(lines)
			}
			lines = append(lines, r)
			group = append(group, title)
		}
	}
	return lines, group, selLine
}

// groupCounts states the number of rows of each group that has rows, since
// a long list does not show every group. A single group needs no counts:
// its title is always shown.
func (m *Model) groupCounts(groups []listGroup) []seg {
	var out []seg
	n := 0
	for _, g := range groups {
		if len(g.rows) == 0 {
			continue
		}
		if n++; n > 1 {
			out = append(out, seg{" · ", m.theme.dim})
		}
		out = append(out, seg{fmt.Sprintf("%d %s", len(g.rows), g.count), g.style})
	}
	if n < 2 {
		return nil
	}
	return out
}

// listRow renders a row of a dialog list like a row of the table, with the
// colors of its segments; a selected row is highlighted to the width iw.
func (m *Model) listRow(ss []seg, selected bool, iw int) string {
	if !selected {
		return line(ss...)
	}
	t := m.theme
	if t.noColor {
		return t.selection(fitANSI(line(ss...), iw))
	}
	var b strings.Builder
	w := 0
	for _, s := range ss {
		text := domain.Printable(s.text)
		b.WriteString(t.onSelected(s.style).Background(t.selectedBg).Bold(true).Render(text))
		w += runewidth.StringWidth(text)
	}
	if w < iw {
		b.WriteString(t.selected.Render(strings.Repeat(" ", iw-w)))
	}
	return b.String()
}

// trimSegs drops the trailing spaces of a row.
func trimSegs(ss []seg) []seg {
	out := slices.Clone(ss)
	for len(out) > 0 {
		last := &out[len(out)-1]
		if last.text = strings.TrimRight(last.text, " "); last.text != "" {
			break
		}
		out = out[:len(out)-1]
	}
	return out
}

// relationSegs shows ahead and behind counts in their colors, padded to w
// cells; behind is the text of the behind count, which may be "?" or
// empty.
func (m *Model) relationSegs(ahead int, behind string, w int) []seg {
	t := m.theme
	var out []seg
	if ahead > 0 {
		out = append(out, seg{fmt.Sprintf("%s%d", m.icons.ahead, ahead), t.ahead})
	}
	if behind != "" {
		if len(out) > 0 {
			out = append(out, seg{" ", t.plain})
		}
		out = append(out, seg{behind, t.behind})
	}
	return append(out, seg{strings.Repeat(" ", max(w-runewidth.StringWidth(plain(out)), 1)), t.plain})
}

// dimLines wraps an explanation to the width iw.
func (m *Model) dimLines(text string, iw int) []string {
	var out []string
	for _, l := range strings.Split(ansi.Wrap(text, max(iw, 8), ""), "\n") {
		out = append(out, m.theme.dim.Render(l))
	}
	return out
}

// reasonLines wraps text behind prefix, indented by indentW cells, into at
// most n lines and ends a shortened text with "…".
func (m *Model) reasonLines(prefix, text string, iw, n, indentW int) []string {
	w := max(iw-indentW, 8)
	wrapped := strings.Split(ansi.Wrap(domain.Printable(text), w, ""), "\n")
	if len(wrapped) > n {
		wrapped = wrapped[:n]
		wrapped[n-1] = ansi.Truncate(wrapped[n-1]+" …", w, "…")
	}
	out := make([]string, n)
	indent := strings.Repeat(" ", indentW)
	for i, l := range wrapped {
		lead := indent
		if i == 0 {
			lead = m.theme.dim.Render(runewidth.FillRight(prefix, indentW))
		}
		out[i] = lead + l
	}
	return out
}

// incomingCountText is the number of incoming commits of r for the update
// confirmation: "" without incoming commits or for an unavailable entry, to
// which they do not apply, "?" if the upstream state is unknown.
func (m *Model) incomingCountText(r *domain.Repository) string {
	rng, ok := app.IncomingOf(r)
	switch {
	case !r.IsAvailable():
		return ""
	case !ok:
		return m.icons.behind + "?"
	case rng.Behind > 0:
		return fmt.Sprintf("%s%d", m.icons.behind, rng.Behind)
	}
	return ""
}

func (m *Model) hiddenMarksNotice(hidden int) string {
	if m.tree {
		return fmt.Sprintf("Includes %d marked %s hidden by filters or collapsed groups.", hidden, plural(hidden, "repo", "repos"))
	}
	return fmt.Sprintf("Includes %d marked %s hidden by the filter.", hidden, plural(hidden, "repository", "repositories"))
}

// viewLaunchers lists the launchers; like the copy menu, an item that
// cannot run for the selected repository names the reason, dimmed.
func (m *Model) viewLaunchers(iw, rows int) (string, []string) {
	title := "Launch"
	r := m.current()
	if r == nil {
		return title, nil
	}
	if m.focus != nil {
		title += " ─ " + m.focus.title()
	} else {
		title += " ─ " + r.Name
	}
	missing := m.menuMissing
	ls := m.menuLaunchers()
	// Without any key, the menu needs no column for them.
	keyed := slices.ContainsFunc(ls, func(l launcher.Custom) bool { return l.Key != "" })
	var body []string
	for i, l := range ls {
		text, style := l.Name, m.theme.plain
		if reason := launcherReason(l, missing); reason != "" {
			text, style = text+"  "+reason, m.theme.dim
		}
		body = append(body, m.menuLine("  ", l.Key, keyed, text, i == m.overlayIdx, iw, style))
	}
	return title, body
}

// rowCount counts the rows of a batch, with adj before the first noun: the
// repositories, and apart from them the branches of a cleanup and the
// pinned branches of an update, such as "1 repository and 2 branches".
func rowCount(rows []app.BatchRow, adj string) string {
	repos, branches := 0, 0
	for _, r := range rows {
		if r.Branch != "" {
			branches++
		} else {
			repos++
		}
	}
	var parts []string
	if repos > 0 || branches == 0 {
		parts = append(parts, fmt.Sprintf("%d %s%s", repos, adj, plural(repos, "repository", "repositories")))
		adj = ""
	}
	if branches > 0 {
		parts = append(parts, fmt.Sprintf("%d %s%s", branches, adj, plural(branches, "branch", "branches")))
	}
	return strings.Join(parts, " and ")
}
