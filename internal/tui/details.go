package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/domain"
)

func (m *Model) detailsBox(w, h int) []string {
	if row := m.currentRow(); row.count > 0 {
		action := "expand"
		if m.isExpanded(row.family) {
			action = "collapse"
		}
		t := m.theme
		lines := []string{t.section("Summary", t.heading, w-2),
			line(m.label("matching"), seg{fmt.Sprint(row.count), t.plain})}
		if summary := m.familySummary(m.familyHealth()[row.family]); len(summary) > 0 {
			lines = append(lines, line(append([]seg{m.label("health")}, summary...)...))
		}
		actions := len(lines) + 1
		lines = append(lines, "", t.section("Actions", t.heading, w-2))
		// The descriptions start in one column, as in the help view.
		for _, a := range [][2]string{{"Enter", action + " family"}, {"Space", "mark family"},
			{"f / u", "fetch / update family"}, {"d", "delete merged branches"}} {
			pad := strings.Repeat(" ", len("Enter")-len(a[0]))
			lines = append(lines, m.keycap(a[0])+pad+" "+t.dim.Render(a[1]))
		}
		return m.panel(string(row.family), "", lines, w, h, false, m.bands(0, actions))
	}
	r := m.current()
	if r == nil {
		return m.panel("Details", "", nil, w, h, false, nil)
	}
	d := m.detailLines(r, w-2)
	rows := h - 1 - panelGap(h)
	var lines []string
	var titles []bool
	if m.focus != nil {
		// The focused panel scrolls instead of dropping commit lines.
		lines, titles = d.allTitled()
		sel := -1
		if d.selected != "" {
			sel = slices.Index(lines, d.selected)
		}
		if len(lines) > rows && rows > 0 {
			start := windowStart(len(lines), sel, rows)
			lines, titles = lines[start:start+rows], titles[start:start+rows]
		}
	} else {
		lines, titles = d.fitTitled(rows)
	}
	// Section titles reach over the padding of the panel.
	return m.panel(r.Name, "", lines, w, h, m.focus != nil, func(i int) bool { return m.theme.banded() && titles[i] })
}

// shortenHome replaces the home directory at the start of path with ~.
func shortenHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || home == "/" {
		return path
	}
	if path == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return "~/" + rest
	}
	return path
}

type detailKind int

const (
	detailText detailKind = iota
	detailBlank
	detailSection
	// detailBranch is a line of the other branches list, which is shortened
	// before other content is dropped.
	detailBranch
	// detailOlderCommit is a recent commit other than the latest one; these
	// lines are dropped first, oldest first.
	detailOlderCommit
	// detailOutgoing is an outgoing commit; after the older commits, these
	// lines are dropped down to the newest, oldest first.
	detailOutgoing
	// detailIncoming is an incoming commit; after the outgoing commits, these
	// lines are dropped down to the newest, oldest first.
	detailIncoming
	// detailChange is a changed entry of the worktree; after the incoming
	// commits, these lines are dropped down to the first.
	detailChange
)

// details collects the lines of the detail panel, grouped into sections.
type details struct {
	lines []string
	kinds []detailKind
	// more renders the line that replaces n hidden other branches.
	more func(n int) string
	// listMore renders the line that stands for n commits of an outgoing or
	// incoming list that are not shown; omitted of them were not read.
	listMore func(n int) string
	omitted  map[detailKind]int
	// title renders a section title across the panel, whose content is
	// width cells wide.
	title func(title string, style lipgloss.Style) string
	width int
	// selected is the rendered line of the focused commit, if it is listed.
	selected string
	// giveWay lists the first lines of the sections that give way before
	// the others when the panel is too small, in this order.
	giveWay []int
}

// sectionRecent marks the recent commits in panelCommit, including the
// latest one, which has the kind detailText.
const sectionRecent = detailOlderCommit

// panelCommit is a commit line of the detail panel and its section:
// detailIncoming, detailOutgoing, or sectionRecent.
type panelCommit struct {
	section detailKind
	commit  domain.CommitSummary
}

// allTitled returns the lines of all and whether each is a section title.
func (d *details) allTitled() ([]string, []bool) {
	count := map[detailKind]int{}
	for _, k := range d.kinds {
		count[k]++
	}
	return d.render(keep{older: count[detailOlderCommit], outgoing: count[detailOutgoing], incoming: count[detailIncoming],
		changes: count[detailChange], branches: min(count[detailBranch], maxBranchLines)}, count[detailBranch])
}

