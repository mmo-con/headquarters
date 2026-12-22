// Package tui implements the Bubble Tea user interface. It consumes the
// application services and never constructs Git commands itself.
package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mattn/go-runewidth"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/clipboard"
	"github.com/mmo-con/headquarters/internal/config"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/jobs"
)

type mode int

const (
	modeNormal mode = iota
	modeFilter
	modeFamily
	modeHelp
	modeError
	modeSort
	modeOperations
	modeUpdatePreview
	modeCleanupPreview
	modeLaunchers
	modeCopy
	modeDetail
)

type repoRow struct {
	id     domain.RepositoryID
	family domain.FamilyID
	count  int // nonzero for a family header
}

// menuTarget is a selected row, a repository or a family, with the item
// that has the focus, if any, and the name of the row for messages.
type menuTarget struct {
	id     domain.RepositoryID
	family domain.FamilyID
	item   string
	name   string
}

// historyEntry holds the recent commits of a repository for the detail
// panel. It stays valid while HEAD points to head and the configured count
// is n.
type historyEntry struct {
	head    string
	n       int
	commits []domain.CommitSummary
	err     error
}

// historyRequest is the read of the recent commits of the selected
// repository.
type historyRequest struct {
	repo domain.RepositoryID
	head string
	n    int
}

// incomingKey identifies the incoming commits of a repository by the
// commits of its range, so a cached list stays valid while they do.
type incomingKey struct {
	repo domain.RepositoryID
	rng  app.IncomingRange
}

// incomingEntry holds up to n incoming commits of a range.
type incomingEntry struct {
	n       int
	commits []domain.CommitSummary
	err     error
}

// incomingRequest is the read of the incoming commits of the selected item.
type incomingRequest struct {
	list incomingKey
	n    int
}

// outgoingKey identifies the outgoing commits of a repository by the
// commits of its range, so a cached list stays valid while they do.
type outgoingKey struct {
	repo domain.RepositoryID
	rng  app.OutgoingRange
}

// outgoingRequest is the read of the outgoing commits of the selected
// repository.
type outgoingRequest struct {
	list outgoingKey
	n    int
}

// unpublishedKey identifies the unpublished commits of a repository by the
// commit they start at. They also depend on the remote-tracking refs, which
// a fetch or a push moves while HEAD stays, so a refresh of the store marks
// the entries stale instead.
type unpublishedKey struct {
	repo domain.RepositoryID
	head string
}

// unpublishedEntry holds up to n unpublished commits and their total.
type unpublishedEntry struct {
	incomingEntry
	total int
	// countErr is why the commits beyond the n read were not counted; total
	// is unknown then.
	countErr error
	// stale marks commits read before their store was refreshed: they stay
	// visible until they are read again.
	stale bool
}

// unpublishedRequest is the read of the unpublished commits of the selected
// repository.
type unpublishedRequest struct {
	list unpublishedKey
	n    int
}

// updatePreview is the update confirmation. It exists while the confirmation
// is open, also behind the quit confirmation, and holds the plan with the
// state the user confirms.
type updatePreview struct {
	targets  []domain.RepositoryID
	ok, skip []app.UpdateCandidate
	// branches lists the pinned branches that are not checked out.
	branches []app.BranchUpdate
	// hidden counts the marked targets hidden from the list.
	hidden int
	// ret is the mode that closing the confirmation returns to.
	ret mode
}

// visit remembers which batch row was opened in the Git client.
type visit struct {
	batch *app.Batch
	row   int
}

