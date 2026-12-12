package tui

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mattn/go-runewidth"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// diffKey identifies the diff of a changed file: the repository, whose
// worktree it is, since linked worktrees of one store have changes of their
// own; the key of the item; and the generation of the inspection that
// listed it, so that a new inspection reads the diff again.
type diffKey struct {
	repo       domain.RepositoryID
	item       string
	generation uint64
}

type diffEntry struct {
	diff domain.FileDiff
	err  error
	// seq numbers the read, see storeDiff.
	seq uint64
}

// diffRequest is the diff job for the focused change.
type diffRequest struct {
	batch uint64
	key   diffKey
}

// diffKeyOf is the cache key of the diff of the change c of r.
func diffKeyOf(r *domain.Repository, c domain.Change) diffKey {
	return diffKey{repo: r.ID, item: changeKey(c), generation: r.Inspected.Generation}
}

// requestDiff reads the diff of the focused change unless it is cached.
// Like the commit details, a request for another file is cancelled, so
// moving through the files starts at most one Git process at a time.
func (m *Model) requestDiff() {
	f, r := m.focus, m.current()
	if f == nil || f.item.change == nil || r == nil || !r.IsAvailable() {
		return
	}
	key := diffKeyOf(r, *f.item.change)
	if _, ok := m.diffs[key]; ok {
		return
	}
	if p := m.diffPending; p != nil {
		if p.key == key {
			return
		}
		m.forget(p.batch)
	}
	unborn := r.Head.Valid && r.Head.Value.Unborn
	job := app.DiffJob(m.app.Git, *r, *f.item.change, unborn, m.app.Config.Git.InspectionTimeout)
	m.diffPending = &diffRequest{batch: m.submit([]jobs.Job{job}, m.applyDiff), key: key}
}

// applyDiff stores the result of the pending diff request and forgets the
// diffs of earlier inspections of the repository, so that the cache holds
// the diffs of one inspection per repository.
func (m *Model) applyDiff(ev jobs.Event, _ map[domain.RepositoryID]bool) {
	p := m.diffPending
	if p == nil || !ev.Result.Status.Final() {
		return
	}
	m.diffPending = nil
	delete(m.routes, ev.BatchID)
	payload, ok := ev.Payload.(app.DiffPayload)
	if !ok {
		return
	}
	for k := range m.diffs {
		if k.repo == p.key.repo && k.generation != p.key.generation {
			delete(m.diffs, k)
		}
	}
	m.storeDiff(p.key, diffEntry{diff: payload.Diff, err: ev.Result.Error})
}

// storeDiff keeps the read diff of a changed file under k, numbered so
// that its rendered lines are not mistaken for those of an earlier read.
func (m *Model) storeDiff(k diffKey, e diffEntry) {
	m.diffSeq++
	e.seq = m.diffSeq
	m.diffs[k] = e
}

// renderedDiff holds the rendered lines of the diff of key, read as seq,
// for a width and a theme.
type renderedDiff struct {
	key   diffKey
	seq   uint64
	width int
	theme uint64
	lines []string
}

// lineEndChanges marks the removed and added lines whose pairs differ in the
// carriage return at their end alone: a run of removed lines followed by a
// run of added ones, compared line by line.
func lineEndChanges(lines []string) map[int]bool {
	marks := map[int]bool{}
	for i := 0; i < len(lines); {
		if !strings.HasPrefix(lines[i], "-") {
			i++
			continue
		}
		start := i
		for i < len(lines) && strings.HasPrefix(lines[i], "-") {
			i++
		}
		plus := i
		for i < len(lines) && strings.HasPrefix(lines[i], "+") {
			i++
		}
		for k := 0; k < plus-start && plus+k < i; k++ {
			a, b := lines[start+k][1:], lines[plus+k][1:]
			if a != b && strings.TrimSuffix(a, "\r") == strings.TrimSuffix(b, "\r") {
				marks[start+k], marks[plus+k] = true, true
			}
		}
	}
	return marks
}