func (d *details) add(l string, k detailKind) {
	d.lines = append(d.lines, l)
	d.kinds = append(d.kinds, k)
}

func (d *details) text(ss ...seg) { d.add(line(ss...), detailText) }

// section starts a titled section: the title in its style within a rule
// across the panel, separated from the previous section by a blank line.
func (d *details) section(title string, style lipgloss.Style) int {
	if len(d.lines) > 0 {
		d.add("", detailBlank)
	}
	// A band reaches over the padding of the panel, so the title starts in
	// the column of the labels below it.
	d.add(d.title(capitalize(title), style), detailSection)
	return len(d.lines) - 1
}

// keep is the number of lines of each shortened list that render keeps.
type keep struct {
	older, outgoing, incoming, changes, branches int
}

// listed returns the number of kept lines of a commit list kind.
func (k keep) listed(kind detailKind) int {
	if kind == detailOutgoing {
		return k.outgoing
	}
	return k.incoming
}

// fit returns at most n lines. At most maxBranchLines other branches are
// listed. If the panel is too small, older commits are dropped first,
// oldest first, then outgoing commits down to the newest, then incoming
// commits down to the newest, then changes down to the first, then blank
// lines, then the other branches list is shortened. If that is not enough, whole sections give way: those
// of giveWay first, in their order, then the others from the bottom up to
// the second, and the rest is fitted again; a section that gave way comes
// back if a later one left enough room, without shortening the others. A
// section title is never dropped, so that no line stands under the title
// of another section.
func (d *details) fit(n int) []string {
	lines, _ := d.fitTitled(n)
	return lines
}

// fitTitled returns the lines of fit and whether each is a section title.
func (d *details) fitTitled(n int) ([]string, []bool) {
	var starts []int
	for i, k := range d.kinds {
		if k == detailSection {
			starts = append(starts, i)
		}
	}
	var order []int
	for _, s := range d.giveWay {
		if slices.Contains(starts, s) && s != starts[0] {
			order = append(order, s)
		}
	}
	for i := len(starts) - 1; i > 0; i-- {
		if !slices.Contains(order, starts[i]) {
			order = append(order, starts[i])
		}
	}
	if out, titles, ok := d.fitSections(n); ok {
		return out, titles
	}
	gone := map[int]bool{}
	for i, s := range order {
		gone[s] = true
		out, titles, ok := d.without(gone).fitSections(n)
		if !ok {
			continue
		}
		// A section that gave way before s comes back if the room that s
		// left is enough for it, the latest first, but not at the cost of
		// lines of the others.
		for j := i - 1; j >= 0; j-- {
			delete(gone, order[j])
			if o, t, ok := d.without(gone).fitSections(n); ok && keepsLines(o, out) {
				out, titles = o, t
			} else {
				gone[order[j]] = true
			}
		}
		return out, titles
	}
	// The first section alone is too long; its end is cut off.
	out, titles, _ := d.without(gone).fitSections(n)
	return out[:min(n, len(out))], titles[:min(n, len(titles))]
}

// keepsLines reports whether lines contains every line of kept other than
// a blank one.
func keepsLines(lines, kept []string) bool {
	for _, l := range kept {
		if l != "" && !slices.Contains(lines, l) {
			return false
		}
	}
	return true
}

// without returns the details without the sections that start at the lines
// in gone, each with the blank line before it.
func (d *details) without(gone map[int]bool) *details {
	c := *d
	c.lines, c.kinds = nil, nil
	skip := false
	for i, l := range d.lines {
		switch {
		case d.kinds[i] == detailSection:
			skip = gone[i]
		case d.kinds[i] == detailBlank && i+1 < len(d.kinds) && d.kinds[i+1] == detailSection:
			// The blank line before a section belongs to it.
			skip = gone[i+1]
		}
		if !skip {
			c.lines, c.kinds = append(c.lines, l), append(c.kinds, d.kinds[i])
		}
	}
	return &c
}