// Model is the Bubble Tea model of headquarters.
type Model struct {
	app *app.Application

	repos   []domain.Repository
	index   map[domain.RepositoryID]int
	visible []domain.RepositoryID // shown repositories, independent of the viewport
	rows    []repoRow
	cursor  int
	repoTop int
	marks   map[domain.RepositoryID]bool

	tree bool
	// expanded holds the families expanded or collapsed at runtime; other
	// families follow [ui].expanded_families.
	expanded map[domain.FamilyID]bool
	// filterExpanded holds expansion changes made while a text or quick
	// filter is active. They are discarded when the filter is cleared, so
	// expanded is restored.
	filterExpanded map[domain.FamilyID]bool

	filter app.Filter
	// filterStart is the row under the cursor when the filter prompt was
	// opened. Typing looks for it in every step, because a step on the way,
	// such as the "is" of is:dirty, can hide it or every row.
	filterStart repoRow
	families    []domain.FamilyID
	familyIdx   int
	familyQuery string
	sortKey     app.SortKey

	mode mode
	// overlayIdx is the selected line of the open list overlay or the scroll
	// position of the help.
	overlayIdx int
	// helpPage is the page of the help view that is shown.
	helpPage int
	// opSelected is the batch row selected in the operations view; it stays
	// on its repository when the row moves to another status group.
	opSelected int
	width      int
	height     int

	loadingInventory bool
	// started is the start of the model; the time until the first inventory
	// is inspected is reported once.
	started         time.Time
	startupReported bool
	// routes holds the handler of every batch whose events the model still
	// needs. Events of other batches, such as inspections of an earlier
	// inventory or a superseded history request, are ignored.
	routes map[uint64]route
	// inspections runs the inspection batches of the current inventory.
	inspections *app.Inspections
	warnings    []string
	// reloadErr is the error of the last reload that failed since the
	// inventory was loaded; a later failure replaces it.
	reloadErr  string
	message    string
	messageErr bool

	// ops runs the fetch and update batches.
	ops *app.Operations
	// tableOps holds the queued or running operation of every store while
	// the table is measured or rendered; it is nil otherwise.
	tableOps map[domain.StoreID]storeOp
	// inventoryWidths caches the widest cells of all repositories for the
	// spread of the table, with the fingerprint of the repositories it
	// was measured for (see inventoryNatural).
	inventoryWidths      []int
	inventoryFingerprint uint64

	// clipboard copies text and returns the name of the tool used.
	clipboard func(ctx context.Context, text string) (string, error)
	// clipboardLines is clipboard for text of several lines.
	clipboardLines func(ctx context.Context, text string) (string, error)

	preview *updatePreview
	cleanup *cleanupPreview
	// confirmQuit is the quit confirmation, which covers the mode instead
	// of replacing it: behind it, the mode keeps following the events.
	confirmQuit bool
	visit       *visit

	// menuAt is the selection that the open launcher menu, copy menu, or
	// error view was opened for.
	menuAt menuTarget
	// menuMissing is why placeholders have no value, read when the
	// launcher menu opened or its repository was inspected again, which
	// menuGen names; see openMenu.
	menuMissing map[string]string
	menuGen     uint64

	// history caches recent commits for the detail panel; only the selected
	// repository is ever requested, one at a time.
	history     map[domain.RepositoryID]historyEntry
	historyRead singleRead[historyRequest]
	// incoming caches the incoming commits of the selected repository, the
	// selected confirmation row, or the selected batch row; one at a time.
	incoming        map[incomingKey]incomingEntry
	incomingRead    singleRead[incomingRequest]
	outgoing        map[outgoingKey]incomingEntry
	outgoingRead    singleRead[outgoingRequest]
	unpublished     map[unpublishedKey]unpublishedEntry
	unpublishedRead singleRead[unpublishedRequest]

	// focus is the selected item, such as a commit, a changed file, or a
	// branch, while the detail panel has the focus.
	focus *detailFocus
	// detailsHidden gives the table the place of the detail panel; the
	// focus shows the panel for as long as it lasts (see detailsShown).
	detailsHidden bool
	// commits caches the details of commits for the session; only the
	// focused commit is ever requested, one at a time.
	commits    map[commitKey]commitEntry
	commitRead singleRead[commitKey]
	// diffs caches the diffs of changed files by repository, item, and the
	// generation of the inspection that listed them; only the focused
	// change is ever requested, one at a time. diffSeq numbers the reads,
	// and diffView holds the rendered lines of the diff shown last.
	diffs     map[diffKey]diffEntry
	diffSeq   uint64
	diffView  renderedDiff
	diffWords wordMarksCache
	// rendererOut is the output of the diff renderer for the diff shown last,
	// rendererView its sanitized lines, and rendererRead its request.
	rendererOut  rendererOutput
	rendererView renderedDiff
	rendererRead singleRead[rendererRequest]
	diffRead     singleRead[diffKey]
	// zoom gives the box of the focused item the whole main area. boxTop
	// is the number of lines that the box is scrolled down, zoomed or not.
	zoom   bool
	boxTop int
	// boxFile selects a file of the focused commit, counted from 1 in the
	// list of its files: the box then shows the diff of that file alone.
	// 0 shows the diff of the whole commit.
	boxFile int
	// boxAnchored keeps the box at the list of the files of the commit
	// while a file is selected, see stepFile.
	boxAnchored bool

	fatal error
	now   func() time.Time

	theme theme
	// dark reports whether the terminal background is dark; it selects
	// the variant of a theme family.
	dark     bool
	icons    icons
	frame    int
	spinning bool
	msgSeq   uint64
	msgTimer uint64
	// version is shown in the bottom border of the help view.
	version string
}

