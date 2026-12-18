package tui

import (
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
	"github.com/muesli/termenv"

	"github.com/mmo-con/headquarters/internal/config"
	"github.com/mmo-con/headquarters/internal/domain"
)

// theme holds the styles derived from the configured colors.
type theme struct {
	focus    lipgloss.Style
	rule     lipgloss.Style
	family   lipgloss.Style
	selected lipgloss.Style
	accent   lipgloss.Style
	key      lipgloss.Style
	branch   lipgloss.Style
	clean    lipgloss.Style
	dirty    lipgloss.Style
	ahead    lipgloss.Style
	behind   lipgloss.Style
	err      lipgloss.Style
	warn     lipgloss.Style
	success  lipgloss.Style
	dim      lipgloss.Style
	bold     lipgloss.Style
	plain    lipgloss.Style
	backdrop lipgloss.Style
	appName  lipgloss.Style
	keycap   lipgloss.Style
	heading  lipgloss.Style
	// faint is a weaker dim for known zeros, which recede behind counts.
	faint lipgloss.Style
	// glow is the light that runs over the running rows of a progress bar.
	glow lipgloss.Style
	// added and removed are the lines of a diff; tinted reports whether they
	// have a background of their own.
	added, removed lipgloss.Style
	tinted         bool
	// addedWord and removedWord are the changed words of such a line.
	addedWord, removedWord lipgloss.Style
	// id tells themes apart for the rendered lines of a diff.
	id uint64

	dimColor, selectedFg, selectedBg lipgloss.Color
	// surface and band are the backgrounds of panels and bands; empty means
	// the terminal background. foreground is the text color on both; empty
	// means the terminal foreground. noColor is set when the terminal shows
	// no colors, such as with NO_COLOR.
	surface, band, foreground lipgloss.Color
	noColor                   bool
	// capLeft and capRight are the rounded ends of badges, pills, and
	// keycaps; empty means padding, as outside the nerd icon set.
	capLeft, capRight string
}

func newTheme(t config.Theme) theme {
	c := func(v string) lipgloss.Color { return lipgloss.Color(config.ResolveColor(v)) }
	fg := func(v string) lipgloss.Style { return lipgloss.NewStyle().Foreground(c(v)) }
	// A section title is in the selected foreground on its band; without a
	// band it is a rule on the panel, where the selected foreground, bright
	// white in the ANSI presets, may not show.
	heading := t.SelectedForeground
	if c(t.Band) == "" {
		heading = t.Foreground
	}
	added, removed, addedWord, removedWord, tinted := diffStyles(t)
	noColor := lipgloss.ColorProfile() == termenv.Ascii
	return theme{
		id:          themeIDs.Add(1),
		added:       added,
		removed:     removed,
		tinted:      tinted && !noColor,
		addedWord:   addedWord,
		removedWord: removedWord,
		focus:       fg(t.Focus),
		rule:        fg(t.Rule),
		family:      fg(t.Family).Bold(true),
		selected:    lipgloss.NewStyle().Background(c(t.SelectedBackground)).Foreground(c(t.SelectedForeground)).Bold(true),
		accent:      fg(t.SelectedAccent).Bold(true),
		key:         fg(t.Key).Bold(true),
		branch:      fg(t.Branch),
		clean:       fg(t.Clean),
		dirty:       fg(t.Dirty),
		ahead:       fg(t.Ahead),
		behind:      fg(t.Behind),
		err:         fg(t.Error),
		warn:        fg(t.Warning),
		success:     fg(t.Success),
		dim:         fg(t.Dim),
		bold:        lipgloss.NewStyle().Bold(true),
		plain:       lipgloss.NewStyle(),
		backdrop:    fg(t.Dim).Faint(true),
		appName:     lipgloss.NewStyle().Background(c(t.HeaderBackground)).Foreground(c(t.HeaderForeground)).Bold(true),
		keycap:      lipgloss.NewStyle().Background(c(t.SelectedBackground)).Foreground(c(t.SelectedForeground)),
		heading:     fg(heading).Bold(true),
		faint:       fg(faint(t)),
		glow:        fg(glow(t)),
		dimColor:    c(t.Dim),
		selectedFg:  c(t.SelectedForeground),
		selectedBg:  c(t.SelectedBackground),
		surface:     c(t.Surface),
		band:        c(t.Band),
		foreground:  c(t.Foreground),
		noColor:     noColor,
	}
}