// fitSections shortens the lists of d to fit n lines, as fit describes,
// and reports whether they fit.
func (d *details) fitSections(n int) ([]string, []bool, bool) {
	count := map[detailKind]int{}
	for _, k := range d.kinds {
		count[k]++
	}
	total := count[detailBranch]
	k := keep{older: count[detailOlderCommit], outgoing: count[detailOutgoing], incoming: count[detailIncoming],
		changes: count[detailChange], branches: min(total, maxBranchLines)}
	try := func(drop ...detailKind) ([]string, []bool, bool) {
		out, titles := d.render(k, total, drop...)
		return out, titles, len(out) <= n
	}
	for ; k.older >= 0; k.older-- {
		if out, titles, ok := try(); ok {
			return out, titles, true
		}
	}
	k.older = 0
	for _, list := range []*int{&k.outgoing, &k.incoming, &k.changes} {
		for newest := min(*list, 1); *list > newest; {
			*list--
			if out, titles, ok := try(); ok {
				return out, titles, true
			}
		}
	}
	for b := k.branches; b >= 0; b-- {
		k.branches = b
		if out, titles, ok := try(detailBlank); ok {
			return out, titles, true
		}
	}
	return try(detailBlank)
}

// render returns the lines, and whether each is a section title, with the older commits, outgoing and incoming
// commits, and other branches of total that k keeps, without the kinds in
// drop. A commit list ends with the number of its commits not shown.
func (d *details) render(k keep, total int, drop ...detailKind) (out []string, titles []bool) {
	add := func(l string, kind detailKind) {
		out = append(out, l)
		titles = append(titles, kind == detailSection)
	}
	listTotal := map[detailKind]int{}
	for _, kind := range d.kinds {
		listTotal[kind]++
	}
	seen := map[detailKind]int{}
	for i, l := range d.lines {
		kind := d.kinds[i]
		seen[kind]++
		switch kind {
		case detailOlderCommit:
			if seen[kind] <= k.older {
				add(l, kind)
			}
		case detailOutgoing, detailIncoming:
			limit := k.listed(kind)
			if seen[kind] <= limit {
				add(l, kind)
			}
			if hidden := listTotal[kind] - min(limit, listTotal[kind]) + d.omitted[kind]; seen[kind] == listTotal[kind] && hidden > 0 {
				add(d.listMore(hidden), kind)
			}
		case detailChange:
			if seen[kind] <= k.changes {
				add(l, kind)
			}
			if hidden := listTotal[kind] - min(k.changes, listTotal[kind]) + d.omitted[kind]; seen[kind] == listTotal[kind] && hidden > 0 {
				add(d.more(hidden), kind)
			}
		case detailBranch:
			if seen[kind] <= k.branches {
				add(l, kind)
			}
			if seen[kind] == total && total > k.branches {
				add(d.more(total-k.branches), kind)
			}
		default:
			if !slices.Contains(drop, kind) {
				add(l, kind)
			}
		}
	}
	return out, titles
}

// detailLabelWidth aligns the labels of the detail panel.
const detailLabelWidth = 10

func (m *Model) label(s string) seg {
	return seg{runewidth.FillRight(s, detailLabelWidth), m.theme.dim}
}

