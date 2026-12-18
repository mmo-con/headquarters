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
	// detailUnknown is the line of one or more sections whose state is
	// unknown, which is never dropped.
	detailUnknown
	// detailBranch is a line of the other branches list.
	detailBranch
	// detailOlderCommit is a recent commit other than the latest one; these
	// lines are dropped first, oldest first.
	detailOlderCommit
	// detailOutgoing is an outgoing commit.
	detailOutgoing
	// detailIncoming is an incoming commit.
	detailIncoming
	// detailChange is a changed entry of the worktree.
	detailChange
)

// details collects the lines of the detail panel, grouped into sections.
type details struct {
	lines []string
	kinds []detailKind
	// more renders the line that replaces n hidden other branches.
	more func(n int) string
	// listMore renders the line that stands for n commits of an outgoing,
	// unpublished, or incoming list that are not shown; omitted of them were
	// not read.
	listMore func(n int) string
	omitted  map[detailKind]int
	// uncounted holds, for a list whose commits beyond those read were not
	// counted, the line that stands for them.
	uncounted map[detailKind]string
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

// sectionRecent marks the recent commits in panelItem, including the
// latest one, which has the kind detailText.
const sectionRecent = detailOlderCommit

// panelItem is a selectable line of the detail panel and its section: a
// changed entry (detailChange), another branch (detailBranch), or a commit
// (detailOutgoing, detailIncoming, or sectionRecent).
type panelItem struct {
	section detailKind
	commit  domain.CommitSummary
	change  *domain.Change
	branch  *domain.BranchState
}

// key identifies the item across readings of the lists: the path of a
// change, the name of a branch, or the ID of a commit. git status lists a
// path twice only as a tracked and an untracked entry, after
// git rm --cached, so untracked entries have keys of their own.
func (p panelItem) key() string {
	switch {
	case p.change != nil:
		return changeKey(*p.change)
	case p.branch != nil:
		return "branch:" + p.branch.Name
	}
	return "commit:" + p.commit.ID
}

func (p panelItem) isCommit() bool { return p.change == nil && p.branch == nil }

// changeKey is the key of the item of the changed entry c.
func changeKey(c domain.Change) string {
	if c.Index == '?' {
		return "untracked:" + c.Path
	}
	return "change:" + c.Path
}

// panelItems returns the selectable lines of the detail panel of r in the
// order of the panel: changes, outgoing commits, other branches, incoming
// commits, and recent commits.
func (m *Model) panelItems(r *domain.Repository) []panelItem {
	var out []panelItem
	if !r.IsAvailable() || !loaded(r) {
		return nil
	}
	if r.Worktree.Valid && r.Changes.Valid {
		for i := range r.Changes.Value.Entries {
			out = append(out, panelItem{section: detailChange, change: &r.Changes.Value.Entries[i]})
		}
	}
	cs := m.commitSections(r)
	for _, c := range cs.outgoing.commits {
		out = append(out, panelItem{section: detailOutgoing, commit: c})
	}
	if r.BranchPolicy.Enabled && r.Branches.Valid {
		bs := r.Branches.Value
		for i := range shownOf(min(len(bs), maxBranchLines), len(bs), 0) {
			out = append(out, panelItem{section: detailBranch, branch: &bs[i]})
		}
	}
	for _, c := range cs.incoming.commits {
		out = append(out, panelItem{section: detailIncoming, commit: c})
	}
	for _, c := range cs.recent.commits {
		out = append(out, panelItem{section: sectionRecent, commit: c})
	}
	return out
}

// selectLine highlights l if it is the line of the focused item with key,
// and remembers it, so that the focused panel scrolls to it.
func (m *Model) selectLine(d *details, l, key string) string {
	if m.focus != nil && m.focus.key == key {
		l = m.theme.selection(fitANSI(ansi.Strip(l), d.width))
		d.selected = l
	}
	return l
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

// fitTitled returns at most n lines and whether each is a section title. At
// most maxBranchLines other branches are listed. If the panel is too small, the sections of giveWay, the static
// repository section, give way first. Then the lists are shortened in the
// reverse order of the risk of losing work, down to one entry each: older
// recent commits, incoming commits, other branches, outgoing commits, and
// changes. Then blank lines are dropped, and then the lists other than the
// latest commit are shortened down to their title and the line that counts
// the rest. Section titles and the lines of unknown sections are never
// dropped; if they do not fit either, the end is cut off.
func (d *details) fitTitled(n int) ([]string, []bool) {
	if out, titles, ok := d.fitSections(n, false); ok {
		return out, titles
	}
	gone := map[int]bool{}
	for _, s := range d.giveWay {
		gone[s] = true
	}
	out, titles, _ := d.without(gone).fitSections(n, true)
	return out[:min(n, len(out))], titles[:min(n, len(titles))]
}

// without returns the details without the sections that start at the lines
// in gone, each with the blank line before it.
func (d *details) without(gone map[int]bool) *details {
	c := *d
	c.lines, c.kinds = nil, nil
	skip := false
	for i, l := range d.lines {
		switch {
		case d.kinds[i] == detailSection || d.kinds[i] == detailUnknown:
			skip = gone[i]
		case d.kinds[i] == detailBlank && i+1 < len(d.kinds) && (d.kinds[i+1] == detailSection || d.kinds[i+1] == detailUnknown):
			// The blank line before a section, or before the line of
			// unknown sections, belongs to it.
			skip = gone[i+1]
		}
		if !skip {
			c.lines, c.kinds = append(c.lines, l), append(c.kinds, d.kinds[i])
		}
	}
	return &c
}

// fitSections returns all lines of d if they fit n lines, or, with
// shorten, shortens the lists as fit describes after the sections of
// giveWay; it reports whether the lines fit.
func (d *details) fitSections(n int, shorten bool) ([]string, []bool, bool) {
	count := map[detailKind]int{}
	for _, k := range d.kinds {
		count[k]++
	}
	total := count[detailBranch]
	k := keep{older: count[detailOlderCommit], outgoing: count[detailOutgoing], incoming: count[detailIncoming],
		changes: count[detailChange], branches: min(total, maxBranchLines)}
	var drop []detailKind
	try := func() ([]string, []bool, bool) {
		out, titles := d.render(k, total, drop...)
		return out, titles, len(out) <= n
	}
	if out, titles, ok := try(); ok || !shorten {
		return out, titles, ok
	}
	shortened := func(lists []*int, floor int) ([]string, []bool, bool) {
		for _, list := range lists {
			for *list > floor {
				*list--
				if out, titles, ok := try(); ok {
					return out, titles, true
				}
			}
		}
		return nil, nil, false
	}
	if out, titles, ok := shortened([]*int{&k.older}, 0); ok {
		return out, titles, true
	}
	lists := []*int{&k.incoming, &k.branches, &k.outgoing, &k.changes}
	if out, titles, ok := shortened(lists, 1); ok {
		return out, titles, true
	}
	drop = []detailKind{detailBlank}
	if out, titles, ok := try(); ok {
		return out, titles, true
	}
	if out, titles, ok := shortened(lists, 0); ok {
		return out, titles, true
	}
	return try()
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
			limit := shownOf(k.listed(kind), listTotal[kind], d.omitted[kind])
			if seen[kind] <= limit {
				add(l, kind)
			}
			hidden := listTotal[kind] - min(limit, listTotal[kind]) + d.omitted[kind]
			switch more, uncounted := d.uncounted[kind]; {
			case seen[kind] != listTotal[kind]:
			case uncounted:
				add(more, kind)
			case hidden > 0:
				add(d.listMore(hidden), kind)
			}
		case detailChange:
			limit := shownOf(k.changes, listTotal[kind], d.omitted[kind])
			if seen[kind] <= limit {
				add(l, kind)
			}
			if hidden := listTotal[kind] - min(limit, listTotal[kind]) + d.omitted[kind]; seen[kind] == listTotal[kind] && hidden > 0 {
				add(d.more(hidden), kind)
			}
		case detailBranch:
			limit := shownOf(k.branches, total, 0)
			if seen[kind] <= limit {
				add(l, kind)
			}
			if seen[kind] == total && total > limit {
				add(d.more(total-limit), kind)
			}
		default:
			if !slices.Contains(drop, kind) {
				add(l, kind)
			}
		}
	}
	return out, titles
}