// themeIDs numbers the themes made by newTheme.
var themeIDs atomic.Uint64

// diffStyles returns the styles of added and removed lines of a diff: the
// clean and error colors on a tint of them over the surface, as delta draws
// them, if all three are #rrggbb colors, else the colors alone, and the
// styles of the changed words of such lines (see wordStyle).
func diffStyles(t config.Theme) (added, removed, addedWord, removedWord lipgloss.Style, tinted bool) {
	fg := func(v string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(config.ResolveColor(v)))
	}
	added, removed = fg(t.Clean), fg(t.Error)
	surface := config.ResolveColor(t.Surface)
	a, ok1 := mix(config.ResolveColor(t.Clean), surface, diffTint)
	r, ok2 := mix(config.ResolveColor(t.Error), surface, diffTint)
	plain := func() (_, _, _, _ lipgloss.Style, _ bool) {
		return added, removed, wordStyle(t.Clean, t.Surface, "", added), wordStyle(t.Error, t.Surface, "", removed), false
	}
	if !ok1 || !ok2 {
		return plain()
	}
	// With fewer colors, such as 256, both tints can become one color, or
	// the surface; the markers then stay.
	if p := lipgloss.ColorProfile(); p != termenv.TrueColor {
		ca, cr, cs := fmt.Sprint(p.Color(a)), fmt.Sprint(p.Color(r)), fmt.Sprint(p.Color(surface))
		if ca == cr || ca == cs || cr == cs {
			return plain()
		}
	}
	added, removed = added.Background(lipgloss.Color(a)), removed.Background(lipgloss.Color(r))
	return added, removed, wordStyle(t.Clean, t.Surface, a, added), wordStyle(t.Error, t.Surface, r, removed), true
}

// wordStyle returns the style of a changed word in a line of a diff in the
// style line, whose tint is the #rrggbb color tint, or "" without tints:
// on a stronger tint of the line color over the surface, as delta draws
// it, if the terminal tells the two tints apart, else in reverse video, as
// diff-highlight of Git draws it. Without colors, neither shows, and the
// markers carry the change alone.
func wordStyle(color, surface, tint string, line lipgloss.Style) lipgloss.Style {
	strong, ok := mix(config.ResolveColor(color), config.ResolveColor(surface), diffWordTint)
	if tint == "" || !ok {
		return line.Reverse(true)
	}
	if p := lipgloss.ColorProfile(); p != termenv.TrueColor && fmt.Sprint(p.Color(strong)) == fmt.Sprint(p.Color(tint)) {
		return line.Reverse(true)
	}
	return line.Background(lipgloss.Color(strong))
}

// diffWordTint is the share of the line color in the background of a
// changed word, which stands out from the tint of its line.
const diffWordTint = 0.4

// diffTint is the share of the line color in the background of a changed
// line: enough to tell the lines apart, little enough to keep the text
// readable.
const diffTint = 0.15

// selection renders text as selected. Without colors, the style would leave
// no trace, so the text is in reverse video then, which Lip Gloss drops
// together with the colors; NO_COLOR concerns colors only.
func (t theme) selection(text string) string {
	if t.noColor {
		return "\x1b[7m" + text + "\x1b[0m"
	}
	return t.selected.Render(text)
}