// detailLines builds the detail panel for a content width of width cells.
// The sections of a fixed height come first: the status of the branch and
// the worktree, errors, and the location, remotes, and linked worktrees of
// the repository. The lists follow, whose length varies: incoming,
// outgoing, and recent commits and other branches. In a small panel, the
// other branches and then the static repository section give way before
// the commits.
func (m *Model) detailLines(r *domain.Repository, width int) *details {
	t := m.theme
	now := m.now()
	d := &details{more: func(n int) string { return line(seg{fmt.Sprintf("+%d more", n), t.dim}) },
		listMore: m.incomingMore, omitted: map[detailKind]int{}, width: width,
		title: func(title string, style lipgloss.Style) string { return t.section(title, style, width) }}

	inspected := r.IsAvailable() && loaded(r)
	if inspected {
		d.section("status", t.heading)
		b := append([]seg{m.label("branch")}, m.branchSegs(r, true)...)
		if r.Upstream.Valid && r.Upstream.Value.Configured {
			b = append(b, seg{" → " + r.Upstream.Value.Ref, t.dim})
		}
		d.text(b...)
		d.text(append([]seg{m.label("relation")}, t.rounded(m.relationSeg(r))...)...)

		// The operation is read from markers of the store, so it is known
		// even if the status of the worktree is not.
		if r.Operation.Valid && r.Operation.Value != domain.NoOperation {
			d.text(append([]seg{m.label("operation")}, t.rounded(t.badge(m.icons.operation+" "+r.Operation.Value.String()+" in progress", tierSolid, t.err))...)...)
		}
		if r.Worktree.Valid {
			d.text(append([]seg{m.label("worktree")}, m.worktreeSegs(r.Worktree.Value)...)...)
			// An unknown count is shown as "?" in the table; a failed
			// inspection has its own section.
			if r.Stashes.Valid && r.Stashes.Value > 0 {
				s := []seg{m.label("stash"), {fmt.Sprintf("%s%d %s", m.icons.stash, r.Stashes.Value,
					plural(r.Stashes.Value, "entry", "entries")), t.warn}}
				if len(m.worktreeSiblings(r)) > 0 {
					s = append(s, seg{"  shared by all worktrees", t.dim})
				}
				d.text(s...)
			}
		}
		d.text(append([]seg{m.label("fetched")}, m.fetchSegs(now, r)...)...)
		if r.RemoteMismatch() {
			d.text(m.label("remote"), seg{m.icons.mismatch + " expected " + remoteName(r.ExpectedRemote) + ": " +
				domain.RedactURL(r.ExpectedRemote.URL), t.warn})
		}
	}

	if e := m.firstError(r); e != "" {
		d.section("error", t.err.Bold(true))
		d.text(seg{m.icons.failed + " " + firstLine(e), t.err})
		d.add(m.hints("e", "details"), detailText)
	}

	repository := d.section("repository", t.heading)
	d.text(m.label("path"), seg{shortenHome(r.Path), t.dim})
	if r.Workspace != "" && r.Workspace != r.Path {
		d.text(m.label("workspace"), seg{shortenHome(r.Workspace), t.dim})
	}
	if inspected && r.Remotes.Valid {
		// Remote names take the label column, unless one is longer.
		nameWidth := detailLabelWidth - 2
		for _, rem := range r.Remotes.Value {
			nameWidth = max(nameWidth, runewidth.StringWidth(domain.Printable(rem.Name)))
		}
		for _, rem := range r.Remotes.Value {
			name := runewidth.FillRight(domain.Printable(rem.Name), nameWidth)
			d.text(seg{name + "  ", t.dim}, seg{domain.RedactURL(rem.URL), t.dim})
		}
		if len(r.Remotes.Value) == 0 {
			d.text(m.label("remotes"), seg{"none", t.dim})
		}
	}
	if inspected {
		for i, p := range m.worktreeSiblings(r) {
			l := m.label("")
			if i == 0 {
				l = m.label("linked")
			}
			d.text(l, seg{shortenHome(p), t.dim})
		}
	}

	if inspected && r.Worktree.Valid && r.Changes.Valid && len(r.Changes.Value.Entries) > 0 {
		d.section("changes", t.heading)
		for _, c := range r.Changes.Value.Entries {
			d.add(m.changeLine(c, width), detailChange)
		}
		d.omitted[detailChange] = r.Changes.Value.More
	}

	if inspected {
		cs := m.commitSections(r)
		if in := cs.incoming; in.shown {
			d.section("incoming commits", t.heading)
			if in.status != "" {
				d.add(in.status, detailText)
			}
			for _, c := range in.commits {
				m.addCommit(d, now, c, detailIncoming)
			}
			d.omitted[detailIncoming] = in.omitted
		}
		if out := cs.outgoing; out.shown {
			d.section("outgoing commits", t.heading)
			if out.status != "" {
				d.add(out.status, detailText)
			}
			for _, c := range out.commits {
				m.addCommit(d, now, c, detailOutgoing)
			}
			d.omitted[detailOutgoing] = out.omitted
		}
		if rec := cs.recent; rec.shown {
			if rec.none || len(rec.commits) > 0 || rec.err != nil {
				title := "last commit"
				if m.historyCount() > 1 {
					title = "recent commits"
				}
				d.section(title, t.heading)
			}
			kind := detailText
			if rec.none {
				d.text(seg{"no commits yet", t.dim})
			}
			for _, c := range rec.commits {
				m.addCommit(d, now, c, kind)
				kind = detailOlderCommit
			}
			if rec.err != nil {
				d.add(line(seg{"older commits unavailable: " + firstLine(rec.err.Error()), t.dim}), kind)
			}
		}

		if bs := m.otherBranchLines(r); len(bs) > 0 {
			d.giveWay = append(d.giveWay, d.section("other branches", t.heading))
			for _, l := range bs {
				d.add(l, detailBranch)
			}
		}
	}
	d.giveWay = append(d.giveWay, repository)

	return d
}

