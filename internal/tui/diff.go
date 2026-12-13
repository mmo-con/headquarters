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
	diff domain.Diff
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

// commitDiffKey is the cache key of the diff of a commit read in r. The
// diff of a commit never changes, but it is kept like the diff of a file,
// until the next inspection, and only for one repository at a time (see
// storeDiff), so that reading many commits does not fill the memory with
// their diffs.
func commitDiffKey(r *domain.Repository, commit string) diffKey {
	return diffKey{repo: r.ID, item: commitDiffPrefix + commit, generation: r.Inspected.Generation}
}

// commitDiffPrefix starts the item of the cache key of the diff of a
// commit, as the key of a commit in the panel.
const commitDiffPrefix = "commit:"

// requestDiff reads the diff of the focused change or commit unless it is
// cached. Like the commit details, a request for another item is
// cancelled, so moving through the items starts at most one Git process
// for a diff at a time.
func (m *Model) requestDiff() {
	f, r := m.focus, m.current()
	if f == nil || r == nil || !r.IsAvailable() {
		return
	}
	var key diffKey
	var job jobs.Job
	timeout := m.app.Config.Git.InspectionTimeout
	switch {
	case f.item.change != nil:
		key = diffKeyOf(r, *f.item.change)
		job = app.DiffJob(m.app.Git, *r, *f.item.change, r.Head.Valid && r.Head.Value.Unborn, timeout)
	case f.commitID() != "":
		// The box shows no diff below details that failed or could not
		// read the changes, as in a partial clone, where the diff would
		// fail for the same reason.
		if e, ok := m.commits[commitKey{store: r.StoreID, commit: f.commitID()}]; ok && (e.err != nil || e.details.Unread != "") {
			m.endDiffRequest()
			return
		}
		key = commitDiffKey(r, f.commitID())
		job = app.CommitDiffJob(m.app.Git, *r, f.commitID(), timeout)
	default:
		// A branch has no diff.
		m.endDiffRequest()
		return
	}
	if _, ok := m.diffs[key]; ok {
		return
	}
	if p := m.diffPending; p != nil {
		if p.key == key {
			return
		}
		m.forget(p.batch)
	}
	m.diffPending = &diffRequest{batch: m.submit([]jobs.Job{job}, m.applyDiff), key: key}
}

// endDiffRequest ends the pending diff request, that of the item that had
// the focus before one without a diff.
func (m *Model) endDiffRequest() {
	if p := m.diffPending; p != nil {
		m.forget(p.batch)
		m.diffPending = nil
	}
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
	if strings.HasPrefix(k.item, commitDiffPrefix) {
		// Commit diffs are kept for one repository: unlike the diffs of
		// files, which the next inspection forgets, those of the commits
		// of every repository stepped through would stay for the session.
		for old := range m.diffs {
			if old.repo != k.repo && strings.HasPrefix(old.item, commitDiffPrefix) {
				delete(m.diffs, old)
			}
		}
	}
	m.diffSeq++
	e.seq = m.diffSeq
	m.diffs[k] = e
}

// wordMarksCache holds the changed words of the lines of the diff of key,
// read as seq. They do not depend on the width, so a resize does not
// compare the lines again.
type wordMarksCache struct {
	key   diffKey
	seq   uint64
	marks map[int][]bool
}

// wordMarks returns the changed words of the lines of the diff e, cached
// as k.
func (m *Model) wordMarks(k diffKey, e diffEntry) map[int][]bool {
	if v := m.diffWords; v.marks == nil || v.key != k || v.seq != e.seq {
		m.diffWords = wordMarksCache{key: k, seq: e.seq, marks: wordChanges(e.diff.Lines)}
	}
	return m.diffWords.marks
}

// renderedDiff holds the rendered lines of the diff of key, read as seq,
// for a width and a theme, and the indexes of the titles of its files.
type renderedDiff struct {
	key    diffKey
	seq    uint64
	width  int
	theme  uint64
	lines  []string
	titles []int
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
	lines, _ := m.drawDiff(k, e, iw, false)
	return lines
}

// commitDiffLines shows the diff of the focused commit of r, which has
// parents parents: a section per file, titled with its path. titles are
// the indexes of these titles.
func (m *Model) commitDiffLines(r *domain.Repository, commit string, parents, iw int) (lines []string, titles []int) {
	t := m.theme
	k := commitDiffKey(r, commit)
	e, ok := m.diffs[k]
	switch {
	case !ok:
		return []string{line(seg{"loading diff…", t.dim})}, nil
	case e.err != nil:
		return []string{line(seg{"diff unavailable: " + firstLine(e.err.Error()), t.warn})}, nil
	case e.diff.Unread != "":
		return []string{line(seg{e.diff.Unread, t.dim})}, nil
	case len(e.diff.Lines) == 0 && parents > 1:
		return []string{line(seg{"no changes against the first parent", t.dim})}, nil
	case len(e.diff.Lines) == 0:
		return []string{line(seg{"no changes", t.dim})}, nil
	}
	if path, ok := m.selectedFile(r); ok {
		k, e = fileDiff(k, e, path)
		switch {
		case len(e.diff.Lines) == 0 && e.diff.Truncated:
			return []string{line(seg{"the diff was cut before this file; Enter shows all of it", t.dim})}, nil
		case len(e.diff.Lines) == 0:
			return []string{line(seg{"no diff of this file", t.dim})}, nil
		}
	}
	return m.drawDiff(k, e, iw, true)
}

