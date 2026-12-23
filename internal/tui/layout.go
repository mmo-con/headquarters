package tui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/mmo-con/headquarters/internal/domain"
)

// seg is a styled piece of text within a cell.
type seg struct {
	text  string
	style lipgloss.Style
}

func plain(ss []seg) string {
	var b strings.Builder
	for _, s := range ss {
		b.WriteString(s.text)
	}
	return b.String()
}

// cellWidth returns the number of terminal cells that s takes. It is the
// one measure of the package (ADR 0095): by grapheme clusters, so that a
// character of several code points, such as an emoji with a variation
// selector, counts once, and without escape sequences. Lip Gloss and
// Bubble Tea measure the frame the same way, with x/ansi; text that is
// measured otherwise is padded to a width at which they then cut it.
func cellWidth(s string) int {
	// Most text is printable ASCII, of one cell per byte. x/ansi runs its
	// parser of escape sequences over every byte of it, which raised the
	// time of a frame with 300 repositories by up to a fifth.
	for i := 0; i < len(s); i++ {
		if s[i] < ' ' || s[i] > '~' {
			return ansi.StringWidth(s)
		}
	}
	return len(s)
}

// tabWidth is the distance of the tab stops in a diff.
const tabWidth = 4

// nextCell returns the first character of s as a line of a diff shows it at
// the column col: a grapheme cluster, which the terminal draws as one
// character, through domain.Printable, or for a tab the blanks up to the
// next tab stop. width is the number of its cells and size its length in
// s, which must not be empty. Every text of a diff is drawn through it, the
// lines of headquarters and those of a diff renderer, so that they agree on
// the tab stops and on the width that the panel then measures.
func nextCell(s string, col int) (text string, width, size int) {
	if s[0] == '\t' {
		n := tabWidth - col%tabWidth
		return strings.Repeat(" ", n), n, 1
	}
	cluster, width := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
	text = domain.Printable(cluster)
	if text != cluster {
		// A control character takes no cell, its replacement does.
		width = cellWidth(text)
	}
	return text, width, len(cluster)
}

// expandTabs returns a line of a diff as it is shown: its tabs as blanks up
// to the next tab stop and the rest through domain.Printable.
func expandTabs(s string) string {
	var b strings.Builder
	for col := 0; s != ""; {
		text, width, size := nextCell(s, col)
		b.WriteString(text)
		col += width
		s = s[size:]
	}
	return b.String()
}

// renderCell truncates the segments to width w, pads them, and renders them
// on top of base, so a selected row keeps its background across segments.
func renderCell(ss []seg, w int, base lipgloss.Style) string {
	var b strings.Builder
	left := w
	for _, s := range ss {
		if left <= 0 {
			break
		}
		text := domain.Printable(s.text)
		tw := cellWidth(text)
		if tw > left {
			text = ansi.Truncate(text, left, "…")
			tw = cellWidth(text)
		}
		left -= tw
		b.WriteString(s.style.Inherit(base).Render(text))
	}
	if left > 0 {
		b.WriteString(base.Render(strings.Repeat(" ", left)))
	}
	return b.String()
}

// padRight fills s with blanks up to w cells.
func padRight(s string, w int) string {
	return s + strings.Repeat(" ", max(w-cellWidth(s), 0))
}

// padLeft fills s with blanks before it up to w cells.
func padLeft(s string, w int) string {
	return strings.Repeat(" ", max(w-cellWidth(s), 0)) + s
}

// fitText truncates or pads s, plain or rendered, to exactly w cells.
func fitText(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if cellWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return padRight(s, w)
}

// panel draws a panel of size w×h without a border: a title line with the
// title as a pill and the rendered info after it, a blank line if the panel is tall
// enough, and the lines, with one cell of padding on each side, on the
// surface color. Lines for which full reports true are bands that reach
// over the padding.
func (m *Model) panel(title, info string, lines []string, w, h int, active bool, full func(int) bool) []string {
	if w < 4 || h < 1 {
		return nil
	}
	t := m.theme
	inner := w - 2
	head := m.pill(title, active)
	if info != "" {
		head += "  " + info
	}
	out := make([]string, 0, h)
	out = append(out, t.paint(" "+fitText(head, inner)+" "))
	if panelGap(h) > 0 {
		out = append(out, t.paint(strings.Repeat(" ", w)))
	}
	for i := 0; len(out) < h; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		if i < len(lines) && full != nil && full(i) {
			out = append(out, t.paintOn(" "+fitText(l, inner)+" ", t.band))
			continue
		}
		out = append(out, t.paint(" "+fitText(l, inner)+" "))
	}
	return out
}

// pill renders a panel title: in the active-border color on a tint of it
// if the panel is active, otherwise in the selected foreground on the
// selection background, like a keycap.
func (m *Model) pill(title string, active bool) string {
	t := m.theme
	text := " " + domain.Printable(title) + " "
	if t.noColor {
		return text
	}
	style := t.keycap.Bold(true)
	if active {
		style = t.badge(domain.Printable(title), tierSoft, t.focus).style
	}
	return line(t.rounded(seg{text, style})...)
}