// changeLine renders a changed entry as git status --short does: the
// states of the index and the worktree, then the path with its directory
// dimmed; a rename shows the original path before an arrow.
func (m *Model) changeLine(c domain.Change, width int) string {
	t := m.theme
	letter := func(b byte, style lipgloss.Style) seg {
		if b == '.' {
			return seg{" ", t.plain}
		}
		return seg{string(b), style}
	}
	x, y := letter(c.Index, t.ahead), letter(c.Worktree, t.dirty)
	switch {
	case c.Conflict:
		x.style, y.style = t.err, t.err
	case c.Index == '?':
		x.style, y.style = t.dim, t.dim
	}
	ss := []seg{x, y, {"  ", t.plain}}
	suffix := ""
	if c.Submodule {
		suffix = " (submodule)"
	}
	room := width - 4 - runewidth.StringWidth(suffix)
	path := domain.Printable(c.Path)
	if c.OrigPath != "" {
		const arrow = " → "
		// The new path keeps its room before the original path.
		path = shortenPath(path, max(room-runewidth.StringWidth(arrow)-1, 1))
		if orig := shortenPath(domain.Printable(c.OrigPath), room-runewidth.StringWidth(arrow)-runewidth.StringWidth(path)); orig != "" {
			ss = append(append(ss, m.pathSegs(orig)...), seg{arrow, t.dim})
		}
	} else {
		path = shortenPath(path, room)
	}
	ss = append(ss, m.pathSegs(path)...)
	if suffix != "" {
		ss = append(ss, seg{suffix, t.dim})
	}
	return line(ss...)
}

// pathSegs shows a path with its directory dimmed.
func (m *Model) pathSegs(p string) []seg {
	if i := strings.LastIndexByte(strings.TrimSuffix(p, "/"), '/'); i >= 0 {
		return []seg{{p[:i+1], m.theme.dim}, {p[i+1:], m.theme.plain}}
	}
	return []seg{{p, m.theme.plain}}
}

// shortenPath fits the path p into w cells: it drops the leading
// directories, replaced by "…/", before it cuts off the end of the name.
// An untracked directory keeps its trailing slash.
func shortenPath(p string, w int) string {
	if w <= 0 {
		return ""
	}
	if runewidth.StringWidth(p) <= w {
		return p
	}
	name := strings.TrimSuffix(p, "/")
	slash := p[len(name):]
	var dirs []string
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		dirs, name = strings.Split(name[:i], "/"), name[i+1:]
	}
	name += slash
	for i := 1; i <= len(dirs); i++ {
		if s := "…/" + strings.Join(append(slices.Clone(dirs[i:]), name), "/"); runewidth.StringWidth(s) <= w {
			return s
		}
	}
	if sw := runewidth.StringWidth(slash); w > sw {
		return runewidth.Truncate(strings.TrimSuffix(name, slash), w-sw, "…") + slash
	}
	return runewidth.Truncate(name, w, "…")
}

// addCommit adds the line of a commit, highlighted if it has the focus.
func (m *Model) addCommit(d *details, now time.Time, c domain.CommitSummary, kind detailKind) {
	l := m.commitLine(now, c, d.width)
	if m.focus != nil && m.focus.commit == c.ID {
		l = m.theme.selected.Render(fitANSI(ansi.Strip(l), d.width))
		d.selected = l
	}
	d.add(l, kind)
}

// commitList is a list of incoming or outgoing commits of the detail panel.
type commitList struct {
	// shown reports whether the panel has the section.
	shown bool
	// status replaces the commits while they are read or unavailable.
	status  string
	commits []domain.CommitSummary
	// omitted counts the commits of the range that were not read.
	omitted int
}

// recentList is the section of recent commits of the detail panel.
type recentList struct {
	// shown reports whether the latest commit is known.
	shown bool
	// none reports a branch without commits.
	none    bool
	commits []domain.CommitSummary
	// err is the failure to read the older commits.
	err error
}

// commitSections are the commit lists of the detail panel of r, in the
// order of the panel and without rendering it. Recent commits that are
// listed as outgoing are not repeated.
type commitSections struct {
	incoming, outgoing commitList
	recent             recentList
}