// onSelected adapts a segment style to the selected row. Secondary and
// unstyled text, a known zero, and text in the terminal's default
// foreground take the selected foreground, so they stay readable on any
// selected background; on it, the faint "–" of a known zero would hardly
// differ from an empty cell (ADR 0095). Other semantic colors are kept.
func (t theme) onSelected(s lipgloss.Style) lipgloss.Style {
	if fg := s.GetForeground(); fg == t.dimColor || fg == t.faint.GetForeground() || fg == (lipgloss.NoColor{}) || fg == lipgloss.Color("") {
		s = s.Foreground(t.selectedFg)
	}
	return s
}

// statusStyle is the color of a finished operation of status s, in the
// bars of the operations view and in the line of the last operation; other
// statuses have none.
func (t theme) statusStyle(s domain.OperationStatus) lipgloss.Style {
	switch s {
	case domain.StatusSucceeded:
		return t.success
	case domain.StatusFailed:
		return t.err
	case domain.StatusSkipped:
		return t.warn
	case domain.StatusCancelled:
		return t.dim
	}
	return lipgloss.NewStyle()
}

// paint puts a rendered line on the surface color in the foreground color:
// both are set at the start and after every reset, so that the background
// also shows behind text that has its own style, and text without a color
// of its own does not depend on the terminal's foreground.
func (t theme) paint(line string) string { return t.paintOn(line, t.surface) }

// paintOn puts a rendered line on the background color c, as paint does.
func (t theme) paintOn(line string, c lipgloss.Color) string {
	if t.noColor {
		return line
	}
	var codes []string
	for _, v := range []struct {
		color lipgloss.Color
		bg    bool
	}{{c, true}, {t.foreground, false}} {
		if v.color == "" {
			continue
		}
		if col := lipgloss.ColorProfile().Color(string(v.color)); col != nil {
			codes = append(codes, col.Sequence(v.bg))
		}
	}
	if len(codes) == 0 {
		return line
	}
	seq := termenv.CSI + strings.Join(codes, ";") + "m"
	return seq + strings.ReplaceAll(line, termenv.CSI+termenv.ResetSeq+"m", termenv.CSI+termenv.ResetSeq+"m"+seq) +
		termenv.CSI + termenv.ResetSeq + "m"
}

// faint mixes the dim color halfway into the panel background; without
// #rrggbb colors it is the dim color.
func faint(t config.Theme) string {
	bg := t.Surface
	if _, ok := rgb(config.ResolveColor(bg)); !ok {
		bg = t.Band
	}
	if c, ok := mix(config.ResolveColor(t.Dim), config.ResolveColor(bg), 0.55); ok {
		return c
	}
	return config.ResolveColor(t.Dim)
}

// glow mixes the dim color halfway into the foreground, or into the
// selected foreground, so that the light stands out from the dim running
// rows by lightness alone, on dark and light surfaces alike, and competes
// with no state color; without colors to mix, it is the selected
// foreground.
func glow(t config.Theme) string {
	dim := config.ResolveColor(t.Dim)
	for _, to := range []string{t.Foreground, t.SelectedForeground} {
		if c, ok := mix(dim, config.ResolveColor(to), 0.5); ok {
			return c
		}
	}
	return config.ResolveColor(t.SelectedForeground)
}

// banded reports whether bands are drawn: there is a band color and the
// terminal shows colors.
func (t theme) banded() bool { return t.band != "" && !t.noColor }

// section renders a section title for a width of w cells: a band with the
// title in style, starting at the left edge, or a titled rule without a
// band.
func (t theme) section(title string, style lipgloss.Style, w int) string {
	title = domain.Printable(title)
	if t.banded() {
		rest := max(w-runewidth.StringWidth(title), 0)
		return style.Bold(true).Background(t.band).Render(title) +
			lipgloss.NewStyle().Background(t.band).Render(strings.Repeat(" ", rest))
	}
	rest := max(w-runewidth.StringWidth(title)-4, 0)
	return t.rule.Render("── ") + style.Render(title) + t.rule.Render(" "+strings.Repeat("─", rest))
}

