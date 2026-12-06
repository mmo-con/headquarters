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

// mainArea returns the repository and detail panels for h lines. Beside the
// table, the detail panel takes 40 % of the width and at most
// maxDetailWidth columns; if the table needs less than the rest, the panel
// moves left to the table and takes the remaining width.
func (m *Model) mainArea(h int) []string {
	active := m.mode == modeNormal || m.mode == modeFilter
	t := m.measureTable()
	// While the detail panel has the focus, the commit box takes the place
	// of the table.
	left := func(w, h int) []string {
		if m.focus != nil {
			return m.commitBox(w, h)
		}
		return m.reposBox(t, w, h, active)
	}
	if !m.detailsShown() {
		// The table keeps its width and spread, as in the stacked layout,
		// so that hiding the panel does not rearrange it.
		return left(m.width, h)
	}
	if m.width >= wideLayout {
		dw := min(m.width*40/100, maxDetailWidth)
		if need := m.tableNeed(t, m.width-dw); need < m.width-dw {
			dw = m.width - need
		}
		rw := m.width - dw
		// One column of the terminal background separates the panels; a
		// rule does without surfaces, which would set them apart.
		sep := " "
		if m.theme.surface == "" || m.theme.noColor {
			sep = m.theme.inactiveBorder.Render("│")
		}
		right := m.detailsBox(dw-1, h)
		for i := range right {
			right[i] = sep + right[i]
		}
		return joinColumns(left(rw, h), right)
	}
	dh := stackedDetailsHeight(h)
	return append(left(m.width, h-dh), m.detailsBox(m.width, dh)...)
}

func stackedDetailsHeight(h int) int {
	if h < 20 {
		return max(h/3, 4)
	}
	return 9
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
		h -= stackedDetailsHeight(h)
	}
	return max(h-2-panelGap(h), 1)
}

func (m *Model) pageSize() int { return max(m.tableRows()-1, 1) }

// quickFilter is a header counter that doubles as a filter shortcut.
type quickFilter struct {
	key, token, label string
	style             lipgloss.Style
}

func (m *Model) quickFilters() []quickFilter {
	t := m.theme
	return []quickFilter{
		{"1", "is:dirty", "dirty", t.dirty},
		{"2", "is:behind", "behind", t.behind},
		{"3", "is:ahead", "ahead", t.ahead},
		{"4", "is:diverged", "diverged", t.err},
		{"5", "is:error", "errors", t.err},
		{"6", "is:branches", "branches", t.warn},
		{"7", "is:stashed", "stashed", t.warn},
		{"8", "is:stale", "stale", t.warn},
	}
}