// New creates the model.
func New(a *app.Application, version string) *Model {
	// In a CJK locale, go-runewidth counts symbols of ambiguous East Asian
	// width, such as – and ●, as two cells, while x/ansi, which Lip Gloss
	// and the header and footer use, counts one. The table measures with
	// go-runewidth, so its columns would shift against their titles; both
	// count one cell instead.
	runewidth.DefaultCondition.EastAsianWidth = false
	m := &Model{
		app:              a,
		index:            map[domain.RepositoryID]int{},
		marks:            map[domain.RepositoryID]bool{},
		expanded:         map[domain.FamilyID]bool{},
		history:          map[domain.RepositoryID]historyEntry{},
		incoming:         map[incomingKey]incomingEntry{},
		outgoing:         map[outgoingKey]incomingEntry{},
		unpublished:      map[unpublishedKey]unpublishedEntry{},
		commits:          map[commitKey]commitEntry{},
		diffs:            map[diffKey]diffEntry{},
		routes:           map[uint64]route{},
		loadingInventory: true,
		started:          time.Now(),
		width:            100,
		height:           30,
		now:              time.Now,
		dark:             true,
		tree:             a.Config.UI.View == config.ViewTree,
		sortKey:          configuredSort(a.Config.UI),
		detailsHidden:    !a.Config.UI.DetailPanel,
		clipboard:        clipboard.System().Copy,
		clipboardLines:   clipboard.System().CopyLines,
		version:          version,
	}
	m.restyle()
	m.ops = app.NewOperations(a, func(js []jobs.Job) uint64 { return m.submit(js, m.applyBatchEvent) },
		func() time.Time { return m.now() })
	m.inspections = app.NewInspections(a, func(js []jobs.Job) uint64 { return m.submit(js, m.applyInspection) })
	return m
}

// SetDarkBackground sets whether the terminal background is dark, which
// selects the variant of a theme family. The default is dark.
func (m *Model) SetDarkBackground(dark bool) {
	m.dark = dark
	m.restyle()
}

// restyle derives the theme and the symbols from the configuration and the
// terminal background; the caps of the icon set round badges, pills, and
// keycaps.
func (m *Model) restyle() {
	m.icons = iconSet(m.app.Config.UI.Icons)
	m.theme = newTheme(m.app.Config.UI.ThemeFor(m.dark))
	m.theme.capLeft, m.theme.capRight = m.icons.capLeft, m.icons.capRight
}

// configuredSort returns the sort order of [ui].sort; the configuration
// validates the name.
func configuredSort(ui config.UI) app.SortKey {
	k, _ := app.SortKeyNamed(ui.Sort)
	return k
}

// Err returns a fatal error that ended the program, if any.
func (m *Model) Err() error { return m.fatal }

func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.loadInventory(), m.waitEvents(), tick())
}

