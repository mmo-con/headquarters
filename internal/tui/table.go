package tui

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/domain"
)

type column struct {
	title string
	// gap is the space before the column.
	gap   int
	width int
	// right aligns a count column; hidden columns take no space.
	right, hidden bool
}

// colSpec bounds a column: min is the hard minimum, pref the width reserved
// even for shorter content (so transient states do not shift the table), and
// cap the maximum, beyond which content is abbreviated even if space is left
// over, so that a single long cell does not widen the table.
// A count column is titled with its symbol, so that its width does not
// depend on a word, and reserves two digits, so that the spacing of the
// columns stays even and a count that reaches 10 does not shift the table.
type colSpec struct {
	title          string
	min, pref, cap int
	symbol         func(icons) string
}

// Column indexes of the repository table.
const (
	colMark = iota
	colHealth
	colName
	colFamily
	colBranch
	colState
	colStaged
	colModified
	colUntracked
	colStashed
	colBranches
	colAhead
	colBehind
	colCommit
)

var colSpecs = []colSpec{
	colMark: {title: "", min: 3, pref: 3, cap: 3}, colHealth: {title: "", min: 1, pref: 1, cap: 6},
	colName:   {title: "Repository", min: 4, pref: 8, cap: 38},
	colFamily: {title: "Family", min: 4, pref: 6, cap: 20}, colBranch: {title: "Branch", min: 6, pref: 10, cap: 20},
	// The State column is as wide as its slots (see stateWidth).
	colState:     {title: "State"},
	colStaged:    {min: 1, pref: 2, cap: 9, symbol: func(ic icons) string { return ic.staged }},
	colModified:  {min: 1, pref: 2, cap: 9, symbol: func(ic icons) string { return ic.modified }},
	colUntracked: {min: 1, pref: 2, cap: 9, symbol: func(ic icons) string { return ic.untracked }},
	colStashed:   {min: 1, pref: 2, cap: 9, symbol: func(ic icons) string { return ic.stash }},
	colBranches:  {min: 1, pref: 2, cap: 9, symbol: func(ic icons) string { return ic.branches }},
	colAhead:     {min: 1, pref: 2, cap: 9, symbol: func(ic icons) string { return ic.ahead }},
	colBehind:    {min: 1, pref: 2, cap: 9, symbol: func(ic icons) string { return ic.behind }},
	colCommit:    {title: "Age", min: 6, pref: 6, cap: 6},
}

// columns sizes the columns of a table of inner width iw to their content.
// natural holds the widest cell of each column. The family column is hidden
// if hideFamily is set: in the tree, whose family rows name it, and with a
// family filter, which gives every row the same family. Space left over
// stays empty at the end of a row; if space is short, columns shrink in
// stages; the State column keeps the width of its slots. spread adds cells
// to the count columns and to the gaps between text columns on a wide
// terminal (see tableSpread).
func columns(iw int, natural []int, ic icons, hideFamily bool, spread int) []column {
	cols := make([]column, len(colSpecs))
	for i, s := range colSpecs {
		title := s.title
		if s.symbol != nil {
			title = s.symbol(ic)
		}
		// A spread widens the count columns and the gaps between text
		// columns; the State column keeps its slots.
		want, gap := max(natural[i], runewidth.StringWidth(title), s.pref), colGap(i)
		if s.symbol != nil {
			// The spread comes on top of the widest count, so that the
			// counts of a row keep even distances.
			want += spread
		} else if gap == textGap {
			gap += spread
		}
		cols[i] = column{title: title, gap: gap, width: min(want, s.cap), right: s.symbol != nil}
	}
	cols[colState].width = stateWidth(ic)
	if hideFamily {
		cols[colFamily] = column{hidden: true}
	}
	free := iw - tableWidth(cols)
	for _, s := range []struct{ col, floor int }{
		{colBranch, 20}, {colName, 18}, {colFamily, 10}, {colBranch, 14}, {colName, 12},
		{colFamily, 6}, {colBranch, 8}, {colName, 8}, {colFamily, 4}, {colBranch, 6},
		{colName, 4},
	} {
		for free < 0 && !cols[s.col].hidden && cols[s.col].width > max(s.floor, colSpecs[s.col].min) {
			cols[s.col].width--
			free++
		}
	}
	return cols
}

