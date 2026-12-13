package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/jobs"
	"github.com/mmo-con/headquarters/internal/launcher"
)

// rendererKey identifies the output of the diff renderer: the diff as it was
// read, the content width of the box, and the background of the terminal,
// which the renderer is told.
type rendererKey struct {
	diff  diffKey
	seq   uint64
	width int
	dark  bool
}

// rendererRequest is the renderer job for the diff of the focused item; file
// records that the renderer was asked for the diff of one file.
type rendererRequest struct {
	batch uint64
	key   rendererKey
	file  bool
}

// rendererOutput is what the renderer wrote for key, as it wrote it, or why it
// failed. One output is kept: that of the diff shown last.
type rendererOutput struct {
	key   rendererKey
	lines []string
	cut   bool
	err   error
	set   bool
}

// rendererState says what the box shows for a diff with a configured renderer.
type rendererState int

const (
	// rendererOff: no renderer draws; headquarters does.
	rendererOff rendererState = iota
	// rendererLoading: the output is not there yet.
	rendererLoading
	// rendererReady: the lines of the renderer.
	rendererReady
	// rendererFailed: headquarters draws, below a line with the reason.
	rendererFailed
)

// diffRendererActive reports whether a configured renderer draws the diffs:
// not without colors, where nothing of its output but text would pass.
func (m *Model) diffRendererActive() bool {
	return m.app.DiffRenderer != nil && m.app.DiffRenderer.Configured() && !m.theme.noColor
}

// fullscreenRun says how the renderer draws a commit for the commit viewer,
// which has the whole terminal; nil if no renderer draws the diffs.
func (m *Model) fullscreenRun() *launcher.DiffRendererRun {
	if !m.diffRendererActive() {
		return nil
	}
	return &launcher.DiffRendererRun{Width: m.width, Dark: m.dark, Fullscreen: true}
}

// focusedDiff returns the diff of the focused item, a changed file or a
// commit, if it is read and has lines to draw; file reports the diff of
// one file. The states without such lines, such as a binary file or
// unread changes, are named by the box itself.
func (m *Model) focusedDiff() (k diffKey, e diffEntry, file, ok bool) {
	f, r := m.focus, m.current()
	if f == nil || r == nil {
		return k, e, false, false
	}
	switch {
	case f.item.change != nil:
		k, file = diffKeyOf(r, *f.item.change), true
	case f.commitID() != "":
		if c, read := m.commits[commitKey{store: r.StoreID, commit: f.commitID()}]; !read || c.err != nil || c.details.Unread != "" {
			return k, e, false, false
		}
		k = commitDiffKey(r, f.commitID())
	default:
		return k, e, false, false
	}
	e, ok = m.diffs[k]
	if path, selected := m.selectedFile(r); ok && !file && selected {
		k, e = fileDiff(k, e, path)
	}
	if !ok || e.err != nil || e.diff.Unread != "" || len(e.diff.Lines) == 0 || file && e.diff.Binary {
		return k, e, file, false
	}
	return k, e, file, true
}

// requestRenderer draws the diff of the focused item with the configured
// renderer, for the content width of its box, unless that output is there
// or requested. The request of another item or width is cancelled, so at
// most one renderer runs at a time.
func (m *Model) requestRenderer() {
	k, e, file, ok := m.focusedDiff()
	if !ok || !m.diffRendererActive() || m.app.DiffRenderer.Err != nil {
		m.endRendererRequest()
		return
	}
	w, _ := m.boxSize()
	key := rendererKey{diff: k, seq: e.seq, width: w - 2, dark: m.dark}
	if m.rendererOut.set && m.rendererOut.key == key {
		m.endRendererRequest()
		return
	}
	if p := m.rendererPending; p != nil {
		if p.key == key {
			return
		}
		m.forget(p.batch)
	}
	run := launcher.DiffRendererRun{Width: key.width, Dark: key.dark, File: file}
	job := app.RendererJob(m.app.DiffRenderer, *m.current(), e.diff.Lines, run, m.app.Config.Git.InspectionTimeout)
	m.rendererPending = &rendererRequest{batch: m.submit([]jobs.Job{job}, m.applyRenderer), key: key, file: file}
}