func tick() tea.Cmd {
	return tea.Tick(30*time.Second, func(time.Time) tea.Msg { return tickMsg{} })
}

// loadInventory builds the inventory of the active configuration. The
// configuration and the client are captured here, in the update loop, so the
// command does not access the Application concurrently.
func (m *Model) loadInventory() tea.Cmd {
	cfg, client := m.app.Config, m.app.Git
	return func() tea.Msg {
		return inventoryMsg{result: app.BuildInventory(context.Background(), cfg, client)}
	}
}

// reload loads the configuration and builds its inventory in the background.
// The update loop activates both together when inventoryMsg arrives.
func (m *Model) reload() tea.Cmd {
	a := m.app
	return func() tea.Msg {
		l, err := a.LoadConfig(context.Background())
		if err != nil {
			return reloadFailedMsg{err: err}
		}
		return inventoryMsg{loaded: l, result: app.BuildInventory(context.Background(), l.Config, l.Git)}
	}
}

// waitEvents is the single forwarder from the scheduler to Bubble Tea. Job
// workers push to an unbounded queue and never block on the user interface.
func (m *Model) waitEvents() tea.Cmd {
	q := m.app.Scheduler.Events
	return func() tea.Msg {
		ev := q.Next()
		if ev == nil {
			return nil
		}
		return eventsMsg{events: ev}
	}
}

func (m *Model) repo(id domain.RepositoryID) *domain.Repository {
	if i, ok := m.index[id]; ok {
		return &m.repos[i]
	}
	return nil
}

func (m *Model) currentRow() repoRow {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return repoRow{}
	}
	return m.rows[m.cursor]
}

func (m *Model) current() *domain.Repository {
	return m.repo(m.currentRow().id)
}

func (m *Model) lastOp(id domain.RepositoryID) *domain.OperationResult {
	if r, ok := m.ops.LastResult(id); ok {
		return &r
	}
	return nil
}

// setMessage and setError show a toast. External text in msg is made
// printable.
func (m *Model) setMessage(msg string) {
	m.message, m.messageErr = domain.Printable(msg), false
	m.msgSeq++
}

func (m *Model) setError(msg string) {
	m.message, m.messageErr = domain.Printable(msg), true
	m.msgSeq++
}

// notify shows a notice of the application services, if it has a text.
func (m *Model) notify(n app.Notice) {
	switch {
	case n.Text == "":
	case n.Error:
		m.setError(n.Text)
	default:
		m.setMessage(n.Text)
	}
}

// busy reports whether a spinner should be animated.
func (m *Model) busy() bool {
	return m.loadingInventory || m.pendingInspect() > 0 || m.ops.Running() || m.cleanupLoading()
}

// pendingInspect returns the number of unfinished inspections.
func (m *Model) pendingInspect() int { return m.inspections.Pending() }

// recompute applies filter and sorting while keeping the cursor on the same
// repository where possible. While the filter is being typed, an inspection
// can bring the first match or hide the one under the cursor; the cursor then
// looks for a match again.
func (m *Model) recompute() {
	m.recomputeAt(m.currentRow())
	if m.mode == modeFilter && m.current() == nil {
		m.recomputeTyped()
	}
}