// bands returns, for panel, whether line i is one of the section titles at
// the indices titles, which reach over the padding of the panel as bands.
func (m *Model) bands(titles ...int) func(int) bool {
	return func(i int) bool { return m.theme.banded() && slices.Contains(titles, i) }
}

// joinColumns places two blocks of lines side by side.
func joinColumns(a, b []string) []string {
	n := max(len(a), len(b))
	out := make([]string, n)
	for i := 0; i < n; i++ {
		if i < len(a) {
			out[i] = a[i]
		}
		if i < len(b) {
			out[i] += b[i]
		}
	}
	return out
}

// overlay draws the modal centered over a dimmed copy of the background.
func (m *Model) overlay(background, modal []string) []string {
	if len(modal) == 0 {
		return background
	}
	mw := cellWidth(modal[0])
	x := max((m.width-mw)/2, 0)
	y := max((len(background)-len(modal))/2, 0)
	out := make([]string, len(background))
	// The dimmed view and the dialog stay on the surface, so that opening
	// a dialog does not change the background.
	for i, line := range background {
		// Without their colors, caps would be half circles around nothing.
		bg := m.theme.uncapped(ansi.Strip(line))
		j := i - y
		if j < 0 || j >= len(modal) {
			out[i] = m.theme.paint(m.theme.backdrop.Render(bg))
			continue
		}
		left := padRight(ansi.Truncate(bg, x, ""), x)
		right := skipWidth(bg, x+mw)
		out[i] = m.theme.paint(m.theme.backdrop.Render(left) + modal[j] + m.theme.backdrop.Render(right))
	}
	return out
}

// skipWidth returns s, a text without escape sequences, without its first n
// cells. A wide character that the edge splits leaves a blank for its cell
// behind the edge, so that the rest keeps its columns.
func skipWidth(s string, n int) string {
	w := 0
	for s != "" && w < n {
		cluster, cw := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		w += cw
		s = s[len(cluster):]
	}
	return strings.Repeat(" ", max(w-n, 0)) + s
}

// barOrder is the order of the rows of a batch in its progress bar: the
// outcomes of finished rows, then the running rows, then the queued rows as
// the track.
var barOrder = []domain.OperationStatus{
	domain.StatusSucceeded, domain.StatusFailed, domain.StatusSkipped, domain.StatusCancelled,
	domain.StatusRunning, domain.StatusQueued,
}

// progressBar renders the rows of a batch, counted by status, as a bar of
// width w in the order of barOrder. Outcomes have their state colors; the
// running rows are dim, with a light that runs over them with the spinner,
// so that they differ from the outcomes and the track by lightness.
func (m *Model) progressBar(counts map[domain.OperationStatus]int, w int) string {
	n := make([]int, len(barOrder))
	for i, s := range barOrder {
		n[i] = counts[s]
	}
	t := m.theme
	var b strings.Builder
	for i, cells := range barWidths(n, w) {
		if cells == 0 {
			continue
		}
		switch s := barOrder[i]; s {
		case domain.StatusRunning:
			if t.noColor {
				// Dim and the light are colors, so the full symbol would
				// make the running rows look finished.
				b.WriteString(strings.Repeat(m.icons.barRunning, cells))
				continue
			}
			// The light pauses for a few frames before it starts over, so
			// that a single running cell blinks instead of glowing.
			light := m.frame % (cells + 3)
			for c := range cells {
				style := t.dim
				if c == light {
					style = t.glow
				}
				b.WriteString(style.Render(m.icons.barFull))
			}
		case domain.StatusQueued:
			b.WriteString(m.barTrack(cells))
		default:
			b.WriteString(t.statusStyle(s).Render(strings.Repeat(m.icons.barFull, cells)))
		}
	}
	return b.String()
}

// barTrack renders the empty part of a bar: the full symbol in the faint
// color, or without colors the empty symbol, which sets it apart.
func (m *Model) barTrack(w int) string {
	if m.theme.noColor {
		return strings.Repeat(m.icons.barEmpty, w)
	}
	return m.theme.faint.Render(strings.Repeat(m.icons.barFull, w))
}

// barWidths divides w cells among the parts n in proportion, by largest
// remainder. A part with rows gets at least one cell, taken from the widest
// part, so that a single failure stays visible in a narrow bar.
func barWidths(n []int, w int) []int {
	total := 0
	for _, c := range n {
		total += c
	}
	if total <= 0 || w <= 0 {
		return nil
	}
	out, rem, used := make([]int, len(n)), make([]int, len(n)), 0
	for i, c := range n {
		out[i], rem[i] = c*w/total, c*w%total
		used += out[i]
	}
	for ; used < w; used++ {
		j := 0
		for i := range rem {
			if rem[i] > rem[j] {
				j = i
			}
		}
		out[j]++
		rem[j] = -1
	}
	for i, c := range n {
		if c == 0 || out[i] > 0 {
			continue
		}
		j := 0
		for k := range out {
			if out[k] > out[j] {
				j = k
			}
		}
		if out[j] > 1 {
			out[j]--
			out[i]++
		}
	}
	return out
}