func (m *Model) commitSections(r *domain.Repository) commitSections {
	var cs commitSections
	if !r.IsAvailable() || !loaded(r) {
		return cs
	}
	if rng, ok := app.IncomingOf(r); ok && rng.Behind > 0 && m.incomingCount() > 0 {
		status, commits := m.incomingStatus(r.ID, rng)
		cs.incoming = commitList{shown: true, status: status}
		if status == "" {
			cs.incoming.commits, cs.incoming.omitted = commits, max(rng.Behind-len(commits), 0)
		}
	}
	var outgoing map[string]bool
	if rng, ok := app.OutgoingOf(r); ok && rng.Ahead > 0 && m.outgoingCount() > 0 {
		status, commits := m.outgoingStatus(r.ID, rng)
		cs.outgoing = commitList{shown: true, status: status}
		if status == "" {
			cs.outgoing.commits, cs.outgoing.omitted = commits, max(rng.Ahead-len(commits), 0)
			outgoing = map[string]bool{}
			for _, c := range commits {
				outgoing[c.ID] = true
			}
		}
	}
	if r.LastCommit.Valid {
		cs.recent.shown = true
		last := r.LastCommit.Value
		if last == nil {
			cs.recent.none = true
			return cs
		}
		commits := []domain.CommitSummary{*last}
		if e, ok := m.recentCommits(r); ok && e.err == nil && len(e.commits) > 0 {
			commits = e.commits
		} else if ok {
			cs.recent.err = e.err
		}
		cs.recent.commits = slices.DeleteFunc(slices.Clone(commits), func(c domain.CommitSummary) bool { return outgoing[c.ID] })
	}
	return cs
}

// listed returns the commit lines in the order of the panel.
func (cs commitSections) listed() []panelCommit {
	var out []panelCommit
	for _, c := range cs.incoming.commits {
		out = append(out, panelCommit{section: detailIncoming, commit: c})
	}
	for _, c := range cs.outgoing.commits {
		out = append(out, panelCommit{section: detailOutgoing, commit: c})
	}
	for _, c := range cs.recent.commits {
		out = append(out, panelCommit{section: sectionRecent, commit: c})
	}
	return out
}

// worktreeSegs shows the state of the worktree as a badge, followed by its
// other nonzero counts with their symbols: conflicts with their count as a
// solid badge, other changes as a soft one, and a clean worktree as a quiet
// one.
func (m *Model) worktreeSegs(w domain.WorktreeState) []seg {
	t, ic := m.theme, m.icons
	var b seg
	switch {
	case w.Conflicts > 0:
		b = t.badge(fmt.Sprintf("%s %d %s", ic.conflict, w.Conflicts, plural(w.Conflicts, "conflict", "conflicts")), tierSolid, t.err)
	case w.Staged+w.Renamed+w.Modified+w.Deleted+w.Untracked > 0:
		b = t.badge(ic.modified+" dirty", tierSoft, t.dirty)
	default:
		b = t.badge(ic.clean+" clean", tierQuiet, t.clean)
	}
	out := t.rounded(b)
	for _, c := range []struct {
		icon, label string
		n           int
		style       lipgloss.Style
	}{
		{ic.staged, "staged", w.Staged, t.ahead},
		{"", "renamed", w.Renamed, t.dim},
		{ic.modified, "modified", w.Modified, t.dirty},
		{ic.deleted, "deleted", w.Deleted, t.dirty},
		{ic.untracked, "untracked", w.Untracked, t.dim},
	} {
		if c.n == 0 {
			continue
		}
		gap := "   "
		if len(out) == 1 {
			gap = " "
		}
		out = append(out, seg{gap, t.plain}, seg{fmt.Sprintf("%s%d %s", c.icon, c.n, c.label), c.style})
	}
	if !w.UntrackedChecked {
		out = append(out, seg{"   untracked not checked", t.dim})
	}
	return out
}

func remoteName(e *domain.ExpectedRemote) string {
	if e.Name == "" {
		return "origin"
	}
	return e.Name
}

func (m *Model) worktreeSiblings(r *domain.Repository) []string {
	if r.StoreID == "" {
		return nil
	}
	var out []string
	for i := range m.repos {
		o := &m.repos[i]
		if o.StoreID == r.StoreID && o.ID != r.ID {
			out = append(out, o.Path)
		}
	}
	return out
}

func (m *Model) firstError(r *domain.Repository) string {
	switch {
	case r.EntryError != nil:
		return r.EntryError.Error()
	case r.Inspected.Err != nil:
		return r.Inspected.Err.Error()
	}
	if last := m.lastOp(r.ID); last != nil && last.Error != nil {
		return fmt.Sprintf("%s %s: %v", last.Operation, last.Status, last.Error)
	}
	return ""
}

// capitalize returns s with its first letter in upper case.
func capitalize(s string) string {
	if s == "" {
		return s
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}