// recomputeAt applies filter and sorting and moves the cursor to the row
// keep where possible.
func (m *Model) recomputeAt(keep repoRow) {
	if !m.filterActive() {
		m.filterExpanded = nil
	}
	m.filter.Family = ""
	if m.familyIdx > 0 && m.familyIdx <= len(m.families) {
		m.filter.Family = m.families[m.familyIdx-1]
	}
	var list []*domain.Repository
	f := m.rowFilter()
	for i := range m.repos {
		r := &m.repos[i]
		if m.matches(f, r, m.marks[r.ID]) {
			list = append(list, r)
		}
	}
	app.Sort(list, m.sortKey, m.healthOf)
	m.rows = m.rows[:0]
	m.visible = m.visible[:0]
	addRepo := func(r *domain.Repository) {
		m.rows = append(m.rows, repoRow{id: r.ID, family: r.Family})
		m.visible = append(m.visible, r.ID)
	}
	if m.tree {
		groups := make(map[domain.FamilyID][]*domain.Repository)
		for _, r := range list {
			groups[r.Family] = append(groups[r.Family], r)
		}
		for _, family := range m.families {
			group := groups[family]
			if len(group) == 0 {
				continue
			}
			m.rows = append(m.rows, repoRow{family: family, count: len(group)})
			if m.isExpanded(family) {
				for _, r := range group {
					addRepo(r)
				}
			}
		}
	} else {
		for _, r := range list {
			addRepo(r)
		}
	}

	to := m.cursor
	if keep.id != "" || keep.count > 0 {
		fallback := -1
		for i, row := range m.rows {
			if keep.id != "" && row.id == keep.id {
				fallback = i
				break
			}
			if fallback == -1 && row.family == keep.family && (row.count > 0 || (keep.count > 0 && !m.tree)) {
				fallback = i
			}
		}
		if fallback >= 0 {
			to = fallback
		}
	}
	m.moveRepoCursor(to)
}

// recomputeTyped applies the filter being typed. The cursor stays on the
// repository where the prompt was opened if it matches, and otherwise goes
// to the first match. Without a filter that takes effect, it returns to the
// row where the prompt was opened.
func (m *Model) recomputeTyped() {
	start := m.filterStart
	m.recomputeAt(start)
	if strings.TrimSpace(m.effectiveFilter().Text) == "" || (start.id != "" && m.currentRow().id == start.id) {
		return
	}
	if i := slices.IndexFunc(m.rows, func(row repoRow) bool { return row.id != "" }); i >= 0 {
		m.moveRepoCursor(i)
	}
}

func (m *Model) moveRepoCursor(to int) {
	m.cursor = min(max(to, 0), max(len(m.rows)-1, 0))
	m.adjustRepoViewport()
}

// compile compiles f at the time of the model, the time that also decides
// the health and the fetch hints.
func (m *Model) compile(f app.Filter) app.CompiledFilter {
	f.Now = m.now()
	return f.Compile()
}

// rowFilter compiles the filter that selects the rows.
func (m *Model) rowFilter() app.CompiledFilter { return m.compile(m.effectiveFilter()) }

// effectiveFilter returns the filter that selects the rows. While the filter
// is being typed, the token being typed takes part only once it can match, so
// that typing is:dirty does not hide every row at is:d.
func (m *Model) effectiveFilter() app.Filter {
	f := m.filter
	if head, tok := splitFilter(f.Text); m.mode == modeFilter && !m.canMatch(tok) {
		f.Text = head
	}
	return f
}

// canMatch reports whether tok, a token being typed, can match: a state or
// family it names in full, text after branch: or path:, or part of a name.
func (m *Model) canMatch(tok string) bool {
	tok = strings.ToLower(tok)
	kind, value, found := strings.Cut(tok, ":")
	if !found {
		return true
	}
	switch kind + ":" {
	case "is:":
		return slices.Contains(app.StateKeywords, tok)
	case "family:":
		return slices.ContainsFunc(m.families, func(f domain.FamilyID) bool { return strings.EqualFold(string(f), value) })
	case "branch:", "path:":
		return value != ""
	}
	return true
}

// matches reports whether r passes f, taking its latest operation result
// into account.
func (m *Model) matches(f app.CompiledFilter, r *domain.Repository, marked bool) bool {
	last, ok := m.ops.LastResult(r.ID)
	return f.Matches(r, marked, ok && last.Status == domain.StatusFailed)
}

// filterActive reports whether a text or quick filter is set. It opens the
// families with matches in the tree.
func (m *Model) filterActive() bool { return strings.TrimSpace(m.filter.Text) != "" }

// isExpanded reports whether a family is expanded in the tree. While a filter
// is active, families are expanded unless collapsed during the filter.
func (m *Model) isExpanded(f domain.FamilyID) bool {
	if m.filterActive() {
		if v, ok := m.filterExpanded[f]; ok {
			return v
		}
		return true
	}
	if v, ok := m.expanded[f]; ok {
		return v
	}
	return slices.Contains(m.app.Config.UI.ExpandedFamilies, string(f))
}