// rowCells returns the cells of r without the cursor and mark column. The
// health symbol has its own column at the left edge, so the most important
// state of every row is in one place and all names start in the same column.
// Only the names of repositories with errors or critical states are
// emphasized, so they stand out among rows that merely need attention. The
// names of healthy repositories are dimmed, so that the rows that need
// attention stand out among many healthy ones; an unknown state is not
// healthy and keeps the name plain.
func (m *Model) rowCells(r *domain.Repository, now time.Time) [][]seg {
	age := seg{"", m.theme.dim}
	if r.LastCommit.Valid && r.LastCommit.Value != nil {
		age.text = commitAge(now, r.LastCommit.Value.Time)
	}
	health, _ := m.health(r)
	name := m.theme.plain
	switch m.healthOf(r) {
	case healthError, healthCritical:
		name = m.theme.bold
	case healthOK:
		name = m.theme.dim
	}
	return append([][]seg{
		{health},
		{{r.Name, name}},
		{{string(r.Family), m.theme.dim}},
		m.branchSegs(r, false),
		m.stateSegs(r),
	}, append(m.countSegs(r), []seg{age})...)
}

// repoTable holds the measured repository table. All repositories are
// measured, not only the rows shown, so the widths do not change on
// scrolling or filtering; the cells of repository rows are built only for
// the rows that reposBox shows, since building them for every row on every
// frame made a frame grow with the inventory.
type repoTable struct {
	now time.Time
	// ops holds the queued or running operation of every store (see
	// Model.tableOps).
	ops map[domain.StoreID]storeOp
	// family holds the toggle, name, and count of a family row of the tree
	// without the cursor, and summary its health summary.
	family  [][]seg
	summary [][]seg
	natural []int
	// spread is the spread of the columns (see tableSpread).
	spread int
	// familyWidth is the width of the widest family row with its cursor.
	familyWidth int
}

func (m *Model) measureTable() repoTable {
	t := repoTable{now: m.now(), ops: m.storeOps(), family: make([][]seg, len(m.rows)),
		summary: make([][]seg, len(m.rows)), natural: make([]int, len(colSpecs))}
	m.tableOps = t.ops
	defer func() { m.tableOps = nil }()
	var health map[domain.FamilyID][]healthLevel
	if m.tree {
		health = m.familyHealth()
	}
	for i, row := range m.rows {
		if row.count > 0 {
			// The toggle takes the mark column, so family names start left of
			// the tree guides and stand out from repository names. Expanded
			// families show the health in their rows instead of a summary.
			toggle := m.icons.collapsed
			expanded := m.isExpanded(row.family)
			if expanded {
				toggle = m.icons.expanded
			}
			t.family[i] = []seg{
				{" " + toggle + " ", m.theme.dim}, {string(row.family), m.theme.family},
				{fmt.Sprintf(" (%d)", row.count), m.theme.dim},
			}
			if !expanded {
				t.summary[i] = m.familySummary(health[row.family])
			}
			w := 1 + runewidth.StringWidth(domain.Printable(plain(t.family[i])))
			if len(t.summary[i]) > 0 {
				w += familySummaryGap + runewidth.StringWidth(domain.Printable(plain(t.summary[i])))
			}
			t.familyWidth = max(t.familyWidth, w)
			continue
		}
		// The inventory below measures the other cells of the row, which
		// change only with an inspection, apart from the State and Age
		// columns, whose widths are fixed. The health symbol also changes
		// with the latest operation result and with time, and the tree adds
		// its guides.
		health, _ := m.health(m.repo(row.id))
		w := runewidth.StringWidth(m.treeGuide(i)) + runewidth.StringWidth(health.text)
		t.natural[colHealth] = max(t.natural[colHealth], w)
	}
	// The columns are as wide as the widest cells of all repositories, so
	// that a filter does not move them; the rows shown add the tree guides.
	inventory := m.inventoryNatural(t.now)
	for j := range t.natural {
		t.natural[j] = max(t.natural[j], inventory[j])
	}
	if m.width >= wideLayout {
		t.spread = tableSpread(m.width, inventory, m.icons)
	}
	return t
}