// endRendererRequest ends the pending renderer request.
func (m *Model) endRendererRequest() {
	if p := m.rendererPending; p != nil {
		m.forget(p.batch)
		m.rendererPending = nil
	}
}

// applyRenderer stores the result of the pending renderer request.
func (m *Model) applyRenderer(ev jobs.Event, _ map[domain.RepositoryID]bool) {
	p := m.rendererPending
	if p == nil || !ev.Result.Status.Final() {
		return
	}
	m.rendererPending = nil
	delete(m.routes, ev.BatchID)
	out := rendererOutput{key: p.key, err: ev.Result.Error}
	if payload, ok := ev.Payload.(app.RendererPayload); ok {
		out.lines, out.cut = payload.Lines, payload.Cut
	}
	m.storeRendered(out)
}

// storeRendered keeps out as the output of the renderer.
func (m *Model) storeRendered(out rendererOutput) {
	out.set = true
	m.rendererOut = out
	m.rendererView = renderedDiff{}
}

// rendererLines returns what the box shows for the diff e, cached as k, in
// a content width of iw cells, with a configured renderer: its lines, cut at
// iw, and what was cut, with files as for cutNote; or, with the state
// rendererFailed, the line that says why headquarters draws the diff
// itself. While the renderer runs for another width, the output of the old
// width stays, so that the zoom and a resize do not blank the box.
func (m *Model) rendererLines(k diffKey, e diffEntry, iw int, files bool) ([]string, rendererState) {
	t := m.theme
	if !m.diffRendererActive() {
		return nil, rendererOff
	}
	failed := func(reason string) ([]string, rendererState) {
		return []string{line(seg{"diff renderer failed: " + firstLine(reason) + "; this is the plain diff", t.warn})}, rendererFailed
	}
	if err := m.app.DiffRenderer.Err; err != nil {
		return []string{line(seg{firstLine(err.Error()), t.warn})}, rendererFailed
	}
	out := m.rendererOut
	if !out.set || out.key.diff != k || out.key.seq != e.seq {
		return nil, rendererLoading
	}
	if out.err != nil {
		return failed(out.err.Error())
	}
	// A long output is sanitized once, not for every frame.
	if v := m.rendererView; v.lines != nil && v.key == k && v.seq == e.seq && v.width == iw && v.theme == t.id {
		return v.lines, rendererReady
	}
	bg, fg := t.colorCode(t.surface, true), t.colorCode(t.foreground, false)
	lines := make([]string, 0, len(out.lines)+2)
	for _, l := range out.lines {
		lines = append(lines, sanitizeRendererLine(l, iw, bg, fg))
	}
	if out.cut {
		lines = append(lines, line(seg{fmt.Sprintf("… output of the diff renderer cut at %d MiB", launcher.MaxRendererOutput>>20), t.dim}))
	}
	if e.diff.Truncated {
		lines = append(lines, m.cutNote(files))
	}
	m.rendererView = renderedDiff{key: k, seq: e.seq, width: iw, theme: t.id, lines: lines}
	return lines, rendererReady
}

// colorCode returns the parameters of the color sequence that selects c as
// the background or the foreground, or "" without such a color.
func (t theme) colorCode(c lipgloss.Color, background bool) string {
	if c == "" {
		return ""
	}
	if col := lipgloss.ColorProfile().Color(string(c)); col != nil {
		return col.Sequence(background)
	}
	return ""
}