// setExpanded expands or collapses a family; while a filter is active, only
// until the filter is cleared.
func (m *Model) setExpanded(f domain.FamilyID, v bool) {
	if !m.filterActive() {
		m.expanded[f] = v
		return
	}
	if m.filterExpanded == nil {
		m.filterExpanded = map[domain.FamilyID]bool{}
	}
	m.filterExpanded[f] = v
}

// familyMembers returns the repositories of a family that match the filter,
// also when the family is collapsed.
func (m *Model) familyMembers(f domain.FamilyID) []*domain.Repository {
	var list []*domain.Repository
	filter := m.rowFilter()
	for i := range m.repos {
		r := &m.repos[i]
		if r.Family == f && m.matches(filter, r, m.marks[r.ID]) {
			list = append(list, r)
		}
	}
	return list
}

// familyErrors returns the members of a family that its summary counts as
// errors, in the order of the table.
func (m *Model) familyErrors(f domain.FamilyID) []*domain.Repository {
	list := slices.DeleteFunc(m.familyMembers(f), func(r *domain.Repository) bool { return m.healthOf(r) != healthError })
	app.Sort(list, m.sortKey, m.healthOf)
	return list
}

// toggleFamilyMarks marks the matching repositories of a family, or unmarks
// them if all are marked.
func (m *Model) toggleFamilyMarks(f domain.FamilyID) {
	members := m.familyMembers(f)
	all := true
	for _, r := range members {
		all = all && m.marks[r.ID]
	}
	for _, r := range members {
		if all {
			delete(m.marks, r.ID)
		} else {
			m.marks[r.ID] = true
		}
	}
}

// moveToFamilyRow moves the cursor to the nearest family row in direction
// step (-1 or 1), if there is one.
func (m *Model) moveToFamilyRow(step int) {
	for i := m.cursor + step; i >= 0 && i < len(m.rows); i += step {
		if m.rows[i].count > 0 {
			m.moveRepoCursor(i)
			return
		}
	}
}

func (m *Model) adjustRepoViewport() {
	rows := m.tableRows()
	margin := min(2, (rows-1)/2)
	if m.cursor < m.repoTop+margin {
		m.repoTop = m.cursor - margin
	} else if m.cursor >= m.repoTop+rows-margin {
		m.repoTop = m.cursor - rows + margin + 1
	}
	m.repoTop = min(max(m.repoTop, 0), max(len(m.rows)-rows, 0))
}

func (m *Model) rebuildFamilies() {
	var current domain.FamilyID
	if m.familyIdx > 0 && m.familyIdx <= len(m.families) {
		current = m.families[m.familyIdx-1]
	}
	seen := map[domain.FamilyID]bool{}
	m.families = m.families[:0]
	for _, r := range m.repos {
		if !seen[r.Family] {
			seen[r.Family] = true
			m.families = append(m.families, r.Family)
		}
	}
	slices.Sort(m.families)
	m.familyIdx = 0
	for i, f := range m.families {
		if f == current {
			m.familyIdx = i + 1
		}
	}
	if m.mode == modeFamily {
		m.overlayIdx = min(m.overlayIdx, max(len(m.familyChoices())-1, 0))
	}
}

func (m *Model) familyLabel(i int) string {
	if i == 0 {
		return "All families"
	}
	return string(m.families[i-1])
}

func (m *Model) familyChoices() []int {
	query := strings.ToLower(strings.TrimSpace(m.familyQuery))
	var choices []int
	for i := 0; i <= len(m.families); i++ {
		if strings.Contains(strings.ToLower(m.familyLabel(i)), query) {
			choices = append(choices, i)
		}
	}
	return choices
}

