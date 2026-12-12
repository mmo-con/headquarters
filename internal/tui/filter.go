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

// filterKey identifies the output of the diff filter: the diff as it was
// read, the content width of the box, and the background of the terminal,
// which the filter is told.
type filterKey struct {
	diff  diffKey
	seq   uint64
	width int
	dark  bool
}

// filterRequest is the filter job for the diff of the focused item; file
// records that the filter was asked for the diff of one file.
type filterRequest struct {
	batch uint64
	key   filterKey
	file  bool
}

// filterOutput is what the filter wrote for key, as it wrote it, or why it
// failed. One output is kept: that of the diff shown last.
type filterOutput struct {
	key   filterKey
	lines []string
	cut   bool
	err   error
	set   bool
}

// filterState says what the box shows for a diff with a configured filter.
type filterState int

const (
	// filterOff: no filter draws; headquarters does.
	filterOff filterState = iota
	// filterLoading: the output is not there yet.
	filterLoading
	// filterReady: the lines of the filter.
	filterReady
	// filterFailed: headquarters draws, below a line with the reason.
	filterFailed
)

// diffFilterActive reports whether a configured filter draws the diffs:
// not without colors, where nothing of its output but text would pass.
func (m *Model) diffFilterActive() bool {
	return m.app.DiffFilter != nil && m.app.DiffFilter.Configured() && !m.theme.noColor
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
	if !ok || e.err != nil || e.diff.Unread != "" || len(e.diff.Lines) == 0 || file && e.diff.Binary {
		return k, e, file, false
	}
	return k, e, file, true
}

// requestFilter draws the diff of the focused item with the configured
// filter, for the content width of its box, unless that output is there
// or requested. The request of another item or width is cancelled, so at
// most one filter runs at a time.
func (m *Model) requestFilter() {
	k, e, file, ok := m.focusedDiff()
	if !ok || !m.diffFilterActive() || m.app.DiffFilter.Err != nil {
		m.endFilterRequest()
		return
	}
	w, _ := m.boxSize()
	key := filterKey{diff: k, seq: e.seq, width: w - 2, dark: m.dark}
	if m.filterOut.set && m.filterOut.key == key {
		m.endFilterRequest()
		return
	}
	if p := m.filterPending; p != nil {
		if p.key == key {
			return
		}
		m.forget(p.batch)
	}
	run := launcher.DiffFilterRun{Width: key.width, Dark: key.dark, File: file}
	job := app.FilterJob(m.app.DiffFilter, *m.current(), e.diff.Lines, run, m.app.Config.Git.InspectionTimeout)
	m.filterPending = &filterRequest{batch: m.submit([]jobs.Job{job}, m.applyFilter), key: key, file: file}
}

// endFilterRequest ends the pending filter request.
func (m *Model) endFilterRequest() {
	if p := m.filterPending; p != nil {
		m.forget(p.batch)
		m.filterPending = nil
	}
}

// applyFilter stores the result of the pending filter request.
func (m *Model) applyFilter(ev jobs.Event, _ map[domain.RepositoryID]bool) {
	p := m.filterPending
	if p == nil || !ev.Result.Status.Final() {
		return
	}
	m.filterPending = nil
	delete(m.routes, ev.BatchID)
	out := filterOutput{key: p.key, err: ev.Result.Error}
	if payload, ok := ev.Payload.(app.FilterPayload); ok {
		out.lines, out.cut = payload.Lines, payload.Cut
	}
	m.storeFiltered(out)
}

// storeFiltered keeps out as the output of the filter.
func (m *Model) storeFiltered(out filterOutput) {
	out.set = true
	m.filterOut = out
	m.filterView = renderedDiff{}
}

// filterLines returns what the box shows for the diff e, cached as k, in
// a content width of iw cells, with a configured filter: its lines, cut at
// iw, and what was cut, with files as for cutNote; or, with the state filterFailed, the line that says why
// headquarters draws the diff itself. While the filter runs for another
// width, the output of the old width stays, so that the zoom and a resize
// do not blank the box.
func (m *Model) filterLines(k diffKey, e diffEntry, iw int, files bool) ([]string, filterState) {
	t := m.theme
	if !m.diffFilterActive() {
		return nil, filterOff
	}
	failed := func(reason string) ([]string, filterState) {
		return []string{line(seg{"diff filter failed: " + firstLine(reason) + "; this is the plain diff", t.warn})}, filterFailed
	}
	if err := m.app.DiffFilter.Err; err != nil {
		return []string{line(seg{firstLine(err.Error()), t.warn})}, filterFailed
	}
	out := m.filterOut
	if !out.set || out.key.diff != k || out.key.seq != e.seq {
		return nil, filterLoading
	}
	if out.err != nil {
		return failed(out.err.Error())
	}
	// A long output is sanitized once, not for every frame.
	if v := m.filterView; v.lines != nil && v.key == k && v.seq == e.seq && v.width == iw && v.theme == t.id {
		return v.lines, filterReady
	}
	bg, fg := t.colorCode(t.surface, true), t.colorCode(t.foreground, false)
	lines := make([]string, 0, len(out.lines)+2)
	for _, l := range out.lines {
		lines = append(lines, sanitizeFilterLine(l, iw, bg, fg))
	}
	if out.cut {
		lines = append(lines, line(seg{fmt.Sprintf("… output of the diff filter cut at %d MiB", launcher.MaxFilterOutput>>20), t.dim}))
	}
	if e.diff.Truncated {
		lines = append(lines, m.cutNote(files))
	}
	m.filterView = renderedDiff{key: k, seq: e.seq, width: iw, theme: t.id, lines: lines}
	return lines, filterReady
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

// sanitizeFilterLine returns a line of the output of a diff filter with
// nothing but its text and its color sequences (SGR), in at most w cells
// (ADR 0071). Every other escape sequence is dropped with its content:
// hyperlinks and other operating system commands, cursor movement, private
// modes, character sets, and device control strings. The text passes
// through domain.Printable, so no control character of a file reaches the
// terminal through a filter either; tabs become blanks up to the next stop.
//
// A reset stands alone, as "ESC [ 0 m", so that the panel can put its
// surface behind what follows (see theme.paint). bg and fg are the
// parameters that select the background and the foreground of the panel,
// which take the place of the default colors 49 and 39; empty, the
// defaults stay. "Erase to the end of the line", with which a filter such
// as delta gives a line its background up to the edge, becomes blanks up
// to w cells.
func sanitizeFilterLine(l string, w int, bg, fg string) string {
	// The carriage return of a line with Windows line ends is not shown; a
	// filter may close its colors after it.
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
