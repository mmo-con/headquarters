package tui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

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
		if runewidth.StringWidth(text) > left {
			text = runewidth.Truncate(text, left, "…")
		}
		left -= runewidth.StringWidth(text)
		b.WriteString(s.style.Inherit(base).Render(text))
	}
	if left > 0 {
		b.WriteString(base.Render(strings.Repeat(" ", left)))
	}
	return b.String()
}

// fitANSI truncates or pads a rendered string to exactly w cells.
func fitANSI(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	if pad := w - ansi.StringWidth(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

// panel draws a panel of size w×h without a border: a title line with the
// title as a pill, the rendered info after it, and the rendered right at
// its right end if the pill fits beside it, a blank line if the panel is
// tall enough, and the lines, with one cell of padding on each side, on
// the surface color. Lines for which full reports true are bands that
// reach over the padding.
func (m *Model) panel(title, info, right string, lines []string, w, h int, active bool, full func(int) bool) []string {
	if w < 4 || h < 1 {
		return nil
	}
	t := m.theme
	inner := w - 2
	head := m.panelHead(title, info, active)
	// Two columns separate right from the info, as the info from the
	// pill. A panel too narrow for the whole pill beside it leaves right
	// out rather than cut both.
	if room := inner - ansi.StringWidth(right) - 2; right != "" && room >= ansi.StringWidth(m.pill(title, active)) {
		head = fitANSI(head, room) + "  " + right
	}
	out := make([]string, 0, h)
	out = append(out, t.paint(" "+fitANSI(head, inner)+" "))
	if panelGap(h) > 0 {
		out = append(out, t.paint(strings.Repeat(" ", w)))
	}
	for i := 0; len(out) < h; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		if i < len(lines) && full != nil && full(i) {
			out = append(out, t.paintOn(" "+fitANSI(l, inner)+" ", t.band))
			continue
		}
		out = append(out, t.paint(" "+fitANSI(l, inner)+" "))
	}
	return out
}

// panelHead renders the left part of a panel's title line: the title as a
// pill and the info after it.
func (m *Model) panelHead(title, info string, active bool) string {
	head := m.pill(title, active)
	if info != "" {
		head += "  " + info
	}
	return head
}

// pill renders a panel title: in the active-border color on a tint of it
// if the panel is active, otherwise in the inactive-border color on the
// selection background.
func (m *Model) pill(title string, active bool) string {
	t := m.theme
	text := " " + domain.Printable(title) + " "
	if t.noColor {
		return text
	}
	style := t.inactiveBorder.Bold(true).Background(t.selectedBg)
	if active {
		style = t.badge(domain.Printable(title), tierSoft, t.activeBorder).style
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
	mw := ansi.StringWidth(modal[0])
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
		left := runewidth.FillRight(runewidth.Truncate(bg, x, ""), x)
		right := skipWidth(bg, x+mw)
		out[i] = m.theme.paint(m.theme.backdrop.Render(left) + modal[j] + m.theme.backdrop.Render(right))
	}
	return out
}

// skipWidth returns s without its first n display cells.
func skipWidth(s string, n int) string {
	w := 0
	for i, r := range s {
		if w >= n {
			return s[i:]
		}
		w += runewidth.RuneWidth(r)
	}
	return ""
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
			style := map[domain.OperationStatus]lipgloss.Style{
				domain.StatusSucceeded: t.success, domain.StatusFailed: t.err, domain.StatusSkipped: t.warn,
				domain.StatusCancelled: t.dim,
			}[s]
			b.WriteString(style.Render(strings.Repeat(m.icons.barFull, cells)))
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