// treeGuide is the tree guide of the repository row i, or "" in the list.
func (m *Model) treeGuide(i int) string {
	switch {
	case !m.tree:
		return ""
	case i+1 == len(m.rows) || m.rows[i+1].count > 0:
		return m.icons.treeLast
	}
	return m.icons.treeItem
}

// widen raises natural to the widths of the cells of a repository row.
func widen(natural []int, cells [][]seg) {
	for j, c := range cells {
		natural[j+colHealth] = max(natural[j+colHealth], runewidth.StringWidth(plain(c)))
	}
}

// inventoryNatural returns the widest cell of each column over all
// repositories, including those that a filter hides, as the list shows
// them, so that the widths and the spread depend on the inventory but not
// on the filter, the tree, or the expanded families. Measuring every repository on every
// frame doubled the time of a frame, so the widths are kept until a new
// inventory or an inspection changes a repository.
func (m *Model) inventoryNatural(now time.Time) []int {
	h := fnv.New64a()
	for i := range m.repos {
		r := &m.repos[i]
		for _, s := range []string{string(r.ID), r.Name, string(r.Family),
			strconv.FormatUint(r.Inspected.Generation, 10), strconv.Itoa(int(r.Availability))} {
			h.Write([]byte(s))
			h.Write([]byte{0})
		}
	}
	fp := h.Sum64()
	if m.inventoryWidths != nil && fp == m.inventoryFingerprint {
		return m.inventoryWidths
	}
	m.inventoryFingerprint = fp
	natural := make([]int, len(colSpecs))
	for i := range m.repos {
		widen(natural, m.rowCells(&m.repos[i], now))
	}
	m.inventoryWidths = natural
	return natural
}

// tableNeed is the width of a repository panel of at most w cells that
// shows the table without space left over, so that the rest goes to the
// detail panel.
func (m *Model) tableNeed(t repoTable, w int) int {
	cols := columns(w-2, t.natural, m.icons, m.hideFamily(), t.spread)
	return max(tableWidth(cols), t.familyWidth) + 2
}