// shownOf returns the number of entries of a list of total entries that
// are shown when kept are to be: one hidden entry is shown instead, since
// the line that would count it takes the same room, unless the line counts
// omitted entries that were not read anyway.
func shownOf(kept, total, omitted int) int {
	if total-kept == 1 && omitted == 0 {
		return total
	}
	return kept
}

// detailLabelWidth aligns the labels of the detail panel.
const detailLabelWidth = 10

func (m *Model) label(s string) seg {
	return seg{runewidth.FillRight(s, detailLabelWidth), m.theme.dim}
}

// detailLines builds the detail panel for a content width of width cells,
// with the same sections in the same order for every repository: the status
// of the branch and the worktree, errors, the location, remotes, and linked
// worktrees of the repository, and the lists in the order of the risk of
// losing work: changes, outgoing commits, other branches, incoming
// commits, and recent commits. A list without entries is left out, unless
// its state is unknown: then a line says so, which consecutive unknown
// lists share. In a small panel, the repository section gives way first.
func (m *Model) detailLines(r *domain.Repository, width int) *details {
	t := m.theme
	now := m.now()
	d := &details{more: func(n int) string { return line(seg{fmt.Sprintf("+%d more", n), t.dim}) },
		listMore: m.incomingMore, omitted: map[detailKind]int{}, uncounted: map[detailKind]string{}, width: width,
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
		} else {
			d.text(m.label("worktree"), seg{"?", t.warn})
		}
		d.text(m.stashSegs(r)...)
		d.text(append([]seg{m.label("fetched")}, m.fetchSegs(now, r)...)...)
		if r.RemoteMismatch() {
			name := r.ExpectedRemote.RemoteName()
			s := " " + name + " does not exist"
			if url := r.ExpectedRemote.URL; url != "" {
				s = " expected " + name + ": " + domain.RedactURL(url)
			}
			d.text(m.label("remote"), seg{m.icons.mismatch + s, t.warn})
		}
	}

	if e := m.firstError(r); e != "" {
		d.section("error", t.err.Bold(true))
		d.text(seg{m.errorLine(r, m.icons.failed+" "+firstLine(e), width), t.err})
		d.add(m.hints("e", "details"), detailText)
	}

	d.giveWay = append(d.giveWay, d.section("repository", t.heading))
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

	if inspected {
		m.addLists(d, r, now)
	}
	return d
}