// headerLine is a band with the application name, the quick filter
// counters, and the active text filter as a badge at the right edge.
func (m *Model) headerLine() string {
	t := m.theme
	left := " " + line(t.rounded(seg{" headquarters ", t.appName})...)
	scope := app.Filter{Family: m.filter.Family}
	prevDim := false
	for _, q := range m.quickFilters() {
		n := 0
		f := app.Filter{Family: scope.Family, Text: q.token}
		for i := range m.repos {
			if m.matches(f, &m.repos[i], false) {
				n++
			}
		}
		c := m.counter(q, n, strings.TrimSpace(m.filter.Text) == q.token)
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
	var right string
	if text := strings.TrimSpace(m.filter.Text); text != "" {
		// The counters give way to the filter, which is shown in full if
		// it fits; otherwise it is shortened within the badge, whose
		// padding and the margin to the edge take three columns.
		text = ansi.Truncate(domain.Printable(text), max(m.width-len("filter ")-3, 1), "…")
		right = line(t.rounded(m.filterBadge(text))...) + " "
	}
	// On a terminal narrower than the shortest badge, the line still ends
	// at its edge.
	right = ansi.Truncate(right, m.width, "…")
	return t.paintOn(fitANSI(left, m.width-ansi.StringWidth(right))+right, t.band)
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
// noticed at the right edge of the header; without colors, the word filter
// keeps it recognizable.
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
	case m.ops.Batch() != nil && !m.ops.Batch().Done() && m.mode != modeOperations:
		// The operations view shows the progress itself.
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
	var left string
	switch m.mode {
	case modeFilter:
		// The prompt needs the whole line; a toast shows again afterward.
		return m.theme.paintOn(fitANSI(m.filterPrompt(), m.width), m.theme.band)
	case modeFamily:
		left = " " + m.hints("↑/↓", "move", "Enter", "choose", "Esc", "cancel", "Ctrl+U", "erase search")
	case modeOperations:
		left = " " + m.hints(m.operationHints()...)
	case modeUpdatePreview:
		left = " " + m.hints("Enter/y", "fetch and update", "j/k", "move", "Esc/n", "cancel")
	case modeCleanupPreview:
		if m.cleanupLoading() || slices.ContainsFunc(m.cleanup.rows(), app.CleanupCandidate.Deletable) {
			left = " " + m.hints("Enter/y", "delete", "j/k", "move", "Esc/n", "cancel")
		} else {
			left = " " + m.hints("j/k", "move", "Esc/n", "close")
		}
	case modeConfirmQuit:
		left = " " + m.hints("Enter/y", "quit", "Esc/n", "keep running")
	case modeSort:
		left = " " + m.hints("j/k", "move", "Enter", "choose", "n…h", "sort at once", "Esc", "close")
	case modeLaunchers, modeCopy:
		left = " " + m.hints("j/k", "move", "Enter", "choose", "Esc", "close")
	case modeError:
		left = " " + m.hints("t", "fetch in terminal", "Esc", "close")
	case modeHelp:
		left = " " + m.hints("j/k", "scroll", "any other key", "close")
	case modeDetail:
		left = " " + m.hints("j/k", "move", "[/]", "section", "Enter", m.app.CommitViewer.Name(), "y", "copy",
			"o", "web page", "Esc", "back")
	default:
		left = " " + m.hints(m.normalHints()...)
	}
	right := ""
	if a := m.activity(); a != "" {
		right = a + " "
	}
	if m.message != "" {
		style, icon := m.theme.success, m.icons.clean
		if m.messageErr {
			style, icon = m.theme.err, m.icons.failed
		}
		msg := icon + " " + m.message
		maxMsg := max(m.width/2, 20) - 2
		if ansi.StringWidth(msg) > maxMsg {
			msg = ansi.Truncate(msg, maxMsg, "…")
		}
		b := m.theme.badge(msg, tierSolid, style)
		// One column of space keeps the message off the edge, like the
		// filter in the header.
		right += line(m.theme.rounded(b)...) + " "
	}
	lw := max(m.width-ansi.StringWidth(right), 0)
	if lw == 0 {
		return m.theme.paintOn(fitANSI(right, m.width), m.theme.band)
	}
	if right != "" {
		// One column keeps shortened hints apart from the activity.
		lw = max(lw-1, 0)
		right = " " + right
	}
	return m.theme.paintOn(fitANSI(left, lw)+right, m.theme.band)
}

// normalHints lists the most important actions for the current row and
// selection; all others are in the help view.
func (m *Model) normalHints() []string {
	var pairs []string
	// With marks, their keys lead, so that the key that clears them stays
	// visible beside the progress of a batch.
	if len(m.marks) > 0 {
		pairs = append(pairs, "f", "fetch marked", "u", "update marked", "A", "clear marks")
	}
	if row := m.currentRow(); row.count > 0 {
		action := "expand"
		if m.isExpanded(row.family) {
			action = "collapse"
		}
		pairs = append(pairs, "Enter", action)
	} else if m.current() != nil {
		pairs = append(pairs, "Enter", m.app.GitClient.Name(), "y", "copy")
	}
	if len(m.marks) == 0 {
		pairs = append(pairs, "f", "fetch", "F", "fetch shown", "u", "update", "U", "update shown")
	}
	pairs = append(pairs, "/", "filter")
	if m.filter.Text != "" {
		pairs = append(pairs, "Esc", "clear filter")
	}
	return append(pairs, "?", "all keys")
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