// reposBox renders the repository table in a panel of size w×h. The
// selection is highlighted to the right edge of the table, not of the panel.
func (m *Model) reposBox(t repoTable, w, h int, active bool) []string {
	iw := w - 2
	m.tableOps = t.ops
	defer func() { m.tableOps = nil }()
	cols := columns(iw, t.natural, m.icons, m.hideFamily(), t.spread)
	// The rail beside the focused panel keeps the health symbol and the
	// name, which takes the rest of the width; the panel shows the state of
	// the selected repository.
	rail := m.railShown()
	if rail {
		for j := colName + 1; j < len(cols); j++ {
			cols[j] = column{hidden: true}
		}
		cols[colName].width = max(iw-tableWidth(cols[:colName])-cols[colName].gap, 1)
	}
	tw := min(tableWidth(cols), iw)
	var lines []string
	// bands are the family rows, whose band reaches over the padding of the
	// panel.
	bands := map[int]bool{}
	rows := h - 2 - panelGap(h)
	var header strings.Builder
	for _, c := range cols {
		if c.hidden {
			continue
		}
		header.WriteString(strings.Repeat(" ", c.gap) + align(c.title, c.width, c.right))
	}
	lines = append(lines, m.theme.dim.Render(header.String()))
	if len(m.rows) == 0 {
		lines = append(lines, m.theme.dim.Render(domain.Printable(m.emptyText())))
	}
	for i := m.repoTop; i < len(m.rows) && i < m.repoTop+rows; i++ {
		entry := m.rows[i]
		base := m.theme.plain
		cursor := " "
		if i == m.cursor {
			base = m.theme.selected
			cursor = m.icons.cursor
		}
		if entry.count > 0 {
			// A family row is a band across the panel.
			band := i != m.cursor && m.theme.banded()
			if band {
				base = lipgloss.NewStyle().Background(m.theme.band)
			}
			ss := append([]seg{{cursor, m.theme.accent}}, t.family[i]...)
			if summary := t.summary[i]; len(summary) > 0 && !rail {
				// The summary starts in the State column, like the state of
				// the repositories, unless the family name reaches into it.
				gap := max(stateStart(cols)-runewidth.StringWidth(domain.Printable(plain(ss))), familySummaryGap)
				ss = append(append(ss, seg{strings.Repeat(" ", gap), m.theme.plain}), summary...)
			}
			if i == m.cursor {
				for k := range ss {
					ss[k].style = m.theme.onSelected(ss[k].style)
				}
			}
			w := min(max(tw, runewidth.StringWidth(domain.Printable(plain(ss)))), iw)
			if band {
				w = iw
				bands[len(lines)] = true
			}
			lines = append(lines, renderCell(ss, w, base))
			continue
		}
		mark := seg{" ", m.theme.plain}
		if m.marks[entry.id] {
			mark = seg{m.icons.mark, m.theme.accent}
		}
		r := m.repo(entry.id)
		cells := m.rowCells(r, t.now)
		if guide := m.treeGuide(i); guide != "" {
			cells[0] = append([]seg{{guide, m.theme.dim}}, cells[0]...)
		}
		// The reason of an unavailable entry runs from the State column over
		// the count columns, which such a row leaves empty.
		span := !r.IsAvailable() && !rail
		row := append([][]seg{{{cursor, m.theme.accent}, {" ", m.theme.plain}, mark}}, cells...)
		if i == m.cursor {
			for _, cell := range row {
				for k := range cell {
					cell[k].style = m.theme.onSelected(cell[k].style)
				}
			}
		}
		var b strings.Builder
		for j, c := range cols {
			if c.hidden || span && j > colState && j <= colBehind {
				continue
			}
			if c.gap > 0 {
				b.WriteString(base.Render(strings.Repeat(" ", c.gap)))
			}
			w := c.width
			if span && j == colState {
				w = tableWidth(cols[:colBehind+1]) - stateStart(cols)
			}
			if c.right {
				if pad := w - runewidth.StringWidth(domain.Printable(plain(row[j]))); pad > 0 {
					b.WriteString(base.Render(strings.Repeat(" ", pad)))
					w -= pad
				}
			}
			b.WriteString(renderCell(row[j], w, base))
		}
		lines = append(lines, b.String())
	}

	if rail {
		// The title has room for the position only; J and K step through
		// the repository rows, so it counts those, also in the tree.
		at, n := m.repoPosition()
		head := m.theme.dim.Render(fmt.Sprintf("%d of %d", at, n))
		return m.panel("Repositories", head, lines, w, h, active, func(i int) bool { return bands[i] })
	}
	// The title line names the view, the sort order, the family, the
	// position, the marks, and the text filter. Like the list, sorting by
	// name is evident and not named.
	var info []string
	if m.tree {
		info = append(info, "tree")
	}
	if m.sortKey != app.SortName {
		info = append(info, "by "+m.sortKey.String())
	}
	if m.filter.Family != "" {
		info = append(info, string(m.filter.Family))
	}
	// The tree counts the matching repositories, also in collapsed
	// families, the list the position of the cursor; a filter adds the
	// total.
	matching := len(m.visible)
	switch {
	case m.tree:
		matching = 0
		for _, row := range m.rows {
			matching += row.count
		}
		noun := "repos"
		if matching == 1 {
			noun = "repo"
		}
		info = append(info, fmt.Sprintf("%d %s", matching, noun))
	case len(m.visible) > 0:
		info = append(info, fmt.Sprintf("%d of %d", m.cursor+1, len(m.visible)))
	case len(m.repos) > 0:
		// Without a cursor position, the count shows that the filter
		// hides every repository, as in the tree.
		info = append(info, "0 repos")
	}
	if matching != len(m.repos) {
		info = append(info, fmt.Sprintf("%d total", len(m.repos)))
	}
	head := m.theme.dim.Render(domain.Printable(strings.Join(info, " · ")))
	// The marks are a badge in their color; the footer names the key that
	// clears them.
	if n := len(m.marks); n > 0 {
		b := m.theme.badge(fmt.Sprintf("%s %d marked", m.icons.mark, n), tierSoft, m.theme.accent)
		head += "  " + line(m.theme.rounded(b)...)
	}
	// The text filter is a badge that ends at the right edge of the table,
	// so that it stays in place when the detail panel is hidden, or further
	// right, up to the edge of the panel, where the title line needs the
	// room; beyond that, it is shortened within the badge. Two columns
	// separate it from the information, as the information from the pill;
	// a panel too narrow for the whole pill beside the shortest badge
	// leaves the badge out.
	if text := strings.TrimSpace(m.filter.Text); text != "" {
		sep := "  "
		if head == "" {
			// The panel puts the gap after the pill.
			sep = ""
		}
		pill := ansi.StringWidth(m.pill("Repositories", active))
		used := pill + 2 + ansi.StringWidth(head) + len(sep)
		// The badge has one column of padding on each side.
		text = ansi.Truncate(domain.Printable(text), max(iw-used-len("filter ")-2, 1), "…")
		b := line(m.theme.rounded(m.filterBadge(text))...)
		bw := ansi.StringWidth(b)
		end := min(max(tw, used+bw), iw)
		if room := end - bw - pill - 2 - len(sep); room >= 0 {
			head = fitANSI(head, room) + sep + b
		}
	}
	return m.panel("Repositories", head, lines, w, h, active, func(i int) bool { return bands[i] })
}

