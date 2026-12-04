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
// title as a pill and dim info after it, a blank line if the panel is tall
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
		head += t.dim.Render("  " + domain.Printable(info))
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

// pill renders a panel title: in the active-border color on a tint of it
// if the panel is active, otherwise in the inactive-border color on the
// selection background.
func (m *Model) pill(title string, active bool) string {
	t := m.theme
	text := " " + domain.Printable(title) + " "
	if t.noColor {
		return text
	}
	if active {
		return t.badge(domain.Printable(title), tierSoft, t.activeBorder).style.Render(text)
	}
	return t.inactiveBorder.Bold(true).Background(t.selectedBg).Render(text)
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
		bg := ansi.Strip(line)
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

// progressBar renders done/total as a bar of width w.
func (m *Model) progressBar(done, total, w int) string {
	if total <= 0 || w <= 0 {
		return ""
	}
	full := done * w / total
	return m.theme.success.Render(strings.Repeat(m.icons.barFull, full)) +
		m.theme.dim.Render(strings.Repeat(m.icons.barEmpty, w-full))
}