// refresh starts inspection of the given entries and returns the ID of the
// inspection batch, or 0 if nothing is inspected.
func (m *Model) refresh(ids []domain.RepositoryID) uint64 {
	var repos []domain.Repository
	seen := map[domain.RepositoryID]bool{}
	for _, id := range ids {
		if e, ok := m.history[id]; ok && e.err != nil {
			delete(m.history, id)
		}
		if r := m.repo(id); r != nil && !seen[id] {
			seen[id] = true
			repos = append(repos, *r)
		}
	}
	for k, e := range m.incoming {
		if seen[k.repo] && e.err != nil {
			delete(m.incoming, k)
		}
	}
	for k, e := range m.outgoing {
		if seen[k.repo] && e.err != nil {
			delete(m.outgoing, k)
		}
	}
	stores := map[domain.StoreID]bool{}
	for _, r := range repos {
		stores[r.StoreID] = true
	}
	inStores := func(id domain.RepositoryID) bool {
		r := m.repo(id)
		return r != nil && stores[r.StoreID]
	}
	for k, e := range m.unpublished {
		switch {
		case !inStores(k.repo):
		case e.err != nil:
			delete(m.unpublished, k)
		default:
			// The remote-tracking refs, which the store shares, may have
			// moved.
			e.stale = true
			m.unpublished[k] = e
		}
	}
	// A pending read may have read the refs before they moved.
	if p := m.unpublishedRead.pending; p != nil && inStores(p.key.list.repo) {
		m.unpublishedRead.end(m)
	}
	for k, e := range m.commits {
		if !stores[k.store] {
			continue
		}
		if e.err != nil {
			delete(m.commits, k)
			continue
		}
		// The refs at the commit may have moved; the details stay visible
		// until they are read again.
		e.stale = true
		m.commits[k] = e
	}
	// A pending read may have read the refs before they moved.
	if p := m.commitRead.pending; p != nil && stores[p.key.store] {
		m.commitRead.end(m)
	}
	return m.inspections.Start(repos)
}

// route handles an event of a batch started by the model. Repositories
// that a finished operation changed are added to reinspect.
type route func(ev jobs.Event, reinspect map[domain.RepositoryID]bool)

// submit starts js and routes the events of the batch to r.
func (m *Model) submit(js []jobs.Job, r route) uint64 {
	id := m.app.Scheduler.Submit(js)
	m.routes[id] = r
	return id
}

// forget cancels a batch and ignores its further events.
func (m *Model) forget(id uint64) {
	m.app.Scheduler.Cancel(id)
	delete(m.routes, id)
}

// singleRead is the background read of one kind for the detail panel, such
// as the details of the focused commit. Only the selected item is read:
// starting the read of another key cancels the pending one, so moving the
// selection starts at most one process per kind.
type singleRead[K comparable] struct {
	pending *pendingRead[K]
}

// pendingRead is a read that was submitted and has not finished.
type pendingRead[K comparable] struct {
	batch uint64
	key   K
}

// start submits job, whose events go to r, as the read of key, unless that
// read is pending; a pending read of another key is cancelled.
func (s *singleRead[K]) start(m *Model, key K, job jobs.Job, r route) {
	if p := s.pending; p != nil {
		if p.key == key {
			return
		}
		m.forget(p.batch)
	}
	s.pending = &pendingRead[K]{batch: m.submit([]jobs.Job{job}, r), key: key}
}

// finish ends the pending read on its final event and returns its key; it
// reports false for the other events.
func (s *singleRead[K]) finish(m *Model, ev jobs.Event) (K, bool) {
	p := s.pending
	if p == nil || !ev.Result.Status.Final() {
		var none K
		return none, false
	}
	s.pending = nil
	delete(m.routes, ev.BatchID)
	return p.key, true
}

// end cancels the pending read.
func (s *singleRead[K]) end(m *Model) {
	if p := s.pending; p != nil {
		m.forget(p.batch)
		s.pending = nil
	}
}

// applyInspection applies a finished inspection. A failed inspection still
// carries the state it could determine.
func (m *Model) applyInspection(ev jobs.Event, _ map[domain.RepositoryID]bool) {
	if m.inspections.Handle(ev, m.repo, m.now()) {
		delete(m.routes, ev.BatchID)
	}
}