// badgeTier is the intensity of a badge, which follows the urgency of its
// state.
type badgeTier int

const (
	tierSolid badgeTier = iota
	tierSoft
	tierQuiet
)

// badge shows text, a symbol and a word, in the color of state with one
// cell of padding on each side. A solid badge has the state color as its
// background; soft and quiet badges have the band tinted with the state
// color, or the band alone unless both are #rrggbb colors. Without colors
// or a band, brackets replace the padding, so the badge keeps its width.
func (t theme) badge(text string, tier badgeTier, state lipgloss.Style) seg {
	if t.noColor {
		return seg{"[" + text + "]", t.plain}
	}
	fg := state.GetForeground()
	style := lipgloss.NewStyle().Bold(tier != tierQuiet)
	if tier == tierSolid {
		style = style.Background(fg).Foreground(t.surface)
		// Without a surface, or in the terminal's default color, which has
		// no color to fill with, the badge is inverted.
		if t.surface == "" || fg == (lipgloss.NoColor{}) || fg == lipgloss.Color("") {
			style = lipgloss.NewStyle().Foreground(fg).Reverse(true).Bold(true)
		}
		return seg{" " + text + " ", style}
	}
	if t.band == "" {
		return seg{"[" + text + "]", style.Foreground(fg)}
	}
	bg := t.band
	if c, ok := fg.(lipgloss.Color); ok {
		if tint, ok := mix(string(c), string(t.band), 0.25); ok {
			bg = lipgloss.Color(tint)
		}
	}
	return seg{" " + text + " ", style.Foreground(fg).Background(bg)}
}

// rounded returns the segments of a badge, pill, or keycap b, whose text
// is padded by one cell on each side: with rounded caps in place of the
// padding if the icon set has them and b has a color to fill with,
// otherwise b alone. A cap has the fill color of b as its foreground on the
// background of the line around it, which paint and paintOn set again after
// every reset, so the badge keeps its width.
func (t theme) rounded(b seg) []seg {
	if t.capLeft == "" || t.noColor || len(b.text) < 2 || b.text[0] != ' ' || b.text[len(b.text)-1] != ' ' {
		return []seg{b}
	}
	var fill lipgloss.TerminalColor
	if b.style.GetReverse() {
		// Inverted, the text color fills the badge; the terminal's default
		// color too, which a cap without a color of its own shows as well.
		fill = b.style.GetForeground()
	} else {
		fill = b.style.GetBackground()
		if fill == (lipgloss.NoColor{}) || fill == lipgloss.Color("") {
			return []seg{b}
		}
	}
	end := lipgloss.NewStyle().Foreground(fill)
	return []seg{{t.capLeft, end}, {b.text[1 : len(b.text)-1], b.style}, {t.capRight, end}}
}

// uncapped returns text with blanks in place of the caps of rounded
// segments, the padding they replaced.
func (t theme) uncapped(text string) string {
	if t.capLeft == "" {
		return text
	}
	return strings.NewReplacer(t.capLeft, " ", t.capRight, " ").Replace(text)
}

// mix blends f of color a into color b; both must be #rrggbb colors.
func mix(a, b string, f float64) (string, bool) {
	ra, ok1 := rgb(a)
	rb, ok2 := rgb(b)
	if !ok1 || !ok2 {
		return "", false
	}
	var out [3]int
	for i := range out {
		out[i] = int(float64(ra[i])*f + float64(rb[i])*(1-f) + 0.5)
	}
	return fmt.Sprintf("#%02x%02x%02x", out[0], out[1], out[2]), true
}

func rgb(c string) ([3]int, bool) {
	if len(c) != 7 || c[0] != '#' {
		return [3]int{}, false
	}
	n, err := strconv.ParseUint(c[1:], 16, 32)
	if err != nil {
		return [3]int{}, false
	}
	return [3]int{int(n >> 16 & 0xff), int(n >> 8 & 0xff), int(n & 0xff)}, true
}