// colGap is the space before column j. Columns are separated by three
// spaces, more than the two between the elements of a cell; the health
// symbol and the name are closer to the cursor and mark, which belong to
// them, and the narrow count columns form a block with two spaces between
// them.
func colGap(j int) int {
	switch {
	case j == colMark:
		return 0
	case j == colHealth, j == colName:
		return 1
	case colSpecs[j].symbol != nil:
		return 2
	}
	return textGap
}

// textGap is the gap before a text column, such as Branch or State.
const textGap = 3

// hideFamily reports whether the family column is hidden: in the tree and
// with a family filter.
func (m *Model) hideFamily() bool { return m.tree || m.filter.Family != "" }

// tableWidth is the width of a table row with its column gaps.
func tableWidth(cols []column) int {
	w := 0
	for _, c := range cols {
		if !c.hidden {
			w += c.gap + c.width
		}
	}
	return w
}

// familySummaryGap is the minimum space between a family name and its health
// summary.
const familySummaryGap = 3

// stateStart is the column at which the State column starts in a row.
func stateStart(cols []column) int {
	return tableWidth(cols[:colState]) + cols[colState].gap
}

// align truncates or pads s to w cells, on the left if right is set.
func align(s string, w int, right bool) string {
	s = fitANSI(s, w)
	if right {
		s = strings.TrimRight(s, " ")
		s = strings.Repeat(" ", max(w-ansi.StringWidth(s), 0)) + s
	}
	return s
}

func (m *Model) emptyText() string {
	switch {
	case m.loadingInventory:
		return " " + m.spinnerFrame() + " loading inventory…"
	case len(m.repos) == 0 && m.app.ScanRoot != "":
		return fmt.Sprintf(" no repositories found below %s", m.app.ScanRoot)
	case len(m.repos) == 0 && m.app.Config.File == "":
		return fmt.Sprintf(" no configuration; run headquarters init to create %s", m.app.ConfigPath)
	case len(m.repos) == 0:
		return " the configuration contains no repositories"
	}
	return " no repository matches the current filter (Esc clears text, t chooses family)"
}

func line(ss ...seg) string {
	var b strings.Builder
	for _, s := range ss {
		b.WriteString(s.style.Render(domain.Printable(s.text)))
	}
	return b.String()
}

// maxSpread is the most cells that a spread adds to each gap and count
// column, so that the counts of a row stay together.
const maxSpread = 2

// maxDetailTarget is the most columns that a spread leaves to the detail
// panel; a wider panel would hold mostly empty space.
const maxDetailTarget = 80

// detailTarget is the width that a spread table leaves to the detail panel
// on a terminal of width columns: 35 % of the width, at least the width
// that the panel has beside an unspread table, and at most
// maxDetailTarget.
func detailTarget(width int) int {
	return min(max(width*35/100, min(width*40/100, maxDetailWidth)), maxDetailTarget)
}

// tableSpread returns the spread of a table whose columns have the widest
// cells natural on a terminal of width columns: the largest spread up to
// maxSpread at which the table fits beside a detail panel of its target
// width without abbreviating a cell.
func tableSpread(width int, natural []int, ic icons) int {
	room := width - detailTarget(width)
	for k := maxSpread; k > 0; k-- {
		// The panel of the table adds a cell of padding on each side.
		if tableWidth(columns(1<<20, natural, ic, false, k))+2 <= room {
			return k
		}
	}
	return 0
}