func (m *Model) allIDs() []domain.RepositoryID {
	ids := make([]domain.RepositoryID, len(m.repos))
	for i, r := range m.repos {
		ids[i] = r.ID
	}
	return ids
}

// targets returns the targets of a batch and the number of marked
// repositories hidden from the list. With visible, these are the visible
// repositories regardless of marks; otherwise the marked repositories if any
// are marked, else the repository under the cursor.
func (m *Model) targets(visible bool) (list []domain.Repository, hidden int) {
	if visible {
		for _, id := range m.visible {
			list = append(list, *m.repo(id))
		}
		return list, 0
	}
	if len(m.marks) > 0 {
		vis := map[domain.RepositoryID]bool{}
		for _, id := range m.visible {
			vis[id] = true
		}
		for i := range m.repos {
			if m.marks[m.repos[i].ID] {
				list = append(list, m.repos[i])
				if !vis[m.repos[i].ID] {
					hidden++
				}
			}
		}
		return list, hidden
	}
	if row := m.currentRow(); row.count > 0 {
		for _, r := range m.familyMembers(row.family) {
			list = append(list, *r)
		}
		return list, 0
	}
	if r := m.current(); r != nil {
		list = append(list, *r)
	}
	return list, 0
}

// batchTargets returns the targets of a batch as targets does; without any,
// it shows why.
func (m *Model) batchTargets(visible bool) (list []domain.Repository, hidden int) {
	list, hidden = m.targets(visible)
	if len(list) == 0 {
		m.setMessage(m.noTargetText())
	}
	return list, hidden
}

// noTargetText says why a key finds no repository to act on, with the key
// that helps. While there are rows, only the visible repositories can be
// missing, because their families are collapsed.
func (m *Model) noTargetText() string {
	switch {
	case len(m.rows) > 0:
		return "all families are collapsed; press z to expand them"
	case len(m.repos) > 0:
		return "no repository matches the filter; press Esc to clear it"
	}
	return "no repository selected"
}

// historyCount returns the configured number of recent commits.
func (m *Model) historyCount() int { return m.app.Config.UI.RecentCommits }

// requestHistory reads the recent commits of the selected repository in the
// background unless they are cached for its current HEAD. A request for
// another repository is cancelled, and so is a pending one when the
// selection needs none, so moving through the list starts at most one Git
// process at a time and waits for no other repository (ADR 0102). A count
// of 1 needs no process, because inspection already reads the latest
// commit.
func (m *Model) requestHistory() {
	n := m.historyCount()
	r := m.current()
	if n <= 1 || r == nil || !r.IsAvailable() || !r.Head.Valid || r.Head.Value.Unborn || r.Head.Value.CommitID == "" {
		m.historyRead.end(m)
		return
	}
	head := r.Head.Value.CommitID
	if e, ok := m.history[r.ID]; ok && e.head == head && e.n == n {
		m.historyRead.end(m)
		return
	}
	job := app.HistoryJob(m.app.Git, *r, n, m.app.Config.Git.InspectionTimeout)
	m.historyRead.start(m, historyRequest{repo: r.ID, head: head, n: n}, job, m.applyHistory)
}

// applyHistory stores the result of the pending history request.
func (m *Model) applyHistory(ev jobs.Event, _ map[domain.RepositoryID]bool) {
	p, done := m.historyRead.finish(m, ev)
	if !done {
		return
	}
	payload, ok := ev.Payload.(app.HistoryPayload)
	if !ok || payload.Head != p.head {
		return
	}
	m.history[p.repo] = historyEntry{head: p.head, n: p.n, commits: payload.Commits, err: ev.Result.Error}
}

// recentCommits returns the cached recent commits of r for its current HEAD.
func (m *Model) recentCommits(r *domain.Repository) (historyEntry, bool) {
	e, ok := m.history[r.ID]
	if !ok || !r.Head.Valid || e.head != r.Head.Value.CommitID || e.n != m.historyCount() {
		return historyEntry{}, false
	}
	return e, true
}