// diffLines shows the diff of the change c of r, read without color and
// colored here by the first character of each line, so that no escape
// sequence of the file reaches the terminal. Tabs are expanded, and long
// lines are cut at the edge.
func (m *Model) diffLines(r *domain.Repository, c domain.Change, iw int) []string {
	t := m.theme
	k := diffKeyOf(r, c)
	e, ok := m.diffs[k]
	switch {
	case !ok:
		return []string{line(seg{"loading diff…", t.dim})}
	case e.err != nil:
		return []string{line(seg{"diff unavailable: " + firstLine(e.err.Error()), t.warn})}
	case e.diff.Unread != "":
		return []string{line(seg{e.diff.Unread, t.dim})}
	case e.diff.Binary:
		return []string{line(seg{"binary file; its changes are not shown", t.dim})}
	case len(e.diff.Lines) == 0:
		// Such as a staged file that is gone from the worktree again.
		return []string{line(seg{"no difference to HEAD in the worktree", t.dim})}
	}
	// A long diff is rendered once, not for every frame.
	if v := m.diffView; v.lines != nil && v.key == k && v.seq == e.seq && v.width == iw && v.theme == t.id {
		return v.lines
	}
	var out []string
	var oldMode, newMode string
	header := true
	// next is the number of the next line in the new file, 0 before the
	// first hunk; numbers are gw cells wide.
	next, gw := 0, numberWidth(e.diff.Lines)
	lineEnd := lineEndChanges(e.diff.Lines)
	for i, l := range e.diff.Lines {
		// A heavily changed rename or a change of the type is two file
		// diffs; the header of the second is left out too.
		if strings.HasPrefix(l, "diff --git ") {
			header = true
		}
		if header && isDiffHeader(l) {
			// The box names the file, its state, and a rename already.
			if v, ok := strings.CutPrefix(l, "old mode "); ok {
				oldMode = v
			} else if v, ok := strings.CutPrefix(l, "new mode "); ok {
				newMode = v
			}
			continue
		}
		header = false
		if g := hunkPattern.FindStringSubmatch(l); g != nil {
			out = append(out, m.hunkRule(g[3], iw))
			next, _ = strconv.Atoi(g[1])
			continue
		}
		// A line of the new file gets its number; a removed line, which the
		// new file lacks, and a note such as "\ No newline at end of file"
		// get blanks.
		number := ""
		if next > 0 {
			number = strings.Repeat(" ", gw+1)
			// diff.suppressBlankEmpty writes a blank context line as "".
			if l == "" || l[0] == '+' || l[0] == ' ' {
				number = fmt.Sprintf("%*d ", gw, next)
				next++
			}
		}
		style, body, changed := t.dim, l, false
		switch {
		case strings.HasPrefix(l, "+"):
			style, changed = t.added, true
		case strings.HasPrefix(l, "-"):
			style, changed = t.removed, true
		case strings.HasPrefix(l, " "):
			style = t.plain
		}
		// The tint tells added and removed lines apart, so the markers give
		// way; without it, they are the only sign.
		if t.tinted && (changed || strings.HasPrefix(l, " ")) {
			body = l[1:]
		}
		// The carriage return of a CRLF line is not shown, unless the line
		// end is all that changed, which ␍ then marks.
		if b, ok := strings.CutSuffix(body, "\r"); ok {
			body = b
			if lineEnd[i] {
				body += "␍"
			}
		}
		w := max(iw-runewidth.StringWidth(number), 1)
		text := runewidth.Truncate(domain.Printable(expandTabs(body)), w, "…")
		if t.tinted && changed {
			text = runewidth.FillRight(text, w)
		}
		out = append(out, line(seg{number, t.dim}, seg{text, style}))
	}
	if oldMode != "" && newMode != "" {
		out = append([]string{line(seg{domain.Printable("mode " + oldMode + " → " + newMode), t.plain})}, out...)
	}
	if len(out) == 0 {
		// Such as a rename without changes to the content.
		out = append(out, line(seg{"no changes to the content", t.dim}))
	}
	if e.diff.Truncated {
		out = append(out, line(seg{fmt.Sprintf("… diff cut at %d lines or 1 MiB; the Git client shows all of it",
			domain.MaxDiffLines), t.dim}))
	}
	m.diffView = renderedDiff{key: k, seq: e.seq, width: iw, theme: t.id, lines: out}
	return out
}

// diffHeaders are the starts of the lines that git diff writes before the
// first hunk of a file.
var diffHeaders = []string{"diff --git ", "index ", "--- ", "+++ ", "old mode ", "new mode ", "new file mode ",
	"deleted file mode ", "similarity index ", "dissimilarity index ", "rename from ", "rename to ", "copy from ", "copy to "}

// isDiffHeader reports whether l is a line of the header of a file diff.
func isDiffHeader(l string) bool {
	return slices.ContainsFunc(diffHeaders, func(p string) bool { return strings.HasPrefix(l, p) })
}

// hunkPattern matches a hunk header and captures the first line in the new
// file, the number of its lines there, and the context, such as the
// enclosing function.
var hunkPattern = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@ ?(.*)$`)

// numberWidth returns the width of the largest line number of the new file
// in the hunks of a diff.
func numberWidth(lines []string) int {
	most := 0
	for _, l := range lines {
		if g := hunkPattern.FindStringSubmatch(l); g != nil {
			start, _ := strconv.Atoi(g[1])
			n := 1
			if g[2] != "" {
				n, _ = strconv.Atoi(g[2])
			}
			most = max(most, start, start+n-1)
		}
	}
	return len(strconv.Itoa(most))
}

// hunkRule shows a hunk header as a rule over w cells with the context of
// the hunk; the line numbers stand beside the lines.
func (m *Model) hunkRule(context string, w int) string {
	t := m.theme
	ctx := strings.TrimSpace(domain.Printable(expandTabs(context)))
	if ctx == "" || w < 8 {
		return line(seg{strings.Repeat("─", w), t.dim})
	}
	ctx = runewidth.Truncate(ctx, w-4, "…")
	rest := max(w-4-runewidth.StringWidth(ctx), 0)
	return line(seg{"── ", t.dim}, seg{ctx, t.heading}, seg{" " + strings.Repeat("─", rest), t.dim})
}

// tabWidth is the distance of the tab stops in a diff.
const tabWidth = 4

// expandTabs replaces tabs with spaces up to the next tab stop.
func expandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	col := 0
	for _, r := range s {
		if r == '\t' {
			n := tabWidth - col%tabWidth
			b.WriteString(strings.Repeat(" ", n))
			col += n
			continue
		}
		b.WriteRune(r)
		col++
	}
	return b.String()
}