// fileDiff returns the part of the diff e of a commit, cached as k, that
// belongs to the file at path, under a key of its own, so that what is
// kept per diff is kept per file. A change of the type is two file diffs
// with one path, and both are returned. Without a diff of the file, the
// result has no lines, and it is marked as truncated if the diff was cut,
// since the file may lie behind the cut.
func fileDiff(k diffKey, e diffEntry, path string) (diffKey, diffEntry) {
	k.item += "\x00" + path
	all := e.diff.Lines
	var lines []string
	last := false
	for i := 0; i < len(all); {
		j := i + 1
		for j < len(all) && !strings.HasPrefix(all[j], "diff --git ") {
			j++
		}
		if strings.HasPrefix(all[i], "diff --git ") && unquotePath(readDiffFile(all[i:j]).title) == path {
			lines = append(lines, all[i:j]...)
			last = j == len(all)
		}
		i = j
	}
	e.diff.Truncated = e.diff.Truncated && (last || len(lines) == 0)
	e.diff.Lines = lines
	return k, e
}

// drawDiff returns the lines of the diff e, which has lines to draw: those
// that the configured renderer wrote (ADR 0071), or those that headquarters
// draws, also below the reason of a renderer that failed. files and titles
// are those of renderDiff; the output of a renderer has no titles.
func (m *Model) drawDiff(k diffKey, e diffEntry, iw int, files bool) (lines []string, titles []int) {
	out, state := m.rendererLines(k, e, iw, files)
	switch state {
	case rendererLoading:
		return []string{line(seg{"loading diff…", m.theme.dim})}, nil
	case rendererReady:
		return out, nil
	case rendererFailed:
		own, ownTitles := m.renderDiff(k, e, iw, files)
		for _, i := range ownTitles {
			titles = append(titles, len(out)+i)
		}
		return append(slices.Clone(out), own...), titles
	}
	return m.renderDiff(k, e, iw, files)
}

// cutNote says that a diff was cut and what shows all of it: Enter opens
// the Git client on a file and the commit viewer on a commit.
func (m *Model) cutNote(files bool) string {
	where := "the Git client"
	if files {
		where = "Enter"
	}
	return line(seg{fmt.Sprintf("… diff cut at %d lines or 1 MiB; %s shows all of it", domain.MaxDiffLines, where), m.theme.dim})
}

// diffFile is the header of a file in a diff: the lines before its first
// hunk.
type diffFile struct {
	// title is the path of the file, and from its former path after a
	// rename or copy.
	title, from      string
	oldMode, newMode string
}

// readDiffFile reads the header of the file diff that starts at
// lines[0], a "diff --git" line. The path comes from the lines that name
// it alone, since the first line names both sides without a separator that
// a path could not contain: a rename or copy names both paths.
func readDiffFile(lines []string) diffFile {
	var f diffFile
	var from, to, minus, plus string
	for _, l := range lines[1:] {
		if !isDiffHeader(l) || strings.HasPrefix(l, "diff --git ") {
			break
		}
		for _, field := range []struct {
			prefix string
			value  *string
		}{{"old mode ", &f.oldMode}, {"new mode ", &f.newMode}, {"rename from ", &from}, {"rename to ", &to},
			{"copy from ", &from}, {"copy to ", &to}, {"--- ", &minus}, {"+++ ", &plus}} {
			if v, ok := strings.CutPrefix(l, field.prefix); ok {
				*field.value = v
			}
		}
	}
	switch {
	case from != "" && to != "":
		f.from, f.title = diffPath(from, ""), diffPath(to, "")
	case plus != "" && plus != "/dev/null":
		f.title = diffPath(plus, "b/")
	case minus != "" && minus != "/dev/null":
		f.title = diffPath(minus, "a/")
	default:
		// Without a rename, both sides have the same path:
		// "a/<path> b/<path>".
		rest := strings.TrimPrefix(lines[0], "diff --git ")
		if q, ok := strings.CutPrefix(rest, `"a/`); ok {
			// Git quotes a path with special characters.
			if i := strings.Index(q, `" "b/`); i >= 0 {
				rest = q[:i]
			}
		} else if n := (len(rest) - len("a/ b/")) / 2; n > 0 && len(rest) == 2*n+len("a/ b/") {
			rest = rest[len("a/") : len("a/")+n]
		}
		f.title = diffPath(rest, "")
	}
	return f
}

// diffPath returns the path that a header line of a diff names after
// prefix, "a/" or "b/": without the tab that Git appends to a path with
// spaces and without the quotes of a path with special characters, whose
// escapes stay.
func diffPath(s, prefix string) string {
	s = strings.TrimSuffix(s, "\t")
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	return strings.TrimPrefix(s, prefix)
}