// sanitizeRendererLine returns a line of the output of a diff renderer with
// nothing but its text and its color sequences (SGR), in at most w cells
// (ADR 0071). Every other escape sequence is dropped with its content:
// hyperlinks and other operating system commands, cursor movement, private
// modes, character sets, and device control strings. The text passes
// through domain.Printable, so no control character of a file reaches the
// terminal through a renderer either; tabs become blanks up to the next stop.
//
// A reset stands alone, as "ESC [ 0 m", so that the panel can put its
// surface behind what follows (see theme.paint). bg and fg are the
// parameters that select the background and the foreground of the panel,
// which take the place of the default colors 49 and 39; empty, the
// defaults stay. "Erase to the end of the line", with which a renderer such
// as delta gives a line its background up to the edge, becomes blanks up
// to w cells.
func sanitizeRendererLine(l string, w int, bg, fg string) string {
	// The carriage return of a line with Windows line ends is not shown; a
	// renderer may close its colors after it.
	l = strings.ReplaceAll(l, "\r", "")
	var b strings.Builder
	width, colored := 0, false
	sgr := func(params []string) {
		if len(params) > 0 {
			b.WriteString("\x1b[" + strings.Join(params, ";") + "m")
			colored = true
		}
	}
	for i := 0; i < len(l) && width < w; {
		if l[i] != 0x1b {
			r, size := utf8.DecodeRuneInString(l[i:])
			i += size
			text := domain.Printable(string(r))
			if r == '\t' {
				text = strings.Repeat(" ", tabWidth-width%tabWidth)
			}
			if rw := runewidth.StringWidth(text); width+rw <= w {
				b.WriteString(text)
				width += rw
			} else {
				// A wide character does not fit before the edge.
				width = w
			}
			continue
		}
		i++
		if i >= len(l) {
			break
		}
		switch c := l[i]; {
		case c == '[':
			// A control sequence: parameters, intermediates, and a final
			// byte.
			j := i + 1
			for j < len(l) && l[j] >= 0x20 && l[j] <= 0x3f {
				j++
			}
			if j >= len(l) || l[j] < 0x40 || l[j] > 0x7e {
				// Cut off or malformed; what follows is read again.
				i = j
				continue
			}
			params, final := l[i+1:j], l[j]
			i = j + 1
			switch {
			case final == 'm' && strings.Trim(params, "0123456789;:") == "":
				var kept []string
				ps := strings.Split(params, ";")
				for n := 0; n < len(ps); n++ {
					switch p := ps[n]; {
					case strings.Trim(p, "0") == "":
						// A reset, also written as 00.
						sgr(kept)
						kept = nil
						b.WriteString("\x1b[0m")
					case p == "49" && bg != "":
						kept = append(kept, bg)
					case p == "39" && fg != "":
						kept = append(kept, fg)
					case p == "38" || p == "48" || p == "58":
						// An extended color takes its parameters along:
						// 5 and an index, or 2 and three components.
						take := 1
						if n+1 < len(ps) && ps[n+1] == "5" {
							take = 3
						} else if n+1 < len(ps) && ps[n+1] == "2" {
							take = 5
						}
						kept = append(kept, ps[n:min(n+take, len(ps))]...)
						n += take - 1
					default:
						kept = append(kept, p)
					}
				}
				sgr(kept)
			case final == 'K' && (params == "" || params == "0"):
				b.WriteString(strings.Repeat(" ", w-width))
				width = w
			}
		case c == ']' || c == 'P' || c == 'X' || c == '^' || c == '_':
			// An operating system command, such as a hyperlink, or
			// another string, which ends with BEL or ESC \.
			end := len(l)
			if j := strings.IndexAny(l[i:], "\x07\x1b"); j >= 0 {
				end = i + j
				switch {
				case l[end] == 0x07:
					end++
				case end+1 < len(l) && l[end+1] == '\\':
					end += 2
				}
				// Another escape character starts the next sequence.
			}
			i = end
		default:
			// Another escape sequence: intermediates and a final byte.
			for i < len(l) && l[i] >= 0x20 && l[i] <= 0x2f {
				i++
			}
			if i < len(l) {
				i++
			}
		}
	}
	if colored || strings.Contains(b.String(), "\x1b") {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}