// addLists adds the lists of r in the order of the panel. A list without
// entries is left out, since the status says why, but an unknown one is
// named, with consecutive ones on shared lines, so that it does not look
// empty.
func (m *Model) addLists(d *details, r *domain.Repository, now time.Time) {
	t := m.theme
	var unknown []string
	flush := func() {
		if len(unknown) > 0 {
			d.add("", detailBlank)
			for _, l := range m.unknownLines(unknown, d.width) {
				d.add(l, detailUnknown)
			}
			unknown = nil
		}
	}
	// section starts a list with entries after the unknown ones before it.
	section := func(title string) {
		flush()
		d.section(title, t.heading)
	}

	switch {
	case !r.Worktree.Valid || !r.Changes.Valid:
		unknown = append(unknown, "changes")
	case len(r.Changes.Value.Entries) > 0:
		section("changes")
		for _, c := range r.Changes.Value.Entries {
			d.add(m.selectLine(d, m.changeLine(c, d.width), changeKey(c)), detailChange)
		}
		d.omitted[detailChange] = r.Changes.Value.More
	}

	cs := m.commitSections(r)
	// The commit lines of all lists share the column of the short ID.
	idWidth := shortIDWidth(cs.outgoing.commits, cs.incoming.commits, cs.recent.commits)
	addRange := func(l commitList, kind detailKind) {
		title := l.title
		switch {
		case !l.shown:
			return
		case l.unknown:
			unknown = append(unknown, title)
			return
		}
		section(title)
		if l.status != "" {
			d.add(l.status, detailText)
		}
		for _, c := range l.commits {
			m.addCommit(d, now, c, idWidth, kind)
		}
		d.omitted[kind] = l.omitted
		if l.uncounted != "" {
			d.uncounted[kind] = line(seg{"… and more; " + l.uncounted, t.dim})
		}
	}
	addRange(cs.outgoing, detailOutgoing)

	if r.BranchPolicy.Enabled {
		switch bs := m.otherBranchLines(r); {
		case !r.Branches.Valid:
			unknown = append(unknown, "branches")
		case len(bs) > 0:
			section("branches")
			for i, l := range bs {
				d.add(m.selectLine(d, l, "branch:"+r.Branches.Value[i].Name), detailBranch)
			}
		}
	}

	addRange(cs.incoming, detailIncoming)

	rec := cs.recent
	switch {
	case !rec.shown:
		flush()
		return
	case rec.unknown:
		unknown = append(unknown, "recent")
		flush()
		return
	case !rec.none && len(rec.commits) == 0 && rec.err == nil:
		// All recent commits are listed as outgoing.
		flush()
		return
	}
	section("recent")
	kind := detailText
	if rec.none {
		d.text(seg{"no commits yet", t.dim})
	}
	for _, c := range rec.commits {
		m.addCommit(d, now, c, idWidth, kind)
		kind = detailOlderCommit
	}
	if rec.err != nil {
		d.add(line(seg{"older commits unavailable: " + firstLine(rec.err.Error()), t.dim}), kind)
	}
}