// unquotePath returns the bytes of a path as a diff names it. Git quotes a
// path with a control character, a quote, or a backslash and writes these
// with a backslash, which only a quoted path contains; diffPath has
// removed the quotes.
func unquotePath(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	escapes := map[byte]byte{'a': '\a', 'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t', 'v': '\v', '"': '"', '\\': '\\'}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			out = append(out, s[i])
			continue
		}
		i++
		if c, ok := escapes[s[i]]; ok {
			out = append(out, c)
		} else if n, err := strconv.ParseUint(s[i:min(i+3, len(s))], 8, 8); err == nil && i+3 <= len(s) {
			// A byte as three octal digits.
			out = append(out, byte(n))
			i += 2
		} else {
			out = append(out, '\\', s[i])
		}
	}
	return string(out)
}

// renderDiff renders the diff e, cached as k, for a content width of iw
// cells. With files, as for a commit, every file starts with a title; a
// diff of one file has none, since its box names the file.
func (m *Model) renderDiff(k diffKey, e diffEntry, iw int, files bool) (lines []string, titles []int) {
	t := m.theme
	// A long diff is rendered once, not for every frame.
	if v := m.diffView; v.lines != nil && v.key == k && v.seq == e.seq && v.width == iw && v.theme == t.id {
		return v.lines, v.titles
	}
	var out []string
	var oldMode, newMode string
	header := true
	// next is the number of the next line in the new file, 0 before the
	// first hunk; numbers are gw cells wide.
	next, gw := 0, numberWidth(e.diff.Lines)
	// hunk reports that the current file has reached its first hunk, whose
	// lines keep the room of the numbers also where next is 0: in a
	// deleted file, which has no lines in the new file.
	hunk := false
	lineEnd := lineEndChanges(e.diff.Lines)
	words := m.wordMarks(k, e)
	// content is the index of the first line after the title of the
	// current file; a file that adds none says so.
	content := 0
	endFile := func(cut bool) {
		// A file whose lines were cut off gets no verdict.
		if files && !cut && len(titles) > 0 && len(out) == content {
			// Such as a rename without changes, or an empty new file.
			out = append(out, line(seg{"no lines changed", t.dim}))
		}
	}
	for i, l := range e.diff.Lines {
		// A heavily changed rename or a change of the type is two file
		// diffs; the header of the second is left out too.
		if strings.HasPrefix(l, "diff --git ") {
			header = true
			if files {
				endFile(false)
				f := readDiffFile(e.diff.Lines[i:])
				if len(out) > 0 {
					out = append(out, "")
				}
				titles = append(titles, len(out))
				// The rule of a title takes four cells; a rename shares
				// the rest between its two paths.
				room := max(iw-6, 10)
				title := shortenPath(domain.Printable(f.title), room)
				if f.from != "" {
					half := max((room-3)/2, 5)
					title = shortenPath(domain.Printable(f.from), half) + " → " + shortenPath(domain.Printable(f.title), half)
				}
				out = append(out, t.section(title, t.heading, iw))
				content, hunk = len(out), false
				if f.oldMode != "" && f.newMode != "" {
					out = append(out, line(seg{domain.Printable("mode " + f.oldMode + " → " + f.newMode), t.plain}))
				}
				next = 0
			}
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
		if files && strings.HasPrefix(l, "Binary files ") && strings.HasSuffix(l, " differ") {
			out = append(out, line(seg{"binary file; its changes are not shown", t.dim}))
			continue
		}
		if g := hunkPattern.FindStringSubmatch(l); g != nil {
			// Directly below the title of its file, a rule without a
			// context would only double the title.
			if !(files && len(out) == content && strings.TrimSpace(g[3]) == "") {
				out = append(out, m.hunkRule(g[3], iw))
			}
			next, _ = strconv.Atoi(g[1])
			hunk = true
			continue
		}
		// A line of the new file gets its number; a removed line, which the
		// new file lacks, and a note such as "\ No newline at end of file"
		// get blanks.
		number := ""
		if next > 0 || files && hunk {
			number = strings.Repeat(" ", gw+1)
		}
		if next > 0 {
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
		// The changed words of a line with a partner stand out; their
		// marks count the runes after the marker.
		word, offset := style, 0
		if changed {
			word = t.addedWord
			if l[0] == '-' {
				word = t.removedWord
			}
			if !t.tinted {
				offset = 1
			}
		}
		w := max(iw-runewidth.StringWidth(number), 1)
		segs := markedSegs(body, words[i], offset, style, word, w, t.tinted && changed)
		out = append(out, line(append([]seg{{number, t.dim}}, segs...)...))
	}
	endFile(e.diff.Truncated)
	if !files && oldMode != "" && newMode != "" {
		out = append([]string{line(seg{domain.Printable("mode " + oldMode + " → " + newMode), t.plain})}, out...)
	}
	if len(out) == 0 {
		// Such as a rename without changes to the content.
		out = append(out, line(seg{"no changes to the content", t.dim}))
	}
	if e.diff.Truncated {
		out = append(out, m.cutNote(files))
	}
	m.diffView = renderedDiff{key: k, seq: e.seq, width: iw, theme: t.id, lines: out, titles: titles}
	return out, titles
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