// unknownLines renders the titles of unknown lists as "Title ?" parts,
// separated by " · ", on as few lines of width cells as they fit on.
func (m *Model) unknownLines(titles []string, width int) []string {
	t := m.theme
	var out []string
	var cur []seg
	w := 0
	for _, title := range titles {
		title = capitalize(title)
		pw := runewidth.StringWidth(title + " ?")
		if len(cur) > 0 && w+3+pw > width {
			out, cur, w = append(out, line(cur...)), nil, 0
		}
		if len(cur) > 0 {
			cur, w = append(cur, seg{" · ", t.dim}), w+3
		}
		// The title keeps the style of the section titles, so that it reads
		// as one.
		cur, w = append(cur, seg{title, t.heading}, seg{" ?", t.warn}), w+pw
	}
	return append(out, line(cur...))
}

// stashSegs shows the stash entries of the store of r: a count, a known
// zero, or unknown.
func (m *Model) stashSegs(r *domain.Repository) []seg {
	t := m.theme
	switch {
	case !r.Stashes.Valid:
		return []seg{m.label("stash"), {"?", t.warn}}
	case r.Stashes.Value == 0:
		return []seg{m.label("stash"), {"–", t.dim}}
	}
	s := []seg{m.label("stash"), {fmt.Sprintf("%s%d %s", m.icons.stash, r.Stashes.Value,
		plural(r.Stashes.Value, "entry", "entries")), t.warn}}
	if len(m.worktreeSiblings(r)) > 0 {
		s = append(s, seg{"  shared by all worktrees", t.dim})
	}
	return s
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

// addCommit adds the line of a commit with its short ID in a column of
// idWidth cells, highlighted if it has the focus.
func (m *Model) addCommit(d *details, now time.Time, c domain.CommitSummary, idWidth int, kind detailKind) {
	d.add(m.selectLine(d, m.commitLine(now, c, idWidth, d.width), "commit:"+c.ID), kind)
}

// commitList is a list of incoming, outgoing, or unpublished commits of the
// detail panel.
type commitList struct {
	// title names the list: incoming, outgoing, or unpublished.
	title string
	// shown reports whether the panel has the section: not if the
	// configuration turns it off, nor for a range that is known to be empty
	// or does not apply.
	shown bool
	// unknown reports a range that could not be determined.
	unknown bool
	// status replaces the commits while they are read or unavailable.
	status  string
	commits []domain.CommitSummary
	// omitted counts the commits of the range that were not read.
	omitted int
	// uncounted says why the commits beyond those read were not counted;
	// omitted is 1 then, since there is at least one more.
	uncounted string
}

// recentList is the section of recent commits of the detail panel.
type recentList struct {
	// shown reports whether the panel has the section: not if the
	// configuration turns it off.
	shown bool
	// unknown reports that the latest commit could not be determined.
	unknown bool
	// none reports a branch without commits.
	none    bool
	commits []domain.CommitSummary
	// err is the failure to read the older commits.
	err error
}

// commitSections are the commit lists of the detail panel of r, in the
// order of the panel and without rendering it. outgoing holds the
// unpublished commits for a branch without an existing upstream, which has
// no outgoing ones. Recent commits that are listed there are not repeated.
type commitSections struct {
	incoming, outgoing commitList
	recent             recentList
}

func (m *Model) commitSections(r *domain.Repository) commitSections {
	var cs commitSections
	if !r.IsAvailable() || !loaded(r) {
		return cs
	}
	if m.incomingCount() > 0 {
		rng, ok := app.IncomingOf(r)
		switch {
		case !ok:
			cs.incoming = commitList{title: "incoming", shown: true, unknown: true}
		case rng.Behind > 0:
			status, commits := m.incomingStatus(r.ID, rng)
			cs.incoming = commitList{title: "incoming", shown: true, status: status}
			if status == "" {
				cs.incoming.commits, cs.incoming.omitted = commits, max(rng.Behind-len(commits), 0)
			}
		}
	}
	rng, ok := app.OutgoingOf(r)
	head, known := app.UnpublishedOf(r)
	switch {
	case m.outgoingCount() == 0:
	case !ok:
		cs.outgoing = commitList{title: "outgoing", shown: true, unknown: true}
	case rng.Ahead > 0:
		status, commits := m.outgoingStatus(r.ID, rng)
		cs.outgoing = commitList{title: "outgoing", shown: true, status: status}
		if status == "" {
			cs.outgoing.commits, cs.outgoing.omitted = commits, max(rng.Ahead-len(commits), 0)
		}
	case !known:
		cs.outgoing = commitList{title: "unpublished", shown: true, unknown: true}
	case head != "":
		status, e := m.unpublishedStatus(r.ID, head)
		// A list known to be empty is left out, as an outgoing one.
		if status != "" || len(e.commits) > 0 {
			cs.outgoing = commitList{title: "unpublished", shown: true, status: status,
				commits: e.commits, omitted: max(e.total-len(e.commits), 0)}
			if e.countErr != nil {
				cs.outgoing.omitted = 1
				cs.outgoing.uncounted = firstLine(e.countErr.Error())
			}
		}
	}
	outgoing := map[string]bool{}
	for _, c := range cs.outgoing.commits {
		outgoing[c.ID] = true
	}
	switch {
	case m.historyCount() == 0:
	case !r.LastCommit.Valid:
		cs.recent = recentList{shown: true, unknown: true}
	default:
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

// errorLine fits the line l with the first error of r into width cells. If
// it ends with the cause of a failed operation, the cause loses its start,
// so that the words before it and the end stay.
func (m *Model) errorLine(r *domain.Repository, l string, width int) string {
	last := m.lastOp(r.ID)
	if last == nil {
		return l
	}
	cause := causeLine(*last)
	lead, ok := strings.CutSuffix(domain.Printable(l), cause)
	if cause == "" || !ok {
		return l
	}
	return lead + truncateStart(cause, max(width-ansi.StringWidth(lead), 1))
}

// capitalize returns s with its first letter in upper case.
func capitalize(s string) string {
	if s == "" {
		return s
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}
