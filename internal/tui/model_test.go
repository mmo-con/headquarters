package tui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/config"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	"github.com/mmo-con/headquarters/internal/inventory"
	"github.com/mmo-con/headquarters/internal/jobs"
	"github.com/mmo-con/headquarters/internal/launcher"
)

func repo(name string, family domain.FamilyID, dirty bool) domain.Repository {
	w := domain.WorktreeState{UntrackedChecked: true}
	if dirty {
		w.Modified = 1
	}
	fetched := time.Now()
	return domain.Repository{
		ID: domain.RepositoryID("/r/" + name), StoreID: domain.StoreID("/r/" + name + "/.git"),
		Name: name, Path: "/r/" + name, Family: family,
		// Unavailable entries are not inspected, which keeps the test free of
		// Git processes.
		Availability: domain.NotARepository,
		Inspected:    domain.InspectionInfo{FinishedAt: time.Now(), Generation: 1},
		Inspection:   domain.Inspection{Worktree: domain.KnownValue(w)},
		// RefreshStoreFetchTimes sets it for every inspected entry.
		LastFetch: domain.KnownValue(&fetched),
	}
}

// testVersion is the version newModel passes to the model.
const testVersion = "v1.2.3-test"

func newModel(t *testing.T) *Model {
	t.Helper()
	a := app.New("/none", config.Default(), git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m.Update(inventoryMsg{result: inventory.Result{Repositories: []domain.Repository{
		repo("api", "Work", true), repo("frontend", "Work", false), repo("dotfiles", "Personal", false),
	}}})
	return m
}

func keys(m *Model, ks ...string) {
	for _, k := range ks {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "left":
			msg = tea.KeyMsg{Type: tea.KeyLeft}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "pgdown":
			msg = tea.KeyMsg{Type: tea.KeyPgDown}
		case "pgup":
			msg = tea.KeyMsg{Type: tea.KeyPgUp}
		case "ctrl+d":
			msg = tea.KeyMsg{Type: tea.KeyCtrlD}
		case "ctrl+u":
			msg = tea.KeyMsg{Type: tea.KeyCtrlU}
		case "backspace":
			msg = tea.KeyMsg{Type: tea.KeyBackspace}
		case "home":
			msg = tea.KeyMsg{Type: tea.KeyHome}
		case "end":
			msg = tea.KeyMsg{Type: tea.KeyEnd}
		case " ":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		m.Update(msg)
	}
}

// inspectionEvent returns a finished inspection of a batch that belongs to
// the current inventory.
func inspectionEvent(m *Model, id domain.RepositoryID, p app.InspectionPayload) eventsMsg {
	const batchID = 999
	m.routes[batchID] = m.applyInspection
	return eventsMsg{events: []jobs.Event{{BatchID: batchID,
		Result: domain.OperationResult{RepositoryID: id, Status: domain.StatusSucceeded}, Payload: p}}}
}

// offline replaces the operations of m with ones whose batches never run:
// their jobs are only listed, and setRow or events deliver their results.
func offline(m *Model) {
	next := uint64(1000)
	m.ops = app.NewOperations(m.app, func([]jobs.Job) uint64 {
		next++
		m.routes[next] = m.applyBatchEvent
		return next
	}, func() time.Time { return m.now() })
}

// fetchBatch starts an offline fetch with one row per repository ID; each
// repository has its own store.
func fetchBatch(t *testing.T, m *Model, ids ...domain.RepositoryID) *app.Batch {
	t.Helper()
	offline(m)
	var targets []domain.Repository
	for _, id := range ids {
		targets = append(targets, domain.Repository{ID: id, StoreID: domain.StoreID(id + "/.git"), Availability: domain.Available})
	}
	if n, ok := m.ops.Fetch(m.repos, targets); !ok {
		t.Fatal(n.Text)
	}
	return m.ops.Batch()
}

// setRow records a result for row i of the current batch without inspecting
// the repository again.
func setRow(m *Model, i int, s domain.OperationStatus, err error) {
	b := m.ops.Batch()
	row := b.Rows[i]
	m.ops.Handle(jobs.Event{BatchID: b.ID, JobID: i, Repositories: []domain.RepositoryID{row.Job.RepositoryID},
		Result: domain.OperationResult{RepositoryID: row.Job.RepositoryID, StoreID: row.Job.StoreID,
			Operation: b.Op, Status: s, Error: err}})
}

// stateText is the state column of r without colors.
func (m *Model) stateText(r *domain.Repository) string { return plain(m.stateSegs(r)) }

// upstreamText is the relation of r to its upstream without colors.
func (m *Model) upstreamText(r *domain.Repository) string {
	s, _, _ := m.relation(r)
	return s.text
}

// fit returns the lines of fitTitled without the marks of the titles.
func (d *details) fit(n int) []string {
	lines, _ := d.fitTitled(n)
	return lines
}

func names(m *Model) string {
	var out []string
	for _, id := range m.visible {
		out = append(out, m.repo(id).Name)
	}
	return strings.Join(out, " ")
}

func TestRepoViewportKeepsContextAndLetsCursorMoveBackUp(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 16}) // seven repository rows
	var repos []domain.Repository
	for i := range 24 {
		repos = append(repos, repo(fmt.Sprintf("repo-%02d", i), "Work", false))
	}
	m.Update(inventoryMsg{result: inventory.Result{Repositories: repos}})

	keys(m, "j", "j", "j", "j", "j")
	if m.current().Name != "repo-05" || m.repoTop != 1 || !strings.Contains(m.View(), "repo-07") {
		t.Fatalf("scroll should keep two rows below the cursor; cursor=%d top=%d", m.cursor, m.repoTop)
	}
	keys(m, "k")
	if m.current().Name != "repo-04" || m.repoTop != 1 {
		t.Fatalf("reversing direction must move the cursor within the view; cursor=%d top=%d", m.cursor, m.repoTop)
	}
	keys(m, "G", "k")
	if m.current().Name != "repo-22" || m.repoTop != 17 || !strings.Contains(m.View(), "repo-23") {
		t.Fatalf("moving up from the last repo must keep the last page in view; cursor=%d top=%d", m.cursor, m.repoTop)
	}
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 16}) // eleven repository rows
	if m.current().Name != "repo-22" || m.repoTop != 13 {
		t.Fatalf("resize must preserve selection and fill the view; cursor=%d top=%d", m.cursor, m.repoTop)
	}
	keys(m, "/", "repo-22", "enter")
	if m.repoTop != 0 || names(m) != "repo-22" || !strings.Contains(m.View(), "repo-22") {
		t.Fatalf("filter must reset the viewport for a short list; top=%d, repos=%q", m.repoTop, names(m))
	}
}

func TestStaleFilterUsesTheClockOfTheModel(t *testing.T) {
	m := newModel(t)
	// Five days before the clock of the model, so the fetch is not stale
	// then, but long before the time the test runs.
	now := time.Date(2020, 1, 10, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	fetched := now.Add(-5 * 24 * time.Hour)
	r := repo("svc", "Work", false)
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "https://example.com/svc.git"}})
	r.LastFetch = domain.KnownValue(&fetched)
	m.Update(inventoryMsg{result: inventory.Result{Repositories: []domain.Repository{r}}})
	if h := m.headerLine(); !strings.Contains(h, " 8 stale 0 ") {
		t.Errorf("the header must count stale fetches at the time of the model, all counters must fit: %q", h)
	}
	keys(m, "8")
	if got := names(m); got != "" {
		t.Errorf("is:stale must match at the time of the model, got %q", got)
	}
}

func TestHeaderKeepsAllCountersOnNarrowerTerminals(t *testing.T) {
	m := newModel(t)
	header := func(width int) string {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
		return ansi.Strip(m.headerLine())
	}
	if h := header(125); !strings.Contains(h, "headquarters") || !strings.Contains(h, "4 diverged 0") || !strings.Contains(h, "8 stale 0") {
		t.Errorf("a wide header shows the name and all counters: %q", h)
	}
	if h := header(110); strings.Contains(h, "headquarters") || !strings.Contains(h, "4 diverged 0") || !strings.Contains(h, "8 stale 0") {
		t.Errorf("the name gives way first: %q", h)
	}
	if h := header(95); !strings.Contains(h, "4 div 0") || !strings.Contains(h, "5 err 0") || !strings.Contains(h, "6 br 0") ||
		!strings.Contains(h, "7 stash 0") || !strings.Contains(h, "8 stale 0") {
		t.Errorf("then the labels are shortened: %q", h)
	}
}

func TestQuickFilterHeaderMarksActiveFilter(t *testing.T) {
	m := newModel(t)
	if view := m.View(); !strings.Contains(view, "headquarters") {
		t.Fatalf("view lacks application name: %q", view)
	}
	if h := m.headerLine(); !strings.Contains(h, "[1 dirty 1]") || !strings.Contains(h, " 2 behind 0 ") || strings.Contains(h, "filter") {
		t.Fatalf("counters with matches are badges, others text, each with its key: %q", h)
	}
	keys(m, "1")
	if h := m.headerLine(); !strings.Contains(h, "[1 dirty 1]") || !strings.Contains(h, " 8 stale 0 ") || strings.Contains(h, "filter") {
		t.Fatalf("an active filter must leave every counter in the header and be named in the panel title: %q", h)
	}
	withColors(t)
	m.theme = newTheme(bandTheme())
	q := m.quickFilters()[0]
	if s := m.counter(q, 1, false); !s.style.GetBold() || s.style.GetReverse() || s.text != " 1 dirty 1 " {
		t.Errorf("a counter with matches is a soft badge: %q %v", s.text, s.style)
	}
	if s := m.counter(q, 1, true); !s.style.GetReverse() && s.style.GetBackground() != m.theme.dirty.GetForeground() {
		t.Errorf("the active quick filter is a solid badge: %v", s.style)
	}
	if s := m.counter(q, 0, false); s.style.GetForeground() != m.theme.dim.GetForeground() || s.text != " 1 dirty 0 " {
		t.Errorf("a counter without matches is dim text: %q %v", s.text, s.style)
	}
	// Without a surface, a solid badge is inverted.
	if s := m.filterBadge("is:dirty"); s.text != " filter is:dirty " || !s.style.GetReverse() || s.style.GetForeground() != m.theme.accent.GetForeground() {
		t.Errorf("the text filter is a solid badge in the accent color: %q %v", s.text, s.style)
	}
	m.theme = newTheme(config.DefaultTheme())
	if s := m.filterBadge("is:dirty"); s.style.GetBackground() != m.theme.accent.GetForeground() {
		t.Errorf("on a surface, the badge has the accent color as background: %v", s.style)
	}
}

// TestPanelTitleShortensALongFilterInsideItsBadge checks that a filter
// wider than the title line is abbreviated within its badge, which stays
// closed, and leaves the position and the total whole.
func TestPanelTitleShortensALongFilterInsideItsBadge(t *testing.T) {
	m := filterModel(t)
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 30})
	typeFilter(m, "is:dirty"+strings.Repeat(" api", 10))
	keys(m, "enter")
	l := ansi.Strip(m.mainArea(22)[0])
	if ansi.StringWidth(l) != 50 || !strings.Contains(l, "1 of 1 · 4 total") || !strings.HasSuffix(l, "…] ") {
		t.Errorf("title line = %q", l)
	}
}

func TestFilterFamilyAndSelection(t *testing.T) {
	m := newModel(t)
	if names(m) != "api dotfiles frontend" {
		t.Fatalf("visible = %q", names(m))
	}
	keys(m, "j", "j") // cursor on frontend
	keys(m, "/", "i", "s", ":", "d", "i", "r", "t", "y", "enter")
	if names(m) != "api" || m.mode != modeNormal {
		t.Fatalf("filter: %q", names(m))
	}
	keys(m, "esc")
	if names(m) != "api dotfiles frontend" {
		t.Fatalf("Esc must clear the filter: %q", names(m))
	}
	keys(m, "t", "pers", "enter")
	if m.filter.Family != "Personal" || names(m) != "dotfiles" {
		t.Fatalf("family: %q %q", m.filter.Family, names(m))
	}
}

// TestUnfinishedTokenDoesNotHideTheRows checks that a state, family,
// branch, or path token being typed filters the rows only once it can
// match, while the tokens before it filter as usual.
func TestUnfinishedTokenDoesNotHideTheRows(t *testing.T) {
	all := "api dotfiles frontend"
	for _, c := range []struct{ typed, want string }{
		{"is:", all}, {"is:d", all}, {"is:dirt", all}, {"is:dirty", "api"},
		{"family:", all}, {"family:wo", all}, {"family:work", "api frontend"},
		{"branch:", all}, {"path:", all},
		{"front is:d", "frontend"},
		// Without a colon, the token is part of a name.
		{"is", ""}, {"fi", "dotfiles"},
	} {
		m := newModel(t)
		keys(m, "/", c.typed)
		if got := names(m); got != c.want {
			t.Errorf("typing %q shows %q, want %q", c.typed, got, c.want)
		}
	}
}

// TestUnfinishedTokenKeepsTheFamiliesOfTheTree checks that the tree keeps
// its family rows while a state token is being typed.
func TestUnfinishedTokenKeepsTheFamiliesOfTheTree(t *testing.T) {
	m := newModel(t)
	keys(m, "v", "/", "is:d")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Personal (1)") || !strings.Contains(v, "Work (2)") {
		t.Errorf("the tree must keep its families:\n%s", v)
	}
}

// TestEnterAppliesAnUnfinishedToken checks that Enter applies the whole
// text, so that a token that cannot match is reported and shows no rows,
// as in headquarters status.
func TestEnterAppliesAnUnfinishedToken(t *testing.T) {
	m := newModel(t)
	keys(m, "/", "is:d", "enter")
	if names(m) != "" || !m.messageErr {
		t.Errorf("Enter must apply is:d: rows %q, message %q", names(m), m.message)
	}
}

func TestFamilyTreeNavigationSortingAndFiltering(t *testing.T) {
	m := newModel(t)
	keys(m, "v")
	view := m.View()
	if names(m) != "" || m.currentRow().family != "Work" ||
		!strings.Contains(view, "▸ Personal (1)") || !strings.Contains(view, "▸ Work (2)") {
		t.Fatal("the tree must start with only collapsed family rows and select the current repo's family")
	}
	keys(m, "g", "enter", "G", "enter")
	if m.current() != nil || names(m) != "dotfiles api frontend" {
		t.Fatal("Enter on a collapsed family must show its repos and keep its header selected")
	}
	keys(m, "enter")
	if names(m) != "dotfiles" || !strings.Contains(m.View(), "▸ Work (2)") {
		t.Fatal("Enter on a family must collapse it and keep the family selected")
	}
	keys(m, "v", "v")
	if m.currentRow().family != "Work" || m.current() != nil || names(m) != "dotfiles" {
		t.Fatal("switching views must retain expansion states and recover the header selection")
	}
	keys(m, "enter", "s", "j", "j", "enter")
	// With no commit data, the sort falls back to name. Give frontend a
	// commit so that latest-commit sorting changes the order within Work.
	m.repo("/r/frontend").LastCommit = domain.KnownValue(&domain.CommitSummary{Time: time.Now()})
	m.recompute()
	if names(m) != "dotfiles frontend api" {
		t.Fatalf("sort must apply within each family: %s", names(m))
	}
	keys(m, "/", "front", "enter")
	if names(m) != "frontend" || strings.Contains(m.View(), "Personal") || !strings.Contains(m.View(), "▾ Work (1)") {
		t.Fatal("the tree must show only families with matches and count matching repositories")
	}
	keys(m, "G")
	if m.current().Name != "frontend" {
		t.Fatal("End must reach the last repository even when a header takes up a row")
	}
}

func TestFamilyTreeBatchScope(t *testing.T) {
	m := newModel(t)
	keys(m, " ", "v", "g", "enter") // mark api, then expand only Personal
	if ts, hidden := m.targets(false); len(ts) != 1 || ts[0].Name != "api" || hidden != 1 {
		t.Fatalf("marked targets must include the collapsed repo: targets=%+v, hidden=%d", ts, hidden)
	}
	if ts, hidden := m.targets(true); len(ts) != 1 || ts[0].Name != "dotfiles" || hidden != 0 {
		t.Fatal("F and U must act on expanded repos only, regardless of marks")
	}
	keys(m, "u")
	if len(m.preview.skip) != 1 || m.preview.skip[0].Repository.Name != "api" || m.preview.hidden != 1 {
		t.Fatal("u must include explicitly marked collapsed repos")
	}
	if !strings.Contains(m.View(), "hidden by filters or collapsed groups") {
		t.Fatal("the update confirmation must explain hidden marks")
	}
	keys(m, "esc", "U")
	if len(m.preview.skip) != 1 || m.preview.skip[0].Repository.Name != "dotfiles" || m.preview.hidden != 0 {
		t.Fatal("U must confirm the expanded repos, regardless of marks")
	}
	keys(m, "esc", "A", "u")
	if m.mode != modeUpdatePreview || len(m.preview.skip) != 1 || m.preview.skip[0].Repository.Name != "dotfiles" {
		t.Fatal("u without marks on a family row must confirm the family's repositories")
	}
	keys(m, "esc", "j", "u")
	if len(m.preview.skip) != 1 || m.preview.skip[0].Repository.Name != "dotfiles" {
		t.Fatal("u without marks must confirm the repository under the cursor")
	}
	keys(m, "esc", "a")
	if len(m.marks) != 1 || !m.marks["/r/dotfiles"] {
		t.Fatal("mark-all must mark only the expanded repos")
	}
}

func TestTreeFilterOpensFamiliesWithMatches(t *testing.T) {
	m := newModel(t)
	keys(m, "v", "/", "api", "enter")
	if names(m) != "api" || !strings.Contains(m.View(), "▾ Work (1)") {
		t.Fatalf("a text filter must open families with matches: %q", names(m))
	}
	keys(m, "esc")
	if names(m) != "" {
		t.Fatalf("clearing the filter must collapse the families again: %q", names(m))
	}
	keys(m, "1")
	if names(m) != "api" {
		t.Fatalf("a quick filter must open families with matches: %q", names(m))
	}
}

// cursorRow names the row under the cursor: the repository, the family with
// a slash, or nothing in an empty table.
func cursorRow(m *Model) string {
	row := m.currentRow()
	if row.count > 0 {
		return string(row.family) + "/"
	}
	if r := m.current(); r != nil {
		return r.Name
	}
	return ""
}

// expandedTree shows the tree with every family expanded: Personal/,
// dotfiles, Work/, api, frontend.
func expandedTree(t *testing.T) *Model {
	t.Helper()
	m := newModel(t)
	keys(m, "v", "z")
	if names(m) != "dotfiles api frontend" {
		t.Fatalf("the families must be expanded: %q", names(m))
	}
	return m
}

func TestTextFilterMovesFromTheFamilyRowToTheMatch(t *testing.T) {
	m := newModel(t)
	keys(m, "v", "G")
	typeFilter(m, "front")
	if got := cursorRow(m); got != "frontend" {
		t.Errorf("typing the filter leaves the cursor on %q, want frontend", got)
	}
	keys(m, "enter", "enter")
	if cursorRow(m) != "frontend" || names(m) != "frontend" {
		t.Errorf("Enter must act on the match, not collapse its family: cursor %q, rows %q", cursorRow(m), names(m))
	}
}

// TestTextFilterKeepsTheCursorOnAMatch types is:dirty character by character:
// on the way, "is" is part of a name and hides every row.
func TestTextFilterKeepsTheCursorOnAMatch(t *testing.T) {
	for name, m := range map[string]*Model{"list": newModel(t), "tree": expandedTree(t)} {
		m.repo("/r/frontend").Worktree = domain.KnownValue(domain.WorktreeState{UntrackedChecked: true, Modified: 1})
		keys(m, "G")
		typeFilter(m, "is:dirty")
		keys(m, "enter")
		if names(m) != "api frontend" || cursorRow(m) != "frontend" {
			t.Errorf("%s: cursor on %q of %q, want frontend", name, cursorRow(m), names(m))
		}
	}
}

func TestTextFilterMovesFromAHiddenRepositoryToTheFirstMatch(t *testing.T) {
	for _, c := range []struct {
		name, matches, want string
		m                   *Model
	}{
		{"list", "api dotfiles", "api", newModel(t)},
		{"tree", "dotfiles api", "dotfiles", expandedTree(t)},
	} {
		keys(c.m, "G") // frontend, which the filter hides
		typeFilter(c.m, "i")
		keys(c.m, "enter")
		if names(c.m) != c.matches || cursorRow(c.m) != c.want {
			t.Errorf("%s: cursor on %q of %q, want %s of %q", c.name, cursorRow(c.m), names(c.m), c.want, c.matches)
		}
	}
}

// TestEnterKeepsTheMatchUnderTheCursor checks that Enter applies the filter
// at the match shown, also if an inspection has put another one first.
func TestEnterKeepsTheMatchUnderTheCursor(t *testing.T) {
	m := newModel(t)
	m.sortKey = app.SortCommitTime
	m.recompute()
	typeFilter(m, "o")
	if names(m) != "dotfiles frontend" || cursorRow(m) != "dotfiles" {
		t.Fatalf("cursor on %q of %q, want dotfiles", cursorRow(m), names(m))
	}
	m.repo("/r/frontend").LastCommit = domain.KnownValue(&domain.CommitSummary{Time: time.Now()})
	m.recompute()
	keys(m, "enter")
	if names(m) != "frontend dotfiles" || cursorRow(m) != "dotfiles" {
		t.Errorf("cursor on %q of %q, want dotfiles", cursorRow(m), names(m))
	}
}

// TestMatchFoundByAnInspectionTakesTheCursor checks that a match that appears
// while the filter is being typed, such as right after the start, gets the
// cursor like one found by typing.
func TestMatchFoundByAnInspectionTakesTheCursor(t *testing.T) {
	m := newModel(t)
	dirty := m.repo("/r/api").Worktree
	m.repo("/r/api").Worktree = m.repo("/r/frontend").Worktree
	keys(m, "v", "G")
	typeFilter(m, "is:dirty")
	if names(m) != "" {
		t.Fatalf("no repository is dirty yet: %q", names(m))
	}
	m.repo("/r/api").Worktree = dirty
	m.recompute()
	if names(m) != "api" || cursorRow(m) != "api" {
		t.Errorf("cursor on %q of %q, want api", cursorRow(m), names(m))
	}
}

func TestUnfinishedTokenKeepsTheCursor(t *testing.T) {
	m := newModel(t)
	keys(m, "v", "G")
	typeFilter(m, "is:d")
	if got := cursorRow(m); got != "Work/" {
		t.Errorf("is:d does not filter yet, but moves the cursor to %q, want Work/", got)
	}
}

func TestErasingTheTextFilterReturnsToItsStart(t *testing.T) {
	for name, erase := range map[string][]string{
		"Esc":       {"esc"},
		"Ctrl+U":    {"ctrl+u"},
		"Backspace": {"backspace", "backspace"},
	} {
		for _, text := range []string{"ap", "xy"} { // one match, no match
			list := newModel(t)
			keys(list, "G")
			tree := newModel(t)
			keys(tree, "v", "G")
			for want, m := range map[string]*Model{"frontend": list, "Work/": tree} {
				typeFilter(m, text)
				keys(m, erase...)
				if got := cursorRow(m); got != want {
					t.Errorf("%s after %q: cursor on %q, want %q", name, text, got, want)
				}
			}
		}
	}
}

func TestClearingAnAppliedTextFilterKeepsTheMatch(t *testing.T) {
	collapsed := newModel(t)
	keys(collapsed, "v")
	for want, m := range map[string]*Model{"frontend": expandedTree(t), "Work/": collapsed} {
		keys(m, "g")
		typeFilter(m, "front")
		keys(m, "enter", "esc")
		if got := cursorRow(m); m.filter.Text != "" || got != want {
			t.Errorf("after Esc, the cursor is on %q, want %q", got, want)
		}
	}
}

// TestQuickFilterKeepsTheFamilyRow checks that a quick filter narrows the
// family under the cursor instead of searching, so that u still acts on all
// its matches.
func TestQuickFilterKeepsTheFamilyRow(t *testing.T) {
	m := newModel(t)
	keys(m, "v", "G", "1")
	if names(m) != "api" || cursorRow(m) != "Work/" {
		t.Errorf("cursor on %q of %q, want Work/", cursorRow(m), names(m))
	}
}

func TestTreeExpansionDuringFilterIsTemporary(t *testing.T) {
	m := newModel(t)
	keys(m, "v", "g", "enter") // expand Personal only
	keys(m, "/", "o", "enter")
	if names(m) != "dotfiles frontend" {
		t.Fatalf("the filter must open all families with matches: %q", names(m))
	}
	keys(m, "g", "enter")
	if names(m) != "frontend" {
		t.Fatalf("Enter during a filter must collapse the family: %q", names(m))
	}
	keys(m, "esc")
	if names(m) != "dotfiles" {
		t.Fatalf("clearing the filter must restore the previous expansion: %q", names(m))
	}
	keys(m, "/", "o", "enter")
	if names(m) != "dotfiles frontend" {
		t.Fatalf("a new filter must start without earlier temporary changes: %q", names(m))
	}
}

func TestTreeExpandAndCollapseKeys(t *testing.T) {
	m := newModel(t)
	keys(m, "v", "g", "l")
	if names(m) != "dotfiles" {
		t.Fatalf("l must expand the family: %q", names(m))
	}
	keys(m, "G", "right")
	if names(m) != "dotfiles api frontend" {
		t.Fatalf("→ must expand the family: %q", names(m))
	}
	keys(m, "G", "k", "k", "h")
	if names(m) != "dotfiles" || m.currentRow().family != "Work" || m.currentRow().count == 0 {
		t.Fatalf("h on a family row must collapse it: %q", names(m))
	}
	keys(m, "g", "left")
	if names(m) != "" {
		t.Fatalf("← must collapse the family: %q", names(m))
	}
}

func TestTreeCollapseFromRepositoryRow(t *testing.T) {
	m := newModel(t)
	keys(m, "v", "g", "enter", "G", "enter", "G") // cursor on frontend
	keys(m, "h")
	if row := m.currentRow(); names(m) != "dotfiles" || row.count == 0 || row.family != "Work" {
		t.Fatalf("h on a repository must collapse its family and select the family row: %q %+v", names(m), row)
	}
	keys(m, "g", "j", "left") // cursor on dotfiles
	if row := m.currentRow(); names(m) != "" || row.count == 0 || row.family != "Personal" {
		t.Fatalf("← on a repository must collapse its family and select the family row: %q %+v", names(m), row)
	}
}

func TestTreeToggleAllFamilies(t *testing.T) {
	m := newModel(t)
	keys(m, "v", "z")
	if names(m) != "dotfiles api frontend" {
		t.Fatalf("z with all families collapsed must expand all: %q", names(m))
	}
	keys(m, "z")
	if names(m) != "" {
		t.Fatalf("z with expanded families must collapse all: %q", names(m))
	}
	keys(m, "g", "enter", "z")
	if names(m) != "" {
		t.Fatalf("z with one expanded family must collapse all: %q", names(m))
	}
}

func TestSpaceOnFamilyRowMarksItsRepositories(t *testing.T) {
	m := newModel(t)
	keys(m, "v", "G", " ")
	if len(m.marks) != 2 || !m.marks["/r/api"] || !m.marks["/r/frontend"] {
		t.Fatalf("Space on a collapsed family must mark its repositories: %v", m.marks)
	}
	keys(m, "G", " ")
	if len(m.marks) != 0 {
		t.Fatalf("Space on a fully marked family must unmark its repositories: %v", m.marks)
	}
	keys(m, "/", "front", "enter", "g", " ")
	if len(m.marks) != 1 || !m.marks["/r/frontend"] {
		t.Fatalf("Space on a family must mark only matching repositories: %v", m.marks)
	}
}

func TestFetchAndUpdateOnFamilyRow(t *testing.T) {
	m := newModel(t)
	keys(m, "v", "G") // collapsed Work row
	if ts, hidden := m.targets(false); len(ts) != 2 || hidden != 0 {
		t.Fatalf("f on a family row must target its repositories: %d targets, %d hidden", len(ts), hidden)
	}
	keys(m, "u")
	if m.mode != modeUpdatePreview || len(m.preview.skip) != 2 || m.preview.hidden != 0 {
		t.Fatal("u on a family row must confirm its repositories without hidden marks")
	}
	keys(m, "esc")
	m.marks["/r/dotfiles"] = true
	if ts, hidden := m.targets(false); len(ts) != 1 || ts[0].Name != "dotfiles" || hidden != 1 {
		t.Fatal("marks must take precedence over the family row")
	}
}

func TestFamilyJumpKeys(t *testing.T) {
	m := newModel(t)
	keys(m, "v", "z", "g", "]") // rows: Personal, dotfiles, Work, api, frontend
	if m.cursor != 2 {
		t.Fatalf("] must move to the next family row: %d", m.cursor)
	}
	keys(m, "]")
	if m.cursor != 2 {
		t.Fatalf("] on the last family must stay: %d", m.cursor)
	}
	keys(m, "G", "[")
	if m.cursor != 2 {
		t.Fatalf("[ on a repository must move to the previous family row: %d", m.cursor)
	}
	keys(m, "[")
	if m.cursor != 0 {
		t.Fatalf("[ must move to the previous family row: %d", m.cursor)
	}
}

func TestTreeKeysDoNothingInList(t *testing.T) {
	m := newModel(t)
	keys(m, "j", "h", "l", "left", "right", "z", "[", "]")
	if m.tree || m.cursor != 1 || names(m) != "api dotfiles frontend" || len(m.marks) != 0 {
		t.Fatalf("tree keys must do nothing in the list: cursor=%d names=%q", m.cursor, names(m))
	}
}

func TestFamilyPickerCombinesWithFiltersAndPreservesMarks(t *testing.T) {
	m := newModel(t)
	keys(m, "a", "1", "t", "wO")
	if m.mode != modeFamily || !strings.Contains(m.View(), "Search: wO") || m.filter.Family != "" {
		t.Fatal("typing in the picker must show the query without applying a family")
	}
	keys(m, "enter")
	if m.mode != modeNormal || m.filter.Family != "Work" || m.filter.Text != "is:dirty" || names(m) != "api" {
		t.Fatalf("pick Work: family=%q, text=%q, repos=%q", m.filter.Family, m.filter.Text, names(m))
	}
	if _, hidden := m.targets(false); len(m.marks) != 3 || hidden != 2 {
		t.Fatalf("picking a family must preserve all marks: marks=%v hidden=%d", m.marks, hidden)
	}
	keys(m, "t", "all", "enter")
	if m.filter.Family != "" || m.filter.Text != "is:dirty" {
		t.Fatalf("choosing All families must keep the text filter: %+v", m.filter)
	}
}

func TestFamilyPickerCancelAndClear(t *testing.T) {
	m := newModel(t)
	keys(m, "t", "pers", "enter", "t", "does not match", "enter")
	if m.mode != modeFamily || !strings.Contains(m.View(), "No matching families") {
		t.Fatal("Enter with no matches must leave the picker open")
	}
	keys(m, "esc")
	if m.mode != modeNormal || m.filter.Family != "Personal" || names(m) != "dotfiles" {
		t.Fatal("Esc must leave the applied family unchanged")
	}
	keys(m, "t")
	if m.familyQuery != "" {
		t.Fatal("a reopened picker must start with an empty query")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	keys(m, "enter")
	if m.mode != modeNormal || m.filter.Family != "" || names(m) != "api dotfiles frontend" {
		t.Fatal("choosing All families must remove the family filter")
	}
}

// TestFamilyPickerBehindQuitKeepsItsSelectionInANewInventory checks that a
// new inventory with fewer families limits the selection of the family
// picker also while the quit confirmation covers it.
func TestFamilyPickerBehindQuitKeepsItsSelectionInANewInventory(t *testing.T) {
	m := newModel(t)
	fetchBatch(t, m, m.repos[0].ID)
	setRow(m, 0, domain.StatusRunning, nil)
	keys(m, "t")
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if !m.confirmQuit {
		t.Fatalf("a running fetch must ask before quitting: mode %v", m.mode)
	}
	m.Update(inventoryMsg{result: inventory.Result{Repositories: []domain.Repository{repo("api", "Work", true)}}})
	keys(m, "esc", "enter")
	if m.mode != modeNormal || m.filter.Family != "Work" {
		t.Errorf("Enter must choose a family of the new inventory: mode %v, family %q", m.mode, m.filter.Family)
	}
}

func TestMarksTargetsAndHiddenCount(t *testing.T) {
	m := newModel(t)
	keys(m, " ", " ") // mark api and dotfiles
	if len(m.marks) != 2 {
		t.Fatalf("marks = %v", m.marks)
	}
	keys(m, "/", "f", "r", "o", "n", "t", "enter")
	targets, hidden := m.targets(false)
	if len(targets) != 2 || hidden != 2 {
		t.Fatalf("targets=%d hidden=%d", len(targets), hidden)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, m.icons.mark+" 2 marked") || strings.Contains(v, "A: clear marks") {
		t.Fatal("repository panel must show the count as a badge, without the key of the footer, even when all marks are hidden")
	}
	keys(m, "u")
	if m.mode != modeUpdatePreview || m.preview.hidden != 2 {
		t.Fatalf("u with marks must open the confirmation: mode=%v hidden=%d", m.mode, m.preview.hidden)
	}
	if !strings.Contains(m.View(), "Includes 2 marked repositories hidden by the filter") {
		t.Fatal("confirmation must mention hidden marks")
	}
	keys(m, "esc", "A")
	if t2, _ := m.targets(false); len(t2) != 1 || len(m.marks) != 0 {
		t.Fatalf("without marks the cursor row is the target: %d", len(t2))
	}
	if strings.Contains(m.View(), "marked") {
		t.Fatal("repository panel must hide the count once marks are cleared")
	}
}

func TestBatchEventsAreApplied(t *testing.T) {
	m := newModel(t)
	r := m.repos[0]
	b := fetchBatch(t, m, r.ID)
	if m.ops.StoreActivity(r.StoreID) != "a fetch" {
		t.Fatal("queued fetch must mark the store busy")
	}
	m.Update(eventsMsg{events: []jobs.Event{{BatchID: b.ID, JobID: 0, Repositories: []domain.RepositoryID{r.ID},
		Result: domain.OperationResult{RepositoryID: r.ID, Operation: domain.OperationFetch, Status: domain.StatusFailed}}}})
	if !b.Done() || m.ops.StoreActivity(r.StoreID) != "" || m.routes[b.ID] != nil {
		t.Fatal("batch must be finished")
	}
	if got := plain(m.fetchSegs(m.now(), m.repo(r.ID))); !strings.Contains(got, "✗ fetch failed") {
		t.Fatalf("fetch line = %q", got)
	}
	m.repo(r.ID).Availability = domain.Available
	if got := m.stateText(m.repo(r.ID)); !strings.HasSuffix(got, "✗") {
		t.Fatalf("state column = %q", got)
	}
	if !m.messageErr {
		t.Fatal("failed batch must be reported as an error")
	}
}

// TestFinishedFetchAppliesToTheFilter checks that a failed fetch moves its
// repository into the is:error filter at once, while the running fetch
// before it leaves the rows as they are.
func TestFinishedFetchAppliesToTheFilter(t *testing.T) {
	m := newModel(t)
	r := m.repos[0]
	b := fetchBatch(t, m, r.ID)
	keys(m, "5")
	event := func(s domain.OperationStatus) {
		m.Update(eventsMsg{events: []jobs.Event{{BatchID: b.ID, JobID: 0, Repositories: []domain.RepositoryID{r.ID},
			Result: domain.OperationResult{RepositoryID: r.ID, Operation: domain.OperationFetch, Status: s}}}})
	}
	event(domain.StatusRunning)
	if got := names(m); got != "" {
		t.Fatalf("a running fetch must not match is:error: %q", got)
	}
	event(domain.StatusFailed)
	if got := names(m); got != r.Name {
		t.Fatalf("a failed fetch must match is:error at once: %q", got)
	}
}

func TestStaleInspectionIsIgnored(t *testing.T) {
	m := newModel(t)
	id := m.repos[0].ID
	m.repo(id).Inspected.Generation = 5
	m.Update(inspectionEvent(m, id, app.InspectionPayload{Generation: 4, Inspection: domain.Inspection{
		Worktree: domain.KnownValue(domain.WorktreeState{Conflicts: 9})}}))
	if m.repo(id).Worktree.Value.Conflicts == 9 {
		t.Fatal("an older generation overwrote newer state")
	}
}

// countText joins the count cells of r with "|".
func countText(m *Model, r *domain.Repository) string {
	var out []string
	for _, c := range m.countSegs(r) {
		out = append(out, plain(c))
	}
	return strings.Join(out, "|")
}

// stateCase is a finding of the State column and the slots it fills with
// the unicode icon set: operation, HEAD and upstream, remote, and fetch.
type stateCase struct {
	name  string
	setup func(t *testing.T, m *Model, r *domain.Repository)
	want  string
}

// slots joins the four State slots of the unicode icon set.
func slots(op, head, remote, fetch string) string {
	return strings.Join([]string{op, head, remote, fetch}, " ")
}

func stateCases() []stateCase {
	fetch := func(s domain.OperationStatus) func(*testing.T, *Model, *domain.Repository) {
		return func(t *testing.T, m *Model, r *domain.Repository) {
			fetchBatch(t, m, r.ID)
			if s != domain.StatusQueued {
				setRow(m, 0, s, nil)
			}
		}
	}
	return []stateCase{
		{"none", func(*testing.T, *Model, *domain.Repository) {}, slots(" ", " ", " ", " ")},
		{"conflicts", func(_ *testing.T, _ *Model, r *domain.Repository) { r.Worktree.Value.Conflicts = 1 }, slots("✘", " ", " ", " ")},
		{"operation", func(_ *testing.T, _ *Model, r *domain.Repository) { r.Operation = domain.KnownValue(domain.Rebasing) }, slots("↻", " ", " ", " ")},
		{"conflicts before operation", func(_ *testing.T, _ *Model, r *domain.Repository) {
			r.Worktree.Value.Conflicts = 1
			r.Operation = domain.KnownValue(domain.Merging)
		}, slots("✘", " ", " ", " ")},
		{"no commits", func(_ *testing.T, _ *Model, r *domain.Repository) {
			r.Head = domain.KnownValue(domain.HeadState{Unborn: true})
		}, slots(" ", "○", " ", " ")},
		{"detached", func(_ *testing.T, _ *Model, r *domain.Repository) {
			r.Head = domain.KnownValue(domain.HeadState{Detached: true, CommitID: "abc1234def"})
		}, slots(" ", "@", " ", " ")},
		{"no upstream", func(_ *testing.T, _ *Model, r *domain.Repository) {
			r.Upstream = domain.KnownValue(domain.UpstreamState{})
		}, slots(" ", "∅", " ", " ")},
		{"upstream gone", func(_ *testing.T, _ *Model, r *domain.Repository) {
			r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main", Gone: true})
		}, slots(" ", "⊘", " ", " ")},
		{"remote mismatch", func(_ *testing.T, _ *Model, r *domain.Repository) {
			r.ExpectedRemote = &domain.ExpectedRemote{URL: "git@a:other.git"}
		}, slots(" ", " ", "≠", " ")},
		{"stale fetch", func(_ *testing.T, m *Model, r *domain.Repository) {
			at := m.now().Add(-8 * 24 * time.Hour)
			r.LastFetch = domain.KnownValue(&at)
		}, slots(" ", " ", " ", "◷")},
		{"never fetched", func(_ *testing.T, _ *Model, r *domain.Repository) { r.LastFetch = domain.KnownValue[*time.Time](nil) }, slots(" ", " ", " ", "◷")},
		{"running fetch", fetch(domain.StatusRunning), slots(" ", " ", " ", "⠋")},
		{"queued fetch", fetch(domain.StatusQueued), slots(" ", " ", " ", "◌")},
		{"failed fetch", fetch(domain.StatusFailed), slots(" ", " ", " ", "✗")},
		{"operation with an unknown worktree", func(_ *testing.T, _ *Model, r *domain.Repository) {
			r.Worktree = domain.Known[domain.WorktreeState]{}
			r.Operation = domain.KnownValue(domain.Rebasing)
		}, slots("↻", " ", " ", " ")},
		{"several findings", func(_ *testing.T, m *Model, r *domain.Repository) {
			r.Operation = domain.KnownValue(domain.Bisecting)
			r.Head = domain.KnownValue(domain.HeadState{Detached: true, CommitID: "abc1234def"})
			r.LastFetch = domain.KnownValue[*time.Time](nil)
		}, slots("↻", "@", " ", "◷")},
	}
}

// stateModel returns a model whose first repository, api, is inspected,
// clean, on main, up to date with its upstream, and fetched recently.
func stateModel(t *testing.T) (*Model, *domain.Repository) {
	t.Helper()
	m := newModel(t)
	r := &m.repos[m.index["/r/api"]]
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main"})
	r.Operation = domain.KnownValue(domain.NoOperation)
	r.Worktree = domain.KnownValue(domain.WorktreeState{UntrackedChecked: true})
	r.Stashes = domain.KnownValue(0)
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@a:api.git"}})
	at := m.now().Add(-time.Hour)
	r.LastFetch = domain.KnownValue(&at)
	return m, r
}

// TestStateSlots checks that every finding of the State column has its
// symbol in its own slot, so that a finding stands in the same place in
// every row.
func TestStateSlots(t *testing.T) {
	for _, c := range stateCases() {
		t.Run(c.name, func(t *testing.T) {
			m, r := stateModel(t)
			c.setup(t, m, r)
			if got := m.stateText(r); got != c.want {
				t.Errorf("state = %q, want %q", got, c.want)
			}
		})
	}
}

// TestStateSymbolsInDetails checks that the detail panel shows every symbol
// of the State column with its text, so that the table explains itself.
func TestStateSymbolsInDetails(t *testing.T) {
	for _, c := range stateCases() {
		t.Run(c.name, func(t *testing.T) {
			m, r := stateModel(t)
			c.setup(t, m, r)
			d := ansi.Strip(strings.Join(m.detailLines(r, 60).fit(100), "\n"))
			for _, s := range strings.Fields(m.stateText(r)) {
				if !strings.Contains(d, s+" ") {
					t.Errorf("the detail panel must show %q with its text:\n%s", s, d)
				}
			}
		})
	}
}

// TestActivityInFetchLine checks that the detail panel shows a running,
// queued, or failed operation in its fetch line, like the fetch slot of
// the table, and that the relation line keeps the relation.
func TestActivityInFetchLine(t *testing.T) {
	m, r := stateModel(t)
	fetchBatch(t, m, r.ID)
	var fetched, relation string
	for _, l := range m.detailLines(r, 60).fit(100) {
		l = ansi.Strip(l)
		switch {
		case strings.Contains(l, "fetched"):
			fetched = l
		case strings.Contains(l, "relation"):
			relation = l
		}
	}
	if !strings.Contains(fetched, "◌ queued") {
		t.Errorf("fetch line = %q, want the queued fetch", fetched)
	}
	if !strings.Contains(relation, "up to date") || strings.Contains(relation, "queued") {
		t.Errorf("relation line = %q, want the relation alone", relation)
	}
}

// TestLegendExplainsStateSymbols checks that the help legend explains
// every symbol that the State column shows alone, in every icon set.
func TestLegendExplainsStateSymbols(t *testing.T) {
	for name, ic := range iconSets {
		keys := map[string]bool{}
		for _, b := range ic.legend() {
			for _, k := range strings.Split(b.Keys, " / ") {
				keys[k] = true
			}
		}
		for _, s := range []string{ic.conflict, ic.operation, ic.noCommits, ic.detached, ic.noUpstream, ic.gone,
			ic.mismatch, ic.queued, ic.failed, ic.stale, ic.spinner[0], "?"} {
			if !keys[s] {
				t.Errorf("%s: the legend does not explain %q", name, s)
			}
		}
	}
}

// TestUnknownStateSlots checks that a slot whose data is unknown shows "?",
// as the count columns do, instead of an empty slot.
func TestUnknownStateSlots(t *testing.T) {
	m, r := stateModel(t)
	r.Worktree = domain.Known[domain.WorktreeState]{}
	if got := m.stateText(r); got != slots("?", " ", " ", " ") {
		t.Errorf("unknown worktree: state = %q", got)
	}
	r.Upstream = domain.Known[domain.UpstreamState]{}
	if got := m.stateText(r); got != slots("?", "?", " ", " ") {
		t.Errorf("unknown worktree and upstream: state = %q", got)
	}
}

// TestStateSlotWidth checks that the State column has a fixed width, the
// slots of the icon set with their gaps, whatever the rows hold.
func TestStateSlotWidth(t *testing.T) {
	for _, c := range []struct {
		set  string
		want int
	}{{"unicode", 7}, {"nerd", 7}, {"ascii", 10}} {
		for _, n := range []int{1, 30} {
			natural := []int{0, 1, 24, 13, 18, n, 1, 1, 1, 1, 1, 2, 1, 6}
			if got := columns(200, natural, iconSet(c.set), false, 0)[colState].width; got != c.want {
				t.Errorf("%s, widest state %d: width %d, want %d", c.set, n, got, c.want)
			}
		}
	}
}

// TestStateSlotSymbolsDiffer checks that in every icon set the symbols of
// one slot differ from each other and from "?", which marks an unknown
// slot.
// confusable lists symbols that many monospaced fonts draw alike.
var confusable = [][]string{{"✗", "✘"}, {"⌀", "∅"}}

func TestSymbolsOfAColumnDoNotLookAlike(t *testing.T) {
	m := newModel(t)
	for name, ic := range iconSets {
		m.icons = ic
		var health []string
		for l := healthError; l <= healthOK; l++ {
			s, _ := m.healthSeg(l, true)
			health = append(health, s.text)
		}
		for _, column := range [][]string{health, {ic.noCommits, ic.detached, ic.noUpstream, ic.gone}} {
			for _, group := range confusable {
				n := 0
				for _, s := range column {
					if slices.Contains(group, s) {
						n++
					}
				}
				if n > 1 {
					t.Errorf("%s: %q uses symbols that look alike: %q", name, column, group)
				}
			}
		}
	}
}

func TestStateSlotSymbolsDiffer(t *testing.T) {
	for name, ic := range iconSets {
		for _, slot := range [][]string{
			{ic.conflict, ic.operation},
			{ic.noCommits, ic.detached, ic.noUpstream, ic.gone},
			{ic.mismatch},
			append([]string{ic.queued, ic.failed, ic.stale}, ic.spinner...),
		} {
			seen := map[string]bool{"?": true}
			for _, s := range slot {
				if seen[s] {
					t.Errorf("%s: %q is used twice in a slot or means unknown", name, s)
				}
				seen[s] = true
			}
		}
	}
}

// TestUnavailableReasonSpansCounts checks that the reason of an unavailable
// entry runs from the State column over the count columns, which such a row
// leaves empty, instead of being abbreviated to the slots.
func TestUnavailableReasonSpansCounts(t *testing.T) {
	m := newModel(t)
	v := ansi.Strip(m.View())
	var header, row string
	for _, l := range strings.Split(v, "\n") {
		switch {
		case strings.Contains(l, "State") && header == "":
			header = l
		case strings.Contains(l, "dotfiles"):
			row = l
		}
	}
	if !strings.Contains(row, "✗ not a repository") {
		t.Errorf("the reason must be whole:\n%s", v)
	}
	state := strings.Index(header, "State")
	// The slots, the gap, and the right-aligned symbol of the first count
	// column, which is two cells wide.
	if got := ansi.StringWidth(header[:strings.Index(header, m.icons.staged)]) - ansi.StringWidth(header[:state]); got != 7+2+1 {
		t.Errorf("the State column reaches %d cells to the first count title, want 10:\n%s", got, header)
	}
}

// TestAmbiguousSymbolsTakeOneCell checks that the table measures symbols of
// ambiguous East Asian width, such as the dash of a known zero, as one cell
// like the terminal, so that the columns after the counts stay in line with
// their titles. A CJK locale does not change that: x/ansi, the one measure
// of the package, does not read it, unlike go-runewidth, which
// TestTextIsMeasuredWithOneLibrary keeps out.
func TestAmbiguousSymbolsTakeOneCell(t *testing.T) {
	m := newModel(t)
	r := &m.repos[m.index[m.current().ID]]
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Operation = domain.KnownValue(domain.NoOperation)
	r.Worktree = domain.KnownValue(domain.WorktreeState{UntrackedChecked: true})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true})
	r.Branches = domain.KnownValue([]domain.BranchState(nil))
	r.Stashes = domain.KnownValue(0)
	r.LastCommit = domain.KnownValue(&domain.CommitSummary{ID: "c1", ShortID: "c1", Time: time.Now()})
	m.recompute()
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	col := func(prefix, s string) int {
		for _, l := range lines {
			if i := strings.Index(l, s); i >= 0 && strings.Contains(l, prefix) {
				return ansi.StringWidth(l[:i])
			}
		}
		t.Fatalf("no line with %q and %q:\n%s", prefix, s, strings.Join(lines, "\n"))
		return 0
	}
	if head, row := col("Repository", "Age"), col("– ", " now"); row+1 != head {
		t.Errorf("the commit age starts at cell %d, its title at %d:\n%s", row+1, head, strings.Join(lines, "\n"))
	}
}

// TestCellWidthIsThatOfTheLibrary checks that the short way of cellWidth for
// printable ASCII counts like x/ansi, also at its limits: a control
// character, an escape sequence, and DEL take no cell.
func TestCellWidthIsThatOfTheLibrary(t *testing.T) {
	for _, s := range []string{"", "abc ~", "a\tb", "a\x7fb", "\x1b[31mab\x1b[0m", "世界", "e\u0301", "\u26a0\ufe0f"} {
		if got, want := cellWidth(s), ansi.StringWidth(s); got != want {
			t.Errorf("cellWidth(%q) = %d, want %d", s, got, want)
		}
	}
}

// TestTableMeasuresANameAsItIsShown checks that the table sizes a column to
// the text that it draws: a tab or a control character in a name takes a
// cell once it is replaced, so a width measured before that would cut the
// name.
func TestTableMeasuresANameAsItIsShown(t *testing.T) {
	m := newModel(t)
	m.Update(inventoryMsg{result: inventory.Result{Repositories: []domain.Repository{repo("a\tname\twith\ttabs\x01", "Work", false)}}})
	v := ansi.Strip(m.View())
	// The row of the table, not the title of the detail panel.
	row := slices.IndexFunc(strings.Split(v, "\n"), func(l string) bool {
		return strings.Contains(l, "a name with tabs\ufffd ") && strings.Contains(l, "not a repository")
	})
	if row < 0 {
		t.Errorf("the row must show the whole name:\n%s", v)
	}
}

func TestStatusTexts(t *testing.T) {
	m := newModel(t)
	r := repo("x", "", false)
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Operation = domain.KnownValue(domain.Merging)
	r.Worktree = domain.KnownValue(domain.WorktreeState{Conflicts: 1, Staged: 2, Modified: 3, Deleted: 1, Untracked: 4, UntrackedChecked: true})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ahead: 1, Behind: 2})
	r.ExpectedRemote = &domain.ExpectedRemote{URL: "git@a:b.git"}
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@a:c.git"}})
	r.Branches = domain.KnownValue([]domain.BranchState{{Name: "wip"}})
	r.Stashes = domain.KnownValue(3)
	if got := m.stateText(&r); got != slots("✘", " ", "≠", " ") {
		t.Errorf("state = %q; divergence is shown by the red counts and the health symbol", got)
	}
	if got := countText(m, &r); got != "2|4|4|3|1|1|2" {
		t.Errorf("counts = %q; modified includes deletions", got)
	}
	if got := m.upstreamText(&r); got != "↑1 ↓2 diverged" {
		t.Errorf("upstream = %q", got)
	}

	r.Operation = domain.KnownValue(domain.NoOperation)
	r.ExpectedRemote, r.Branches = nil, domain.KnownValue([]domain.BranchState(nil))
	r.Worktree = domain.KnownValue(domain.WorktreeState{})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true})
	r.Stashes = domain.KnownValue(0)
	if got := m.stateText(&r) + "#" + countText(m, &r); got != slots(" ", " ", " ", " ")+"#–|–|off|–|–|–|–" {
		t.Errorf("a healthy repository has no state, known zeros are dashes, and unchecked untracked files are off: %q", got)
	}
	r.Upstream = domain.KnownValue(domain.UpstreamState{})
	if got := m.stateText(&r) + "#" + countText(m, &r); got != slots(" ", "∅", " ", " ")+"#–|–|off|–|–||" {
		t.Errorf("without an upstream, ahead and behind do not apply: %q", got)
	}
	r.Worktree = domain.Known[domain.WorktreeState]{}
	r.Upstream = domain.Known[domain.UpstreamState]{}
	r.Stashes = domain.Known[int]{}
	if got := m.stateText(&r) + "#" + countText(m, &r); got != slots("?", "?", " ", " ")+"#?|?|?|?|–|?|?" {
		t.Errorf("unknown state must not be shown as zero: %q", got)
	}
	// With [branches] enabled = false, other branches are not read, so the
	// cell stays empty instead of showing an unknown value in every row; if
	// reading them failed, the count is unknown.
	r.Branches = domain.Known[[]domain.BranchState]{}
	if got := countText(m, &r); got != "?|?|?|?||?|?" {
		t.Errorf("branches that are not read must leave the cell empty: %q", got)
	}
	r.BranchPolicy.Enabled = true
	if got := countText(m, &r); got != "?|?|?|?|?|?|?" {
		t.Errorf("branches that could not be read must be unknown: %q", got)
	}
	r.Availability = domain.Missing
	if got := m.stateText(&r) + "#" + countText(m, &r); got != "✗ missing#||||||" {
		t.Errorf("missing = %q", got)
	}

	m.icons = iconSet("ascii")
	r.Availability = domain.Available
	r.Worktree = domain.KnownValue(domain.WorktreeState{Modified: 1, UntrackedChecked: true})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Gone: true})
	r.Stashes = domain.KnownValue(1)
	if got := m.stateText(&r) + "#" + countText(m, &r); got != "  /       #–|1|–|1|?||" {
		t.Errorf("ascii = %q", got)
	}
}

func TestStashHints(t *testing.T) {
	m := newModel(t)
	for i := range m.repos {
		r := &m.repos[i]
		r.Availability = domain.Available
		r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
		r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true})
		r.Stashes = domain.KnownValue(0)
	}
	api := m.repo("/r/api")
	api.Stashes = domain.KnownValue(2)
	keys(m, "7")
	if m.filter.Text != "is:stashed" || names(m) != "api" {
		t.Fatalf("7 must show the repositories with stash entries: %q", names(m))
	}
	detail := func() string { return strings.Join(m.detailLines(api, 60).fit(100), "\n") }
	if v := detail(); !strings.Contains(v, "stash     ≡2 entries") || strings.Contains(v, "shared") {
		t.Fatalf("detail:\n%s", v)
	}
	m.repo("/r/frontend").StoreID = api.StoreID
	if v := detail(); !strings.Contains(v, "stash     ≡2 entries  shared by all worktrees") {
		t.Fatalf("a store with linked worktrees must say that they share the stash:\n%s", v)
	}
	api.Stashes = domain.Known[int]{}
	if v := detail(); !strings.Contains(v, "stash     ?") || strings.Contains(v, "entries") {
		t.Fatalf("an unknown count must be reported as unknown, not as a number of stash entries:\n%s", v)
	}
	if got := countText(m, api); got != "–|1|–|?||–|–" {
		t.Fatalf("the table must show an unknown count as ?: %q", got)
	}
}

func TestCountsOfOneAreSingular(t *testing.T) {
	m := newModel(t)
	r := repo("svc", "Work", false)
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true})
	r.Worktree = domain.KnownValue(domain.WorktreeState{Conflicts: 1, UntrackedChecked: true})
	r.Stashes = domain.KnownValue(1)
	v := strings.Join(m.detailLines(&r, 60).fit(100), "\n")
	if !strings.Contains(v, "1 conflict]") || !strings.Contains(v, "≡1 entry") {
		t.Errorf("one conflict and one stash entry must be singular:\n%s", v)
	}
	if lines := previewLines(m, 96, 0, nil, updatable("api")); !strings.Contains(lines[0], "Fetch and update 1 repository?") {
		t.Errorf("question = %q", lines[0])
	}
	fetchBatch(t, m, "/r/api")
	if title, _ := m.viewOperations(96, 40); !strings.Contains(title, "1 repository ") {
		t.Errorf("operations title = %q", title)
	}
}

func TestInapplicableValuesStayEmpty(t *testing.T) {
	m := newModel(t)
	missing := repo("gone", "Work", false)
	missing.Availability = domain.Missing
	if got := plain(m.branchSegs(&missing, false)); got != "" {
		t.Errorf("an unavailable entry has no branch, which is not a known zero: %q", got)
	}
	unknown := repo("svc", "Work", false)
	unknown.Availability = domain.Available
	if got := plain(m.branchSegs(&unknown, false)); got != "?" {
		t.Errorf("an unknown HEAD must be ?: %q", got)
	}

	local := updatable("local")
	local.Upstream.Value = domain.UpstreamState{}
	local.Remotes = domain.KnownValue([]domain.Remote{})
	local.LastFetch = domain.KnownValue[*time.Time](nil)
	lines := previewLines(m, 96, 0, nil, missing, local)
	for _, name := range []string{"gone ", "local "} {
		row := slices.DeleteFunc(linesWith(lines, name), func(l string) bool { return !strings.HasPrefix(l, name) })
		if len(row) != 1 || strings.Contains(row[0], "?") || strings.Contains(row[0], "unknown") || strings.Contains(row[0], "never") {
			t.Errorf("row %q must leave the counts and the fetch age empty: %q", name, row)
		}
	}
	if v := strings.Join(m.detailLines(&local, 60).fit(100), "\n"); !strings.Contains(v, "fetched   no remote") {
		t.Errorf("a repository without a remote is never fetched and need not be:\n%s", v)
	}
}

func TestHealthPrefersTheMostImportantState(t *testing.T) {
	m := newModel(t)
	r := repo("x", "", false)
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Operation = domain.KnownValue(domain.NoOperation)
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true})
	check := func(want string, wantHealthy bool) {
		t.Helper()
		if s, healthy := m.health(&r); s.text != want || healthy != wantHealthy {
			t.Errorf("health = %q %v, want %q %v", s.text, healthy, want, wantHealthy)
		}
	}
	check("✓", true)
	r.Stashes = domain.KnownValue(1)
	check("!", false)
	if s, _ := m.health(&r); s.style.GetForeground() != m.theme.warn.GetForeground() {
		t.Error("stash entries are unpublished work and must be highlighted as a warning")
	}
	r.Stashes = domain.KnownValue(0)
	r.Branches = domain.KnownValue([]domain.BranchState{{Name: "wip"}})
	check("!", false)
	r.Upstream.Value.Ahead = 1
	check("↑", false)
	r.Upstream.Value.Behind = 2
	check("▲", false)
	r.Upstream.Value.Ahead = 0
	check("↓", false)
	r.Worktree.Value.Untracked = 1
	check("●", false)
	r.Availability = domain.Missing
	check("✗", false)
}

func TestSelectedRowKeepsSemanticColorsReadable(t *testing.T) {
	m := newModel(t)
	th := m.theme
	if fg := th.onSelected(th.dim).GetForeground(); fg != th.selectedFg {
		t.Errorf("secondary text must use the selected foreground, got %v", fg)
	}
	if fg := th.onSelected(th.bold).GetForeground(); fg != th.selectedFg {
		t.Errorf("unstyled text must use the selected foreground, got %v", fg)
	}
	// A known zero would hardly differ from an empty cell (ADR 0095).
	if fg := th.onSelected(th.faint).GetForeground(); fg != th.selectedFg {
		t.Errorf("a known zero must use the selected foreground, got %v", fg)
	}
	if fg := th.onSelected(th.err).GetForeground(); fg != th.err.GetForeground() {
		t.Errorf("semantic colors must be kept, got %v", fg)
	}
}

func TestFooterHintsFollowContext(t *testing.T) {
	m := newModel(t)
	hints := func() string { return strings.Join(m.normalHints(), " ") }
	if h := hints(); !strings.Contains(h, "Enter lazygit") || !strings.Contains(h, "F fetch shown") || strings.Contains(h, "clear") {
		t.Errorf("default hints = %q", h)
	}
	keys(m, " ", "/", "api", "enter")
	if h := hints(); !strings.Contains(h, "f fetch marked") || !strings.Contains(h, "A clear marks") ||
		!strings.Contains(h, "Esc clear filter") || strings.Contains(h, "fetch shown") {
		t.Errorf("hints with marks and filter = %q", h)
	}
	keys(m, "esc", "A", "v")
	if h := hints(); !strings.HasPrefix(h, "Enter expand") {
		t.Errorf("hints on a family row = %q", h)
	}

	fetchBatch(t, m, "a", "b")
	setRow(m, 0, domain.StatusRunning, nil)
	setRow(m, 1, domain.StatusFailed, nil)
	ops := func() string { return strings.Join(m.operationHints(), " ") }
	if h := ops(); !strings.Contains(h, "c cancel") || strings.Contains(h, "retry") {
		t.Errorf("running batch hints = %q", h)
	}
	setRow(m, 0, domain.StatusSucceeded, nil)
	m.opSelected = 1
	if h := ops(); strings.Contains(h, "cancel") || !strings.Contains(h, "x retry failed") || !strings.Contains(h, "t retry in terminal") {
		t.Errorf("finished batch hints = %q", h)
	}
}

// TestKeysForVisibleRepositoriesNameWhyThereAreNone checks that the keys for
// the visible repositories, with all families collapsed, name the reason
// and the key that expands them, and start nothing.
func TestKeysForVisibleRepositoriesNameWhyThereAreNone(t *testing.T) {
	for _, key := range []string{"F", "U", "D", "a"} {
		m := newModel(t)
		keys(m, "v", key)
		if want := "all families are collapsed; press z to expand them"; m.message != want {
			t.Errorf("%s with all families collapsed: message = %q, want %q", key, m.message, want)
		}
		if m.mode != modeNormal || m.ops.Batch() != nil || len(m.marks) != 0 {
			t.Errorf("%s with all families collapsed must do nothing: mode %v, marks %v", key, m.mode, m.marks)
		}
	}
}

// TestKeysForRepositoriesNameAFilterWithoutMatches checks that the keys for
// repositories name a filter that matches nothing and the key that clears
// it, in the list and in the tree.
func TestKeysForRepositoriesNameAFilterWithoutMatches(t *testing.T) {
	for _, view := range [][]string{nil, {"v"}} {
		for _, key := range []string{"f", "F", "u", "U", "d", "D", "a"} {
			m := newModel(t)
			keys(m, append(view, "/", "nomatch", "enter", key)...)
			if want := "no repository matches the filter; press Esc to clear it"; m.message != want {
				t.Errorf("%v %s without a match: message = %q, want %q", view, key, m.message, want)
			}
			if m.mode != modeNormal || m.ops.Batch() != nil {
				t.Errorf("%v %s without a match must do nothing: mode %v", view, key, m.mode)
			}
		}
	}
}

// TestFooterOffersBatchKeysOnlyWithTargets checks that the footer leaves out
// F and U without a visible repository, and f and u without a row, unless
// repositories are marked.
func TestFooterOffersBatchKeysOnlyWithTargets(t *testing.T) {
	for name, tc := range map[string]struct {
		keys []string
		want string
	}{
		"collapsed families":      {[]string{"v"}, "Enter expand f fetch u update / filter ? keys"},
		"an expanded family":      {[]string{"v", "enter"}, "Enter collapse f fetch F fetch shown u update U update shown / filter ? keys"},
		"no match":                {[]string{"/", "nomatch", "enter"}, "/ filter Esc clear filter ? keys"},
		"no match, marked hidden": {[]string{" ", "/", "nomatch", "enter"}, "f fetch marked u update marked d delete merged A clear marks / filter Esc clear filter ? keys"},
	} {
		m := newModel(t)
		// An unavailable repository is an error, which adds a hint to its
		// family row.
		for i := range m.repos {
			m.repos[i].Availability = domain.Available
		}
		keys(m, tc.keys...)
		if h := strings.Join(m.normalHints(), " "); h != tc.want {
			t.Errorf("%s: hints = %q, want %q", name, h, tc.want)
		}
	}
}

func TestFooterHintsNameTheGitClient(t *testing.T) {
	m := newModel(t)
	// The name comes from the configuration, so the client need not exist.
	m.app.GitClient = launcher.NewGitClient(config.GitClient{Command: []string{"/opt/tools/tig"}}, "")
	if h := strings.Join(m.normalHints(), " "); !strings.Contains(h, "Enter tig") || strings.Contains(h, "lazygit") {
		t.Errorf("main view hints = %q", h)
	}
	fetchBatch(t, m, "a")
	if h := strings.Join(m.operationHints(), " "); !strings.Contains(h, "Enter tig") || strings.Contains(h, "lazygit") {
		t.Errorf("operations view hints = %q", h)
	}
}

func TestFooterOffersErrorsAndCommitsOfTheRow(t *testing.T) {
	m := newModel(t)
	hints := func() string { return strings.Join(m.normalHints(), " ") }
	r := &m.repos[m.index[m.current().ID]]
	r.EntryError = errors.New("not a repository")
	if h := hints(); !strings.Contains(h, "e errors") || strings.Contains(h, "c inspect") {
		t.Errorf("an entry with an error offers e, one without items no c: %q", h)
	}
	r.Availability, r.EntryError = domain.Available, nil
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.LastCommit = domain.KnownValue(&domain.CommitSummary{ID: "c1", ShortID: "c1", Time: time.Now()})
	if h := hints(); strings.Contains(h, "e errors") || !strings.Contains(h, "c inspect") {
		t.Errorf("a repository without an error offers no e, one with listed items c: %q", h)
	}
}

func TestFooterKeepsTheHelpKeyWhenHintsDoNotFit(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m.message = ""
	f := ansi.Strip(m.footerLine())
	if !strings.Contains(f, "[?] keys") || !strings.Contains(f, "[u] update") || strings.Contains(f, "update shown") {
		t.Errorf("hints that do not fit give way in a fixed order, keeping ?: %q", f)
	}
}

// footerMessage is the error message of footerVariants.
const footerMessage = "fetch finished: 0 succeeded, 1 failed (details in the operations view)"

// footerHints returns the footer without the error message of
// footerVariants, which starts with its icon.
func footerHints(m *Model) string {
	f := ansi.Strip(m.footerLine())
	if i := strings.Index(f, m.icons.failed+" "+footerMessage[:5]); i >= 0 {
		return f[:i]
	}
	return f
}

// footerVariants calls check with the footer at widths from minWidth to 200
// columns, with and without an error message and an activity.
func footerVariants(t *testing.T, m *Model, minWidth int, check func(desc string)) {
	t.Helper()
	for w := minWidth; w <= 200; w += 5 {
		for _, toast := range []bool{false, true} {
			for _, busy := range []bool{false, true} {
				m.width, m.message, m.messageErr, m.loadingInventory = w, "", false, busy
				if toast {
					m.setError(footerMessage)
				}
				check(fmt.Sprintf("width %d, toast %v, activity %v", w, toast, busy))
			}
		}
	}
}

// TestFooterAlwaysKeepsTheHelpKey checks that the main view names ? at every
// width that leaves room for it, also beside a message and an activity.
func TestFooterAlwaysKeepsTheHelpKey(t *testing.T) {
	m := newModel(t)
	r := &m.repos[m.index[m.current().ID]]
	r.EntryError = errors.New("not a repository")
	m.filter.Text = "api"
	m.recompute()
	footerVariants(t, m, 40, func(desc string) {
		if f := footerHints(m); !strings.Contains(f, "[?] keys") {
			t.Errorf("%s: footer = %q", desc, f)
		}
	})
}

// TestFooterKeepsTheHelpKeyBesideABatch checks that ? stays beside the
// progress of a batch, which is wider than loading, and the first key of
// marks without a message, which may take their room.
func TestFooterKeepsTheHelpKeyBesideABatch(t *testing.T) {
	m := newModel(t)
	keys(m, " ", "j", " ")
	fetchBatch(t, m, "/r/api", "/r/frontend")
	setRow(m, 0, domain.StatusRunning, nil)
	footerVariants(t, m, 60, func(desc string) {
		f := footerHints(m)
		if !strings.Contains(f, "[?] keys") || m.message == "" && !strings.Contains(f, "[f] fetch marked") {
			t.Errorf("%s: footer = %q", desc, f)
		}
	})
}

// TestFooterMessageKeepsItsRoomBesideMarks checks that a message is
// shortened, not left out, beside the keys of marks and ?.
func TestFooterMessageKeepsItsRoomBesideMarks(t *testing.T) {
	m := newModel(t)
	keys(m, " ", "j", " ")
	m.setError(footerMessage)
	for _, w := range []int{70, 80, 90, 100} {
		m.width = w
		f := ansi.Strip(m.footerLine())
		i := strings.Index(f, m.icons.failed+" fetch f")
		if i < 0 || !strings.Contains(f[:i], "[?] keys") || !strings.Contains(f[:i], "[f] fetch marked") {
			t.Errorf("width %d: footer = %q", w, f)
		}
	}
}

// footerModes sets up each mode of the footer with hints and returns the
// label of its last hint, which leaves the mode.
var footerModes = []struct {
	mode  mode
	setup func(*testing.T, *Model)
	last  string
}{
	{modeNormal, nil, "keys"},
	{modeFamily, nil, "cancel"},
	{modeOperations, func(t *testing.T, m *Model) { fetchBatch(t, m, "a") }, "close"},
	{modeUpdatePreview, nil, "cancel"},
	{modeCleanupPreview, func(_ *testing.T, m *Model) { m.cleanup = &cleanupPreview{} }, "close"},
	{modeNormal, func(_ *testing.T, m *Model) { m.confirmQuit = true }, "keep running"},
	{modeSort, nil, "close"},
	{modeLaunchers, nil, "close"},
	{modeCopy, nil, "close"},
	{modeError, nil, "close"},
	{modeHelp, nil, "close"},
	{modeDetail, nil, "back"},
}

// TestFooterLeavesOutWholeHints checks that no mode cuts a hint off in the
// middle: hints that do not fit are left out whole.
func TestFooterLeavesOutWholeHints(t *testing.T) {
	for _, fm := range footerModes {
		m := newModel(t)
		if fm.setup != nil {
			fm.setup(t, m)
		}
		m.mode = fm.mode
		footerVariants(t, m, 40, func(desc string) {
			// The sort menu names its keys n…h on purpose.
			if f := footerHints(m); strings.Contains(strings.ReplaceAll(f, "n…h", ""), "…") {
				t.Errorf("mode %d, %s: footer = %q", fm.mode, desc, f)
			}
		})
	}
}

// TestFooterKeepsTheWayOutOfADialog checks that the last hint of every mode,
// which closes the dialog or leaves the mode, stays when others give way.
func TestFooterKeepsTheWayOutOfADialog(t *testing.T) {
	for _, fm := range footerModes {
		m := newModel(t)
		if fm.setup != nil {
			fm.setup(t, m)
		}
		m.mode = fm.mode
		footerVariants(t, m, 60, func(desc string) {
			if f := footerHints(m); !strings.Contains(f, " "+fm.last) {
				t.Errorf("mode %d, %s: footer = %q", fm.mode, desc, f)
			}
		})
	}
}

func TestErrorViewOffersTheTerminalFetchOnlyAfterAFailedFetch(t *testing.T) {
	m := newModel(t)
	r := m.current()
	keys(m, "e")
	if f := ansi.Strip(m.footerLine()); strings.Contains(f, "fetch in terminal") {
		t.Errorf("without a failed fetch, t does not apply: %q", f)
	}
	if cmd := m.keyError("t"); cmd != nil || m.mode != modeError {
		t.Error("t must do nothing without a failed fetch")
	}
	fetchBatch(t, m, r.ID)
	setRow(m, 0, domain.StatusFailed, errors.New("passphrase needed"))
	if f := ansi.Strip(m.footerLine()); !strings.Contains(f, "[t] fetch in terminal") {
		t.Errorf("after a failed fetch, t applies: %q", f)
	}
}

// failFetch records a failed fetch of the selected repository with stderr.
func failFetch(t *testing.T, m *Model, stderr string) {
	t.Helper()
	id := m.current().ID
	b := fetchBatch(t, m, id)
	m.ops.Handle(jobs.Event{BatchID: b.ID, JobID: 0, Repositories: []domain.RepositoryID{id},
		Result: domain.OperationResult{RepositoryID: id, Operation: b.Op, Status: domain.StatusFailed,
			Error: &git.CommandError{ExitCode: 128, Stderr: stderr + "\n"}, Stderr: stderr + "\n"}})
}

// longStderr is a line of Git error output that is wider than any dialog
// and ends with the cause.
const longStderr = "fatal: unable to access 'https://git.invalid.example/a/long/path/to/the/repository.git/': " +
	"the remote end hung up while the connection was set up: Could not resolve host: git.invalid.example"

// TestErrorViewWrapsLongLines checks that the error view shows a long line
// of stderr whole, wrapped behind the indent of stderr.
func TestErrorViewWrapsLongLines(t *testing.T) {
	m := newModel(t)
	failFetch(t, m, longStderr)
	keys(m, "e")
	v := ansi.Strip(m.View())
	for _, w := range strings.Fields(longStderr) {
		if !strings.Contains(v, w) {
			t.Errorf("the error view must show %q:\n%s", w, v)
		}
	}
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, "resolve host") && !strings.Contains(l, "│   ") {
			t.Errorf("a wrapped line keeps the indent of stderr: %q", l)
		}
	}
}

// TestErrorViewScrolls checks that an error view longer than the screen
// scrolls with the keys of the help view and starts at the top again.
func TestErrorViewScrolls(t *testing.T) {
	m := newModel(t)
	var lines []string
	for i := 1; i <= 40; i++ {
		lines = append(lines, fmt.Sprintf("stderr line %02d", i))
	}
	failFetch(t, m, strings.Join(lines, "\n"))
	keys(m, "e")
	shows := func(s string) bool { return strings.Contains(ansi.Strip(m.View()), s) }
	if !shows("last fetch") || shows("stderr line 40") {
		t.Fatal("the error view starts at the top")
	}
	keys(m, "j")
	if shows("last fetch") || !shows("stderr line 01") {
		t.Error("j scrolls down one line")
	}
	keys(m, "G")
	if !shows("stderr line 40") || shows("stderr line 01") {
		t.Error("G scrolls to the end")
	}
	keys(m, "k")
	if shows("stderr line 40") {
		t.Error("k scrolls up one line from the end")
	}
	keys(m, "g", "pgdown")
	if shows("last fetch") || !shows("stderr line 30") {
		t.Error("PgDn scrolls down one page")
	}
	keys(m, "pgup")
	if !shows("last fetch") {
		t.Error("PgUp scrolls up one page")
	}
	keys(m, "esc", "e")
	if !shows("last fetch") {
		t.Error("the error view opens at the top again")
	}
}

// TestErrorViewShowsItsPosition checks that the bottom border names the
// lines on screen and the footer the scroll key while the error view does
// not fit.
func TestErrorViewShowsItsPosition(t *testing.T) {
	m := newModel(t)
	failFetch(t, m, "short")
	keys(m, "e")
	if v := ansi.Strip(m.View()); regexp.MustCompile(`lines \d+–\d+ of`).MatchString(v) || strings.Contains(v, "scroll") {
		t.Errorf("an error view that fits shows no position and no scroll key:\n%s", v)
	}
	keys(m, "esc")
	failFetch(t, m, strings.Repeat("stderr line\n", 40))
	keys(m, "e")
	if v := ansi.Strip(m.View()); !regexp.MustCompile(`lines 1–\d+ of 41`).MatchString(v) || !strings.Contains(v, "[j/k] scroll") {
		t.Errorf("the position and the scroll key must show at the top:\n%s", v)
	}
	keys(m, "G")
	if v := ansi.Strip(m.View()); !regexp.MustCompile(`lines \d+–41 of 41`).MatchString(v) {
		t.Errorf("the position must show at the end:\n%s", v)
	}
}

// TestErrorViewScrollsBackAtOnceAfterAResize checks that scrolling back
// moves the view at once after a wider terminal shortened it.
func TestErrorViewScrollsBackAtOnceAfterAResize(t *testing.T) {
	m := newModel(t)
	failFetch(t, m, strings.Repeat(longStderr+"\n", 12))
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	keys(m, "e", "G")
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
	before := regexp.MustCompile(`lines \d+–\d+ of \d+`).FindString(ansi.Strip(m.View()))
	keys(m, "k")
	if after := regexp.MustCompile(`lines \d+–\d+ of \d+`).FindString(ansi.Strip(m.View())); after == before {
		t.Errorf("k must scroll back at once: %q, then %q", before, after)
	}
}

// errorDialog returns the title and all lines of the open error view.
func errorDialog(t *testing.T, m *Model) (title, text string) {
	t.Helper()
	if m.mode != modeError {
		t.Fatalf("mode = %v, want the error view", m.mode)
	}
	_, _, title, lines, _ := m.dialog(m.mainHeight())
	return title, ansi.Strip(strings.Join(lines, "\n"))
}

// familyWithErrors returns a tree with the cursor on the collapsed family
// Work: the fetch of api failed, the inspection of frontend failed, and
// worker is healthy. dotfiles in another family has an error too.
func familyWithErrors(t *testing.T) *Model {
	t.Helper()
	m := newModel(t)
	m.Update(inventoryMsg{result: inventory.Result{Repositories: []domain.Repository{
		repo("api", "Work", false), repo("frontend", "Work", false), repo("worker", "Work", false),
		repo("dotfiles", "Personal", false),
	}}})
	for i := range m.repos {
		if m.repos[i].Name == "api" {
			m.cursor = slices.IndexFunc(m.rows, func(r repoRow) bool { return r.id == m.repos[i].ID })
		}
	}
	failFetch(t, m, "fatal: no route to host")
	for i := range m.repos {
		m.repos[i].Availability = domain.Available
		switch m.repos[i].Name {
		case "frontend":
			m.repos[i].Inspected.Err = errors.New("index is corrupt")
		case "dotfiles":
			m.repos[i].Inspected.Err = errors.New("another family")
		}
	}
	m.tree = true
	m.recompute()
	onFamily(t, m, "Work")
	return m
}

// onFamily moves the cursor to the row of family.
func onFamily(t *testing.T, m *Model, family domain.FamilyID) {
	t.Helper()
	i := slices.IndexFunc(m.rows, func(r repoRow) bool { return r.count > 0 && r.family == family })
	if i < 0 {
		t.Fatalf("no row of family %s", family)
	}
	m.moveRepoCursor(i)
}

func TestErrorViewOfAFamilyListsTheErrorsOfItsRepositories(t *testing.T) {
	m := familyWithErrors(t)
	if m.isExpanded("Work") {
		t.Fatal("the family must be collapsed")
	}
	keys(m, "e")
	title, text := errorDialog(t, m)
	if !strings.HasPrefix(title, "Work ") {
		t.Errorf("title = %q, want the name of the family", title)
	}
	for _, want := range []string{"api", "last fetch: failed", "fatal: no route to host", "frontend", "inspection: index is corrupt"} {
		if !strings.Contains(text, want) {
			t.Errorf("the error view lacks %q:\n%s", want, text)
		}
	}
	for _, not := range []string{"worker", "dotfiles", "another family", "no errors"} {
		if strings.Contains(text, not) {
			t.Errorf("the error view must not show %q:\n%s", not, text)
		}
	}
}

// TestErrorViewOfAFamilyFollowsTheTable checks that an expanded family shows
// the same as a collapsed one, in the order of the table.
func TestErrorViewOfAFamilyFollowsTheTable(t *testing.T) {
	m := familyWithErrors(t)
	keys(m, "e")
	_, collapsed := errorDialog(t, m)
	keys(m, "esc", "enter", "e")
	if _, expanded := errorDialog(t, m); expanded != collapsed {
		t.Errorf("expanded:\n%s\ncollapsed:\n%s", expanded, collapsed)
	}
	keys(m, "esc")
	// The newest commit first puts frontend before api.
	for i := range m.repos {
		if m.repos[i].Name == "frontend" {
			m.repos[i].LastCommit = domain.KnownValue(&domain.CommitSummary{Time: m.now().Add(time.Hour)})
		}
	}
	m.sortKey = app.SortCommitTime
	m.recompute()
	onFamily(t, m, "Work")
	keys(m, "e")
	if _, text := errorDialog(t, m); !strings.Contains(text, "frontend") || strings.Index(text, "frontend") > strings.Index(text, "api") {
		t.Errorf("the repositories must have the order of the table %q:\n%s", names(m), text)
	}
}

func TestErrorViewOfAFamilyRespectsTheFilter(t *testing.T) {
	m := familyWithErrors(t)
	m.filter.Text = "front"
	m.recompute()
	onFamily(t, m, "Work")
	keys(m, "e")
	if _, text := errorDialog(t, m); !strings.Contains(text, "index is corrupt") || strings.Contains(text, "api") {
		t.Errorf("only matching repositories belong to the family row:\n%s", text)
	}
}

func TestErrorViewWithoutErrorsSaysSo(t *testing.T) {
	m := newModel(t)
	for i := range m.repos {
		m.repos[i].Availability = domain.Available
	}
	m.tree = true
	m.recompute()
	onFamily(t, m, "Work")
	keys(m, "e")
	if _, text := errorDialog(t, m); !strings.Contains(text, "no errors") {
		t.Errorf("a family without errors must say so: %q", text)
	}
	keys(m, "esc")
	m.filter.Text = "matches-nothing"
	m.recompute()
	keys(m, "e")
	if _, text := errorDialog(t, m); !strings.Contains(text, "no errors") {
		t.Errorf("an empty table has no errors: %q", text)
	}
}

func TestErrorViewOfAFamilyScrolls(t *testing.T) {
	m := familyWithErrors(t)
	for i := range m.repos {
		if m.repos[i].Name == "frontend" {
			m.repos[i].Inspected.Err = errors.New(strings.Repeat("a line of the error\n", 40) + "the last line")
		}
	}
	keys(m, "e")
	if v := ansi.Strip(m.View()); !regexp.MustCompile(`lines 1–\d+ of \d+`).MatchString(v) || strings.Contains(v, "the last line") {
		t.Errorf("the view must show its position at the top:\n%s", v)
	}
	keys(m, "G")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "the last line") {
		t.Errorf("G must scroll to the end:\n%s", v)
	}
}

func TestErrorViewOfAFamilyOffersNoTerminalFetch(t *testing.T) {
	m := familyWithErrors(t)
	keys(m, "e")
	if f := ansi.Strip(m.footerLine()); strings.Contains(f, "fetch in terminal") {
		t.Errorf("t acts on a single repository: %q", f)
	}
	if cmd := m.keyError("t"); cmd != nil || m.mode != modeError {
		t.Error("t must do nothing for a family")
	}
}

func TestFooterOffersErrorsOfAFamily(t *testing.T) {
	m := familyWithErrors(t)
	if f := ansi.Strip(m.footerLine()); !strings.Contains(f, "[e] errors") {
		t.Errorf("footer of a family with errors = %q", f)
	}
	for i := range m.repos {
		m.repos[i].Inspected.Err = nil
	}
	offline(m)
	if f := ansi.Strip(m.footerLine()); strings.Contains(f, "[e] errors") {
		t.Errorf("footer of a family without errors = %q", f)
	}
}

func TestLauncherMenuNeedsARepository(t *testing.T) {
	const want = "select a repository to launch from"
	m := newModel(t)
	m.app.Launchers = []launcher.Custom{{Name: "Edit", Key: "e", Path: "true"}}
	m.tree = true
	m.recompute()
	onFamily(t, m, "Work")
	keys(m, "o")
	if m.mode != modeNormal || m.message != want {
		t.Errorf("family row: mode = %v, message = %q, want %q", m.mode, m.message, want)
	}
	m.setMessage("")
	m.filter.Text = "matches-nothing"
	m.recompute()
	keys(m, "o")
	if m.mode != modeNormal || m.message != want {
		t.Errorf("empty table: mode = %v, message = %q, want %q", m.mode, m.message, want)
	}
}

// TestErrorViewFromTheFocusedPanel checks that e, which the panel names for
// an error, opens the error view also while the panel has the focus, and
// that closing it returns to where it was opened.
func TestErrorViewFromTheFocusedPanel(t *testing.T) {
	for _, closeKey := range []string{"esc", "q", "e"} {
		m, _ := itemsModel(t)
		failFetch(t, m, "fatal: no route to host")
		keys(m, "c", "j")
		item := focusedKey(m)
		keys(m, "e")
		if _, text := errorDialog(t, m); !strings.Contains(text, "fatal: no route to host") {
			t.Errorf("the error view must show the error of the repository:\n%s", text)
		}
		keys(m, closeKey)
		if m.mode != modeDetail || focusedKey(m) != item {
			t.Errorf("%s: mode %v, focus %q, want the panel on %q", closeKey, m.mode, focusedKey(m), item)
		}
	}

	m, _ := itemsModel(t)
	failFetch(t, m, "fatal: no route to host")
	keys(m, "c", "i", "e")
	errorDialog(t, m)
	keys(m, "esc")
	if m.mode != modeDetail || !m.zoom {
		t.Errorf("from the zoomed box: mode %v, zoom %v, want the zoomed box again", m.mode, m.zoom)
	}

	m, _ = itemsModel(t)
	keys(m, "e")
	errorDialog(t, m)
	keys(m, "esc")
	if m.mode != modeNormal || m.focus != nil {
		t.Errorf("from the table: mode %v, want the table", m.mode)
	}
}

// TestTerminalFetchFromTheFocusedPanelReturnsToIt checks that t in an error
// view opened from the panel hands the terminal over and keeps the panel.
func TestTerminalFetchFromTheFocusedPanelReturnsToIt(t *testing.T) {
	m, r := itemsModel(t)
	r.Availability = domain.Available
	failFetch(t, m, "fatal: passphrase needed")
	keys(m, "c", "j")
	item := focusedKey(m)
	keys(m, "e")
	if cmd := m.keyError("t"); cmd == nil {
		t.Fatalf("t must start the fetch in the terminal; message %q", m.message)
	}
	if m.mode != modeDetail || focusedKey(m) != item {
		t.Errorf("mode %v, focus %q, want the panel on %q", m.mode, focusedKey(m), item)
	}
}

// batchRepos returns the names of the repositories of the current batch.
func batchRepos(m *Model) string {
	var out []string
	if b := m.ops.Batch(); b != nil {
		for _, row := range b.Rows {
			out = append(out, m.repo(row.Job.RepositoryID).Name)
		}
	}
	return strings.Join(out, " ")
}

// markOther marks frontend, which is available, so that a batch on the marks
// would include it.
func markOther(m *Model) domain.RepositoryID {
	other := m.repo("/r/frontend")
	other.Availability = domain.Available
	m.marks[other.ID] = true
	return other.ID
}

// inPanel reports whether the focused panel is active on item.
func inPanel(m *Model, item string) bool { return m.mode == modeDetail && focusedKey(m) == item }

func TestFetchInTheFocusedPanelFetchesTheRepositoryShown(t *testing.T) {
	m, r := itemsModel(t)
	offline(m)
	other := markOther(m)
	keys(m, "c", "j")
	item := focusedKey(m)
	keys(m, "f")
	if got := batchRepos(m); got != r.Name {
		t.Errorf("f fetched %q, want only %s", got, r.Name)
	}
	if !m.marks[other] {
		t.Error("the marks must be kept")
	}
	if !inPanel(m, item) {
		t.Errorf("mode %v, focus %q, want the panel on %q", m.mode, focusedKey(m), item)
	}
}

func TestUpdateInTheFocusedPanelUpdatesTheRepositoryShown(t *testing.T) {
	m, r := focusModel(t)
	offline(m)
	other := markOther(m)
	keys(m, "c", "j")
	item := focusedKey(m)
	keys(m, "u")
	if m.mode != modeUpdatePreview || !slices.Equal(m.preview.targets, []domain.RepositoryID{r.ID}) {
		t.Fatalf("mode %v, want the confirmation for %s alone", m.mode, r.Name)
	}
	keys(m, "esc")
	if !inPanel(m, item) || !m.marks[other] {
		t.Errorf("Esc: mode %v, focus %q, marks %v, want the panel on %q and the marks", m.mode, focusedKey(m), m.marks, item)
	}
	keys(m, "u", "enter")
	if m.mode != modeOperations || batchRepos(m) != r.Name {
		t.Fatalf("Enter: mode %v, batch %q, want the operations view for %s", m.mode, batchRepos(m), r.Name)
	}
	keys(m, "esc")
	if !inPanel(m, item) {
		t.Errorf("closing the operations view: mode %v, focus %q, want the panel on %q", m.mode, focusedKey(m), item)
	}
}

func TestCleanupInTheFocusedPanelReadsTheRepositoryShown(t *testing.T) {
	m, r := itemsModel(t)
	markOther(m)
	keys(m, "c", "j")
	item := focusedKey(m)
	keys(m, "d")
	if m.mode != modeCleanupPreview || len(m.cleanup.read) != 1 || m.cleanup.read[0].ID != r.ID {
		t.Fatalf("mode %v, want the preview for %s alone", m.mode, r.Name)
	}
	keys(m, "esc")
	if !inPanel(m, item) {
		t.Errorf("mode %v, focus %q, want the panel on %q", m.mode, focusedKey(m), item)
	}
}

func TestOperationsViewFromTheFocusedPanel(t *testing.T) {
	m, r := itemsModel(t)
	keys(m, "c", "j")
	item := focusedKey(m)
	keys(m, "b")
	if !inPanel(m, item) || m.message != "no operations yet" {
		t.Errorf("without operations: mode %v, message %q", m.mode, m.message)
	}
	fetchBatch(t, m, r.ID)
	keys(m, "b")
	if m.mode != modeOperations {
		t.Fatalf("b must open the operations view: mode %v", m.mode)
	}
	keys(m, "esc")
	if !inPanel(m, item) {
		t.Errorf("mode %v, focus %q, want the panel on %q", m.mode, focusedKey(m), item)
	}
}

func TestBatchKeysInTheZoomedBox(t *testing.T) {
	for key, want := range map[string]mode{"u": modeUpdatePreview, "d": modeCleanupPreview, "b": modeOperations} {
		m, r := focusModel(t)
		offline(m)
		fetchBatch(t, m, r.ID)
		keys(m, "c", "i", key)
		if m.mode != want {
			t.Fatalf("%s in the zoomed box: mode %v, want %v", key, m.mode, want)
		}
		keys(m, "esc")
		if m.mode != modeDetail || !m.zoom {
			t.Errorf("%s: mode %v, zoom %v, want the zoomed box again", key, m.mode, m.zoom)
		}
	}
	m, r := focusModel(t)
	offline(m)
	keys(m, "c", "i", "f")
	if batchRepos(m) != r.Name || m.mode != modeDetail || !m.zoom {
		t.Errorf("f in the zoomed box: batch %q, mode %v, zoom %v", batchRepos(m), m.mode, m.zoom)
	}
}

// TestKeysOfTheCollectionStayInTheTable checks that the keys that act on the
// collection or its rows do nothing in the focused panel.
func TestKeysOfTheCollectionStayInTheTable(t *testing.T) {
	for _, key := range []string{"F", "U", "D", " ", "a", "A", "/"} {
		m, _ := itemsModel(t)
		offline(m)
		other := markOther(m)
		keys(m, "c")
		item := focusedKey(m)
		keys(m, key)
		if !inPanel(m, item) || m.ops.Batch() != nil || len(m.marks) != 1 || !m.marks[other] || m.filter.Text != "" {
			t.Errorf("%q: mode %v, batch %q, marks %v, filter %q, want no change", key, m.mode, batchRepos(m), m.marks, m.filter.Text)
		}
	}
}

// TestDialogOfThePanelReturnsToTheTableWithoutFocus checks that a dialog
// opened in the panel returns to the table if the focus left meanwhile, such
// as when the items of the repository are gone.
func TestDialogOfThePanelReturnsToTheTableWithoutFocus(t *testing.T) {
	for key, want := range map[string]mode{"u": modeUpdatePreview, "d": modeCleanupPreview, "b": modeOperations, "e": modeError} {
		m, r := focusModel(t)
		offline(m)
		fetchBatch(t, m, r.ID)
		keys(m, "c", key)
		if m.mode != want {
			t.Fatalf("%s: mode %v, want %v", key, m.mode, want)
		}
		m.leaveFocus()
		keys(m, "esc")
		if m.mode != modeNormal || m.focus != nil {
			t.Errorf("%s: mode %v after the focus left, want the table", key, m.mode)
		}
	}
}

// panelCleanup replaces the preview that d opened in the panel with one whose
// branch of r is read and deletable.
func panelCleanup(m *Model, r *domain.Repository) {
	m.cleanup = &cleanupPreview{read: []domain.Repository{*r}, done: []bool{true},
		plans: [][]app.CleanupCandidate{{{Repository: *r, Branch: "old", CommitID: "c1", Merge: app.MergedByAncestry, Default: "origin/main"}}}}
}

func TestConfirmedCleanupInTheFocusedPanelReturnsToIt(t *testing.T) {
	m, r := focusModel(t)
	offline(m)
	keys(m, "c", "j")
	item := focusedKey(m)
	keys(m, "d")
	panelCleanup(m, r)
	keys(m, "enter")
	if m.mode != modeOperations || batchRepos(m) != r.Name {
		t.Fatalf("Enter: mode %v, batch %q, want the operations view for %s", m.mode, batchRepos(m), r.Name)
	}
	keys(m, "esc")
	if !inPanel(m, item) {
		t.Errorf("mode %v, focus %q, want the panel on %q", m.mode, focusedKey(m), item)
	}
}

// TestNewInventoryKeepsTheQuitConfirmationOfThePanel checks that the quit
// dialog, opened over a cleanup preview of the panel that a new inventory
// closes, returns to a mode that fits the focus.
func TestNewInventoryKeepsTheQuitConfirmationOfThePanel(t *testing.T) {
	m, r := focusModel(t)
	keys(m, "c", "d")
	panelCleanup(m, r)
	m.mode, m.confirmQuit = modeCleanupPreview, true
	m.Update(inventoryMsg{result: inventory.Result{Repositories: slices.Clone(m.repos)}})
	if !m.confirmQuit || m.cleanup != nil {
		t.Fatalf("mode %v, cleanup %v, want the quit dialog without the preview", m.mode, m.cleanup)
	}
	keys(m, "esc")
	if m.confirmQuit {
		t.Fatal("Esc must close the quit dialog")
	}
	if (m.focus != nil) != (m.mode == modeDetail) || (m.mode != modeDetail && m.mode != modeNormal) {
		t.Errorf("after Esc: mode %v with focus %v", m.mode, m.focus != nil)
	}
}

func TestCleanupInTheFocusedPanelWaitsForTheInventory(t *testing.T) {
	m, _ := itemsModel(t)
	keys(m, "c")
	m.loadingInventory = true
	keys(m, "d")
	if m.mode != modeDetail || m.message != "the inventory is still loading" {
		t.Errorf("mode %v, message %q", m.mode, m.message)
	}
}

// TestFooterOfThePanelOffersFetchAndUpdate checks that the footer of the
// panel offers f and u where they fit, and that they give way before the
// other hints.
func TestFooterOfThePanelOffersFetchAndUpdate(t *testing.T) {
	m, _ := itemsModel(t)
	keys(m, "c")
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
	if f := footerHints(m); !strings.Contains(f, "[f] fetch") || !strings.Contains(f, "[u] update") {
		t.Errorf("a wide footer must offer f and u: %q", f)
	}
	footerVariants(t, m, 60, func(desc string) {
		f := footerHints(m)
		if !strings.Contains(f, "[f] fetch") && !strings.Contains(f, "[u] update") {
			return
		}
		for _, h := range []string{"[j/k] move", "[[/]] section", "[J/K] repository", "[y] copy", "[Esc] back"} {
			if !strings.Contains(f, h) {
				t.Errorf("%s: f or u is shown while %s gave way: %q", desc, h, f)
			}
		}
	})
}

// mergeCommit returns testCommit with two parents.
func mergeCommit(c byte, subject string) domain.CommitSummary {
	m := testCommit(c, subject)
	m.Parents = 2
	return m
}

// viewLineWith returns the line of the view that contains s, or "".
func viewLineWith(m *Model, s string) string {
	for _, l := range strings.Split(ansi.Strip(m.View()), "\n") {
		if strings.Contains(l, s) {
			return l
		}
	}
	return ""
}

// TestCommitListsMarkMerges checks that the recent, incoming, and outgoing
// commits, and the incoming commits of the update confirmation, start with
// a symbol that tells a merge from an ordinary commit.
func TestCommitListsMarkMerges(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 50})
	commitLists(m, []domain.CommitSummary{mergeCommit('1', "incoming merge"), testCommit('2', "incoming plain")},
		[]domain.CommitSummary{mergeCommit('3', "outgoing merge")},
		[]domain.CommitSummary{mergeCommit('3', "outgoing merge"), testCommit('4', "recent plain"), mergeCommit('5', "recent merge")})
	for _, subject := range []string{"incoming merge", "outgoing merge", "recent merge"} {
		if l := viewLineWith(m, subject); !regexp.MustCompile(`◆ \S+  ` + subject).MatchString(l) {
			t.Errorf("the line of %q must mark the merge: %q", subject, l)
		}
	}
	for id, subject := range map[string]string{"2222222": "incoming plain", "4444444": "recent plain"} {
		if l := viewLineWith(m, subject); !strings.Contains(l, "○ "+id+"  "+subject) {
			t.Errorf("the line of %q must have the symbol of a commit: %q", subject, l)
		}
	}
	offline(m)
	keys(m, "u")
	if l := viewLineWith(m, "incoming merge"); !strings.Contains(l, "◆ 1111111  incoming merge") {
		t.Errorf("the update confirmation must mark the merge: %q", l)
	}
}

// TestBranchBoxMarksAMerge checks that the latest commit of a focused
// branch is marked when it is a merge.
func TestBranchBoxMarksAMerge(t *testing.T) {
	m, r := itemsModel(t)
	r.Branches.Value[0].Parents, r.Branches.Value[0].Subject = 2, "merge into wip"
	focusBranch(t, m)
	if l := viewLineWith(m, "merge into wip"); !strings.Contains(l, "◆ 9999999  merge into wip") {
		t.Errorf("the box of the branch must mark its merge: %q", l)
	}
}

// TestCommitListsAlignTheirSubjects checks that the subjects of all commit
// lists of the panel start in one column, also when Git abbreviated one ID
// further to keep it unique.
func TestCommitListsAlignTheirSubjects(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 50})
	long := testCommit('1', "incoming long")
	long.ShortID = strings.Repeat("1", 9)
	commitLists(m, []domain.CommitSummary{long, testCommit('2', "incoming short")},
		[]domain.CommitSummary{testCommit('3', "outgoing short")},
		[]domain.CommitSummary{testCommit('3', "outgoing short"), testCommit('4', "recent short")})
	want := colOf(viewLineWith(m, "incoming long"), "incoming long")
	for _, subject := range []string{"incoming short", "outgoing short", "recent short"} {
		if got := colOf(viewLineWith(m, subject), subject); got != want {
			t.Errorf("%q starts in column %d, want %d like the subject beside the longer ID", subject, got, want)
		}
	}
}

// TestBranchBoxNamesTheAuthor checks that the box of a focused branch names
// the author of its latest commit, which no commit box shows, since the
// latest commit of another branch cannot be focused.
func TestBranchBoxNamesTheAuthor(t *testing.T) {
	m, r := itemsModel(t)
	r.Branches.Value[0].Author = "Robin Roe"
	focusBranch(t, m)
	if l := viewLineWith(m, "Robin Roe"); !strings.Contains(l, "author") {
		t.Errorf("the box of the branch must name the author of its latest commit: %q", l)
	}
}

// TestBranchBoxShowsTheIDOnce checks that the line of the latest commit of
// a focused branch names its short ID once, as other commit lines do.
func TestBranchBoxShowsTheIDOnce(t *testing.T) {
	m, r := itemsModel(t)
	b := r.Branches.Value[0]
	focusBranch(t, m)
	if l := viewLineWith(m, b.Subject); strings.Count(l, b.ShortID) != 1 {
		t.Errorf("the line of the latest commit must name %s once: %q", b.ShortID, l)
	}
}

// TestCommitLineStartsWithItsSymbol checks that the lines of a merge and of
// an ordinary commit start with their symbol and the short ID, and keep
// their width in every icon set.
func TestCommitLineStartsWithItsSymbol(t *testing.T) {
	long := strings.Repeat("subject ", 20)
	for name, set := range iconSets {
		m := newModel(t)
		m.icons = set
		for _, c := range []domain.CommitSummary{testCommit('1', long), mergeCommit('2', long)} {
			if w := ansi.StringWidth(m.commitLine(time.Now(), c, 7, 60)); w != 60 {
				t.Errorf("%s, %d parents: width %d, want 60", name, c.Parents, w)
			}
		}
		if l := ansi.Strip(m.commitLine(time.Now(), mergeCommit('2', "short"), 7, 60)); !strings.HasPrefix(l, set.merge+" 2222222  short ") {
			t.Errorf("%s: %q must start with the symbol %q", name, l, set.merge)
		}
		if l := ansi.Strip(m.commitLine(time.Now(), testCommit('1', "short"), 7, 60)); !strings.HasPrefix(l, set.commit+" 1111111  short ") {
			t.Errorf("%s: %q must start with the symbol %q", name, l, set.commit)
		}
	}
}

// TestCommitBoxNamesTheParent checks that the box of a commit with one
// parent names it by its short ID.
func TestCommitBoxNamesTheParent(t *testing.T) {
	m, _, _, _ := focusCommit(t, domain.CommitDetails{Parents: []string{"a1b2c3d"}, Message: "work"})
	if l := viewLineWith(m, "a1b2c3d"); !strings.Contains(l, "parent ") || strings.Contains(l, "parents") || strings.Contains(l, "merge") {
		t.Errorf("parent line = %q, want it labeled parent and not marked as a merge", l)
	}
}

// TestMergeBoxNamesBothParentsInOrder checks that the box of a merge names
// its parents in Git's order, the first parent, against which the changes
// are read, first.
func TestMergeBoxNamesBothParentsInOrder(t *testing.T) {
	m, _, _, _ := focusCommit(t, domain.CommitDetails{Parents: []string{"a1b2c3d", "4e5f6a7"}, Message: "merge topic"})
	if l := viewLineWith(m, "a1b2c3d"); !strings.Contains(l, "parents") || !strings.Contains(l, "a1b2c3d · 4e5f6a7") {
		t.Errorf("parents line = %q, want both parents in Git's order", l)
	}
}

// TestRootCommitBoxSaysItHasNoParent checks that the box of a root commit
// says that it has no parent, which is why its changes are all its files.
func TestRootCommitBoxSaysItHasNoParent(t *testing.T) {
	m, _, _, _ := focusCommit(t, domain.CommitDetails{Message: "initial"})
	if l := viewLineWith(m, "root commit"); !strings.Contains(l, "parent") || !strings.Contains(l, "none") {
		t.Errorf("parent line = %q, want none (root commit)", l)
	}
}

// TestMergeBoxNamesItsDiffAsTheSum checks that the parent line of a merge
// marks it and says that its diff is all it brought in, so that it is not
// taken for a change of its own, and that no other line repeats it.
func TestMergeBoxNamesItsDiffAsTheSum(t *testing.T) {
	m, _, _, _ := focusCommit(t, domain.CommitDetails{Parents: []string{"aaaaaaa", "bbbbbbb"}, Message: "merge topic"})
	if l := viewLineWith(m, "aaaaaaa · bbbbbbb"); !strings.Contains(l, "merge") || !strings.Contains(l, "shows all it brought in") {
		t.Errorf("parents line = %q, want the merge marked with its diff", l)
	}
	if v := ansi.Strip(m.View()); strings.Count(v, "brought in") != 1 || strings.Contains(v, "2 parents") {
		t.Errorf("the merge must be stated once, on the parents line:\n%s", v)
	}
}

func TestLegendExplainsTheCommitSymbols(t *testing.T) {
	for name, set := range iconSets {
		for _, want := range []Binding{{set.commit, "commit"}, {set.merge, "merge commit"}} {
			if !slices.Contains(set.legend(), want) {
				t.Errorf("%s: the legend lacks %q", name, want)
			}
		}
	}
}

// TestCommitSymbolsAreACircleAndADiamond checks the symbols of commit lines:
// a hollow circle for a commit and a diamond for a merge, in the unicode
// and nerd sets alike, and characters that differ from the other symbols of
// the ascii set.
func TestCommitSymbolsAreACircleAndADiamond(t *testing.T) {
	for name, want := range map[string][2]string{"unicode": {"○", "◆"}, "nerd": {"○", "◆"}, "ascii": {".", "M"}} {
		if set := iconSets[name]; set.commit != want[0] || set.merge != want[1] {
			t.Errorf("%s: commit %q and merge %q, want %q and %q", name, set.commit, set.merge, want[0], want[1])
		}
	}
}

// TestOperationsWrapsStderr checks that the operations view wraps the
// stderr of the selected row instead of cutting it off at its width.
func TestOperationsWrapsStderr(t *testing.T) {
	m := newModel(t)
	failFetch(t, m, longStderr)
	keys(m, "b")
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "resolve host") {
		t.Errorf("the stderr must be wrapped:\n%s", v)
	}
}

// launcherModel returns a model with the commit lists of focusModel, an
// available repository with a web address, and the given launchers.
func launcherModel(t *testing.T, ls ...config.Launcher) (*Model, *domain.Repository) {
	t.Helper()
	m, r := focusModel(t)
	r.Availability = domain.Available
	r.Location.WorktreeRoot = t.TempDir()
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@host:o/api.git"}})
	r.PrimaryRemote = &r.Remotes.Value[0]
	m.app.Launchers = launcher.NewCustom(ls)
	return m, r
}

// recorder returns an executable that writes its arguments to out.
func recorder(t *testing.T) (exe, out string) {
	t.Helper()
	dir := t.TempDir()
	exe, out = filepath.Join(dir, "recorder"), filepath.Join(dir, "out")
	script := "#!/bin/sh\necho \"$@\" > " + out + ".tmp && mv " + out + ".tmp " + out + "\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe, out
}

// waitForFile returns the trimmed content of path once it exists.
func waitForFile(t *testing.T, path string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if data, err := os.ReadFile(path); err == nil {
			return strings.TrimSpace(string(data))
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s was not written", path)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

var (
	shellLauncher      = config.Launcher{Name: "Shell", Command: []string{"true"}}
	commitPageLauncher = config.Launcher{Name: "Commit page", Command: []string{"true", "{commit_url}"}, Detach: true}
)

// TestLauncherMenuListsRepositoryLaunchers checks that the menu of a
// repository lists only the configured repository launchers, without a
// built-in entry.
func TestLauncherMenuListsRepositoryLaunchers(t *testing.T) {
	m, _ := launcherModel(t, shellLauncher, commitPageLauncher)
	keys(m, "o")
	if m.mode != modeLaunchers {
		t.Fatalf("o must open the launcher menu: mode %v", m.mode)
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "Launch ─ api") || !strings.Contains(v, "Shell") {
		t.Errorf("the menu must list the repository launchers:\n%s", v)
	}
	for _, unwanted := range []string{"Commit page", "Open remote in browser"} {
		if strings.Contains(v, unwanted) {
			t.Errorf("the menu of a repository must not list %q:\n%s", unwanted, v)
		}
	}
}

// TestLauncherMenuOnACommit checks that o on a focused commit opens the
// launcher menu with the repository launchers and then the commit
// launchers, and that closing it returns to the commit.
func TestLauncherMenuOnACommit(t *testing.T) {
	m, _ := launcherModel(t, commitPageLauncher, shellLauncher)
	for _, closeKey := range []string{"esc", "q", "o"} {
		keys(m, "c", "o")
		if m.mode != modeLaunchers {
			t.Fatalf("o on a commit must open the launcher menu: mode %v", m.mode)
		}
		v := ansi.Strip(m.View())
		if !strings.Contains(v, "Launch ─ "+out1.ShortID) {
			t.Errorf("the title must name the commit:\n%s", v)
		}
		if s, c := strings.Index(v, "Shell"), strings.Index(v, "Commit page"); s < 0 || c < 0 || s > c {
			t.Errorf("the repository launchers must precede the commit launchers:\n%s", v)
		}
		keys(m, closeKey)
		if m.mode != modeDetail || focused(m) != out1.ID {
			t.Errorf("%s must return to the commit: mode %v, commit %q", closeKey, m.mode, focused(m))
		}
		keys(m, "esc")
	}
}

// TestLauncherMenuOfACommitClosesWhenTheFocusIsGone checks that the menu
// opened on a commit closes when the commit is gone, as the copy menu does.
func TestLauncherMenuOfACommitClosesWhenTheFocusIsGone(t *testing.T) {
	m, r := launcherModel(t, shellLauncher)
	keys(m, "c", "o")
	if m.mode != modeLaunchers {
		t.Fatalf("o on a commit must open the launcher menu: mode %v", m.mode)
	}
	r.Availability = domain.NotARepository
	m.Update(tickMsg{})
	if m.mode != modeNormal || m.focus != nil {
		t.Errorf("the menu of a commit that is gone must close: mode %v", m.mode)
	}
}

// TestLauncherWithoutWebURLNamesTheReason checks that an entry whose
// placeholder has no value names the reason of the copy menu and stays
// open when chosen.
func TestLauncherWithoutWebURLNamesTheReason(t *testing.T) {
	browser := config.Launcher{Name: "Browser", Command: []string{"true", "{web_url}"}, Detach: true}
	tests := []struct {
		name   string
		remote func(r *domain.Repository)
		want   string
	}{
		{"unknown remotes", func(r *domain.Repository) { r.Remotes, r.PrimaryRemote = domain.Known[[]domain.Remote]{}, nil }, "remotes unknown"},
		{"no remote", func(r *domain.Repository) { r.Remotes, r.PrimaryRemote = domain.KnownValue([]domain.Remote(nil)), nil }, "no remote configured"},
		{"local remote", func(r *domain.Repository) {
			r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "/srv/git/api.git"}})
			r.PrimaryRemote = &r.Remotes.Value[0]
		}, "no web URL for this remote"},
	}
	for _, tt := range tests {
		for _, ctx := range []struct {
			name, label string
			keys        []string
		}{{"repository", "Browser", []string{"o"}}, {"commit", "Commit page", []string{"c", "o"}}} {
			t.Run(tt.name+" on a "+ctx.name, func(t *testing.T) {
				m, r := launcherModel(t, browser, commitPageLauncher)
				tt.remote(r)
				keys(m, ctx.keys...)
				if line := lineWith(t, ansi.Strip(m.View()), ctx.label); !strings.Contains(line, tt.want) {
					t.Errorf("the entry must name the reason %q: %q", tt.want, line)
				}
				if ctx.name == "commit" {
					keys(m, "j")
				}
				if cmd := m.keyLaunchers("enter"); cmd != nil || m.mode != modeLaunchers || !m.messageErr ||
					m.message != ctx.label+": "+tt.want {
					t.Errorf("choosing it must keep the menu open and report the reason: mode %v, message %q", m.mode, m.message)
				}
			})
		}
	}
}

// TestDetachedLauncherStartsWithoutHandover checks that a detached launcher
// gets its placeholders, does not take over the terminal or the store, and
// starts while a fetch holds the store.
func TestDetachedLauncherStartsWithoutHandover(t *testing.T) {
	exe, out := recorder(t)
	m, r := launcherModel(t, config.Launcher{Name: "Pages", Command: []string{exe, "{path}", "{workspace}", "{web_url}", "{commit}", "{commit_url}"}, Detach: true})
	r.Workspace = filepath.Dir(r.Location.WorktreeRoot)
	offline(m)
	if n, ok := m.ops.Fetch(m.repos, []domain.Repository{*r}); !ok {
		t.Fatal(n.Text)
	}
	keys(m, "c", "o")
	if cmd := m.keyLaunchers("enter"); cmd != nil {
		t.Error("a detached launcher must not hand over the terminal")
	}
	if m.mode != modeDetail || m.messageErr || m.message != "started Pages" {
		t.Errorf("mode %v, message %q", m.mode, m.message)
	}
	if got := m.ops.StoreActivity(r.StoreID); got != "a fetch" {
		t.Errorf("a detached launcher must not take the store: activity %q", got)
	}
	want := r.Location.WorktreeRoot + " " + r.Workspace + " https://host/o/api " + out1.ID + " https://host/o/api/commit/" + out1.ID
	if got := waitForFile(t, out); got != want {
		t.Errorf("arguments %q; want %q", got, want)
	}
}

// TestDetachedLauncherReportsAFailedStart checks that a launcher whose
// program is gone after the configuration was loaded reports the error.
func TestDetachedLauncherReportsAFailedStart(t *testing.T) {
	exe, _ := recorder(t)
	m, _ := launcherModel(t, config.Launcher{Name: "Gone", Command: []string{exe}, Detach: true})
	if err := os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	keys(m, "o", "enter")
	if !m.messageErr || !strings.HasPrefix(m.message, "Gone: ") {
		t.Errorf("a failed start must be reported: %q", m.message)
	}
}

// TestLauncherMenuWithoutLaunchers checks that o opens no empty menu and
// points at the configuration instead.
func TestLauncherMenuWithoutLaunchers(t *testing.T) {
	const repos = "no launchers for repositories; add [[launchers]] to the configuration"
	m, _ := launcherModel(t)
	keys(m, "o")
	if m.mode != modeNormal || m.message != repos {
		t.Errorf("without launchers: mode %v, message %q", m.mode, m.message)
	}
	keys(m, "c", "o")
	if want := "no launchers for commits; add [[launchers]] to the configuration"; m.mode != modeDetail || m.message != want {
		t.Errorf("on a commit without launchers: mode %v, message %q", m.mode, m.message)
	}
	keys(m, "esc")
	m.app.Launchers = launcher.NewCustom([]config.Launcher{commitPageLauncher})
	keys(m, "o")
	if m.mode != modeNormal || m.message != repos {
		t.Errorf("with only commit launchers: mode %v, message %q", m.mode, m.message)
	}
	keys(m, "c", "o")
	if m.mode != modeLaunchers {
		t.Errorf("a commit launcher must open the menu on a commit: mode %v", m.mode)
	}
}

// TestCommitFooterOffersLaunchersOnlyWhenConfigured checks that the footer
// of a focused commit offers o only when a launcher applies.
func TestCommitFooterOffersLaunchersOnlyWhenConfigured(t *testing.T) {
	m, _ := launcherModel(t)
	keys(m, "c")
	if f := hintText(m.footerLine()); strings.Contains(f, "o ") {
		t.Errorf("without launchers, the footer must not offer o: %q", f)
	}
	m.app.Launchers = launcher.NewCustom([]config.Launcher{shellLauncher})
	if f := hintText(m.footerLine()); !strings.Contains(f, "o launch") {
		t.Errorf("with a launcher, the footer must offer o: %q", f)
	}
}

func TestFamilyActionsListTheBranchCleanup(t *testing.T) {
	m := newModel(t)
	keys(m, "v")
	v := ansi.Strip(strings.Join(m.detailsBox(60, 20), "\n"))
	if !strings.Contains(v, "delete merged branches") {
		t.Errorf("the actions of a family must list d:\n%s", v)
	}
	if colOf(lineWith(t, v, "mark family"), "mark family") != colOf(lineWith(t, v, "delete merged"), "delete merged") {
		t.Errorf("the descriptions of the actions must be aligned:\n%s", v)
	}
}

func TestFamilySummaryCountsHealthLevels(t *testing.T) {
	m := newModel(t)
	got := plain(m.familySummary([]healthLevel{healthOK, healthDirty, healthError, healthDirty, healthUnknown}))
	if got != "✗1 error  ●2 dirty" {
		t.Errorf("summary = %q", got)
	}
	if got := plain(m.familySummary([]healthLevel{healthOK, healthOK})); got != "✓" {
		t.Errorf("a healthy family must show only the symbol: %q", got)
	}
	if got := plain(m.familySummary([]healthLevel{healthOK, healthUnknown})); got != "" {
		t.Errorf("a family that is still inspected must not be called healthy: %q", got)
	}
}

// viewLine returns the first line of the plain view that contains s.
func viewLine(m *Model, s string) string {
	for _, l := range strings.Split(ansi.Strip(m.View()), "\n") {
		if strings.Contains(l, s) {
			return l
		}
	}
	return ""
}

// colOf returns the display column at which s starts in l, or -1.
func colOf(l, s string) int {
	i := strings.Index(l, s)
	if i < 0 {
		return -1
	}
	return ansi.StringWidth(l[:i])
}

func TestFamilyRowsStandOutFromRepositories(t *testing.T) {
	m := newModel(t)
	keys(m, "v", "g", "enter")
	family, repo := viewLine(m, "Personal (1)"), viewLine(m, "dotfiles")
	if c := colOf(family, "▾"); c != 3 {
		t.Errorf("the toggle must take the mark column, after border and cursor, got %d:\n%q", c, family)
	}
	if fc, rc := colOf(family, "Personal"), colOf(repo, "dotfiles"); rc-fc < 5 {
		t.Errorf("repository names must be indented clearly below the family name: %d vs %d", fc, rc)
	}
	tbl := m.measureTable()
	for i, row := range m.rows {
		if row.count > 0 {
			name := tbl.family[i][1]
			if name.text != "Personal" || name.style.GetForeground() != m.theme.family.GetForeground() {
				t.Errorf("the family name must use the title color: %+v", name)
			}
			break
		}
	}
}

func TestFamilySummaryIsAlignedAndOnlyForCollapsedFamilies(t *testing.T) {
	m := newModel(t)
	keys(m, "v")
	header, row := viewLine(m, "State"), viewLine(m, "Work (2)")
	if hc, sc := colOf(header, "State"), colOf(row, "✗2 error"); hc < 0 || sc != hc {
		t.Errorf("the summary must start in the State column (%d), got %d:\n%q\n%q", hc, sc, header, row)
	}
	keys(m, "G", "enter")
	if row := viewLine(m, "Work (2)"); strings.Contains(row, "error") {
		t.Errorf("an expanded family shows the health in its rows, not in a summary: %q", row)
	}
	if row := viewLine(m, "Personal (1)"); !strings.Contains(row, "✗1 error") {
		t.Errorf("a collapsed family must keep its summary: %q", row)
	}
}

func TestOnlyErrorsAndCriticalStatesEmphasizeNames(t *testing.T) {
	m := newModel(t)
	r := repo("x", "", true)
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Operation = domain.KnownValue(domain.NoOperation)
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true})
	bold := func() bool { return m.rowCells(&r, time.Now())[1][0].style.GetBold() }
	if bold() {
		t.Error("a dirty repository must not have a bold name")
	}
	r.Worktree.Value.Conflicts = 1
	if !bold() {
		t.Error("a critical repository must have a bold name")
	}
	r.Availability = domain.Missing
	if !bold() {
		t.Error("an unavailable repository must have a bold name")
	}
}

// healthyRepo returns a repository whose state is fully known and healthy.
func healthyRepo(t *testing.T, m *Model) domain.Repository {
	t.Helper()
	r := repo("x", "", false)
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Operation = domain.KnownValue(domain.NoOperation)
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main"})
	r.Stashes = domain.KnownValue(0)
	if l := m.healthOf(&r); l != healthOK {
		t.Fatalf("setup: health %v, want healthy", l)
	}
	return r
}

// nameDimmed reports whether the name of r is dimmed in its row.
func nameDimmed(m *Model, r *domain.Repository) bool {
	return m.rowCells(r, time.Now())[1][0].style.GetForeground() == m.theme.dim.GetForeground()
}

// TestHealthyNamesAreDimmed checks that the name of a healthy repository is
// dimmed, so that the rows that need attention stand out.
func TestHealthyNamesAreDimmed(t *testing.T) {
	m := newModel(t)
	r := healthyRepo(t, m)
	if !nameDimmed(m, &r) {
		t.Error("the name of a healthy repository must be dimmed")
	}
}

// TestUnknownNamesAreNotDimmed checks that a repository whose state is
// unknown is not dimmed like a healthy one: unknown is not healthy.
func TestUnknownNamesAreNotDimmed(t *testing.T) {
	m := newModel(t)
	r := healthyRepo(t, m)
	r.Worktree = domain.Known[domain.WorktreeState]{}
	if l := m.healthOf(&r); l != healthUnknown {
		t.Fatalf("setup: health %v, want unknown", l)
	}
	if nameDimmed(m, &r) {
		t.Error("the name of a repository with an unknown state must not be dimmed")
	}
}

// TestNamesThatNeedAttentionAreNotDimmed checks that the names of dirty,
// behind, ahead, and other repositories that need attention keep their
// color.
func TestNamesThatNeedAttentionAreNotDimmed(t *testing.T) {
	m := newModel(t)
	for name, change := range map[string]func(*domain.Repository){
		"dirty":     func(r *domain.Repository) { r.Worktree.Value.Modified = 1 },
		"behind":    func(r *domain.Repository) { r.Upstream.Value.Behind = 1 },
		"ahead":     func(r *domain.Repository) { r.Upstream.Value.Ahead = 1 },
		"attention": func(r *domain.Repository) { r.Stashes = domain.KnownValue(1) },
	} {
		r := healthyRepo(t, m)
		change(&r)
		if m.healthOf(&r) == healthOK {
			t.Fatalf("%s: setup: still healthy", name)
		}
		if nameDimmed(m, &r) {
			t.Errorf("%s: the name must not be dimmed", name)
		}
	}
}

func TestFilterDoesNotMoveTheColumns(t *testing.T) {
	m := newModel(t)
	m.Update(inventoryMsg{result: inventory.Result{Repositories: []domain.Repository{
		repo("api", "Work", false), repo("billing-service-for-the-shop", "Commerce", false),
	}}})
	for _, width := range []int{110, 160} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
		keys(m, "esc")
		before := m.tableNeed(m.measureTable(), m.width)
		keys(m, "/", "api", "enter")
		if after := m.tableNeed(m.measureTable(), m.width); names(m) != "api" || after != before {
			t.Errorf("width %d: the filter changed the table from %d to %d cells", width, before, after)
		}
	}
}

func TestFamilyFilterHidesFamilyColumn(t *testing.T) {
	m := newModel(t)
	if !strings.Contains(viewLine(m, "Repository"), "Family") {
		t.Fatal("the flat list must show the family column")
	}
	keys(m, "t", "pers", "enter")
	if h := viewLine(m, "Repository"); m.filter.Family == "" || strings.Contains(h, "Family") {
		t.Errorf("with a family filter, every row has the same family: %q", h)
	}
}

// TestIncompleteFetchIsNamed checks that the fetch line does not present a
// fetch that brought nothing as a recent one.
func TestIncompleteFetchIsNamed(t *testing.T) {
	m := newModel(t)
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	at := now.Add(-5 * time.Minute)
	r := repo("x", "", false)
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@a:b.git"}})
	r.LastFetch, r.LastFetchEmpty = domain.KnownValue(&at), true
	if got := plain(m.fetchSegs(now, &r)); got != "◷ not completed, 5m ago" {
		t.Errorf("fetch line = %q", got)
	}
	r.LastFetchEmpty = false
	if got := plain(m.fetchSegs(now, &r)); got != "5m ago" {
		t.Errorf("fetch line of a complete fetch = %q", got)
	}
}

// TestIncompleteFetchFitsTheUpdateConfirmation checks that the narrow
// column of the fetch age names an incomplete fetch whole.
func TestIncompleteFetchFitsTheUpdateConfirmation(t *testing.T) {
	m := newModel(t)
	r := updatable("api")
	at := m.now().Add(-5 * time.Minute)
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@a:b.git"}})
	r.LastFetch, r.LastFetchEmpty = domain.KnownValue(&at), true
	if v := ansi.Strip(strings.Join(previewLines(m, 96, 0, nil, r), "\n")); !regexp.MustCompile(`api .*↓\d+ +no result `).MatchString(v) {
		t.Errorf("the row must name the incomplete fetch:\n%s", v)
	}
}

// TestIncompleteFetchCountsAsNotFetched checks that the cleanup preview
// counts a repository whose fetch since the start brought nothing.
func TestIncompleteFetchCountsAsNotFetched(t *testing.T) {
	start := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	at := start.Add(time.Minute)
	r := repo("x", "", false)
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@a:b.git"}})
	r.LastFetch = domain.KnownValue(&at)
	if n := notFetchedSince([]domain.Repository{r}, start); n != 0 {
		t.Errorf("after a fetch: %d, want 0", n)
	}
	r.LastFetchEmpty = true
	if n := notFetchedSince([]domain.Repository{r}, start); n != 1 {
		t.Errorf("after an incomplete fetch: %d, want 1", n)
	}
}

// reversed returns the text in reverse video on the lines of v.
func reversed(v string) []string {
	var out []string
	for _, x := range regexp.MustCompile("\x1b\\[7m(.*?)\x1b\\[0m").FindAllStringSubmatch(v, -1) {
		out = append(out, strings.TrimSpace(x[1]))
	}
	return out
}

// TestSelectionShowsWithoutColors checks that without colors the selected
// entry of each dialog, the focused item, and the selected file of a commit
// are in reverse video, and nothing else is.
func TestSelectionShowsWithoutColors(t *testing.T) {
	selected := func(m *Model, want string) {
		t.Helper()
		got := strings.Join(reversed(m.View()), "|")
		if !strings.Contains(got, want) || strings.Count(m.View(), "\x1b[7m") > 2 {
			t.Errorf("selected %q, want %q", got, want)
		}
	}
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if v := m.View(); strings.Contains(v, "\x1b[7m") {
		t.Errorf("the table has a cursor symbol and needs no reverse video")
	}
	keys(m, "s", "j")
	selected(m, "family")
	keys(m, "esc", "t")
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	selected(m, "Personal")
	keys(m, "esc")

	m = openMixedPreview(t, 40, 3, 2)
	keys(m, "j")
	selected(m, "update-01")

	m = newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	fetchBatch(t, m, "/r/api", "/r/frontend")
	m.mode, m.opSelected = modeOperations, 1
	selected(m, "frontend")

	m, _ = focusModel(t)
	keys(m, "c", "j")
	selected(m, "incoming new")
	m, _ = fileSelectionModel(t, twoFiles, domain.Diff{Lines: twoFileDiff})
	keys(m, "l", "l")
	selected(m, "b.txt")
	keys(m, "y", "j")
	selected(m, "Short ID")
}

// TestCleanupSelectionShowsWithoutColors checks a row of segments, as the
// cleanup confirmation draws it.
func TestCleanupSelectionShowsWithoutColors(t *testing.T) {
	m := newModel(t)
	row := []seg{{"api ", m.theme.plain}, {"merged", m.theme.dim}}
	if got := m.listRow(row, true, 20); got != "\x1b[7mapi merged          \x1b[0m" {
		t.Errorf("selected row = %q", got)
	}
	if got := m.listRow(row, false, 20); strings.Contains(got, "\x1b[7m") {
		t.Errorf("other row = %q", got)
	}
}

// TestSelectionKeepsItsColors checks that reverse video is only for a
// terminal without colors.
func TestSelectionKeepsItsColors(t *testing.T) {
	withColors(t)
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	keys(m, "s", "j")
	if v := m.View(); strings.Contains(v, "\x1b[7m") {
		t.Error("with colors, the selection must keep its colors")
	}
}

// TestFirstStartNamesInit checks that a start without a configuration names
// the command that creates one, also where the path is cut off.
func TestFirstStartNamesInit(t *testing.T) {
	m := newModel(t)
	m.app.ConfigPath = "/home/a-user-with-a-long-name/.config/headquarters/config.toml"
	m.app.Config.File = ""
	m.Update(inventoryMsg{result: inventory.Result{}})
	for _, width := range []int{80, 160} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		if v := ansi.Strip(m.View()); !strings.Contains(v, "headquarters init") || strings.Contains(v, "examples/") {
			t.Errorf("width %d:\n%s", width, v)
		}
	}
}

func TestStaleFetchNeedsAttention(t *testing.T) {
	m := newModel(t)
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	r := repo("x", "", false)
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Operation = domain.KnownValue(domain.NoOperation)
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true})
	r.Stashes = domain.KnownValue(0)
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@a:b.git"}})
	at := func(d time.Duration) domain.Known[*time.Time] {
		v := now.Add(-d)
		return domain.KnownValue(&v)
	}
	for _, c := range []struct {
		name    string
		fetch   domain.Known[*time.Time]
		remotes bool
		want    string
	}{
		{"recent", at(6 * 24 * time.Hour), true, ""},
		{"stale", at(8 * 24 * time.Hour), true, "◷"},
		{"never", domain.KnownValue[*time.Time](nil), true, "◷"},
		{"unknown", domain.Known[*time.Time]{}, true, ""},
		{"no remote", domain.KnownValue[*time.Time](nil), false, ""},
	} {
		r.LastFetch = c.fetch
		r.Remotes = domain.KnownValue([]domain.Remote{})
		if c.remotes {
			r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@a:b.git"}})
		}
		s, healthy := m.health(&r)
		if got := strings.TrimSpace(m.stateText(&r)); got != c.want {
			t.Errorf("%s: state = %q, want %q", c.name, got, c.want)
		}
		if !c.fetch.Valid {
			// Not stale, but not known to be up to date either (ADR 0080).
			if l := m.healthOf(&r); l != healthUnknown {
				t.Errorf("%s: health %s, want %s", c.name, l, healthUnknown)
			}
			continue
		}
		if c.want == "" && !healthy {
			t.Errorf("%s: the repository must stay healthy, got %q", c.name, s.text)
		}
		if c.want != "" && (s.text != "!" || s.style.GetForeground() != m.theme.warn.GetForeground()) {
			t.Errorf("%s: a stale fetch needs attention as a warning, got %q", c.name, s.text)
		}
	}
}

func TestOperationsAreGroupedByStatus(t *testing.T) {
	m := newModel(t)
	fetchBatch(t, m, "/r/api", "/r/frontend", "/r/dotfiles", "x")
	setRow(m, 0, domain.StatusSucceeded, nil)
	setRow(m, 2, domain.StatusFailed, nil)
	setRow(m, 3, domain.StatusRunning, nil)
	if got := fmt.Sprint(m.opOrder()); got != "[3 2 1 0]" {
		t.Fatalf("order = %s, want running, failed, queued, completed", got)
	}
	keys(m, "b")
	if m.opSelected != 3 {
		t.Fatalf("the first shown row must be selected, got %d", m.opSelected)
	}
	keys(m, "j", "j")
	if m.opSelected != 1 {
		t.Fatalf("j must follow the display order, got %d", m.opSelected)
	}
	setRow(m, 1, domain.StatusRunning, nil)
	keys(m, "j")
	if m.opSelected != 3 {
		t.Fatalf("the selection must stay on its row when it changes group, got %d", m.opSelected)
	}
	v := m.View()
	if !strings.Contains(v, "Running 2") || !strings.Contains(v, "Completed 1") || strings.Index(v, "Failed") > strings.Index(v, "Completed") {
		t.Fatal("groups must be titled and ordered")
	}
}

// TestOperationsRowShowsTheLabel checks that a skipped row with a label
// shows only the label, so that the row stays short.
func TestOperationsRowShowsTheLabel(t *testing.T) {
	m := newModel(t)
	fetchBatch(t, m, "/r/api")
	setRow(m, 0, domain.StatusSkipped, &app.SkipError{Reason: app.Reason{Label: "diverged",
		Text: "diverged from origin/main: 2 local and 5 incoming commits; merge or rebase manually"}})
	keys(m, "b")
	v := ansi.Strip(m.View())
	row := lineWith(t, v, "– api")
	if !strings.Contains(row, "– api") || !strings.HasSuffix(strings.TrimRight(row, " │"), " diverged") {
		t.Fatalf("row = %q", row)
	}
	if !strings.Contains(v, "Skipped: diverged from origin/main: 2 local and 5 incoming commits") {
		t.Fatalf("the selected row must show the full reason:\n%s", v)
	}
}

// TestOperationsFailedRowShowsTheFirstLineAndTheFullError checks that a
// row without a label shows the shortened first line of its error and the
// selected row the full error.
func TestOperationsFailedRowShowsTheFirstLineAndTheFullError(t *testing.T) {
	m := newModel(t)
	fetchBatch(t, m, "/r/api")
	first := "fatal: unable to access 'https://example.invalid/team/api.git/': Could not resolve host"
	setRow(m, 0, domain.StatusFailed, errors.New(first+"\nsecond line"))
	keys(m, "b")
	_, lines := m.viewOperations(96, 40)
	v := ansi.Strip(strings.Join(lines, "\n"))
	row := lineWith(t, v, "api ")
	if reason := strings.TrimSpace(row[strings.Index(row, "api ")+3:]); !strings.HasPrefix(reason, "fatal: unable") ||
		!strings.HasSuffix(reason, "…") || ansi.StringWidth(reason) > 32 {
		t.Fatalf("row = %q", row)
	}
	if !strings.Contains(v, "Failed:  fatal: unable to access") || !strings.Contains(v, "second line") {
		t.Fatalf("the selected row must show the full error:\n%s", v)
	}
}

// TestOperationsFailedRowRefersToItsStderr checks that the reason of a
// failed row does not repeat the stderr listed below it.
func TestOperationsFailedRowRefersToItsStderr(t *testing.T) {
	m := newModel(t)
	b, status := fetchBatch(t, m, "/r/api"), 128
	stderr := "fatal: repository 'https://example.invalid/api.git/' not found"
	m.ops.Handle(jobs.Event{BatchID: b.ID, JobID: 0, Repositories: []domain.RepositoryID{"/r/api"},
		Result: domain.OperationResult{RepositoryID: "/r/api", Operation: b.Op, Status: domain.StatusFailed,
			Error: &git.CommandError{ExitCode: 128, Stderr: stderr + "\n"}, Stderr: stderr + "\n", ExitCode: &status}})
	keys(m, "b")
	_, lines := m.viewOperations(96, 40)
	v := ansi.Strip(strings.Join(lines, "\n"))
	// The row names the cause, and the stderr block shows the whole message.
	if !strings.Contains(v, "Failed:  git exited with status 128; see stderr below") || strings.Count(v, "not found") != 2 {
		t.Fatalf("the reason must refer to the stderr instead of repeating it:\n%s", v)
	}
}

// TestFailureNamesItsCauseInTheLists checks that the rows of the operations
// view and the error line of the panel show the cause of a failed Git
// process: the message of Git or SSH instead of the exit status, and of a
// message that is too long its end, where the cause stands.
func TestFailureNamesItsCauseInTheLists(t *testing.T) {
	for _, tc := range []struct{ name, stderr, row, panel string }{
		{"ssh", "git@host: Permission denied (publickey).\nfatal: Could not read from remote repository.",
			"git@host: Permission denied (publickey).", "fetch failed: git@host: Permission denied (publickey)."},
		{"long", longStderr, "Could not resolve host: git.invalid.example", "Could not resolve host: git.invalid.example"},
	} {
		m := newModel(t)
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		failFetch(t, m, tc.stderr)
		_, lines := m.viewOperations(96, 40)
		row := linesWith(strings.Split(ansi.Strip(strings.Join(lines, "\n")), "\n"), " ✗ api ")
		if len(row) != 1 || !strings.HasSuffix(strings.TrimRight(row[0], " "), tc.row) || ansi.StringWidth(row[0]) > 96 {
			t.Errorf("%s: row = %q, want it to end with %q", tc.name, row, tc.row)
		}
		d := ansi.Strip(strings.Join(m.detailLines(m.current(), 70).fit(40), "\n"))
		l := linesWith(strings.Split(d, "\n"), "✗ fetch failed: ")
		if len(l) != 1 || !strings.HasSuffix(l[0], tc.panel) || ansi.StringWidth(l[0]) > 70 || strings.Contains(d, "exited with") {
			t.Errorf("%s: error line = %q, want it to end with %q", tc.name, l, tc.panel)
		}
	}
}

// TestLongCauseLeavesRoomForTheFollowUp checks that the cause of a failed
// update does not push out what the row says about the repository since.
func TestLongCauseLeavesRoomForTheFollowUp(t *testing.T) {
	m := newModel(t)
	r := updatable("api")
	r.ID = "/r/api"
	b := fetchBatch(t, m, r.ID)
	b.Op = domain.OperationUpdate
	m.ops.Handle(jobs.Event{BatchID: b.ID, JobID: 0, Repositories: []domain.RepositoryID{r.ID},
		Result: domain.OperationResult{RepositoryID: r.ID, Operation: b.Op, Status: domain.StatusFailed,
			Error: &git.CommandError{ExitCode: 128, Stderr: longStderr}, Stderr: longStderr}})
	r.Inspected.FinishedAt = m.now().Add(time.Hour)
	m.repos[m.index[r.ID]] = r
	m.mode = modeOperations
	_, lines := m.viewOperations(96, 40)
	row := linesWith(strings.Split(ansi.Strip(strings.Join(lines, "\n")), "\n"), " ✗ api ")
	if len(row) != 1 || !strings.HasSuffix(strings.TrimRight(row[0], " "), "git.invalid.example  → now eligible") || ansi.StringWidth(row[0]) > 96 {
		t.Errorf("row = %q, want the cause and the follow-up", row)
	}
}

// TestSkippedUpdateNamesTheCauseOfItsFetch checks that the reason of an
// update that was skipped after a failed fetch leads with the message of Git
// and not with the exit status.
func TestSkippedUpdateNamesTheCauseOfItsFetch(t *testing.T) {
	m := newModel(t)
	b := fetchBatch(t, m, "/r/api")
	b.Op = domain.OperationUpdate
	err := &git.CommandError{ExitCode: 128, Stderr: "fatal: unable to access 'https://host.invalid/a.git/': Could not resolve host: host.invalid\n"}
	setRow(m, 0, domain.StatusSkipped, &app.SkipError{Reason: app.Reason{Label: "fetch failed", Text: "fetch failed: " + err.Error()}})
	m.mode = modeOperations
	_, lines := m.viewOperations(72, 40)
	v := ansi.Strip(strings.Join(lines, "\n"))
	if !strings.Contains(v, "Skipped: fetch failed: fatal: unable to access") || !strings.Contains(v, "Could not resolve host:") || strings.Contains(v, "exited with") {
		t.Errorf("the reason must name the cause:\n%s", v)
	}
}

func TestOperationsKeepsItsHeightWhileTheSelectionMoves(t *testing.T) {
	m := newModel(t)
	fetchBatch(t, m, "/r/api", "/r/frontend", "/r/dotfiles")
	setRow(m, 0, domain.StatusSkipped, &app.SkipError{Reason: app.Reason{Label: "diverged", Text: "diverged from origin/main"}})
	setRow(m, 1, domain.StatusSucceeded, nil)
	setRow(m, 2, domain.StatusSucceeded, nil)
	keys(m, "b")
	n := -1
	for range 3 {
		_, lines := m.viewOperations(96, 40)
		if n >= 0 && len(lines) != n {
			t.Fatalf("row %d: %d lines, want %d", m.opSelected, len(lines), n)
		}
		n = len(lines)
		keys(m, "j")
	}
}

// lineWith returns the first line of v that contains s.
func lineWith(t *testing.T, v, s string) string {
	t.Helper()
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, s) {
			return l
		}
	}
	t.Fatalf("no line with %q:\n%s", s, v)
	return ""
}

// TestDetailPanelNamesAMissingPrimaryRemote checks the mismatch of an entry
// that names a primary remote without a URL.
func TestDetailPanelNamesAMissingPrimaryRemote(t *testing.T) {
	m := newModel(t)
	r := repo("svc", "Work", false)
	r.Availability = domain.Available
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@a:b.git"}})
	r.ExpectedRemote = &domain.ExpectedRemote{Name: "fork"}
	if v := ansi.Strip(strings.Join(m.detailLines(&r, 60).fit(100), "\n")); !strings.Contains(v, "remote    ≠ fork does not exist") {
		t.Errorf("the panel must name the missing remote:\n%s", v)
	}
}

func TestDetailPanelGroupsStatusAndRepository(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	m := newModel(t)
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	fetched := now.Add(-2 * time.Hour)
	r := repo("svc", "Work", false)
	r.Path = "/home/u/src/svc"
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main"})
	r.LastFetch = domain.KnownValue(&fetched)
	r.LastCommit = domain.KnownValue(&domain.CommitSummary{ShortID: "c28633b", Author: "Ada", Time: now.Add(-15 * time.Hour), Subject: "Ship it"})
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@a:b.git"}})
	r.ExpectedRemote = &domain.ExpectedRemote{URL: "git@a:c.git"}
	r.BranchPolicy.Enabled = true
	r.Branches = domain.KnownValue([]domain.BranchState{{Name: "wip", CommitTime: now}})
	lines := m.detailLines(&r, 60).fit(100)
	idx := func(prefix string) int {
		for i, l := range lines {
			if strings.HasPrefix(ansi.Strip(l), prefix) {
				return i
			}
		}
		return -1
	}
	v := ansi.Strip(strings.Join(lines, "\n"))
	status, commits, branches, repository := idx("── Status"), idx("── Recent"), idx("── Branches"), idx("── Repository")
	if status != 0 || strings.Contains(v, "── Branch ") || strings.Contains(v, "── Worktree") {
		t.Fatalf("branch and worktree must form the first section, STATUS:\n%s", v)
	}
	for _, want := range []string{"branch    main → origin/main", "relation  [✓ up to date]", "fetched   2h ago", "worktree  [✓ clean]", "remote    ≠ expected origin: git@a:c.git"} {
		if i := idx(want); i <= status || i >= repository {
			t.Errorf("STATUS must contain the line %q:\n%s", want, v)
		}
	}
	if !(status < repository && repository < branches && branches < commits) {
		t.Fatalf("the sections of a fixed height must come before the lists, in the order of the risk: STATUS, REPOSITORY, BRANCHES, RECENT:\n%s", v)
	}
	if i := idx("○ c28633b  Ship it"); i <= commits || !regexp.MustCompile(`^○ \S+  Ship it +15h$`).MatchString(ansi.Strip(lines[i])) {
		t.Errorf("a recent commit must show its short ID and age like an incoming commit:\n%s", v)
	}
	if strings.Contains(v, "── Remotes") || strings.Contains(v, "── Linked worktrees") {
		t.Fatalf("remotes and linked worktrees belong to REPOSITORY:\n%s", v)
	}
	for _, want := range []string{"path      ~/src/svc", "origin    git@a:b.git"} {
		if i := idx(want); i <= repository || i >= branches {
			t.Errorf("REPOSITORY must contain the line %q:\n%s", want, v)
		}
	}
	// The table or the tree names the family, and the source is only needed
	// to debug the configuration, which --check covers.
	for _, unwanted := range []string{"family", "source", "configured"} {
		if strings.Contains(v, unwanted) {
			t.Errorf("REPOSITORY must not list %q:\n%s", unwanted, v)
		}
	}

	m.repos[0].StoreID, m.repos[0].Path = r.StoreID, "/home/u/src/svc-wt"
	lines = m.detailLines(&r, 60).fit(100)
	if i := idx("linked    ~/src/svc-wt"); i <= idx("── Repository") || i >= idx("── Branches") {
		t.Errorf("linked worktrees belong to REPOSITORY and are shortened to ~:\n%s", ansi.Strip(strings.Join(lines, "\n")))
	}

	r.Inspected.Err = errors.New("inspection failed")
	lines = m.detailLines(&r, 60).fit(100)
	if e := idx("── Error"); !(idx("── Status") < e && e < idx("── Repository")) {
		t.Errorf("an error must follow the status it explains, before REPOSITORY:\n%s", ansi.Strip(strings.Join(lines, "\n")))
	}
}

func TestQuickFiltersToggle(t *testing.T) {
	m := newModel(t)
	keys(m, "1")
	if m.filter.Text != "is:dirty" || names(m) != "api" {
		t.Fatalf("quick filter: %q %q", m.filter.Text, names(m))
	}
	if !strings.Contains(m.headerLine(), "dirty 1") {
		t.Fatalf("header must count dirty repositories: %q", m.headerLine())
	}
	keys(m, "1")
	if m.filter.Text != "" {
		t.Fatal("pressing the key again must clear the quick filter")
	}
}

func TestToastExpires(t *testing.T) {
	m := newModel(t)
	m.setMessage("hello")
	m.Update(tickMsg{})
	seq := m.msgSeq
	m.Update(toastExpiredMsg{seq: seq - 1})
	if m.message == "" {
		t.Fatal("an outdated expiry must not hide a newer message")
	}
	m.Update(toastExpiredMsg{seq: seq})
	if m.message != "" {
		t.Fatal("message must expire")
	}
}

func TestUpdateWorklistAfterLazygit(t *testing.T) {
	m := newModel(t)
	now := time.Now().Add(time.Hour)
	m.now = func() time.Time { return now }
	for _, id := range []domain.RepositoryID{"/r/api", "/r/frontend"} {
		r := m.repo(id)
		r.Availability = domain.Available
		r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
		r.Operation = domain.KnownValue(domain.NoOperation)
		r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true})
	}
	api := *m.repo("/r/api")

	offline(m)
	m.preview = &updatePreview{targets: []domain.RepositoryID{"/r/api", "/r/frontend"}}
	m.startUpdate()
	setRow(m, 0, domain.StatusSucceeded, nil)
	setRow(m, 1, domain.StatusSucceeded, nil)
	m.advanceUpdate()
	b := m.ops.Batch()
	if m.mode != modeOperations || b.Op != domain.OperationUpdate || len(b.Rows) != 1 || b.Rows[0].Job.RepositoryID != api.ID {
		t.Fatalf("blocked repositories must form the worklist, up-to-date ones not: mode=%v batch=%+v", m.mode, b)
	}
	if fu, _ := m.followUp(b.Rows[0]); fu != "" {
		t.Fatalf("no follow-up before a new inspection: %q", fu)
	}

	// Return from lazygit opened on the row, then a new inspection arrives.
	m.ops.BeginHandover(api.StoreID)
	m.visit = &visit{batch: b, row: 0}
	m.Update(handoverDoneMsg{label: "lazygit", repo: api.ID, store: api.StoreID})
	if m.mode != modeOperations || b.Rows[0].RevisitedAt.IsZero() {
		t.Fatal("the operations view must stay open and remember the visit")
	}
	inspect := func(w domain.WorktreeState) {
		now = now.Add(time.Minute)
		r := m.repo(api.ID)
		m.Update(inspectionEvent(m, api.ID, app.InspectionPayload{Generation: r.Inspected.Generation + 1, Inspection: domain.Inspection{
			Head:      domain.KnownValue(domain.HeadState{Branch: "main"}),
			Operation: domain.KnownValue(domain.NoOperation),
			Worktree:  domain.KnownValue(w),
			Upstream:  domain.KnownValue(domain.UpstreamState{Configured: true, CommitID: "up1", Behind: 2}),
		}}))
	}
	m.repo(api.ID).Availability = domain.Available
	inspect(domain.WorktreeState{Modified: 1})
	if fu, ok := m.followUp(b.Rows[0]); fu != "still blocked: local changes" || ok {
		t.Fatalf("follow-up = %q", fu)
	}
	inspect(domain.WorktreeState{})
	if fu, ok := m.followUp(b.Rows[0]); fu != "now eligible" || !ok {
		t.Fatalf("follow-up = %q", fu)
	}
	if !strings.Contains(m.View(), "→ now eligible") {
		t.Fatal("operations view must show the follow-up")
	}

	keys(m, "u")
	if m.mode != modeUpdatePreview || len(m.preview.ok) != 1 || m.preview.ok[0].Repository.ID != api.ID {
		t.Fatalf("continue must open a new preview for open rows: mode=%v ok=%d", m.mode, len(m.preview.ok))
	}
	keys(m, "esc")
	if m.mode != modeOperations {
		t.Fatal("cancelling the continued preview must return to the operations view")
	}
}

func TestViewRendersAllModes(t *testing.T) {
	m := newModel(t)
	for _, width := range []int{80, 120, 160} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
		for _, k := range []string{"", "?", "e", "s", "u", "d", "o", "y"} {
			if k != "" {
				keys(m, k)
			}
			for i, l := range strings.Split(m.View(), "\n") {
				if w := lipgloss.Width(l); w > width {
					t.Errorf("width %d, mode %q: line %d is %d cells wide", width, k, i, w)
				}
			}
			if v := m.View(); strings.Count(v, "\n") != m.height-1 {
				t.Errorf("width %d, mode %q renders %d lines, want %d", width, k, strings.Count(v, "\n")+1, m.height)
			}
			if k == "" {
				continue
			}
			keys(m, "esc")
			if m.mode != modeNormal {
				t.Errorf("Esc must close mode after %q", k)
			}
		}
	}
}

func TestOtherBranchesCountAndDetails(t *testing.T) {
	m := newModel(t)
	r := repo("svc", "Work", false)
	r.Availability = domain.Available
	var bs []domain.BranchState
	bs = append(bs, domain.BranchState{Name: "main", Upstream: "origin/main", Behind: 2, CommitTime: time.Now()})
	// branchesCell is the cell of the Branches column of r.
	branchesCell := func() seg {
		t.Helper()
		c := m.countSegs(&r)[colBranches-colStaged]
		if len(c) != 1 {
			t.Fatalf("branches cell = %q", plain(c))
		}
		return c[0]
	}
	r.Branches = domain.KnownValue(bs)
	if c := branchesCell(); c.text != "1" || c.style.GetForeground() != m.theme.behind.GetForeground() {
		t.Fatalf("a published branch is counted in the color of behind: %q", c.text)
	}
	if strings.Contains(m.stateText(&r), "1") {
		t.Errorf("the State column must not count other branches: %q", m.stateText(&r))
	}
	for i := 0; i < 11; i++ {
		bs = append(bs, domain.BranchState{Name: fmt.Sprintf("wip-%d", i), CommitTime: time.Now()})
	}
	r.Branches = domain.KnownValue(bs)
	if r.UnpublishedBranches() != 11 {
		t.Fatalf("unpublished = %d", r.UnpublishedBranches())
	}
	if c := branchesCell(); c.text != "12" || c.style.GetForeground() != m.theme.warn.GetForeground() {
		t.Errorf("unpublished work is counted in the warning color: %q", c.text)
	}
	lines := m.otherBranchLines(&r)
	if len(lines) != 12 || !strings.Contains(lines[0], "↓2") {
		t.Fatalf("lines = %q", lines)
	}
	gone := m.otherBranchLines(&domain.Repository{Inspection: domain.Inspection{Branches: domain.KnownValue(
		[]domain.BranchState{{Name: "old", Upstream: "origin/old", Gone: true, CommitTime: time.Now()}})}})
	if len(gone) != 1 || !strings.Contains(gone[0], "⊘ upstream gone") {
		t.Errorf("a gone upstream has its own symbol, as in the relation line: %q", gone)
	}
	r.BranchPolicy.Enabled = true
	if v := strings.Join(m.detailLines(&r, 60).fit(100), "\n"); !strings.Contains(v, "wip-8") ||
		strings.Contains(v, "wip-9") || !strings.Contains(v, "+2 more") {
		t.Fatalf("the detail panel lists at most %d other branches:\n%s", maxBranchLines, v)
	}
}

// TestAgeColumnIsFourCellsWide checks that the Age column of the table
// takes four cells, as many as its widest value, such as "23mo".
func TestAgeColumnIsFourCellsWide(t *testing.T) {
	m := newModel(t)
	if w := columns(200, m.measureTable().natural, m.icons, false, 0)[colCommit].width; w != 4 {
		t.Errorf("the Age column is %d cells wide, want 4", w)
	}
}

// TestAgoUsesTheScaleOfCommitAge checks that the ages of fetches and
// branches use the scale of the commit ages, with "ago", also beyond two
// months, instead of switching to a date.
func TestAgoUsesTheScaleOfCommitAge(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	for d, want := range map[time.Duration]string{
		10 * time.Second:     "just now",
		5 * time.Minute:      "5m ago",
		2 * time.Hour:        "2h ago",
		21 * 24 * time.Hour:  "21d ago",
		90 * 24 * time.Hour:  "3mo ago",
		800 * 24 * time.Hour: "2y ago",
	} {
		if got := ago(now, now.Add(-d)); got != want {
			t.Errorf("ago(-%v) = %q, want %q", d, got, want)
		}
	}
}

func TestDetailSectionsAndCommitLine(t *testing.T) {
	m := newModel(t)
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	r := repo("svc", "Work", false)
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main"})
	r.LastCommit = domain.KnownValue(&domain.CommitSummary{ShortID: "c28633b", Author: "Sam",
		Time: now.Add(-5 * time.Hour), Subject: "Show delivery estimate"})
	lines := m.detailLines(&r, 61).fit(100)
	v := strings.Join(lines, "\n")
	// The short ID and the subject come first; the age is a column at the
	// edge of the panel, and the author is left to the box of the commit.
	if l := lineWith(t, v, "Show delivery"); l != "○ c28633b  Show delivery estimate                          5h" {
		t.Fatalf("the commit must be one line of symbol, short ID, subject, and age:\n%q", l)
	}
	r.LastCommit.Value.Subject = "Show the delivery estimate on the order page and in the confirmation"
	v = strings.Join(m.detailLines(&r, 61).fit(100), "\n")
	if l := lineWith(t, v, "Show the delivery"); l != "○ c28633b  Show the delivery estimate on the order pag…    5h" {
		t.Fatalf("a long subject must be cut off before the age:\n%q", l)
	}
	lines = m.detailLines(&r, 40).fit(100)
	v = strings.Join(lines, "\n")
	found := false
	for _, l := range lines {
		if strings.HasPrefix(l, "── Status ─") {
			found = true
			if w := lipgloss.Width(l); w != 40 {
				t.Errorf("a section rule must span the panel: width %d, want 40", w)
			}
		}
	}
	if !found {
		t.Fatalf("sections must be titled within a rule:\n%s", v)
	}

	for _, c := range []struct {
		d   time.Duration
		age string
	}{
		{10 * time.Second, "now"},
		{45 * time.Minute, "45m"},
		{15 * time.Hour, "15h"},
		{21 * 24 * time.Hour, "21d"},
		{100 * 24 * time.Hour, "3mo"},
		{800 * 24 * time.Hour, "2y"},
	} {
		if got := commitAge(now, now.Add(-c.d)); got != c.age {
			t.Errorf("commitAge(-%v) = %q, want %q", c.d, got, c.age)
		}
	}

	// The table shows the age of the latest commit.
	m.repos[0].LastCommit = domain.KnownValue(&domain.CommitSummary{Time: now.Add(-21 * 24 * time.Hour)})
	if v := ansi.Strip(strings.Join(m.reposBox(m.measureTable(), 160, 10, true), "\n")); !strings.Contains(v, "21d") || strings.Contains(v, "Nov  1") {
		t.Errorf("the table must show the commit age:\n%s", v)
	}
}

// changedRepo returns an inspected repository with the changes cs.
func changedRepo(now time.Time, cs domain.ChangeList) domain.Repository {
	r := repo("svc", "Work", true)
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.LastCommit = domain.KnownValue(&domain.CommitSummary{ShortID: "c28633b", Author: "Sam",
		Time: now.Add(-time.Hour), Subject: "Show delivery estimate"})
	r.Changes = domain.KnownValue(cs)
	return r
}

// TestDetailPanelListsChangedFiles checks that the changes stand between
// the repository and the commits, with the status letters of git status
// --short, a rename as old → new, and the number of entries not listed.
func TestDetailPanelListsChangedFiles(t *testing.T) {
	m := newModel(t)
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	r := changedRepo(now, domain.ChangeList{Entries: []domain.Change{
		{Index: 'U', Worktree: 'U', Path: "conflict.txt", Conflict: true},
		{Index: 'M', Worktree: '.', Path: "staged.txt"},
		{Index: 'M', Worktree: 'M', Path: "dir/both.txt"},
		{Index: 'R', Worktree: '.', Path: "new.txt", OrigPath: "old.txt"},
		{Index: '.', Worktree: 'M', Path: "lib", Submodule: true},
		{Index: '?', Worktree: '?', Path: "notes/"},
	}, More: 3})
	lines := m.detailLines(&r, 60).fit(100)
	for i := range lines {
		lines[i] = strings.TrimRight(ansi.Strip(lines[i]), " ")
	}
	v := strings.Join(lines, "\n")
	want := []string{"── Changes ─", "UU  conflict.txt", "M   staged.txt", "MM  dir/both.txt",
		"R   old.txt → new.txt", " M  lib (submodule)", "??  notes/", "+3 more", "", "Outgoing ? · Incoming ?"}
	start := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, want[0]) })
	if start < 0 || start+len(want) > len(lines) {
		t.Fatalf("no changes section:\n%s", v)
	}
	for i, w := range want {
		if l := lines[start+i]; !strings.HasPrefix(l, w) || (w == "" && l != "") {
			t.Errorf("line %d = %q, want %q\n%s", i, l, w, v)
		}
	}
	if repo := strings.Index(v, "── Repository ─"); repo < 0 || repo > strings.Index(v, want[0]) {
		t.Errorf("the changes must follow the repository section:\n%s", v)
	}
}

// TestChangeLineShortensTheDirectoryFirst checks that a path too long for
// the panel loses the start of its directory before the file name.
func TestChangeLineShortensTheDirectoryFirst(t *testing.T) {
	m := newModel(t)
	now := time.Now()
	r := changedRepo(now, domain.ChangeList{Entries: []domain.Change{
		{Index: '.', Worktree: 'M', Path: "internal/service/handlers/orders/create_order.go"},
		{Index: '.', Worktree: 'M', Path: "a/an_extremely_long_file_name_that_does_not_fit.go"},
	}})
	var got []string
	for _, l := range m.detailLines(&r, 30).fit(100) {
		if l = strings.TrimRight(ansi.Strip(l), " "); strings.HasPrefix(l, " M  ") {
			got = append(got, l)
		}
	}
	want := []string{" M  …/orders/create_order.go", " M  an_extremely_long_file_na…"}
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
	// An untracked directory keeps its slash, also when its name is cut.
	if got := shortenPath("a/b/averyverylongdirectory/", 10); got != "averyver…/" {
		t.Errorf("shortenPath = %q, want the name cut before the slash", got)
	}
}

// TestDetailPanelListsNoChangesOfAnUnknownWorktree checks that a worktree
// whose state is unknown lists no changes but says that they are unknown,
// and that a clean one has no changes section.
func TestDetailPanelListsNoChangesOfAnUnknownWorktree(t *testing.T) {
	m := newModel(t)
	now := time.Now()
	unknown := changedRepo(now, domain.ChangeList{Entries: []domain.Change{{Index: '.', Worktree: 'M', Path: "f"}}})
	// The list alone must not make an unknown worktree look known.
	unknown.Worktree = domain.Known[domain.WorktreeState]{}
	clean := changedRepo(now, domain.ChangeList{})
	clean.Worktree.Value.Modified = 0
	if v := ansi.Strip(strings.Join(m.detailLines(&unknown, 60).fit(100), "\n")); strings.Contains(v, "── Changes") || !strings.Contains(v, "Changes ?") {
		t.Errorf("unknown worktree: \"Changes ?\" and no list expected:\n%s", v)
	}
	if v := ansi.Strip(strings.Join(m.detailLines(&clean, 60).fit(100), "\n")); strings.Contains(v, "Changes") {
		t.Errorf("clean worktree: no changes section expected:\n%s", v)
	}
}

// panelOutline returns the section titles and the lines of unknown sections
// of the detail panel of r, in order.
func panelOutline(m *Model, r *domain.Repository, width int) []string {
	var out []string
	for _, l := range m.detailLines(r, width).fit(200) {
		l = strings.TrimRight(ansi.Strip(l), " ")
		switch {
		case strings.HasPrefix(l, "── "):
			out = append(out, strings.Trim(l, "─ "))
		case strings.Contains(l, " – ") || strings.HasSuffix(l, " –") || strings.Contains(l, " ?") ||
			strings.Contains(l, "no upstream") || strings.Contains(l, "upstream gone") || strings.Contains(l, "detached HEAD"):
			if !strings.HasPrefix(l, "relation") && !strings.HasPrefix(l, "branch") && !strings.HasPrefix(l, "worktree") &&
				!strings.HasPrefix(l, "stash") && !strings.HasPrefix(l, "fetched") {
				out = append(out, "["+l+"]")
			}
		}
	}
	return out
}

// TestDetailPanelSectionsInAFixedOrder checks that the sections follow the
// risk of losing work: changes, outgoing, branches, incoming, recent.
func TestDetailPanelSectionsInAFixedOrder(t *testing.T) {
	m, r := focusModel(t)
	r.Changes = domain.KnownValue(domain.ChangeList{Entries: []domain.Change{{Index: '.', Worktree: 'M', Path: "a.go"}}})
	r.BranchPolicy.Enabled = true
	r.Branches = domain.KnownValue([]domain.BranchState{{Name: "wip", Ahead: 1, Upstream: "origin/wip", CommitTime: time.Now()}})
	got := panelOutline(m, r, 60)
	want := []string{"Status", "Repository", "Changes", "Outgoing", "Branches", "Incoming", "Recent"}
	if !slices.Equal(got, want) {
		t.Errorf("sections = %q, want %q", got, want)
	}
}

// TestDetailPanelStatusHasFixedLines checks that the status always shows
// the worktree and the stash entries, as known zero, unknown, or a count.
func TestDetailPanelStatusHasFixedLines(t *testing.T) {
	m, r := focusModel(t)
	r.Stashes = domain.KnownValue(0)
	v := ansi.Strip(strings.Join(m.detailLines(r, 60).fit(200), "\n"))
	if l := strings.TrimRight(lineWith(t, v, "stash "), " "); l != "stash     –" {
		t.Errorf("stash line = %q, want a known zero", l)
	}
	r.Stashes = domain.Known[int]{}
	r.Worktree = domain.Known[domain.WorktreeState]{}
	v = ansi.Strip(strings.Join(m.detailLines(r, 60).fit(200), "\n"))
	for _, want := range []string{"stash     ?", "worktree  ?"} {
		if l := strings.TrimRight(lineWith(t, v, want[:6]), " "); l != want {
			t.Errorf("line = %q, want %q", l, want)
		}
	}
}

// TestUnknownSectionTitlesLookLikeTitles checks that the title of an
// unknown section has the style of the section titles, while its state
// warns.
func TestUnknownSectionTitlesLookLikeTitles(t *testing.T) {
	withColors(t)
	m, r := focusModel(t)
	r.Worktree, r.Changes = domain.Known[domain.WorktreeState]{}, domain.Known[domain.ChangeList]{}
	v := strings.Join(m.detailsBox(60, 30), "\n")
	for _, want := range []string{m.theme.heading.Render("Changes"), m.theme.warn.Render(" ?")} {
		if !strings.Contains(v, want) {
			t.Errorf("the unknown section lacks %q:\n%s", want, v)
		}
	}
}

// cleanPanel returns the model of focusModel with a repository that is
// clean, up to date, and without other branches.
func cleanPanel(t *testing.T) (*Model, *domain.Repository) {
	t.Helper()
	m, r := focusModel(t)
	r.BranchPolicy.Enabled = true
	r.Worktree = domain.KnownValue(domain.WorktreeState{UntrackedChecked: true})
	r.Changes = domain.KnownValue(domain.ChangeList{})
	r.Branches = domain.KnownValue([]domain.BranchState{})
	commitLists(m, nil, nil, []domain.CommitSummary{old1, old2})
	return m, r
}

// TestDetailPanelLeavesOutEmptySections checks that a list that is known to
// be empty, or that does not apply, has no line in the panel.
func TestDetailPanelLeavesOutEmptySections(t *testing.T) {
	for name, change := range map[string]func(*domain.Repository){
		"up to date": func(*domain.Repository) {},
		// With a remote, these two list their unpublished commits.
		"no upstream without a remote": func(r *domain.Repository) {
			r.Remotes = domain.KnownValue([]domain.Remote{})
			r.Upstream = domain.KnownValue(domain.UpstreamState{})
		},
		"upstream gone without a remote": func(r *domain.Repository) {
			r.Remotes = domain.KnownValue([]domain.Remote{})
			r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main", Gone: true})
		},
		"detached": func(r *domain.Repository) {
			r.Head = domain.KnownValue(domain.HeadState{Detached: true, CommitID: old1.ID})
		},
	} {
		m, r := cleanPanel(t)
		change(r)
		if got, want := panelOutline(m, r, 80), []string{"Status", "Repository", "Recent"}; !slices.Equal(got, want) {
			t.Errorf("%s: sections = %q, want %q", name, got, want)
		}
	}
}

// TestDetailPanelShowsUnknownSections checks that a list whose state is
// unknown stays in the panel, so that it does not look empty, that
// consecutive ones share a line, which wraps on a narrow panel, and that
// sections the configuration turns off are left out.
func TestDetailPanelShowsUnknownSections(t *testing.T) {
	m, r := cleanPanel(t)
	r.Worktree, r.Changes, r.Branches = domain.Known[domain.WorktreeState]{}, domain.Known[domain.ChangeList]{}, domain.Known[[]domain.BranchState]{}
	if got, want := panelOutline(m, r, 60), []string{"Status", "Repository", "[Changes ? · Branches ?]", "Recent"}; !slices.Equal(got, want) {
		t.Errorf("sections = %q, want %q", got, want)
	}
	r.Upstream = domain.Known[domain.UpstreamState]{}
	if got, want := panelOutline(m, r, 30), []string{"Status", "Repository", "[Changes ? · Outgoing ?]", "[Branches ? · Incoming ?]", "Recent"}; !slices.Equal(got, want) {
		t.Errorf("narrow: sections = %q, want %q", got, want)
	}
	m.app.Config.UI.IncomingCommits, m.app.Config.UI.OutgoingCommits = 0, 0
	r.BranchPolicy.Enabled = false
	if got, want := panelOutline(m, r, 60), []string{"Status", "Repository", "[Changes ?]", "Recent"}; !slices.Equal(got, want) {
		t.Errorf("lists turned off: sections = %q, want %q", got, want)
	}
}

// unpublishedPanel returns the model of cleanPanel whose checked-out branch
// has no upstream in a repository with a remote.
func unpublishedPanel(t *testing.T) (*Model, *domain.Repository) {
	t.Helper()
	m, r := cleanPanel(t)
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@example.com:a/b.git"}})
	r.Upstream = domain.KnownValue(domain.UpstreamState{})
	return m, r
}

// TestUnpublishedCommitsWithUnknownRemotes checks that the unpublished
// commits of a branch without upstream are unknown, not absent, while it is
// unknown whether the repository has a remote.
func TestUnpublishedCommitsWithUnknownRemotes(t *testing.T) {
	m, r := unpublishedPanel(t)
	r.Remotes = domain.Known[[]domain.Remote]{}
	if got, want := panelOutline(m, r, 60), []string{"Status", "Repository", "[Unpublished ?]", "Recent"}; !slices.Equal(got, want) {
		t.Errorf("sections = %q, want %q", got, want)
	}
}

// TestUnpublishedCommitsShowAReadError checks that a failed read of the
// unpublished commits says so instead of leaving the list out.
func TestUnpublishedCommitsShowAReadError(t *testing.T) {
	m, r := unpublishedPanel(t)
	m.unpublished[unpublishedKey{r.ID, r.Head.Value.CommitID}] = unpublishedEntry{
		incomingEntry: incomingEntry{n: m.outgoingCount(), err: errors.New("bad object")}}
	v := ansi.Strip(strings.Join(m.detailLines(r, 80).fit(200), "\n"))
	if !strings.Contains(v, "Unpublished") || !strings.Contains(v, "unavailable: bad object") {
		t.Errorf("the panel must show the read error of the unpublished commits:\n%s", v)
	}
}

// TestUnpublishedCommitsTurnedOff checks that outgoing_commits = 0 also
// turns off the unpublished commits: no section, known or unknown, and no
// Git process.
func TestUnpublishedCommitsTurnedOff(t *testing.T) {
	m, r := unpublishedPanel(t)
	m.app.Config.UI.OutgoingCommits = 0
	m.Update(tickMsg{})
	if got, want := panelOutline(m, r, 60), []string{"Status", "Repository", "Recent"}; !slices.Equal(got, want) {
		t.Errorf("sections = %q, want %q", got, want)
	}
	if m.unpublishedRead.pending != nil {
		t.Error("a list that is turned off must not be read")
	}
	r.Remotes = domain.Known[[]domain.Remote]{}
	if got, want := panelOutline(m, r, 60), []string{"Status", "Repository", "Recent"}; !slices.Equal(got, want) {
		t.Errorf("unknown remotes: sections = %q, want %q", got, want)
	}
}

// TestRefreshMarksTheUnpublishedCommitsOfItsStoresStale checks that a
// refresh marks the unpublished commits of every repository of a refreshed
// store stale, a linked worktree included, since they share the
// remote-tracking refs, and leaves those of other stores, so that only
// they are read again.
func TestRefreshMarksTheUnpublishedCommitsOfItsStoresStale(t *testing.T) {
	m := newModel(t)
	byName := map[string]*domain.Repository{}
	for i := range m.repos {
		byName[m.repos[i].Name] = &m.repos[i]
	}
	api, linked, other := byName["api"], byName["frontend"], byName["dotfiles"]
	api.StoreID, linked.StoreID, other.StoreID = "store", "store", "other"
	for _, r := range []*domain.Repository{api, linked, other} {
		m.unpublished[unpublishedKey{r.ID, "c1"}] = unpublishedEntry{incomingEntry: incomingEntry{n: 10}}
	}
	m.refresh([]domain.RepositoryID{api.ID})
	for _, c := range []struct {
		r     *domain.Repository
		stale bool
	}{{api, true}, {linked, true}, {other, false}} {
		if e := m.unpublished[unpublishedKey{c.r.ID, "c1"}]; e.stale != c.stale {
			t.Errorf("%s: stale = %v, want %v", c.r.Name, e.stale, c.stale)
		}
	}
}

// TestDetailPanelKeepsTheOrderWithoutEmptySections checks that the sections
// with entries keep their order when those between them are left out.
func TestDetailPanelKeepsTheOrderWithoutEmptySections(t *testing.T) {
	m, r := cleanPanel(t)
	r.Worktree.Value.Modified = 1
	r.Changes = domain.KnownValue(domain.ChangeList{Entries: []domain.Change{{Index: '.', Worktree: 'M', Path: "a.go"}}})
	r.Branches = domain.KnownValue([]domain.BranchState{{Name: "wip", Ahead: 1, Upstream: "origin/wip", CommitTime: time.Now()}})
	if got, want := panelOutline(m, r, 60), []string{"Status", "Repository", "Changes", "Branches", "Recent"}; !slices.Equal(got, want) {
		t.Errorf("sections = %q, want %q", got, want)
	}
}

// TestSmallDetailPanelGivesWayInAFixedOrder checks that a small panel
// drops the repository section first, then shortens the lists in the
// reverse order of the risk down to one entry, then drops blank lines,
// then shortens the lists down to their title, and never drops a title.
func TestSmallDetailPanelGivesWayInAFixedOrder(t *testing.T) {
	d := &details{omitted: map[detailKind]int{},
		title:    func(title string, _ lipgloss.Style) string { return "## " + title },
		more:     func(n int) string { return fmt.Sprintf("+%d more", n) },
		listMore: func(n int) string { return fmt.Sprintf("+%d more", n) }}
	d.section("status", lipgloss.Style{})
	d.add("status branch", detailText)
	d.add("status worktree", detailText)
	d.giveWay = append(d.giveWay, d.section("repository", lipgloss.Style{}))
	d.add("repo path", detailText)
	d.add("repo remote", detailText)
	for _, l := range []struct {
		title, name string
		kind        detailKind
	}{{"changes", "change", detailChange}, {"outgoing", "out", detailOutgoing}, {"branches", "branch", detailBranch},
		{"incoming", "in", detailIncoming}} {
		d.section(l.title, lipgloss.Style{})
		for i := 1; i <= 3; i++ {
			d.add(fmt.Sprintf("%s %d", l.name, i), l.kind)
		}
	}
	d.section("recent", lipgloss.Style{})
	d.add("latest", detailText)
	d.add("older 1", detailOlderCommit)
	d.add("older 2", detailOlderCommit)
	titles := []string{"## Status", "## Changes", "## Outgoing", "## Branches", "## Incoming", "## Recent", "latest"}
	for _, c := range []struct {
		n          int
		want, gone []string
	}{
		{32, []string{"repo path", "older 2"}, nil},
		{31, []string{"older 2", "in 3", "change 3"}, []string{"repo path", "## Repository"}},
		{26, []string{"in 3"}, []string{"older 1"}},
		{25, []string{"in 1", "+2 more", "branch 3"}, []string{"in 2"}},
		{22, []string{"change 1", "out 1", "branch 1"}, []string{"change 2", "out 2", "branch 2"}},
		{17, []string{"change 1", "in 1"}, nil},
		{13, nil, []string{"change 1", "out 1", "branch 1", "in 1"}},
	} {
		lines := d.fit(c.n)
		v := strings.Join(lines, "\n")
		if len(lines) > c.n {
			t.Errorf("fit(%d) returned %d lines", c.n, len(lines))
		}
		for _, w := range append(slices.Clone(titles), c.want...) {
			if !slices.Contains(lines, w) && !strings.Contains(v, w) {
				t.Errorf("fit(%d) must show %q:\n%s", c.n, w, v)
			}
		}
		for _, g := range c.gone {
			if slices.Contains(lines, g) {
				t.Errorf("fit(%d) must not show %q:\n%s", c.n, g, v)
			}
		}
		if c.n <= 17 && slices.Contains(lines, "") {
			t.Errorf("fit(%d) must drop blank lines before it empties lists:\n%s", c.n, v)
		}
	}
}

// TestShortenedListNeverHidesASingleEntry checks that a list is never
// shortened by one entry only, because the line that counts it takes the
// room of the entry: a single change stays, and two changes become
// "+2 more" rather than one change and "+1 more".
func TestShortenedListNeverHidesASingleEntry(t *testing.T) {
	d := &details{omitted: map[detailKind]int{},
		title:    func(title string, _ lipgloss.Style) string { return "## " + title },
		more:     func(n int) string { return fmt.Sprintf("+%d more", n) },
		listMore: func(n int) string { return fmt.Sprintf("+%d more", n) }}
	d.section("changes", lipgloss.Style{})
	d.add("change 1", detailChange)
	d.add("change 2", detailChange)
	d.section("outgoing", lipgloss.Style{})
	d.add("out 1", detailOutgoing)
	d.section("recent", lipgloss.Style{})
	d.add("latest", detailText)
	for n := 1; n <= len(d.lines); n++ {
		v := strings.Join(d.fit(n), "\n")
		if strings.Contains(v, "+1 more") {
			t.Errorf("fit(%d) must not hide a single entry:\n%s", n, v)
		}
	}
	if v := strings.Join(d.fit(6), "\n"); !strings.Contains(v, "+2 more") || !strings.Contains(v, "out 1") {
		t.Errorf("fit(6) must count both changes and keep the outgoing commit:\n%s", v)
	}
}

// TestShortenedListHidesOneOfSomeUnreadEntries checks that a list whose
// line counts entries that were not read anyway is shortened by a single
// entry, since that saves a line.
func TestShortenedListHidesOneOfSomeUnreadEntries(t *testing.T) {
	d := &details{omitted: map[detailKind]int{detailIncoming: 5},
		title:    func(title string, _ lipgloss.Style) string { return "## " + title },
		more:     func(n int) string { return fmt.Sprintf("+%d more", n) },
		listMore: func(n int) string { return fmt.Sprintf("+%d more", n) }}
	d.section("status", lipgloss.Style{})
	d.add("status branch", detailText)
	d.section("incoming", lipgloss.Style{})
	d.add("in 1", detailIncoming)
	d.add("in 2", detailIncoming)
	want := []string{"## Status", "status branch", "", "## Incoming", "in 1", "+6 more"}
	if got := d.fit(6); !slices.Equal(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

// TestUnknownSectionsKeepTheirBlankLine checks that the line of unknown
// sections stays apart from the status when the repository section before
// it gives way.
func TestUnknownSectionsKeepTheirBlankLine(t *testing.T) {
	d := &details{omitted: map[detailKind]int{},
		title: func(title string, _ lipgloss.Style) string { return "## " + title },
		more:  func(n int) string { return fmt.Sprintf("+%d more", n) }}
	d.section("status", lipgloss.Style{})
	d.add("status branch", detailText)
	d.giveWay = append(d.giveWay, d.section("repository", lipgloss.Style{}))
	d.add("repo path", detailText)
	d.add("", detailBlank)
	d.add("Changes ?", detailUnknown)
	d.section("recent", lipgloss.Style{})
	d.add("latest", detailText)
	want := []string{"## Status", "status branch", "", "Changes ?", "", "## Recent", "latest"}
	if got := d.fit(len(d.lines) - 1); !slices.Equal(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

// TestSmallDetailPanelKeepsEveryLineUnderItsTitle checks that a small panel
// never shows a line under the title of another section, at any height.
func TestSmallDetailPanelKeepsEveryLineUnderItsTitle(t *testing.T) {
	d := &details{omitted: map[detailKind]int{},
		title:    func(title string, _ lipgloss.Style) string { return "## " + title },
		more:     func(n int) string { return fmt.Sprintf("+%d more", n) },
		listMore: func(n int) string { return fmt.Sprintf("+%d more", n) }}
	d.section("status", lipgloss.Style{})
	for _, l := range []string{"status branch", "status relation", "status worktree", "status fetched"} {
		d.add(l, detailText)
	}
	add := func(section string, kind detailKind, n int) int {
		start := d.section(section, lipgloss.Style{})
		for i := range n {
			k := kind
			if kind == detailOlderCommit && i == 0 {
				k = detailText
			}
			d.add(fmt.Sprintf("%s %d", section, i), k)
		}
		return start
	}
	d.giveWay = []int{add("repository", detailText, 4)}
	add("changes", detailChange, 3)
	add("outgoing", detailOutgoing, 2)
	add("branches", detailBranch, 3)
	add("incoming", detailIncoming, 3)
	add("recent", detailOlderCommit, 3)
	for n := 4; n <= 40; n++ {
		out := d.fit(n)
		if len(out) > n {
			t.Fatalf("%d rows: %d lines", n, len(out))
		}
		title := ""
		for _, l := range out {
			if s, ok := strings.CutPrefix(l, "## "); ok {
				title = strings.ToLower(s)
				continue
			}
			if section, _, _ := strings.Cut(l, " "); l != "" && !strings.HasPrefix(l, "+") && section != title {
				t.Fatalf("%d rows: %q stands under the title %q:\n%s", n, l, title, strings.Join(out, "\n"))
			}
		}
	}
}

// stackedDetailRows is the number of lines inside the detail panel below
// the table or the box of the focused item.
func stackedDetailRows(m *Model) int {
	dh := m.stackedDetailsHeight(m.panelsHeight(), m.focus != nil)
	return dh - 1 - panelGap(dh)
}

func TestStackedDetailPanelTakesTheRoomTheTableLeaves(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 40})
	// Three repositories in two families need at most five rows.
	if rows, details := m.tableRows(), stackedDetailRows(m); rows != 5 || details != 38-8-2 {
		t.Errorf("table rows = %d, detail rows = %d; the table needs 8 lines", rows, details)
	}
	keys(m, "/", "api", "enter")
	if rows := m.tableRows(); rows != 5 {
		t.Errorf("a filter must not move the panels: table rows = %d", rows)
	}
	m.focus = &detailFocus{}
	// The line that names the repository takes one of the 38 lines.
	if rows, details := m.tableRows(), stackedDetailRows(m); rows != 5 || details != 37/2-2 {
		t.Errorf("with the focus, the panels share the height below the line of the repository: table rows = %d, detail rows = %d", rows, details)
	}
	m.focus = nil

	var many []domain.Repository
	for i := range 40 {
		many = append(many, repo(fmt.Sprintf("r%02d", i), "Work", false))
	}
	m.Update(inventoryMsg{result: inventory.Result{Repositories: many}})
	if details := stackedDetailRows(m); details != 9-2 {
		t.Errorf("with many repositories, the detail panel keeps 9 lines: detail rows = %d", details)
	}
	m.Update(inventoryMsg{result: inventory.Result{}})
	if v := ansi.Strip(m.View()); !strings.Contains(v, strings.TrimSpace(m.emptyText())) {
		t.Errorf("an empty inventory keeps a row for its notice:\n%s", v)
	}
}

// TestSmallDetailPanelShortensOtherBranches checks that many other
// branches do not push the worktree state, an error, or the titles of the
// other lists out of the panel.
func TestSmallDetailPanelShortensOtherBranches(t *testing.T) {
	m := newModel(t)
	r := &m.repos[m.index[m.current().ID]]
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true})
	r.Operation = domain.KnownValue(domain.Merging)
	var bs []domain.BranchState
	for i := 0; i < 10; i++ {
		bs = append(bs, domain.BranchState{Name: fmt.Sprintf("wip-%d", i), CommitTime: time.Now()})
	}
	r.Branches = domain.KnownValue(bs)
	fetchBatch(t, m, r.ID)
	setRow(m, 0, domain.StatusFailed, errors.New("offline"))
	// The repository section gives way first; the other branches are then
	// shortened down to their title and the count of the rest.
	r.BranchPolicy.Enabled = true
	v := strings.Join(m.detailsBox(120, 18), "\n")
	for _, want := range []string{"merging in progress", "offline", "Branches", "wip-0", "+9 more", "Recent"} {
		if !strings.Contains(v, want) {
			t.Errorf("a small detail panel must show %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "/r/api") || strings.Contains(v, "wip-1") {
		t.Errorf("the repository must give way and the branches be shortened:\n%s", v)
	}
	v = strings.Join(m.detailsBox(120, 40), "\n")
	if !strings.Contains(v, "/r/api") || !strings.Contains(v, "wip-9") {
		t.Errorf("a large panel must show the repository and all branches:\n%s", v)
	}
}

// TestUpdateAfterFailedFetchSkipsStore checks that a failed fetch is the
// skip reason even if the old state looks up to date, so the repository
// stays on the worklist, and that the update starts without opening a view.
func TestUpdateAfterFailedFetchSkipsStore(t *testing.T) {
	m := newModel(t)
	r := &m.repos[0]
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Operation = domain.KnownValue(domain.NoOperation)
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true})
	r.Worktree.Value.Modified = 0
	offline(m)
	m.preview = &updatePreview{targets: []domain.RepositoryID{r.ID}}
	m.startUpdate()
	m.mode = modeNormal // the user closed the operations view during the fetch
	setRow(m, 0, domain.StatusFailed, errors.New("remote unavailable"))
	m.advanceUpdate()
	if m.mode != modeNormal || m.ops.UpdatePending() {
		t.Fatalf("the update must not open a view on its own: mode=%v", m.mode)
	}
	if b := m.ops.Batch(); b.Op != domain.OperationUpdate || len(b.Rows) != 1 ||
		b.Rows[0].Result.Error.Error() != "fetch failed: remote unavailable" {
		t.Fatalf("rows = %+v", b.Rows)
	}
}

// TestCancelDuringFetchCancelsUpdate checks that c drops the confirmed update
// even if the remaining fetches still succeed.
func TestCancelDuringFetchCancelsUpdate(t *testing.T) {
	m := newModel(t)
	r := &m.repos[0]
	r.Availability = domain.Available
	offline(m)
	m.preview = &updatePreview{targets: []domain.RepositoryID{r.ID}}
	m.startUpdate()
	if m.mode != modeOperations || !m.ops.FetchForUpdate() {
		t.Fatalf("the confirmed update must fetch first: mode=%v", m.mode)
	}
	// R acts in the table, not in the operations view.
	keys(m, "esc", "R")
	if m.loadingInventory {
		t.Fatal("R must not drop an update that waits for its fetch")
	}
	keys(m, "b", "c")
	setRow(m, 0, domain.StatusSucceeded, nil)
	m.advanceUpdate()
	if m.ops.UpdatePending() || m.ops.Batch().Op != domain.OperationFetch || m.message != "update cancelled" {
		t.Fatalf("the update must not start after c: op=%s message=%q", m.ops.Batch().Op, m.message)
	}
}

// TestCancelAgainNamesTheBatch checks that c, pressed again while the fetch
// of a cancelled update still runs, names the batch it cancels instead of
// keeping the message of the update.
func TestCancelAgainNamesTheBatch(t *testing.T) {
	m := newModel(t)
	r := &m.repos[0]
	r.Availability = domain.Available
	offline(m)
	m.preview = &updatePreview{targets: []domain.RepositoryID{r.ID}}
	m.startUpdate()
	keys(m, "c")
	if m.message != "update cancelled" {
		t.Fatalf("the first c cancels the update: %q", m.message)
	}
	keys(m, "c")
	if m.message != "cancelling batch" {
		t.Errorf("the second c cancels the batch: %q", m.message)
	}
}

// TestNewInventoryCancelsInspections checks that the inspections of a
// replaced inventory are cancelled instead of running to their timeout in
// the pool that the new inspections need.
func TestNewInventoryCancelsInspections(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "git")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Git.InspectionTimeout = time.Minute
	a := app.New("/none", cfg, git.New(exe))
	t.Cleanup(a.Close)
	t.Cleanup(a.Scheduler.Events.Close)
	events := make(chan jobs.Event, 64)
	go func() {
		for {
			evs := a.Scheduler.Events.Next()
			if evs == nil {
				return
			}
			for _, ev := range evs {
				select {
				case events <- ev:
				default:
				}
			}
		}
	}()
	m := New(a, testVersion)
	r := domain.Repository{ID: domain.RepositoryID(dir), StoreID: domain.StoreID(dir + "/.git"), Name: "slow",
		Path: dir, Availability: domain.Available, Location: domain.Location{WorktreeRoot: dir}}
	m.Update(inventoryMsg{result: inventory.Result{Repositories: []domain.Repository{r}}})
	old := slices.Collect(maps.Keys(m.routes))
	if len(old) != 1 {
		t.Fatalf("routes = %v, want the inspection batch", old)
	}
	m.Update(inventoryMsg{result: inventory.Result{Repositories: []domain.Repository{r}}})
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.BatchID == old[0] && ev.Result.Status.Final() {
				if ev.Result.Status != domain.StatusCancelled {
					t.Fatalf("old inspection ended as %v", ev.Result.Status)
				}
				return
			}
		case <-timeout:
			t.Fatal("the inspection of the replaced inventory still runs")
		}
	}
}

// TestRowsNameTheOperationOfTheirStore checks the state column of a row
// whose store has a queued or running job, for every kind of batch.
func TestRowsNameTheOperationOfTheirStore(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	m.repos[0].Availability = domain.Available
	r := m.repos[0]
	// The row shows the symbol in its fetch slot, the fetch line of the
	// detail panel names the operation.
	shows := func(symbol, verb string) bool {
		return strings.HasSuffix(m.stateText(m.repo(r.ID)), symbol) &&
			strings.Contains(plain(m.fetchSegs(m.now(), m.repo(r.ID))), verb)
	}
	fetchBatch(t, m, r.ID)
	if !shows(m.icons.queued, "queued") {
		t.Fatalf("a queued fetch must be shown:\n%s", ansi.Strip(m.View()))
	}
	setRow(m, 0, domain.StatusRunning, nil)
	if !shows(m.spinnerFrame(), "fetching") {
		t.Fatalf("a running fetch must be shown:\n%s", ansi.Strip(m.View()))
	}
	setRow(m, 0, domain.StatusSucceeded, nil)
	if n, ok := m.ops.ConfirmCleanup(m.repos, []app.CleanupCandidate{{Repository: r, Branch: "old", CommitID: "c1"}}); !ok {
		t.Fatal(n.Text)
	}
	setRow(m, 0, domain.StatusRunning, nil)
	if !shows(m.spinnerFrame(), "deleting") {
		t.Fatalf("a running branch deletion must be shown:\n%s", ansi.Strip(m.View()))
	}
}

// TestCleanupWaitsForTheInventory checks that d plans no deletion while a
// new inventory loads, whose pinned branches the plan could miss.
func TestCleanupWaitsForTheInventory(t *testing.T) {
	m := newModel(t)
	m.repos[0].Availability = domain.Available
	keys(m, "R", "d")
	if m.mode != modeNormal || m.cleanup != nil || !strings.Contains(m.message, "inventory is still loading") {
		t.Fatalf("d must wait for the inventory: mode=%v message=%q", m.mode, m.message)
	}
}

// TestNewInventoryClosesCleanupPreview checks that an inventory that
// arrives while the branch cleanup preview is open closes it, because its
// plan belongs to the previous inventory.
func TestNewInventoryClosesCleanupPreview(t *testing.T) {
	m := newModel(t)
	m.repos[0].Availability = domain.Available
	keys(m, "d")
	if m.mode != modeCleanupPreview || !m.cleanupLoading() {
		t.Fatalf("d must open the preview and read the branches: mode=%v", m.mode)
	}
	batch := m.cleanup.batch
	m.Update(inventoryMsg{result: inventory.Result{Repositories: slices.Clone(m.repos)}})
	if m.mode != modeNormal || m.cleanup != nil || m.routes[batch] != nil {
		t.Fatalf("a new inventory must close the preview and stop reading: mode=%v", m.mode)
	}
}

// TestClosedCleanupPreviewNamesItsKey checks that the message about a
// preview closed by a new inventory names the key that opened it.
func TestClosedCleanupPreviewNamesItsKey(t *testing.T) {
	for _, key := range []string{"d", "D"} {
		m := newModel(t)
		keys(m, key)
		m.Update(inventoryMsg{result: inventory.Result{Repositories: slices.Clone(m.repos)}})
		if !strings.HasSuffix(m.message, "press "+key+" again") {
			t.Errorf("after %s: message = %q", key, m.message)
		}
	}
}

func TestNewInventoryKeepsQuitConfirmation(t *testing.T) {
	m := cleanupModel(t, 120, 30)
	m.mode, m.confirmQuit = modeCleanupPreview, true
	m.Update(inventoryMsg{result: inventory.Result{Repositories: slices.Clone(m.repos)}})
	if !m.confirmQuit || m.cleanup != nil {
		t.Fatalf("inventory must close cleanup but preserve quit confirmation: mode=%v cleanup=%v", m.mode, m.cleanup)
	}
	// Esc must not return to the closed preview, whose keys need m.cleanup.
	if m.mode != modeNormal {
		t.Fatalf("mode behind the quit dialog = %v, want modeNormal", m.mode)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.confirmQuit || m.mode != modeNormal {
		t.Fatalf("mode after Esc = %v, want modeNormal", m.mode)
	}
}

func TestMonochromeSelectionKeepsDefaultColorsReadable(t *testing.T) {
	th := newTheme(config.ThemePresets["monochrome"])
	for _, s := range []lipgloss.Style{th.err, th.key, th.branch, th.dim} {
		if fg := th.onSelected(s).GetForeground(); fg != th.selectedFg {
			t.Errorf("the default foreground is not readable on the selected background, got %v", fg)
		}
	}
}

func TestLightBackgroundUsesLightThemeVariant(t *testing.T) {
	cfg, err := config.Parse([]byte("[ui.theme]\npreset = \"gruvbox\"\n"), "/x", func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	a := app.New("/none", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.SetDarkBackground(false)
	light := lipgloss.Color(config.ResolveColor(config.ThemePresets["gruvbox-light"].Error))
	if fg := m.theme.err.GetForeground(); fg != light {
		t.Fatalf("a light background must use the light variant, got %v", fg)
	}
	m.Update(inventoryMsg{loaded: &app.Loaded{Config: cfg, Git: a.Git}})
	if fg := m.theme.err.GetForeground(); fg != light {
		t.Fatalf("a reloaded configuration must keep the detected background, got %v", fg)
	}
}

func TestOperationsKeepGroupTitleWhenScrolled(t *testing.T) {
	m := newModel(t)
	var ids []domain.RepositoryID
	for i := 0; i < 40; i++ {
		ids = append(ids, domain.RepositoryID(fmt.Sprint(i)))
	}
	fetchBatch(t, m, ids...)
	for i := range ids {
		setRow(m, i, domain.StatusCancelled, nil)
	}
	keys(m, "b")
	for i := 0; i < 30; i++ {
		keys(m, "j")
	}
	if v := m.View(); !strings.Contains(v, "Cancelled 40") || !strings.Contains(v, "– 30 ") {
		t.Fatalf("the title of the shown group must stay visible:\n%s", v)
	}
}

func TestColumnsFollowContent(t *testing.T) {
	// The longest name, "Engine Portal" and a long branch fit without
	// truncation; the remaining space is not given to the name column. Count
	// columns have their symbols as titles even with space left over, so the
	// layout does not depend on the space.
	ic := iconSet("unicode")
	natural := []int{0, 1, 24, 13, 18, 7, 1, 1, 1, 1, 1, 2, 1, 4}
	cols := columns(166, natural, ic, false, 0)
	for i, want := range []int{3, 1, 24, 13, 18, 7, 2, 2, 2, 2, 2, 2, 2, 4} {
		if cols[i].width != want {
			t.Errorf("%s: width %d, want %d", cols[i].title, cols[i].width, want)
		}
	}
	if cols[colStaged].title != "✚" || cols[colBehind].title != "↓" {
		t.Errorf("count columns must use their symbols: %q, %q", cols[colStaged].title, cols[colBehind].title)
	}
	if !cols[colStaged].right || cols[colName].right {
		t.Error("only count columns are right-aligned")
	}
	// If space is short, the table still fits.
	for _, iw := range []int{73, 80, 100} {
		cols := columns(iw, natural, ic, false, 0)
		if w := tableWidth(cols); w > iw {
			t.Errorf("iw %d: table width %d", iw, w)
		}
		if cols[colStaged].title != "✚" || cols[colBranches].title != "⎇" || cols[colBehind].title != "↓" || cols[colAhead].width != 2 {
			t.Errorf("iw %d: count columns must use their symbols: %+v", iw, cols)
		}
	}
	// With ASCII symbols, the State column is 10 cells wide.
	if w := tableWidth(columns(76, natural, iconSet("ascii"), false, 0)); w > 76 {
		t.Errorf("ascii: table width %d", w)
	}
	// The tree names the family in its family rows, so the column is hidden.
	cols = columns(166, natural, ic, true, 0)
	if !cols[colFamily].hidden || tableWidth(cols) > 166 {
		t.Errorf("tree: %+v", cols)
	}
}

// TestCountColumnsReserveTwoDigits checks that count columns with symbol
// titles are two cells wide even for single digits, so that their spacing
// stays even and a count that reaches 10 does not shift the table, and that
// a longer count is not cut.
func TestCountColumnsReserveTwoDigits(t *testing.T) {
	ic := iconSet("unicode")
	natural := []int{0, 1, 24, 13, 18, 7, 1, 1, 1, 1, 1, 2, 1, 6}
	cols := columns(100, natural, ic, false, 0)
	for i := colStaged; i <= colBehind; i++ {
		if cols[i].width != 2 {
			t.Errorf("%s: width %d, want 2", cols[i].title, cols[i].width)
		}
	}
	natural[colBehind] = 3
	if w := columns(100, natural, ic, false, 0)[colBehind].width; w != 3 {
		t.Errorf("a three-digit count: width %d, want 3", w)
	}
}

// TestColumnsSpread checks that a spread widens the gaps between text
// columns and the count columns by its cells, but not the State column.
func TestColumnsSpread(t *testing.T) {
	ic := iconSet("unicode")
	natural := []int{0, 1, 24, 13, 18, 7, 1, 1, 1, 1, 1, 2, 1, 6}
	plain, spread := columns(1<<20, natural, ic, false, 0), columns(1<<20, natural, ic, false, 2)
	for _, j := range []int{colFamily, colBranch, colState, colCommit} {
		if spread[j].gap != plain[j].gap+2 {
			t.Errorf("%s: gap %d, want %d", spread[j].title, spread[j].gap, plain[j].gap+2)
		}
	}
	for j := colStaged; j <= colBehind; j++ {
		if spread[j].width != 4 || spread[j].gap != plain[j].gap {
			t.Errorf("%s: width %d and gap %d, want 4 and %d", spread[j].title, spread[j].width, spread[j].gap, plain[j].gap)
		}
	}
	if spread[colState].width != 7 || spread[colName].gap != plain[colName].gap {
		t.Errorf("state width %d, name gap %d: neither may spread", spread[colState].width, spread[colName].gap)
	}
	// A count wider than two digits widens its column by the spread as
	// well, so that the counts of a row keep even distances.
	natural[colBehind] = 3
	if w := columns(1<<20, natural, ic, false, 2)[colBehind].width; w != 5 {
		t.Errorf("a three-digit count with spread 2: width %d, want 5", w)
	}
}

// TestSpreadNeedsRoom checks that the table spreads only as far as it fits
// without abbreviating a cell beside a detail panel of its target width,
// and at most two cells.
func TestSpreadNeedsRoom(t *testing.T) {
	ic := iconSet("unicode")
	natural := []int{0, 1, 24, 13, 18, 7, 1, 1, 1, 1, 1, 2, 1, 6}
	need := func(k int) int { return tableWidth(columns(1<<20, natural, ic, false, k)) + 2 }
	for w := wideLayout; w <= 400; w++ {
		k, room := tableSpread(w, natural, ic), w-detailTarget(w)
		if k > 0 && need(k) > room {
			t.Errorf("width %d: spread %d needs %d cells, room %d", w, k, need(k), room)
		}
		if k < maxSpread && need(k+1) <= room {
			t.Errorf("width %d: spread %d, but %d fits", w, k, k+1)
		}
	}
	if k := tableSpread(400, natural, ic); k != maxSpread || maxSpread != 2 {
		t.Errorf("a wide terminal spreads by %d, want 2", k)
	}
	if k := tableSpread(wideLayout, natural, ic); k != 0 {
		t.Errorf("at %d columns the table spreads by %d, want 0", wideLayout, k)
	}
}

// TestSpreadIgnoresTheView checks that the spread depends on the terminal
// width and the inventory, not on the filter, the tree, or the expanded
// families, so that none of them rearranges the table.
func TestSpreadIgnoresTheView(t *testing.T) {
	m := newModel(t)
	long := repo("a-repository-with-a-rather-long-name", "Archive", false)
	m.Update(inventoryMsg{result: inventory.Result{Repositories: append(append([]domain.Repository(nil), m.repos...), long)}})
	// pitch is the distance between the titles of the first two count
	// columns in the header.
	pitch := func() int {
		for _, l := range strings.Split(ansi.Strip(m.View()), "\n") {
			if i := strings.Index(l, m.icons.staged); i >= 0 && strings.Contains(l, "Age") {
				return ansi.StringWidth(l[:strings.Index(l, m.icons.modified)]) - ansi.StringWidth(l[:i])
			}
		}
		t.Fatalf("no header:\n%s", ansi.Strip(m.View()))
		return 0
	}
	spread := map[int]bool{}
	for w := wideLayout; w <= 300; w += 5 {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
		list := pitch()
		spread[list] = true
		keys(m, "/", "a", "p", "i", "enter")
		filtered := pitch()
		keys(m, "esc", "v")
		tree := pitch()
		keys(m, "z")
		collapsed := pitch()
		keys(m, "z", "v")
		if filtered != list || tree != list || collapsed != list {
			t.Errorf("width %d: count pitch %d in the list, %d filtered, %d in the tree, %d collapsed", w, list, filtered, tree, collapsed)
		}
	}
	if len(spread) < 2 {
		t.Errorf("the widths must cover more than one spread: pitches %v", spread)
	}
}

// TestSpreadFollowsInspections checks that the spread is measured again
// when an inspection changes a cell, here a branch that takes the room of
// the spread.
func TestSpreadFollowsInspections(t *testing.T) {
	m, r := stateModel(t)
	// The narrowest terminal at which the table spreads fully.
	for w := wideLayout; m.measureTable().spread < maxSpread; w++ {
		if w > 400 {
			t.Fatal("the table does not spread")
		}
		m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
	}
	before := m.measureTable().spread
	// Only the generation of the inspection tells that the branch changed;
	// name, family, and availability stay the same.
	in := r.Inspection
	in.Head = domain.KnownValue(domain.HeadState{Branch: "feature/a-branch-that-reaches-the-maximum"})
	r.ApplyInspection(r.Inspected.Generation+1, in, nil, m.now())
	if after := m.measureTable().spread; after >= before {
		t.Errorf("spread %d after a wider branch, want less than %d", after, before)
	}
}

// TestSpreadLeavesTheDetailPanelItsTarget checks that on a wide terminal
// the spread table leaves the detail panel at least its target width.
func TestSpreadLeavesTheDetailPanelItsTarget(t *testing.T) {
	m := newModel(t)
	for _, w := range []int{wideLayout, 200, 300} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
		if d := w - repoPanelWidth(t, m); d < detailTarget(w) {
			t.Errorf("width %d: detail panel %d, want at least %d", w, d, detailTarget(w))
		}
	}
}

// TestColumnsKeepTheirMaximum checks that a cell longer than the maximum of
// its column is abbreviated even if space is left over, so that a single
// long name, family, or branch does not widen the table.
func TestColumnsKeepTheirMaximum(t *testing.T) {
	ic := iconSet("unicode")
	natural := []int{0, 1, 50, 30, 54, 45, 1, 1, 1, 1, 1, 2, 1, 6}
	cols := columns(300, natural, ic, false, 0)
	for _, c := range []struct{ col, want int }{{colName, 38}, {colFamily, 20}, {colBranch, 20}} {
		if got := cols[c.col].width; got != c.want {
			t.Errorf("%s: width %d, want %d", cols[c.col].title, got, c.want)
		}
	}
}

// TestNamesStartInOneColumn checks that health symbols of different widths
// do not shift the names.
func TestNamesStartInOneColumn(t *testing.T) {
	m := newModel(t)
	m.icons = iconSet("ascii")
	r := &m.repos[m.index["/r/frontend"]]
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true})
	r.Operation = domain.KnownValue(domain.NoOperation)
	if s, healthy := m.health(r); !healthy || s.text != "ok" {
		t.Fatalf("frontend must be healthy: %q", s.text)
	}
	col := map[string]int{}
	for _, l := range strings.Split(ansi.Strip(m.View()), "\n") {
		for _, name := range []string{"frontend", "dotfiles"} {
			if _, seen := col[name]; seen {
				continue
			}
			if i := strings.Index(l, " "+name+" "); i >= 0 {
				col[name] = ansi.StringWidth(l[:i])
			}
		}
	}
	if len(col) != 2 || col["frontend"] != col["dotfiles"] {
		t.Fatalf("names must start in one column: %v", col)
	}
}

// TestBranchSymbolOnlyInDetails checks that the titled Branch column shows
// the name alone, while the detail panel keeps the symbol.
func TestBranchSymbolOnlyInDetails(t *testing.T) {
	m := newModel(t)
	m.icons = iconSet("nerd")
	r := repo("svc", "Work", false)
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true})
	if got := plain(m.rowCells(&r, time.Now())[colBranch-colHealth]); got != "main" {
		t.Errorf("branch cell = %q, want the name alone", got)
	}
	if v := strings.Join(m.detailLines(&r, 60).fit(100), "\n"); !strings.Contains(v, m.icons.branch+"main") {
		t.Errorf("the detail panel must keep the branch symbol:\n%s", v)
	}
}

// TestDetailPanelMovesToTheTable checks that on a wide terminal the
// repository panel is only as wide as its table and the detail panel takes
// all space left over, however wide the terminal is.
func TestDetailPanelMovesToTheTable(t *testing.T) {
	m := newModel(t)
	for _, width := range []int{220, 320} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
		need := m.tableNeed(m.measureTable(), width-min(width*40/100, maxDetailWidth))
		if width-need <= maxDetailWidth {
			t.Fatalf("width %d: the test table must leave more than %d columns: need %d", width, maxDetailWidth, need)
		}
		if got := repoPanelWidth(t, m); got != need {
			t.Errorf("width %d: the repository panel is %d wide, want %d", width, got, need)
		}
	}
}

// TestLongBranchLeavesSpaceToDetails checks that on a wide terminal a
// branch longer than its column is abbreviated in the table, and the
// detail panel, which gets the space left over, shows it in full.
func TestLongBranchLeavesSpaceToDetails(t *testing.T) {
	m := newModel(t)
	const branch = "release/2026.11-hotfix-for-the-payment-provider-timeout"
	r := &m.repos[m.index[m.current().ID]]
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: branch})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true})
	m.Update(tea.WindowSizeMsg{Width: 260, Height: 30})
	pw := repoPanelWidth(t, m)
	var table, details string
	for _, l := range m.mainArea(max(m.height-2, 4)) {
		l = ansi.Strip(l)
		table += ansi.Truncate(l, pw, "") + "\n"
		details += strings.TrimPrefix(l, ansi.Truncate(l, pw, "")) + "\n"
	}
	if strings.Contains(table, branch) || !strings.Contains(table, branch[:19]+"…") || !strings.Contains(table, "…") {
		t.Errorf("the table must abbreviate the branch:\n%s", table)
	}
	if !strings.Contains(details, branch) {
		t.Errorf("the detail panel must show the full branch:\n%s", details)
	}
}

// repoPanelWidth is the width of the repository panel beside the detail
// panel, measured at the title of the detail panel, which follows one
// column of gap and one of padding.
func repoPanelWidth(t *testing.T, m *Model) int {
	t.Helper()
	l := ansi.Strip(m.mainArea(max(m.height-2, 4))[0])
	i := strings.Index(l, " "+m.current().Name+" ")
	if i < 0 {
		t.Fatalf("no detail panel beside the table: %q", l)
	}
	return ansi.StringWidth(l[:i]) - 2
}

// expandedModel starts the tree with the families Personal (dotfiles) and
// Work (api, frontend) and the given [ui].expanded_families.
func expandedModel(t *testing.T, expanded ...string) *Model {
	t.Helper()
	m := New(app.New("/none", expandedConfig(expanded...), git.New("git")), testVersion)
	t.Cleanup(m.app.Close)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m.Update(inventoryMsg{result: inventory.Result{Repositories: expandedRepos()}})
	return m
}

func expandedConfig(expanded ...string) *config.Config {
	cfg := config.Default()
	cfg.UI.View, cfg.UI.ExpandedFamilies = "tree", expanded
	return cfg
}

func expandedRepos(extra ...domain.Repository) []domain.Repository {
	return append([]domain.Repository{repo("api", "Work", false), repo("frontend", "Work", false),
		repo("dotfiles", "Personal", false)}, extra...)
}

// reloadExpanded activates a reloaded configuration with the given
// [ui].expanded_families and inventory.
func reloadExpanded(m *Model, repos []domain.Repository, expanded ...string) {
	m.Update(inventoryMsg{loaded: &app.Loaded{Config: expandedConfig(expanded...), Git: m.app.Git},
		result: inventory.Result{Repositories: repos}})
}

func TestConfiguredFamiliesStartExpanded(t *testing.T) {
	if m := expandedModel(t, "Work"); names(m) != "api frontend" {
		t.Fatalf("only the listed family must start expanded: %q", names(m))
	}
	if m := expandedModel(t, "work"); names(m) != "" {
		t.Fatalf("family names must match case-sensitively: %q", names(m))
	}
}

func TestConfiguredFamiliesCanBeCollapsed(t *testing.T) {
	m := expandedModel(t, "Work")
	keys(m, "G", "h")
	if names(m) != "" {
		t.Fatalf("h must collapse a configured family: %q", names(m))
	}
	m = expandedModel(t, "Work")
	keys(m, "z")
	if names(m) != "" {
		t.Fatalf("z must collapse all when a configured family is expanded: %q", names(m))
	}
}

func TestReloadWithUnchangedExpandedFamiliesKeepsExpansion(t *testing.T) {
	m := expandedModel(t, "Work", "Tools", "Personal")
	keys(m, "G", "h") // collapse Work
	tools := repo("hammer", "Tools", false)
	reloadExpanded(m, expandedRepos(tools), "Personal", "Tools", "Work") // same set, other order
	if names(m) != "dotfiles hammer" {
		t.Fatalf("a reload must keep the expansion chosen at runtime and expand new listed families: %q", names(m))
	}
}

func TestReloadWithChangedExpandedFamiliesResetsExpansion(t *testing.T) {
	m := expandedModel(t, "Work")
	keys(m, "G", "h", "g", "l") // collapse Work, expand Personal
	reloadExpanded(m, expandedRepos(), "Work")
	if names(m) != "dotfiles" {
		t.Fatalf("an unchanged setting must keep the runtime expansion: %q", names(m))
	}
	reloadExpanded(m, expandedRepos(), "Work", "Tools")
	if names(m) != "api frontend" {
		t.Fatalf("a changed setting must reset the expansion to the configuration: %q", names(m))
	}
}

func TestClearingFilterRestoresConfiguredExpansion(t *testing.T) {
	m := expandedModel(t, "Work")
	keys(m, "/", "o", "enter")
	if names(m) != "dotfiles frontend" {
		t.Fatalf("the filter must open all families with matches: %q", names(m))
	}
	keys(m, "esc")
	if names(m) != "api frontend" {
		t.Fatalf("clearing the filter must restore the configured expansion: %q", names(m))
	}
}

func TestUnknownExpandedFamilyIsAWarning(t *testing.T) {
	cfg := config.Default()
	cfg.UI.ExpandedFamilies = []string{"Work", "Wrok"}
	a := app.New("/none", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(inventoryMsg{result: inventory.Result{Repositories: []domain.Repository{repo("api", "Work", false)},
		Warnings: []string{"missing root"}}})
	want := []string{"missing root", `[ui].expanded_families: no family "Wrok"`}
	if !slices.Equal(m.warnings, want) {
		t.Fatalf("warnings = %q, want %q", m.warnings, want)
	}
}

func TestConfiguredViewAndTreeMarkers(t *testing.T) {
	cfg := config.Default()
	cfg.UI.View, cfg.UI.Icons = "tree", "ascii"
	a := app.New("/none", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m.Update(inventoryMsg{result: inventory.Result{Repositories: []domain.Repository{repo("api", "Work", false)}}})
	if !m.tree || !strings.Contains(m.View(), "[+] Work (1)") {
		t.Fatal("view = \"tree\" must start in the tree with ASCII markers")
	}
	keys(m, "enter")
	if v := m.View(); !strings.Contains(v, "[-] Work (1)") || !strings.Contains(v, "`- x api") {
		t.Fatal("expanded family must use the ASCII markers")
	}

	// A reload keeps the view the user switched to unless the configured
	// default changes.
	keys(m, "v")
	reload := func(view string) {
		c := config.Default()
		c.UI.View = view
		m.Update(inventoryMsg{loaded: &app.Loaded{Config: c, Git: a.Git},
			result: inventory.Result{Repositories: []domain.Repository{repo("api", "Work", false)}}})
	}
	reload("tree")
	if m.tree {
		t.Fatal("an unchanged view setting must not override the user's choice")
	}
	reload("list")
	if m.tree {
		t.Fatal("view = \"list\" must show the list")
	}
	reload("tree")
	if !m.tree || !strings.Contains(m.View(), "▾ Work (1)") {
		t.Fatal("a changed view setting must take effect; the family stays expanded")
	}
}

func TestStartupTimeIsReportedOnce(t *testing.T) {
	start := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	newStarted := func() *Model {
		a := app.New("/none", config.Default(), git.New("git"))
		t.Cleanup(a.Close)
		m := New(a, testVersion)
		m.started = start
		m.now = func() time.Time { return start.Add(1500 * time.Millisecond) }
		return m
	}
	missing := repo("missing", "Work", false)
	missing.Availability, missing.Path = domain.Available, filepath.Join(t.TempDir(), "missing")
	inv := inventoryMsg{result: inventory.Result{Repositories: []domain.Repository{repo("api", "Work", false), missing}}}

	m := newStarted()
	m.Update(inv)
	if m.message != "" {
		t.Fatalf("the startup time must wait for the inspections, got %q", m.message)
	}
	pump(t, m)
	if m.message != "loaded 2 repositories in 1.5 s" || m.messageErr {
		t.Fatalf("the startup time must be reported after the inspections, got %q", m.message)
	}
	keys(m, "R")
	m.message = ""
	m.Update(inv)
	pump(t, m)
	if m.message != "" {
		t.Fatalf("the startup time must be reported only once, got %q after a reload", m.message)
	}

	m = newStarted()
	inv.result.Warnings = []string{"unknown key"}
	m.Update(inv)
	pump(t, m)
	if !m.messageErr || !strings.Contains(m.message, "configuration warning") {
		t.Fatalf("the startup time must not replace a configuration warning, got %q", m.message)
	}
}

func TestSortOverlayKeys(t *testing.T) {
	m := newModel(t)
	keys(m, "s", "h")
	if m.mode != modeNormal || m.sortKey != app.SortHealth {
		t.Fatalf("h must sort by health at once: mode %v, sort %s", m.mode, m.sortKey)
	}
	keys(m, "s", "n")
	if m.mode != modeNormal || m.sortKey != app.SortName {
		t.Fatalf("n must sort by name at once: mode %v, sort %s", m.mode, m.sortKey)
	}
	keys(m, "s", "k")
	if m.overlayIdx != len(app.SortKeys)-1 {
		t.Fatalf("k on the first entry must wrap to the last, got %d", m.overlayIdx)
	}
	keys(m, "j")
	if m.overlayIdx != 0 {
		t.Fatalf("j on the last entry must wrap to the first, got %d", m.overlayIdx)
	}
}

func TestConfiguredSort(t *testing.T) {
	repos := func() []domain.Repository {
		return []domain.Repository{repo("api", "Work", false), repo("dotfiles", "Personal", false)}
	}
	cfg := config.Default()
	cfg.UI.Sort = "family"
	a := app.New("/none", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m.Update(inventoryMsg{result: inventory.Result{Repositories: repos()}})
	if m.sortKey != app.SortFamily || m.visible[0] != "/r/dotfiles" {
		t.Fatalf("sort = \"family\" must sort by family at startup: %s %v", m.sortKey, m.visible)
	}

	// A reload keeps the sort the user chose unless the configured default
	// changes.
	m.sortKey = app.SortName
	reload := func(sort string) {
		c := config.Default()
		c.UI.Sort = sort
		m.Update(inventoryMsg{loaded: &app.Loaded{Config: c, Git: a.Git}, result: inventory.Result{Repositories: repos()}})
	}
	reload("family")
	if m.sortKey != app.SortName {
		t.Fatal("an unchanged sort setting must not override the user's choice")
	}
	reload("health")
	if m.sortKey != app.SortHealth {
		t.Fatalf("a changed sort setting must take effect, got %s", m.sortKey)
	}
}

func TestHelpShowsVersionInBottomBorder(t *testing.T) {
	m := newModel(t)
	keys(m, "?")
	box := m.modal(200)
	if len(box) < 2 {
		t.Fatal("no help box")
	}
	if bottom := ansi.Strip(box[len(box)-1]); !strings.Contains(bottom, "headquarters "+testVersion) {
		t.Fatalf("bottom border without version: %q", bottom)
	}
}

func TestOtherDialogsShowNoVersion(t *testing.T) {
	m := newModel(t)
	keys(m, "s")
	if m.mode != modeSort {
		t.Fatalf("mode = %v, want the sort dialog", m.mode)
	}
	if out := ansi.Strip(m.View()); strings.Contains(out, testVersion) {
		t.Fatalf("sort dialog shows the version:\n%s", out)
	}
}

// helpBox opens the help view in a terminal of the given width and returns
// the plain lines of all its pages without the border.
func helpBox(t *testing.T, m *Model, width int) []string {
	t.Helper()
	m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
	keys(m, "?")
	defer keys(m, "esc")
	var out []string
	for first := helpTitle(m); ; {
		box := m.modal(200)
		if len(box) < 3 {
			t.Fatalf("width %d: no help box", width)
		}
		for _, l := range box[1 : len(box)-1] {
			out = append(out, strings.Trim(ansi.Strip(l), "│"))
		}
		if keys(m, "tab"); helpTitle(m) == first {
			return out
		}
	}
}

// helpEntries lists every key binding and legend entry of the help view.
func helpEntries(m *Model) []Binding {
	var out []Binding
	for _, g := range bindings {
		out = append(out, g.Bindings...)
	}
	return append(append(out, m.icons.healthLegend()...), m.icons.legend()...)
}

// helpPosition returns the position in the bottom border of the help, or
// "" while the help fits.
func helpPosition(m *Model) string {
	return regexp.MustCompile(`lines \d+–\d+ of \d+`).FindString(ansi.Strip(m.View()))
}

// TestHelpPagesThroughItsLines checks that the help scrolls by page and to
// its ends with the keys of the error view, which are not closing keys.
func TestHelpPagesThroughItsLines(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	keys(m, "?")
	top := helpPosition(m)
	if !strings.HasPrefix(top, "lines 1–") {
		t.Fatalf("the help must start at the top and not fit: %q", top)
	}
	for _, k := range [][]string{{"pgdown"}, {" "}, {"G"}, {"end"}} {
		keys(m, "g")
		keys(m, k...)
		if m.mode != modeHelp || helpPosition(m) == top {
			t.Errorf("%q must scroll down: mode %v, %q", k, m.mode, helpPosition(m))
		}
	}
	keys(m, "G")
	end := helpPosition(m)
	for _, k := range [][]string{{"pgup"}, {"g"}, {"home"}} {
		keys(m, "G")
		keys(m, k...)
		if m.mode != modeHelp || helpPosition(m) == end {
			t.Errorf("%q must scroll up: mode %v, %q", k, m.mode, helpPosition(m))
		}
	}
}

// TestHelpClosesOnlyWithItsKeys checks that ?, q, and Esc close the help
// and other keys leave it open.
func TestHelpClosesOnlyWithItsKeys(t *testing.T) {
	m := newModel(t)
	for _, k := range []string{"?", "q", "esc"} {
		keys(m, "?", "x", "f", "enter")
		if m.mode != modeHelp {
			t.Fatalf("other keys must leave the help open, mode %v", m.mode)
		}
		keys(m, k)
		if m.mode != modeNormal {
			t.Errorf("%q must close the help, mode %v", k, m.mode)
		}
	}
}

// TestHelpShowsItsPositionBesideTheVersion checks that the bottom border
// names the lines shown beside the version while the help does not fit.
func TestHelpShowsItsPositionBesideTheVersion(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 80})
	keys(m, "?")
	if p := helpPosition(m); p != "" {
		t.Errorf("a help that fits shows no position: %q", p)
	}
	keys(m, "esc")
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	keys(m, "?")
	box := m.modal(m.mainHeight())
	if bottom := ansi.Strip(box[len(box)-1]); !regexp.MustCompile(`lines 1–\d+ of \d+ · headquarters ` + regexp.QuoteMeta(testVersion)).MatchString(bottom) {
		t.Errorf("bottom border = %q", bottom)
	}
}

func TestHelpShowsEveryEntryOnOneLineInAWideTerminal(t *testing.T) {
	m := newModel(t)
	for _, set := range []string{"unicode", "nerd", "ascii"} {
		m.icons = iconSet(set)
		lines := helpBox(t, m, 120)
		for _, l := range lines {
			if strings.Contains(strings.ReplaceAll(l, "1 … 8", ""), "…") {
				t.Errorf("%s: truncated help line %q", set, l)
			}
		}
		for _, b := range helpEntries(m) {
			if !slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, b.Action) }) {
				t.Errorf("%s: no help line shows %q in full", set, b.Action)
			}
		}
	}
}

func TestHelpWrapsInsteadOfTruncatingInANarrowTerminal(t *testing.T) {
	m := newModel(t)
	for _, set := range []string{"unicode", "nerd", "ascii"} {
		m.icons = iconSet(set)
		lines := helpBox(t, m, 60)
		for _, l := range lines {
			if strings.Contains(strings.ReplaceAll(l, "1 … 8", ""), "…") {
				t.Errorf("%s: truncated help line %q", set, l)
			}
		}
		text := strings.Join(strings.Fields(strings.Join(lines, " ")), " ")
		for _, b := range helpEntries(m) {
			if !strings.Contains(text, strings.Join(strings.Fields(b.Action), " ")) {
				t.Errorf("%s: the help lost text of %q", set, b.Action)
			}
		}
	}
}

func TestHelpIsNoWiderThanItsContent(t *testing.T) {
	m := newModel(t)
	wide, wider := helpBox(t, m, 160), helpBox(t, m, 240)
	if w, ww := ansi.StringWidth(wide[0]), ansi.StringWidth(wider[0]); w != ww {
		t.Errorf("the help must not grow beyond its content: %d columns at width 160, %d at 240", w, ww)
	}
}

// helpText returns the plain dialog of the open help, without the main view
// around it, whose panels have titles of their own.
func helpText(m *Model) string {
	return ansi.Strip(strings.Join(m.modal(m.mainHeight()), "\n"))
}

// helpTitle returns the top border of the open help, which names its page.
func helpTitle(m *Model) string {
	return ansi.Strip(m.modal(m.mainHeight())[0])
}

// TestHelpOpensWithTheKeysOfTheTable checks that the help opened from the
// table lists the keys that act there and not those of the detail panel or
// of a dialog.
func TestHelpOpensWithTheKeysOfTheTable(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 80})
	keys(m, "?")
	v := helpText(m)
	if title := helpTitle(m); !strings.Contains(title, "Help ─ table") {
		t.Errorf("the title must name the table: %q", title)
	}
	for _, group := range []string{"Navigation", "View", "Repository", "Batch"} {
		if !strings.Contains(v, "── "+group+" ") {
			t.Errorf("the help of the table must list the group %q:\n%s", group, v)
		}
	}
	for _, group := range []string{"Items of the detail panel", "Operations view", "Error view", "Update confirmation", "Help view", "Health column", "Symbols"} {
		if strings.Contains(v, "── "+group+" ") {
			t.Errorf("the help of the table must not list the group %q", group)
		}
	}
}

// TestHelpOpensWithTheKeysOfTheDetailPanel checks that the help opened from
// the focused detail panel lists its keys alone and returns to it.
func TestHelpOpensWithTheKeysOfTheDetailPanel(t *testing.T) {
	m := stepModel(t)
	keys(m, "c")
	if m.mode != modeDetail {
		t.Fatalf("c must focus the detail panel: mode %v", m.mode)
	}
	keys(m, "?")
	v := helpText(m)
	if title := helpTitle(m); !strings.Contains(title, "Help ─ detail panel") {
		t.Errorf("the title must name the detail panel: %q", title)
	}
	if !strings.Contains(v, "── Items of the detail panel ") || !strings.Contains(v, "back to the table") {
		t.Errorf("the help of the detail panel must list its keys:\n%s", v)
	}
	for _, group := range []string{"Navigation", "View", "Repository", "Batch", "Operations view", "Symbols"} {
		if strings.Contains(v, "── "+group+" ") {
			t.Errorf("the help of the detail panel must not list the group %q", group)
		}
	}
	keys(m, "esc")
	if m.mode != modeDetail {
		t.Errorf("closing the help must return to the detail panel: mode %v", m.mode)
	}
}

// TestHelpListsEveryKeyOnOnePage checks that the page of all keys still
// lists every binding, from the table and from the detail panel, and no
// legend.
func TestHelpListsEveryKeyOnOnePage(t *testing.T) {
	for name, open := range map[string][]string{"table": {"?", "tab"}, "detail panel": {"c", "?", "tab"}} {
		m := stepModel(t)
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 80})
		keys(m, open...)
		v := helpText(m)
		if title := helpTitle(m); !strings.Contains(title, "Help ─ all keys") {
			t.Errorf("%s: Tab must show the page of all keys: %q", name, title)
		}
		for _, g := range bindings {
			if !strings.Contains(v, "── "+g.Title+" ") {
				t.Errorf("%s: the page of all keys must list the group %q", name, g.Title)
			}
			for _, b := range g.Bindings {
				if !strings.Contains(v, "["+b.Keys+"]") || !strings.Contains(v, b.Action) {
					t.Errorf("%s: the page of all keys must list %q (%s)", name, b.Keys, b.Action)
				}
			}
		}
		if strings.Contains(v, "Health column") || strings.Contains(v, "── Symbols") {
			t.Errorf("%s: the page of all keys must not have a legend:\n%s", name, v)
		}
	}
}

// TestHelpNamesTheItemsOfTheDetailPanel checks that the keys that lead into
// the detail panel name all kinds of its items, not only commits, and that
// Shift+Tab leads to the last list.
func TestHelpNamesTheItemsOfTheDetailPanel(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 80})
	keys(m, "?")
	v := helpText(m)
	for _, want := range []string{"inspect files, commits, and branches", "inspect the last list of the panel"} {
		if !strings.Contains(v, want) {
			t.Errorf("the help must say %q:\n%s", want, v)
		}
	}
}

// TestHelpOfTheTableFitsTheScreen checks what the page of the context is
// for: in a terminal of 120×30, the keys of the table show without
// scrolling.
func TestHelpOfTheTableFitsTheScreen(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	keys(m, "?")
	if p := helpPosition(m); p != "" {
		t.Errorf("the keys of the table must fit 120×30: %q\n%s", p, ansi.Strip(m.View()))
	}
}

// TestHelpExplainsTheSymbolsOnAPageOfTheirOwn checks that Tab shows the
// legends of the health column and of the other symbols without the keys.
func TestHelpExplainsTheSymbolsOnAPageOfTheirOwn(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 80})
	for _, set := range []string{"unicode", "nerd", "ascii"} {
		m.icons = iconSet(set)
		keys(m, "?", "tab", "tab")
		v := ansi.Strip(m.View())
		if !strings.Contains(v, "Health column") {
			t.Fatalf("%s: the help must have a health legend:\n%s", set, v)
		}
		for _, legend := range [][]Binding{m.icons.healthLegend(), m.icons.legend()} {
			for _, b := range legend {
				if !strings.Contains(v, b.Keys) || !strings.Contains(v, b.Action) {
					t.Errorf("%s: the help must explain %q (%s)", set, b.Keys, b.Action)
				}
			}
		}
		if strings.Contains(v, "Navigation") || strings.Contains(v, "previous row") {
			t.Errorf("%s: the page of the symbols must not list keys:\n%s", set, v)
		}
		keys(m, "esc")
	}
}

// TestHelpTurnsItsPagesInACircle checks that Tab reaches the first page
// after the last one and Shift+Tab the last one before the first.
func TestHelpTurnsItsPagesInACircle(t *testing.T) {
	m := newModel(t)
	keys(m, "?")
	first := helpTitle(m)
	seen := map[string]bool{first: true}
	for keys(m, "tab"); helpTitle(m) != first; keys(m, "tab") {
		if seen[helpTitle(m)] {
			t.Fatalf("Tab must show every page once before the first: %q twice", helpTitle(m))
		}
		seen[helpTitle(m)] = true
	}
	if len(seen) < 2 {
		t.Fatalf("the help must have more than one page: %v", seen)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	last := helpTitle(m)
	if last == first || m.mode != modeHelp {
		t.Fatalf("Shift+Tab must show the last page: %q, mode %v", last, m.mode)
	}
	keys(m, "tab")
	if got := helpTitle(m); got != first {
		t.Errorf("Tab on the last page must show the first: %q", got)
	}
}

// TestHelpStartsAPageAtItsTop checks that a page does not inherit the
// scroll position of the page before.
func TestHelpStartsAPageAtItsTop(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	keys(m, "?", "pgdown")
	if p := helpPosition(m); p == "" || strings.HasPrefix(p, "lines 1–") {
		t.Fatalf("the help must have scrolled: %q", p)
	}
	keys(m, "tab")
	if p := helpPosition(m); !strings.HasPrefix(p, "lines 1–") {
		t.Errorf("the next page must start at its top: %q", p)
	}
}

// TestHelpNamesItsPageAndTheNext checks that the title names the page shown
// and the footer the page that Tab shows.
func TestHelpNamesItsPageAndTheNext(t *testing.T) {
	m := newModel(t)
	keys(m, "?")
	for i, page := range []struct{ title, next string }{
		{"Help ─ table", "[Tab] all keys"}, {"Help ─ all keys", "[Tab] symbols"}, {"Help ─ symbols", "[Tab] table"},
	} {
		if title, footer := helpTitle(m), ansi.Strip(m.footerLine()); !strings.Contains(title, page.title) || !strings.Contains(footer, page.next) {
			t.Errorf("page %d: title %q, footer %q, want %q and %q", i+1, title, footer, page.title, page.next)
		}
		keys(m, "tab")
	}
}

// TestHelpOpensOnItsFirstPageAgain checks that the page is not kept after
// the help was closed.
func TestHelpOpensOnItsFirstPageAgain(t *testing.T) {
	m := newModel(t)
	keys(m, "?")
	first := helpTitle(m)
	keys(m, "tab", "esc", "?")
	if got := helpTitle(m); got != first {
		t.Errorf("the help must open on its first page: %q, want %q", got, first)
	}
}

// TestHelpKeepsItsWidthBetweenPages checks that the frame does not jump
// while paging, in a wide and in a narrow terminal.
func TestHelpKeepsItsWidthBetweenPages(t *testing.T) {
	m := newModel(t)
	for _, width := range []int{200, 90} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
		keys(m, "?")
		first := helpTitle(m)
		for keys(m, "tab"); helpTitle(m) != first; keys(m, "tab") {
			if w, want := ansi.StringWidth(helpTitle(m)), ansi.StringWidth(first); w != want {
				t.Errorf("width %d: %q is %d columns wide, the first page %d", width, helpTitle(m), w, want)
			}
		}
		keys(m, "esc")
	}
}

// TestBindingsDocumented keeps docs/usage.md in step with the help
// view: every key of a help group appears in the first column of the
// documentation section with the same title.
func TestBindingsDocumented(t *testing.T) {
	data, err := os.ReadFile("../../docs/usage.md")
	if err != nil {
		t.Fatal(err)
	}
	sections := map[string]map[string]bool{}
	var keys map[string]bool
	for _, line := range strings.Split(string(data), "\n") {
		if title, ok := strings.CutPrefix(line, "## "); ok {
			keys = map[string]bool{}
			sections[title] = keys
			continue
		}
		if keys == nil || !strings.HasPrefix(line, "| `") {
			continue
		}
		cell := strings.Split(line, "|")[1]
		for _, part := range strings.Split(cell, "`")[1:] {
			keys[part] = true
		}
	}
	aliases := strings.NewReplacer("S-Tab", "Shift+Tab")
	for _, g := range bindings {
		doc, ok := sections[g.Title]
		if !ok {
			t.Errorf("docs/usage.md has no section %q", g.Title)
			continue
		}
		for _, b := range g.Bindings {
			for _, k := range strings.FieldsFunc(aliases.Replace(b.Keys), func(r rune) bool { return r == '/' || r == '…' }) {
				if k = strings.TrimSpace(k); !doc[k] {
					t.Errorf("section %q of docs/usage.md does not document key %q", g.Title, k)
				}
			}
		}
	}
}

func TestFailedInspectionAppliesPartialStateAndJobError(t *testing.T) {
	m := newModel(t)
	id := m.repos[0].ID
	ev := inspectionEvent(m, id, app.InspectionPayload{Generation: 5, Inspection: domain.Inspection{
		Stashes: domain.KnownValue(2)}})
	ev.events[0].Result.Status = domain.StatusFailed
	ev.events[0].Result.Error = errors.New("timed out after 1s")
	m.Update(ev)
	r := m.repo(id)
	if r.Inspected.Err == nil || r.Inspected.Err.Error() != "timed out after 1s" || r.Stashes.Value != 2 {
		t.Fatalf("err=%v stashes=%v", r.Inspected.Err, r.Stashes)
	}
	if m.pendingInspect() != 0 || len(m.routes) != 0 {
		t.Fatalf("finished inspection batch must be forgotten: pending=%d routes=%d", m.pendingInspect(), len(m.routes))
	}
}

// copyModel returns a model whose only repository is r, with a fake
// clipboard that records the copied texts or fails with err.
func copyModel(t *testing.T, r domain.Repository, err error) (*Model, *[]string) {
	t.Helper()
	m := newModel(t)
	r.PrimaryRemote = domain.SelectPrimaryRemote(r.Remotes, "")
	m.Update(inventoryMsg{result: inventory.Result{Repositories: []domain.Repository{r}}})
	var copied []string
	m.clipboard = func(_ context.Context, text string) (string, error) {
		if err != nil {
			return "", err
		}
		copied = append(copied, text)
		return "fake-copy", nil
	}
	return m, &copied
}

// copyEntry opens the copy menu, moves down n entries, and presses Enter,
// delivering the result of the copy command.
func copyEntry(m *Model, n int) {
	keys(m, "y")
	for range n {
		keys(m, "j")
	}
	if cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
		m.Update(cmd())
	}
}

func copyRepo() domain.Repository {
	r := repo("api", "Work", false)
	r.Location.WorktreeRoot = "/r/api"
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main", CommitID: "abc"})
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@host:o/api.git"}})
	return r
}

func TestCopyMenuCopiesRepositoryValues(t *testing.T) {
	m, copied := copyModel(t, copyRepo(), nil)
	keys(m, "y")
	view := ansi.Strip(m.View())
	for _, want := range []string{"Copy ─ api", "Path", "/r/api", "Branch", "main", "Remote URL", "git@host:o/api.git",
		"Web URL", "https://host/o/api"} {
		if !strings.Contains(view, want) {
			t.Errorf("copy menu lacks %q", want)
		}
	}
	keys(m, "esc")
	for i, want := range []string{"/r/api", "main", "git@host:o/api.git", "https://host/o/api"} {
		copyEntry(m, i)
		if m.mode != modeNormal || len(*copied) != i+1 || (*copied)[i] != want {
			t.Fatalf("entry %d: mode %v, copied %q", i, m.mode, *copied)
		}
		if !strings.Contains(m.message, want) || !strings.Contains(m.message, "fake-copy") || m.messageErr {
			t.Errorf("entry %d: message %q", i, m.message)
		}
	}
}

func TestCopyOnlyOnRepositoryRows(t *testing.T) {
	m, _ := copyModel(t, copyRepo(), nil)
	if h := strings.Join(m.normalHints(), " "); !strings.Contains(h, "y copy") {
		t.Errorf("hints on a repository row = %q", h)
	}
	keys(m, "v")
	if m.currentRow().count == 0 {
		t.Fatal("tree view must start on the family row")
	}
	keys(m, "y")
	if m.mode != modeNormal {
		t.Fatal("y on a family row must not open the copy menu")
	}
	if h := strings.Join(m.normalHints(), " "); strings.Contains(h, "copy") {
		t.Errorf("hints on a family row = %q", h)
	}
}

func TestCopyUnavailableEntries(t *testing.T) {
	cases := []struct {
		name  string
		edit  func(r *domain.Repository)
		entry int
		want  string
	}{
		{"detached", func(r *domain.Repository) { r.Head.Value = domain.HeadState{CommitID: "abc", Detached: true} }, 1, "detached HEAD"},
		{"head unknown", func(r *domain.Repository) { r.Head = domain.Known[domain.HeadState]{} }, 1, "branch unknown"},
		{"no remote", func(r *domain.Repository) { r.Remotes = domain.KnownValue([]domain.Remote{}) }, 2, "no remote configured"},
		{"remotes unknown", func(r *domain.Repository) { r.Remotes = domain.Known[[]domain.Remote]{} }, 2, "remotes unknown"},
		{"no web URL", func(r *domain.Repository) {
			r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "/srv/git/api.git"}})
		}, 3, "no web URL for this remote"},
		{"control characters", func(r *domain.Repository) { r.Location.WorktreeRoot = "/r/a\nb" }, 0, "control characters"},
	}
	for _, tc := range cases {
		r := copyRepo()
		tc.edit(&r)
		m, copied := copyModel(t, r, nil)
		keys(m, "y")
		if view := ansi.Strip(m.View()); !strings.Contains(view, tc.want) {
			t.Errorf("%s: menu does not show %q", tc.name, tc.want)
		}
		keys(m, "esc")
		copyEntry(m, tc.entry)
		if len(*copied) != 0 || !m.messageErr || !strings.Contains(m.message, tc.want) {
			t.Errorf("%s: copied %q, message %q", tc.name, *copied, m.message)
		}
	}
}

func TestCopyUnbornBranch(t *testing.T) {
	r := copyRepo()
	r.Head = domain.KnownValue(domain.HeadState{Branch: "trunk", Unborn: true})
	m, copied := copyModel(t, r, nil)
	copyEntry(m, 1)
	if len(*copied) != 1 || (*copied)[0] != "trunk" {
		t.Fatalf("copied %q", *copied)
	}
}

func TestCopyRemoteURLWithoutCredentials(t *testing.T) {
	r := copyRepo()
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "https://user:s3cret@host/o/api.git"}})
	m, copied := copyModel(t, r, nil)
	keys(m, "y")
	menu := m.View()
	keys(m, "esc")
	copyEntry(m, 2)
	copyEntry(m, 3)
	if strings.Join(*copied, " ") != "https://host/o/api.git https://host/o/api" {
		t.Fatalf("copied %q", *copied)
	}
	if strings.Contains(menu+m.message, "s3cret") {
		t.Fatal("the token must not be shown")
	}
}

func TestCopyReportsClipboardErrors(t *testing.T) {
	m, _ := copyModel(t, copyRepo(), errors.New("no clipboard tool found (xclip, xsel)"))
	copyEntry(m, 0)
	if !m.messageErr || !strings.Contains(m.message, "no clipboard tool found (xclip, xsel)") {
		t.Fatalf("message %q", m.message)
	}
}

// cleanupModel opens the branch cleanup preview with rows that are already
// read, in a terminal of the given size, at a fixed clock.
func cleanupModel(t *testing.T, width, height int, rows ...app.CleanupCandidate) *Model {
	t.Helper()
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	r := cleanupFixtureRepo()
	for i := range rows {
		rows[i].Repository = r
	}
	m.cleanup = &cleanupPreview{read: []domain.Repository{r}, plans: [][]app.CleanupCandidate{rows}, done: []bool{true}}
	m.mode, m.overlayIdx = modeCleanupPreview, 0
	return m
}

// cleanupFixtureRepo is fetched two hours before the clock of cleanupModel.
func cleanupFixtureRepo() domain.Repository {
	fetched := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	return domain.Repository{ID: "/r/loyalty", StoreID: "/r/loyalty/.git", Name: "loyalty", Availability: domain.Available,
		PrimaryRemote: &domain.Remote{Name: "origin"}, LastFetch: domain.KnownValue(&fetched)}
}

// cleanupLine returns the line of the view that contains s.
func cleanupLine(t *testing.T, m *Model, s string) string {
	t.Helper()
	v := ansi.Strip(m.View())
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, s) {
			return l
		}
	}
	t.Fatalf("no line with %q:\n%s", s, v)
	return ""
}

func TestCleanupPreviewShowsServerMergeAndAge(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	m := cleanupModel(t, 120, 30,
		app.CleanupCandidate{Branch: "feature/tier-badges", CommitID: "c1", RefDelete: true, Server: app.ServerGone,
			Merge: app.MergedByContent, Upstream: "origin/feature/tier-badges", Default: "origin/main",
			CommitTime: now.Add(-5 * 24 * time.Hour)},
		app.CleanupCandidate{Branch: "chore/old-script", CommitID: "c2", Server: app.ServerNone,
			Merge: app.MergedByAncestry, Default: "origin/main", CommitTime: now.AddDate(-2, 0, -1)},
		app.CleanupCandidate{Branch: "release/2026.08", CommitID: "c3", Server: app.ServerExists, Merge: app.MergedByAncestry,
			Upstream: "origin/release/2026.08", Default: "origin/main", CommitTime: now.Add(-90 * 24 * time.Hour),
			Reason: app.Reason{Label: "on server", Text: "upstream origin/release/2026.08 still exists"}},
		app.CleanupCandidate{Branch: "feature/abandoned", CommitID: "c4", Server: app.ServerGone, Merge: app.NotMerged,
			Upstream: "origin/feature/abandoned", Default: "origin/main", CommitTime: now.Add(-3 * time.Hour),
			Reason: app.Reason{Label: "changes left", Text: "upstream gone, changes not in origin/main"}},
		app.CleanupCandidate{Branch: "feature/old-git", CommitID: "c5", Server: app.ServerGone, Merge: app.MergeUnchecked,
			Upstream: "origin/feature/old-git", Default: "origin/main", CommitTime: now.Add(-10 * time.Minute),
			Reason: app.Reason{Label: "needs Git 2.38", Text: "upstream gone; squash check needs Git 2.38"}},
	)
	if l := cleanupLine(t, m, "Server"); !regexp.MustCompile(`Server\s+Merge\s+Age\s+Reason`).MatchString(l) {
		t.Fatalf("header = %q", l)
	}
	for branch, want := range map[string]string{
		"feature/tier-badges": `│ loyalty\s+feature/tier-badges\s+gone\s+by content\s+5d`,
		"chore/old-script":    `│ loyalty\s+chore/old-script\s+none\s+merged\s+2y`,
		"release/2026.08":     `│ loyalty\s+release/2026.08\s+exists\s+merged\s+3mo\s+on server$`,
		"feature/abandoned":   `│ loyalty\s+feature/abandoned\s+gone\s+not merged\s+3h\s+changes left$`,
		"feature/old-git":     `│ loyalty\s+feature/old-git\s+gone\s+unchecked\s+10m\s+needs Git 2.38$`,
	} {
		if l := strings.TrimRight(cleanupLine(t, m, branch), " │"); !regexp.MustCompile(want).MatchString(l) {
			t.Errorf("%s: %q does not match %s", branch, l, want)
		}
	}
}

// TestCleanupPreviewShowsTheLabel checks that a row with columns ends with
// the label of its reason, also the longest of a kept branch, and leaves
// out the text.
func TestCleanupPreviewShowsTheLabel(t *testing.T) {
	labels := []string{"checked out", "pinned", "needs Git 2.38", "changes left", "rebasing", "bisecting", "unpushed",
		"on server", "no own commits", "update first", "search limit", "partial clone", "not merged", "alias"}
	var rows []app.CleanupCandidate
	for i, label := range labels {
		rows = append(rows, app.CleanupCandidate{Branch: fmt.Sprintf("branch-%d", i),
			CommitID: "c", Server: app.ServerExists, Merge: app.MergedByAncestry,
			Reason: app.Reason{Label: label, Text: "a full reason that is much too long to fit into the row of the preview"}})
	}
	// The dialog is 100 columns wide, its narrowest width with columns.
	m := cleanupModel(t, 104, 40, rows...)
	for i, label := range labels {
		l := strings.TrimRight(cleanupLine(t, m, fmt.Sprintf(" branch-%d ", i)), " │")
		if !strings.HasSuffix(l, "  "+label) || strings.Contains(l, "full reason") {
			t.Errorf("row %q must end with %q", l, label)
		}
	}
}

// TestCleanupNamesAKeptBranchAlikeInPreviewAndOperations checks that the
// operations view shows a kept branch with the label of the preview, not
// with the start of its full reason.
func TestCleanupNamesAKeptBranchAlikeInPreviewAndOperations(t *testing.T) {
	m := cleanupModel(t, 120, 40,
		app.CleanupCandidate{Branch: "feature/done", CommitID: "c1", Server: app.ServerNone, Merge: app.MergedByAncestry},
		app.CleanupCandidate{Branch: "feature/partner-api", CommitID: "c2", Server: app.ServerExists, Merge: app.MergedByAncestry,
			Upstream: "origin/feature/partner-api",
			Reason:   app.Reason{Label: "unpushed", Text: "has commits not pushed to origin/feature/partner-api"}})
	offline(m)
	if l := strings.TrimRight(cleanupLine(t, m, " feature/partner-api "), " │"); !strings.HasSuffix(l, "  unpushed") {
		t.Fatalf("the preview must end the row with the label: %q", l)
	}
	keys(m, "enter")
	if m.mode != modeOperations {
		t.Fatalf("mode = %v, message %q; want the operations view", m.mode, m.message)
	}
	l := strings.TrimRight(cleanupLine(t, m, " feature/partner-api "), " │")
	if !strings.HasSuffix(l, " unpushed") || strings.Contains(l, "has commits") {
		t.Fatalf("the operations view must name the kept branch like the preview: %q", l)
	}
}

func TestCleanupPreviewLeavesOutColumnsWhenNarrow(t *testing.T) {
	m := cleanupModel(t, 80, 30, app.CleanupCandidate{Branch: "release/2026.08", CommitID: "c1",
		Server: app.ServerExists, Merge: app.MergedByAncestry, Upstream: "origin/release/2026.08",
		Default: "origin/main", Reason: app.Reason{Label: "on server", Text: "upstream origin/release/2026.08 still exists"}})
	v := ansi.Strip(m.View())
	if strings.Contains(v, "Server") || !regexp.MustCompile(`release/2026.08\s+upstream origin/rel`).MatchString(cleanupLine(t, m, "release/2026.08")) {
		t.Fatalf("a narrow preview must show the reason without columns:\n%s", v)
	}
}

// finishedRow is a merged branch that is checked out and finished: the
// worktree switches to main, fast-forwarded from m0 to d0, first.
func finishedRow() app.CleanupCandidate {
	return app.CleanupCandidate{Branch: "feature/done", CommitID: "c1c1c1c1", Server: app.ServerGone,
		Merge: app.MergedByAncestry, Upstream: "origin/feature/done", Default: "origin/main",
		Switch: app.CleanupSwitch{Branch: "main", From: "m0m0m0m0m0", To: "d0d0d0d0d0"}}
}

func TestCleanupPreviewMarksAFinishedBranch(t *testing.T) {
	m := cleanupModel(t, 120, 30, finishedRow(),
		app.CleanupCandidate{Branch: "chore/old-script", CommitID: "c2", Merge: app.MergedByAncestry, Default: "origin/main"})
	if l := strings.TrimRight(cleanupLine(t, m, "feature/done"), " │"); !strings.HasSuffix(l, "  after switch") {
		t.Errorf("row %q must end with after switch", l)
	}
	if l := strings.TrimRight(cleanupLine(t, m, "chore/old-script"), " │"); strings.Contains(l, "switch") {
		t.Errorf("row %q must not mention a switch", l)
	}
	m = cleanupModel(t, 80, 30, finishedRow())
	if l := cleanupLine(t, m, "feature/done"); !strings.Contains(l, "feature/done  after switching to main") {
		t.Errorf("narrow row %q must name the switch", l)
	}
}

func TestCleanupPreviewCountsFinishedBranches(t *testing.T) {
	other := app.CleanupCandidate{Branch: "chore/old-script", CommitID: "c2", Merge: app.MergedByAncestry, Default: "origin/main"}
	m := cleanupModel(t, 120, 30, finishedRow(), other)
	cleanupLine(t, m, "Delete 2 merged branches in loyalty?")
	cleanupLine(t, m, "1 of them after switching its worktree to the default branch.")
	m = cleanupModel(t, 120, 30, finishedRow(), func() app.CleanupCandidate { c := finishedRow(); c.Branch = "fix/done"; return c }())
	cleanupLine(t, m, "2 of them after switching their worktrees to the default branch.")
	m = cleanupModel(t, 120, 30, other)
	if v := ansi.Strip(m.View()); strings.Contains(v, "after switching") {
		t.Errorf("the question must not mention a switch without one:\n%s", v)
	}
}

func TestCleanupPreviewDetailNamesTheSwitch(t *testing.T) {
	m := cleanupModel(t, 120, 40, finishedRow())
	wantDetail(t, m, map[string]string{"decision  ": "switch to main, fast-forwarded to d0d0d0d, then delete: git branch -d"})
	row := finishedRow()
	row.Switch.From, row.RefDelete = row.Switch.To, true
	m = cleanupModel(t, 120, 40, row)
	wantDetail(t, m, map[string]string{"decision  ": "switch to main, then delete: compare-and-delete at c1c1c1c"})
}

// cleanupDetailRows are a squash-merged branch, a merged branch without
// upstream, and a kept branch, in the order of the preview.
func cleanupDetailRows() []app.CleanupCandidate {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	return []app.CleanupCandidate{
		{Branch: "feature/tier-badges", CommitID: "3f2a91c0ffee", ContainedIn: "9b1e2d4abcdef", RefDelete: true, Server: app.ServerGone,
			Merge: app.MergedByContent, Upstream: "origin/feature/tier-badges", Default: "origin/main",
			CommitTime: now.Add(-5 * 24 * time.Hour), Subject: "Show badges in the header"},
		{Branch: "chore/old-script", CommitID: "a1b2c3d4", Server: app.ServerNone, Merge: app.MergedByAncestry,
			Default: "origin/main", CommitTime: now.Add(-3 * time.Hour), Subject: "Add an import script"},
		{Branch: "feature/partner-api", CommitID: "77e1a0b2", Server: app.ServerExists, Merge: app.MergedByAncestry,
			Upstream: "origin/feature/partner-api", Default: "origin/main", CommitTime: now.Add(-24 * time.Hour),
			Subject: "Document the partner API", Reason: app.Reason{Label: "unpushed",
				Text: "has commits not pushed to origin/feature/partner-api"}},
	}
}

// wantDetail checks that each label of the detail block is followed by its
// value on the same line.
func wantDetail(t *testing.T, m *Model, want map[string]string) {
	t.Helper()
	for label, value := range want {
		if l := cleanupLine(t, m, label); !strings.Contains(l, value) {
			t.Errorf("%s: %q lacks %q", label, l, value)
		}
	}
}

func TestCleanupPreviewDetailDescribesTheSelectedBranch(t *testing.T) {
	m := cleanupModel(t, 120, 40, cleanupDetailRows()...)
	wantDetail(t, m, map[string]string{
		"feature/tier-badges in loyalty": "feature/tier-badges in loyalty",
		"upstream  ":                     "gone as of the last fetch (2h ago): origin/feature/tier-badges",
		"default   ":                     "origin/main had all its changes at 9b1e2d4, by content (squash or rebase merge)",
		"commit    ":                     "5d · 3f2a91c Show badges in the header",
		"decision  ":                     "delete: compare-and-delete at 3f2a91c",
	})
}

func TestCleanupPreviewDetailFollowsTheSelection(t *testing.T) {
	m := cleanupModel(t, 120, 40, cleanupDetailRows()...)
	keys(m, "j")
	wantDetail(t, m, map[string]string{
		"chore/old-script in loyalty": "chore/old-script in loyalty",
		"upstream  ":                  "none",
		"default   ":                  "origin/main contains the branch",
		"commit    ":                  "3h · a1b2c3d Add an import script",
		"decision  ":                  "delete: git branch -d",
	})
	keys(m, "j")
	wantDetail(t, m, map[string]string{
		"upstream  ": "exists as of the last fetch (2h ago): origin/feature/partner-api",
		"decision  ": "keep: has commits not pushed to origin/feature/partner-api",
	})
	keys(m, "k")
	wantDetail(t, m, map[string]string{"decision  ": "delete: git branch -d"})
}

func TestCleanupPreviewKeepsItsHeight(t *testing.T) {
	rows := append(cleanupDetailRows(), app.CleanupCandidate{Reason: app.Reason{Label: "no remote", Text: "no remote; the default branch is unknown"}})
	m := cleanupModel(t, 120, 40, rows...)
	height := len(m.modal(36))
	for range rows {
		keys(m, "j")
		if h := len(m.modal(36)); h != height {
			t.Fatalf("row %d: height %d, want %d", m.overlayIdx, h, height)
		}
	}
}

func TestCleanupPreviewDetailDescribesARepositoryRow(t *testing.T) {
	m := cleanupModel(t, 120, 40, app.CleanupCandidate{
		Reason: app.Reason{Label: "default unknown",
			Text: "default branch unknown: refs/remotes/origin/HEAD is not set; run git remote set-head origin --auto"}})
	wantDetail(t, m, map[string]string{"remote    ": "origin", "fetched   ": "2h ago", "decision  ": "keep: default branch unknown"})
	// The decision wraps below its label, so the remedy is shown in full;
	// a hyphen may end a line.
	if l := cleanupLine(t, m, "decision  ") + cleanupLine(t, m, "--auto"); !strings.Contains(l, "run git remote") ||
		!regexp.MustCompile(`set-(\s*│\s*)*head origin --auto`).MatchString(l) {
		t.Errorf("remedy = %q", l)
	}
	if strings.Contains(ansi.Strip(m.View()), "upstream  ") {
		t.Fatal("a repository row has no upstream")
	}
}

func TestCleanupPreviewShowsNoDetailWithoutRows(t *testing.T) {
	m := cleanupModel(t, 120, 40, cleanupDetailRows()...)
	m.cleanup.pending = 1
	if v := ansi.Strip(m.View()); strings.Contains(v, "decision  ") {
		t.Fatalf("no detail while reading:\n%s", v)
	}
	m = cleanupModel(t, 120, 40)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "No merged branches") || strings.Contains(v, "decision  ") {
		t.Fatalf("no detail without rows:\n%s", v)
	}
}

func TestCleanupPreviewDropsTheDetailInAShortTerminal(t *testing.T) {
	rows := cleanupDetailRows()
	for i := range 4 {
		rows = append(rows, app.CleanupCandidate{Branch: fmt.Sprintf("kept-%d", i), CommitID: "k", Reason: app.Reason{Label: "pinned", Text: "pinned"}})
	}
	if v := ansi.Strip(cleanupModel(t, 120, 40, rows...).View()); !strings.Contains(v, "decision  ") {
		t.Fatalf("a tall terminal shows the detail:\n%s", v)
	}
	m := cleanupModel(t, 120, 18, rows...)
	v := ansi.Strip(m.View())
	listed := 0
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, "│ loyalty ") {
			listed++
		}
	}
	for _, label := range []string{"upstream  ", "default   ", "commit    ", "decision  "} {
		if strings.Contains(v, label) {
			t.Fatalf("the detail must be left out entirely, found %q:\n%s", label, v)
		}
	}
	if listed < 3 {
		t.Fatalf("the list must keep at least three rows, got %d:\n%s", listed, v)
	}
}

// updatable returns an inspected repository on main that is 2 commits
// behind origin/main.
func updatable(name string) domain.Repository {
	fetched := time.Now().Add(-2 * time.Hour)
	return domain.Repository{
		ID: domain.RepositoryID("/r/" + name), StoreID: domain.StoreID("/r/" + name + "/.git"), Name: name,
		Availability: domain.Available, Inspected: domain.InspectionInfo{FinishedAt: time.Now(), Generation: 1},
		Inspection: domain.Inspection{
			Head:      domain.KnownValue(domain.HeadState{Branch: "main", CommitID: "abc1234"}),
			Operation: domain.KnownValue(domain.NoOperation),
			Worktree:  domain.KnownValue(domain.WorktreeState{UntrackedChecked: true}),
			Upstream:  domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main", CommitID: "up1", Behind: 2}),
		},
		LastFetch: domain.KnownValue(&fetched),
	}
}

// keptBranch returns a pinned branch of r that the update keeps.
func keptBranch(r domain.Repository, name string, ahead, behind int, label, text string) app.BranchUpdate {
	return app.BranchUpdate{Repository: r, Branch: name, Upstream: "origin/" + name, Ahead: ahead, Behind: behind,
		Reason: app.Reason{Label: label, Text: text}}
}

// previewLines opens the update confirmation for repos and branches and
// returns its body at the content width iw with selected as the selected
// row.
func previewLines(m *Model, iw, selected int, branches []app.BranchUpdate, repos ...domain.Repository) []string {
	ok, skip := app.PlanUpdate(repos, func(domain.StoreID) string { return "" })
	m.preview = &updatePreview{ok: ok, skip: skip, branches: branches}
	m.mode, m.overlayIdx = modeUpdatePreview, selected
	_, lines := m.viewUpdatePreview(iw, 40)
	for i, l := range lines {
		lines[i] = ansi.Strip(l)
	}
	return lines
}

func linesWith(lines []string, s string) []string {
	var out []string
	for _, l := range lines {
		if strings.Contains(l, s) {
			out = append(out, l)
		}
	}
	return out
}

func divergedRepo() domain.Repository {
	r := updatable("billing")
	r.Upstream.Value.Ahead, r.Upstream.Value.Behind = 2, 5
	return r
}

func TestUpdatePreviewRowShowsCountsAndLabel(t *testing.T) {
	m := newModel(t)
	lines := previewLines(m, 96, 1, nil, updatable("api"), divergedRepo())
	row := slices.DeleteFunc(linesWith(lines, "billing "), func(l string) bool { return !strings.HasPrefix(l, "billing ") })
	if len(row) != 1 || !strings.Contains(row[0], m.icons.ahead+"2 "+m.icons.behind+"5") ||
		!strings.HasSuffix(strings.TrimRight(row[0], " "), " diverged") {
		t.Fatalf("row = %q", row)
	}
}

func TestUpdatePreviewShowsTheReasonOfTheSelectedRow(t *testing.T) {
	m := newModel(t)
	r := updatable("api")
	r.Upstream.Value.Behind = 0
	kept := keptBranch(r, "develop", 0, 2, "rebasing", "rebase in progress; finish or abort it first")
	lines := previewLines(m, 96, 0, []app.BranchUpdate{kept}, divergedRepo(), r)
	if got := linesWith(lines, "reason "); len(got) != 1 || !strings.Contains(got[0], "reason    diverged from origin/main: 2 local") {
		t.Fatalf("blocked row:\n%s", strings.Join(lines, "\n"))
	}
	// The kept branch follows the blocked repository in its group.
	lines = previewLines(m, 96, 1, []app.BranchUpdate{kept}, divergedRepo(), r)
	if got := linesWith(lines, "reason "); len(got) != 1 || !strings.Contains(got[0], "reason    rebase in progress; finish or abort it first") {
		t.Fatalf("kept branch:\n%s", strings.Join(lines, "\n"))
	}
}

func TestUpdatePreviewWrapsALongReasonToTwoLines(t *testing.T) {
	m := newModel(t)
	r := updatable("api")
	r.Inspected.Err = errors.New("inspection failed: " + strings.Repeat("very long message ", 20))
	lines := previewLines(m, 60, 0, nil, r)
	i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "reason ") })
	if i < 0 || i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], strings.Repeat(" ", 10)) || lines[i+1][10] == ' ' ||
		!strings.HasSuffix(lines[i+1], "…") ||
		(i+2 < len(lines) && strings.TrimSpace(lines[i+2]) != "") {
		t.Fatalf("the reason must take two lines and end with …:\n%s", strings.Join(lines, "\n"))
	}
}

func TestUpdatePreviewKeepsItsHeightWhileTheSelectionMoves(t *testing.T) {
	m := newModel(t)
	m.app.Config.UI.IncomingCommits = 0
	current := updatable("current")
	current.Upstream.Value.Behind = 0
	n := -1
	for sel := range 3 {
		lines := previewLines(m, 96, sel, nil, updatable("api"), divergedRepo(), current)
		if n >= 0 && len(lines) != n {
			t.Fatalf("row %d: %d lines, want %d:\n%s", sel, len(lines), n, strings.Join(lines, "\n"))
		}
		n = len(lines)
	}
}

func TestUpdatePreviewFitsNarrowTerminals(t *testing.T) {
	m := newModel(t)
	r := updatable("a-repository-with-a-long-name")
	r.Head.Value.Branch = "feature/long-branch-name"
	branches := []app.BranchUpdate{
		keptBranch(r, "release/2026.11-hotfix-for-the-provider", 1, 2, "diverged", "diverged"),
		keptBranch(r, "main", 0, 3, "local upstream", "upstream mirror is not a remote-tracking branch"),
	}
	lines := previewLines(m, 72, 0, branches, r, divergedRepo())
	for _, l := range lines {
		if w := ansi.StringWidth(l); w > 72 {
			t.Errorf("line is %d wide: %q", w, l)
		}
	}
	for _, want := range [][]string{{"release/", m.icons.ahead + "1 " + m.icons.behind + "2", "diverged"},
		{"main ", m.icons.behind + "3", "local upstream"}, {"billing", m.icons.ahead + "2 " + m.icons.behind + "5", "diverged"}} {
		row := linesWith(lines, want[0])
		if len(row) != 1 || !strings.Contains(row[0], want[1]+" ") || !strings.HasSuffix(row[0], " "+want[2]) {
			t.Errorf("no row %q with %q and %q:\n%s", want[0], want[1], want[2], strings.Join(lines, "\n"))
		}
	}
}

func TestUpdatePreviewWithoutBlockedRowsReservesNoReason(t *testing.T) {
	m := newModel(t)
	m.app.Config.UI.IncomingCommits = 0
	lines := previewLines(m, 96, 0, nil, updatable("api"))
	if last := lines[len(lines)-1]; !strings.Contains(last, "api") {
		t.Fatalf("the list must end the dialog:\n%s", strings.Join(lines, "\n"))
	}
}

func TestUpdatePreviewShowsIncomingCommitsBelowTheReason(t *testing.T) {
	m := newModel(t)
	lines := previewLines(m, 96, 0, nil, divergedRepo())
	reason := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "reason ") })
	incoming := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "Incoming to billing") })
	if reason < 0 || incoming < reason {
		t.Fatalf("reason at %d, incoming commits at %d:\n%s", reason, incoming, strings.Join(lines, "\n"))
	}

	// The commit lines are those of the detail panel, with the age at the
	// edge of the dialog.
	incomingFor(m, divergedRepo(), 1)
	lines = previewLines(m, 96, 0, nil, divergedRepo())
	l := linesWith(lines, "  change 0")
	if len(l) != 1 || !regexp.MustCompile(`^○ \S+  change 0 +1h$`).MatchString(l[0]) || ansi.StringWidth(l[0]) != 96 {
		t.Fatalf("incoming commit line = %q", l)
	}
}

func TestCleanupPreviewOffersDeletionOnlyForDeletableBranches(t *testing.T) {
	footer := func(m *Model) string {
		v := strings.Split(m.View(), "\n")
		return hintText(v[len(v)-1])
	}
	kept := app.CleanupCandidate{Branch: "release/1", CommitID: "c1", Server: app.ServerExists, Merge: app.MergedByAncestry,
		Reason: app.Reason{Label: "on server", Text: "upstream origin/release/1 still exists"}}
	deletable := app.CleanupCandidate{Branch: "feature/done", CommitID: "c2", Server: app.ServerNone, Merge: app.MergedByAncestry}
	for _, tc := range []struct {
		name    string
		rows    []app.CleanupCandidate
		loading bool
		offer   bool
	}{
		{"no rows", nil, false, false},
		{"only kept rows", []app.CleanupCandidate{kept}, false, false},
		{"a deletable row", []app.CleanupCandidate{kept, deletable}, false, true},
		// While reading, the rows are not known yet.
		{"reading", nil, true, true},
	} {
		m := cleanupModel(t, 120, 30, tc.rows...)
		if tc.loading {
			m.cleanup.pending = 1
		}
		f := footer(m)
		if strings.Contains(f, "Enter/y delete") != tc.offer {
			t.Errorf("%s: footer %q, want Enter/y delete offered: %v", tc.name, f, tc.offer)
		}
		if !strings.Contains(f, "Esc") {
			t.Errorf("%s: footer %q must offer Esc", tc.name, f)
		}
	}
}

// testCommit returns a commit whose IDs repeat c.
func testCommit(c byte, subject string) domain.CommitSummary {
	id := strings.Repeat(string(c), 40)
	return domain.CommitSummary{ID: id, ShortID: id[:7], Author: "Sam", Time: time.Now().Add(-time.Hour), Subject: subject}
}

// commitLists makes the selected repository list the incoming, outgoing,
// and recent commits from the caches of the model, so that no Git process
// reads them. The first outgoing commit is HEAD, so it is not repeated
// among the recent commits.
func commitLists(m *Model, incoming, outgoing, recent []domain.CommitSummary) *domain.Repository {
	r := &m.repos[m.index[m.current().ID]]
	r.Availability = domain.Available
	head, up := recent[0].ID, strings.Repeat("f", 40)
	if len(outgoing) > 0 {
		head = outgoing[0].ID
	}
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main", CommitID: head})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main", CommitID: up,
		Behind: len(incoming), Ahead: len(outgoing)})
	r.LastCommit = domain.KnownValue(&recent[0])
	m.incoming[incomingKey{r.ID, app.IncomingRange{Head: head, Upstream: up, Behind: len(incoming)}}] =
		incomingEntry{n: m.incomingCount(), commits: incoming}
	m.outgoing[outgoingKey{r.ID, app.OutgoingRange{Head: head, Upstream: up, Ahead: len(outgoing)}}] =
		incomingEntry{n: m.outgoingCount(), commits: outgoing}
	m.history[r.ID] = historyEntry{head: head, n: m.historyCount(), commits: recent}
	return r
}

var (
	in1, in2   = testCommit('1', "incoming new"), testCommit('2', "incoming old")
	out1       = testCommit('3', "outgoing work")
	old1, old2 = testCommit('4', "older one"), testCommit('5', "older two")
)

// focusModel returns a model whose selected repository lists two incoming,
// one outgoing, and two further recent commits.
func focusModel(t *testing.T) (*Model, *domain.Repository) {
	t.Helper()
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	r := commitLists(m, []domain.CommitSummary{in1, in2}, []domain.CommitSummary{out1}, []domain.CommitSummary{out1, old1, old2})
	return m, r
}

// itemsModel returns the model of focusModel whose repository also has two
// changes and another branch, so that every list of the panel has items.
func itemsModel(t *testing.T) (*Model, *domain.Repository) {
	t.Helper()
	m, r := focusModel(t)
	addItems(r)
	return m, r
}

// addItems gives r two changes and another branch.
func addItems(r *domain.Repository) {
	r.Worktree = domain.KnownValue(domain.WorktreeState{Staged: 1, Modified: 1, Untracked: 1, UntrackedChecked: true})
	r.Changes = domain.KnownValue(domain.ChangeList{Entries: []domain.Change{
		{Index: 'M', Worktree: 'M', Path: "src/app.go"}, {Index: '?', Worktree: '?', Path: "notes.md"}}})
	r.BranchPolicy.Enabled = true
	r.Branches = domain.KnownValue([]domain.BranchState{{Name: "wip", Upstream: "origin/wip", Ahead: 2,
		CommitID: strings.Repeat("9", 40), ShortID: "9999999", Author: "Ann", Subject: "wip work", CommitTime: time.Now().Add(-time.Hour)}})
}

func focusedKey(m *Model) string {
	if m.focus == nil {
		return ""
	}
	return m.focus.key
}

// TestDetailFocusMovesOverAllItems checks that the focus moves over the
// changes, the commits, and the other branches in the order of the panel.
func TestDetailFocusMovesOverAllItems(t *testing.T) {
	m, _ := itemsModel(t)
	keys(m, "c")
	if m.mode != modeDetail || focusedKey(m) != "change:src/app.go" {
		t.Fatalf("c must focus the first change: mode %v, item %q", m.mode, focusedKey(m))
	}
	for _, step := range []struct{ key, want string }{
		{"j", "untracked:notes.md"}, {"j", "commit:" + out1.ID}, {"j", "branch:wip"}, {"j", "commit:" + in1.ID},
		{"G", "commit:" + old2.ID}, {"g", "change:src/app.go"}, {"]", "commit:" + out1.ID}, {"]", "branch:wip"},
		{"]", "commit:" + in1.ID}, {"[", "branch:wip"}, {"[", "commit:" + out1.ID}, {"[", "change:src/app.go"},
	} {
		keys(m, step.key)
		if focusedKey(m) != step.want {
			t.Fatalf("after %s: focus on %q, want %q", step.key, focusedKey(m), step.want)
		}
	}
	keys(m, "esc")
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if focusedKey(m) != "commit:"+old1.ID {
		t.Errorf("Shift+Tab must focus the first item of the last section: %q", focusedKey(m))
	}
}

// TestFocusPassesAFileListedTwice checks that a path that git status lists
// twice, as a staged deletion and as untracked after git rm --cached, is
// two items that j passes.
func TestFocusPassesAFileListedTwice(t *testing.T) {
	m, r := itemsModel(t)
	r.Changes = domain.KnownValue(domain.ChangeList{Entries: []domain.Change{
		{Index: 'D', Worktree: '.', Path: "foo"}, {Index: '?', Worktree: '?', Path: "foo"}, {Index: '?', Worktree: '?', Path: "zzz"}}})
	keys(m, "c", "j", "j")
	if focusedKey(m) != "untracked:zzz" {
		t.Errorf("j must pass both entries of foo: focus on %q", focusedKey(m))
	}
}

// TestFocusedChangeBox checks that the box of a focused change shows its
// full path and its state in words.
func TestFocusedChangeBox(t *testing.T) {
	m, r := itemsModel(t)
	long := "internal/service/handlers/orders/very/deep/directory/create_order_handler_test.go"
	r.Changes = domain.KnownValue(domain.ChangeList{Entries: []domain.Change{
		{Index: 'M', Worktree: 'M', Path: "src/app.go"},
		{Index: 'R', Worktree: '.', Path: "new.go", OrigPath: "old.go"},
		{Index: 'U', Worktree: 'U', Path: "conflict.go", Conflict: true},
		{Index: '.', Worktree: 'M', Path: "lib", Submodule: true},
		{Index: '?', Worktree: '?', Path: long},
	}})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	keys(m, "c")
	for i, want := range [][]string{
		{"File", "src/app.go", "staged    modified", "worktree  modified", "partially staged"},
		{"new.go", "from      old.go", "staged    renamed"},
		{"conflict.go", "conflict  both modified"},
		{"lib", "worktree  modified", "submodule"},
		{"untracked", "create_order_handler_test.go"},
	} {
		v := ansi.Strip(m.View())
		for _, w := range want {
			if !strings.Contains(v, w) {
				t.Errorf("change %d: the box lacks %q:\n%s", i, w, v)
			}
		}
		if i == 1 && strings.Contains(v, "partially staged") {
			t.Errorf("a staged rename is not partially staged:\n%s", v)
		}
		keys(m, "j")
	}
}

// TestFocusedBranchBox checks that the box of a focused branch shows its
// upstream, its latest commit, and why it is listed.
func TestFocusedBranchBox(t *testing.T) {
	m, _ := itemsModel(t)
	keys(m, "c", "]", "]")
	if focusedKey(m) != "branch:wip" {
		t.Fatalf("focus on %q", focusedKey(m))
	}
	v := ansi.Strip(m.View())
	for _, want := range []string{"Branch wip", "branch    wip", "upstream  origin/wip", "2 commits ahead of its upstream, not pushed",
		"○ 9999999  wip work", "1h"} {
		if !strings.Contains(v, want) {
			t.Errorf("the branch box lacks %q:\n%s", want, v)
		}
	}
}

// TestFocusedItemActions checks Enter, y, and o on a change and a branch:
// the Git client, their own values to copy, and only the launchers of the
// repository.
func TestFocusedItemActions(t *testing.T) {
	m, r := itemsModel(t)
	m.app.GitClient = launcher.NewGitClient(config.GitClient{Command: []string{"true"}}, "")
	m.app.Launchers = launcher.NewCustom([]config.Launcher{shellLauncher, commitPageLauncher})
	r.Location.WorktreeRoot = "/w/api"
	keys(m, "c")
	if h := hintText(m.footerLine()); !strings.Contains(h, "Enter true") {
		t.Errorf("the footer must name the Git client on a change: %q", h)
	}
	keys(m, "y")
	v := ansi.Strip(m.View())
	for _, want := range []string{"Copy ─ src/app.go", "src/app.go", "/w/api/src/app.go"} {
		if !strings.Contains(v, want) {
			t.Errorf("the copy menu of a change lacks %q:\n%s", want, v)
		}
	}
	keys(m, "esc", "o")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Shell") || strings.Contains(v, "Commit page") {
		t.Errorf("a change must offer only the launchers of the repository:\n%s", v)
	}
	keys(m, "esc", "]", "]", "y")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Copy ─ wip") || !strings.Contains(v, "Branch") {
		t.Errorf("the copy menu of a branch must offer its name:\n%s", v)
	}
	keys(m, "esc")
	if cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil || m.ops.StoreActivity(r.StoreID) != "an interactive session" {
		t.Errorf("Enter on a branch must open the Git client: activity %q, message %q", m.ops.StoreActivity(r.StoreID), m.message)
	}
}

// TestFocusFollowsItsItem checks that the focus stays on a change after the
// list changes, moves to the top of its section when the change is gone,
// and returns to the table when no item is left.
func TestFocusFollowsItsItem(t *testing.T) {
	m, r := itemsModel(t)
	keys(m, "c", "j")
	r.Changes = domain.KnownValue(domain.ChangeList{Entries: []domain.Change{
		{Index: '.', Worktree: 'M', Path: "a.go"}, {Index: '?', Worktree: '?', Path: "notes.md"}}})
	m.Update(tickMsg{})
	if focusedKey(m) != "untracked:notes.md" {
		t.Fatalf("the focus must stay on its change: %q", focusedKey(m))
	}
	r.Changes = domain.KnownValue(domain.ChangeList{Entries: []domain.Change{{Index: '.', Worktree: 'M', Path: "a.go"}}})
	m.Update(tickMsg{})
	if focusedKey(m) != "change:a.go" {
		t.Fatalf("a change that is gone moves the focus to the top of its section: %q", focusedKey(m))
	}
	r.Availability = domain.NotARepository
	m.Update(tickMsg{})
	if m.mode != modeNormal || m.focus != nil {
		t.Fatalf("without items, the focus returns to the table: mode %v", m.mode)
	}
}

// TestFocusedPanelHighlightsAChange checks that a focused change is
// highlighted and scrolled into view.
func TestFocusedPanelHighlightsAChange(t *testing.T) {
	m, r := itemsModel(t)
	var cs []domain.Change
	for i := range 30 {
		cs = append(cs, domain.Change{Index: '.', Worktree: 'M', Path: fmt.Sprintf("file%02d.go", i)})
	}
	r.Changes = domain.KnownValue(domain.ChangeList{Entries: cs})
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 20})
	keys(m, "c")
	for range 25 {
		keys(m, "j")
	}
	box := ansi.Strip(strings.Join(m.detailsBox(56, 18), "\n"))
	if d := m.detailLines(r, 54); !strings.Contains(ansi.Strip(d.selected), "file25.go") || !strings.Contains(box, "file25.go") {
		t.Fatalf("the focused change must be selected and shown:\n%s", box)
	}
}

// stepModel returns a model with the available repositories api, dotfiles,
// and frontend; api and frontend have a change each, every one a commit.
func stepModel(t *testing.T) *Model {
	t.Helper()
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	for _, c := range []struct{ name, change string }{{"api", "a.go"}, {"dotfiles", ""}, {"frontend", "f.go"}} {
		r := m.repo(domain.RepositoryID("/r/" + c.name))
		r.Availability = domain.Available
		r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
		r.LastCommit = domain.KnownValue(&domain.CommitSummary{ID: c.name + "1", ShortID: c.name, Subject: "init " + c.name,
			Time: time.Now()})
		var cs []domain.Change
		if c.change != "" {
			cs = append(cs, domain.Change{Index: '.', Worktree: 'M', Path: c.change})
		}
		r.Worktree = domain.KnownValue(domain.WorktreeState{Modified: len(cs), UntrackedChecked: true})
		r.Changes = domain.KnownValue(domain.ChangeList{Entries: cs})
	}
	m.recompute()
	m.moveRepoCursor(slices.IndexFunc(m.rows, func(r repoRow) bool { return r.id == "/r/api" }))
	return m
}

// TestStepToTheNextRepositoryKeepsTheFocus checks that J and K select the
// next and the previous repository and keep the focus in the same section,
// or move it to the first section with items.
func TestStepToTheNextRepositoryKeepsTheFocus(t *testing.T) {
	m := stepModel(t)
	keys(m, "c")
	if focusedKey(m) != "change:a.go" {
		t.Fatalf("c must focus the change of api: %q", focusedKey(m))
	}
	// The rows are sorted by name: api, dotfiles, frontend. dotfiles has no
	// changes, so the focus moves to its first list with items, which it
	// then keeps.
	for _, step := range []struct{ key, repo, item string }{
		{"J", "/r/dotfiles", "commit:dotfiles1"},
		{"J", "/r/frontend", "commit:frontend1"},
		{"K", "/r/dotfiles", "commit:dotfiles1"},
		{"K", "/r/api", "commit:api1"},
	} {
		keys(m, step.key)
		if m.mode != modeDetail || m.current().ID != domain.RepositoryID(step.repo) || focusedKey(m) != step.item {
			t.Fatalf("after %s: mode %v, repository %q, item %q; want %q, %q", step.key, m.mode, m.current().ID, focusedKey(m), step.repo, step.item)
		}
	}
}

// TestStepToTheNextRepositoryWaitsForItsLists checks that J keeps the
// focus in the same list when the commit lists of the next repository are
// still being read: it rests on the first item until they are read.
func TestStepToTheNextRepositoryWaitsForItsLists(t *testing.T) {
	m := stepModel(t)
	m.repo("/r/dotfiles").Availability = domain.NotARepository
	o1, o2 := testCommit('6', "api work"), testCommit('7', "frontend work")
	row := func(id domain.RepositoryID) int {
		return slices.IndexFunc(m.rows, func(r repoRow) bool { return r.id == id })
	}
	// frontend has an outgoing commit whose list is not read yet.
	m.moveRepoCursor(row("/r/frontend"))
	commitLists(m, nil, []domain.CommitSummary{o2}, []domain.CommitSummary{o2})
	delete(m.history, "/r/frontend")
	for k := range m.outgoing {
		if k.repo == "/r/frontend" {
			delete(m.outgoing, k)
		}
	}
	m.moveRepoCursor(row("/r/api"))
	commitLists(m, nil, []domain.CommitSummary{o1}, []domain.CommitSummary{o1})
	keys(m, "c", "]")
	if focusedKey(m) != "commit:"+o1.ID {
		t.Fatalf("] must focus the outgoing commit of api: %q", focusedKey(m))
	}
	keys(m, "J")
	if m.current().ID != "/r/frontend" || focusedKey(m) != "change:f.go" {
		t.Fatalf("while its lists are read, J must rest on the first item of frontend: %q %q", m.current().ID, focusedKey(m))
	}
	commitLists(m, nil, []domain.CommitSummary{o2}, []domain.CommitSummary{o2})
	m.Update(tickMsg{})
	if focusedKey(m) != "commit:"+o2.ID {
		t.Errorf("once the lists are read, the focus must move to the outgoing commit of frontend: %q", focusedKey(m))
	}
}

// TestStepAwayEndsThePendingReadsOfTheRepositoryLeft checks that J cancels
// the reads of the repository it leaves when the lists of the next one are
// cached (ADR 0102), so that the focus never waits for a read of another
// repository when these lists change.
func TestStepAwayEndsThePendingReadsOfTheRepositoryLeft(t *testing.T) {
	m := stepModel(t)
	m.repo("/r/dotfiles").Availability = domain.NotARepository
	o1, o2 := testCommit('6', "api work"), testCommit('7', "frontend work")
	row := func(id domain.RepositoryID) int {
		return slices.IndexFunc(m.rows, func(r repoRow) bool { return r.id == id })
	}
	m.moveRepoCursor(row("/r/frontend"))
	commitLists(m, nil, []domain.CommitSummary{o2}, []domain.CommitSummary{o2})
	m.moveRepoCursor(row("/r/api"))
	commitLists(m, nil, []domain.CommitSummary{o1}, []domain.CommitSummary{o1})
	keys(m, "c", "]")
	// The lists of api are read again, as after an inspection.
	delete(m.history, "/r/api")
	for k := range m.outgoing {
		if k.repo == "/r/api" {
			delete(m.outgoing, k)
		}
	}
	m.Update(tickMsg{})
	if m.historyRead.pending == nil || m.outgoingRead.pending == nil {
		t.Fatal("the lists of api must be read")
	}
	keys(m, "J")
	if m.current().ID != "/r/frontend" {
		t.Fatalf("J must select frontend: %q", m.current().ID)
	}
	if m.historyRead.pending != nil || m.incomingRead.pending != nil || m.outgoingRead.pending != nil {
		t.Errorf("J must cancel the reads of api")
	}
}

// TestFocusOnACachedItemEndsThePendingRead checks that moving the focus to
// an item whose details or diff are cached cancels the read of the item
// left, as moving to one that is read does.
func TestFocusOnACachedItemEndsThePendingRead(t *testing.T) {
	for _, c := range []struct {
		name    string
		cache   func(m *Model, r *domain.Repository, id string)
		pending func(m *Model) bool
	}{
		{"details", func(m *Model, r *domain.Repository, id string) {
			m.commits[commitKey{store: r.StoreID, commit: id}] = commitEntry{}
		}, func(m *Model) bool { return m.commitRead.pending != nil }},
		{"diff", func(m *Model, r *domain.Repository, id string) {
			m.diffs[commitDiffKey(r, id)] = diffEntry{}
		}, func(m *Model) bool { return m.diffRead.pending != nil }},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, r := focusModel(t)
			keys(m, "c")
			listed := m.panelItems(r)
			if len(listed) < 2 || !listed[1].isCommit() || !c.pending(m) {
				t.Fatalf("the focused commit %q must be read, and another follow it", focusedKey(m))
			}
			next := listed[1].commit.ID
			c.cache(m, r, next)
			keys(m, "j")
			if focusedKey(m) != "commit:"+next {
				t.Fatalf("j must focus the next commit: %q", focusedKey(m))
			}
			if c.pending(m) {
				t.Errorf("the read of the commit left must be cancelled")
			}
		})
	}
}

// TestFocusMovesOnWhenItsRepositoryLeavesTheList checks that the focus
// moves to the repository then selected, in the same list, when its
// repository no longer matches the filter, and returns to the table when no
// repository is left.
func TestFocusMovesOnWhenItsRepositoryLeavesTheList(t *testing.T) {
	m := stepModel(t)
	keys(m, "/", "is:dirty", "enter", "g", "c")
	if m.current().ID != "/r/api" || focusedKey(m) != "change:a.go" {
		t.Fatalf("setup: %q %q", m.current().ID, focusedKey(m))
	}
	clean := func(id domain.RepositoryID) {
		r := m.repo(id)
		r.Worktree = domain.KnownValue(domain.WorktreeState{UntrackedChecked: true})
		r.Changes = domain.KnownValue(domain.ChangeList{})
		m.recompute()
		m.Update(tickMsg{})
	}
	clean("/r/api")
	if m.mode != modeDetail || m.current().ID != "/r/frontend" || focusedKey(m) != "change:f.go" {
		t.Fatalf("the focus must move on to frontend: mode %v, %q %q", m.mode, m.current().ID, focusedKey(m))
	}
	if m.message != "api left the list; on to frontend" {
		t.Errorf("message %q", m.message)
	}
	clean("/r/frontend")
	if m.mode != modeNormal || m.focus != nil {
		t.Errorf("without a repository left, the focus must return to the table: mode %v", m.mode)
	}
}

// cleanRepo makes the repository id clean, as an inspection that finds its
// changes committed does, and lets the model follow.
func cleanRepo(m *Model, id domain.RepositoryID) {
	r := m.repo(id)
	r.Worktree = domain.KnownValue(domain.WorktreeState{UntrackedChecked: true})
	r.Changes = domain.KnownValue(domain.ChangeList{})
	m.recompute()
	m.Update(tickMsg{})
}

// TestMenusCloseWhenTheirRepositoryLeavesTheList checks that the launcher
// menu, the copy menu, and the error view close when their repository
// leaves a filtered list, instead of acting on the next one.
func TestMenusCloseWhenTheirRepositoryLeavesTheList(t *testing.T) {
	for _, tc := range []struct{ key, name string }{{"o", "launcher menu"}, {"y", "copy menu"}, {"e", "error view"}} {
		m := stepModel(t)
		m.app.Launchers = launcher.NewCustom([]config.Launcher{shellLauncher})
		keys(m, "1", tc.key)
		if m.mode == modeNormal || m.current().ID != "/r/api" {
			t.Fatalf("%s: setup: mode %v, %q", tc.name, m.mode, m.current().ID)
		}
		cleanRepo(m, "/r/api")
		if m.mode != modeNormal || m.current().ID != "/r/frontend" {
			t.Errorf("%s must close: mode %v, %q", tc.name, m.mode, m.current().ID)
		}
		if want := tc.name + " closed because api left the list"; m.message != want {
			t.Errorf("message %q, want %q", m.message, want)
		}
	}
}

// TestMenuStaysOpenWhileItsRepositoryStaysSelected checks that a menu stays
// open when an inspection moves the row of its repository without
// selecting another one.
func TestMenuStaysOpenWhileItsRepositoryStaysSelected(t *testing.T) {
	m := stepModel(t)
	m.app.Launchers = launcher.NewCustom([]config.Launcher{shellLauncher})
	keys(m, "1", "j", "o")
	if m.mode != modeLaunchers || m.current().ID != "/r/frontend" {
		t.Fatalf("setup: mode %v, %q", m.mode, m.current().ID)
	}
	cleanRepo(m, "/r/api")
	if m.mode != modeLaunchers || m.cursor != 0 {
		t.Errorf("the menu must stay open on frontend, now the first row: mode %v, cursor %d", m.mode, m.cursor)
	}
}

// TestCopyMenuClosesWhenTheFocusedItemIsGone checks that the copy menu of
// the focused panel closes when an inspection removes its item, instead of
// copying the item that the focus moves to.
func TestCopyMenuClosesWhenTheFocusedItemIsGone(t *testing.T) {
	m, r := itemsModel(t)
	keys(m, "c", "y")
	if m.mode != modeCopy || focusedKey(m) != "change:src/app.go" {
		t.Fatalf("setup: mode %v, %q", m.mode, focusedKey(m))
	}
	r.Changes = domain.KnownValue(domain.ChangeList{Entries: []domain.Change{{Index: '?', Worktree: '?', Path: "notes.md"}}})
	m.Update(tickMsg{})
	if m.mode != modeDetail || focusedKey(m) != "untracked:notes.md" {
		t.Errorf("the menu must close and the focus move on: mode %v, %q", m.mode, focusedKey(m))
	}
	if want := "copy menu closed because the focused item of " + r.Name + " changed"; m.message != want {
		t.Errorf("message %q, want %q", m.message, want)
	}
}

// TestLauncherMenuClosesWhenTheFocusMovesOn checks that the launcher menu of
// the focused panel closes when its repository leaves the list and the
// focus moves on to the next one.
func TestLauncherMenuClosesWhenTheFocusMovesOn(t *testing.T) {
	m := stepModel(t)
	m.app.Launchers = launcher.NewCustom([]config.Launcher{shellLauncher})
	keys(m, "1", "c", "o")
	if m.mode != modeLaunchers || focusedKey(m) != "change:a.go" {
		t.Fatalf("setup: mode %v, %q", m.mode, focusedKey(m))
	}
	cleanRepo(m, "/r/api")
	if m.mode != modeDetail || m.current().ID != "/r/frontend" {
		t.Errorf("the menu must close in the panel of frontend: mode %v, %q", m.mode, m.current().ID)
	}
	if want := "launcher menu closed because api left the list; on to frontend"; m.message != want {
		t.Errorf("message %q, want %q", m.message, want)
	}
}

// TestMenuBehindTheQuitDialogClosesWhenItsRepositoryLeavesTheList checks
// that the quit confirmation stays open and returns to the table, not to a
// menu whose repository has left the list meanwhile.
func TestMenuBehindTheQuitDialogClosesWhenItsRepositoryLeavesTheList(t *testing.T) {
	m := stepModel(t)
	m.app.Launchers = launcher.NewCustom([]config.Launcher{shellLauncher})
	fetchBatch(t, m, "/r/dotfiles")
	setRow(m, 0, domain.StatusRunning, nil)
	keys(m, "1", "o")
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if !m.confirmQuit || m.mode != modeLaunchers {
		t.Fatalf("setup: quit dialog %v, mode %v", m.confirmQuit, m.mode)
	}
	cleanRepo(m, "/r/api")
	if !m.confirmQuit {
		t.Fatalf("the quit confirmation must stay open: mode %v", m.mode)
	}
	keys(m, "esc")
	if m.confirmQuit || m.mode != modeNormal {
		t.Errorf("Esc must return to the table: mode %v", m.mode)
	}
	if want := "launcher menu closed because api left the list"; m.message != want {
		t.Errorf("message %q, want %q", m.message, want)
	}
}

// TestFilterBeingTypedBehindTheQuitDialogKeepsTheRows checks that a filter
// token being typed takes no part behind the quit confirmation either: an
// inspection must not apply is:d and so empty the table (ADR 0076).
func TestFilterBeingTypedBehindTheQuitDialogKeepsTheRows(t *testing.T) {
	m := stepModel(t)
	fetchBatch(t, m, "/r/dotfiles")
	setRow(m, 0, domain.StatusRunning, nil)
	keys(m, "/", "i", "s", ":", "d")
	want := names(m)
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	cleanRepo(m, "/r/dotfiles")
	if got := names(m); got != want {
		t.Errorf("behind the quit dialog, rows %q, want %q", got, want)
	}
	keys(m, "esc")
	if got := names(m); m.mode != modeFilter || m.filter.Text != "is:d" || got != want {
		t.Errorf("Esc must return to the filter being typed: mode %v, filter %q, rows %q", m.mode, m.filter.Text, got)
	}
}

// TestUpdateStartingBehindTheQuitDialogSelectsItsFirstRow checks that an
// operations view behind the quit confirmation shows a confirmed update
// that starts meanwhile as an uncovered one does, from its first row.
func TestUpdateStartingBehindTheQuitDialogSelectsItsFirstRow(t *testing.T) {
	m := stepModel(t)
	offline(m)
	m.preview = &updatePreview{targets: []domain.RepositoryID{"/r/api", "/r/dotfiles", "/r/frontend"}}
	m.startUpdate()
	keys(m, "j", "j")
	if m.mode != modeOperations || m.opSelected == m.firstOpRow() {
		t.Fatalf("setup: mode %v, selected %d", m.mode, m.opSelected)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	for i := range 3 {
		setRow(m, i, domain.StatusFailed, errors.New("remote unavailable"))
	}
	m.advanceUpdate()
	keys(m, "esc")
	if m.mode != modeOperations || m.ops.Batch().Op != domain.OperationUpdate {
		t.Fatalf("Esc must return to the operations view of the update: mode %v, op %s", m.mode, m.ops.Batch().Op)
	}
	if m.opSelected != m.firstOpRow() {
		t.Errorf("selected row %d, want the first row %d of the update", m.opSelected, m.firstOpRow())
	}
}

// TestIncomingCommitsBehindTheQuitDialogFollowThePreview checks that the
// incoming commits read behind the quit confirmation stay those of the
// selected row of the update confirmation, not of the selected repository.
func TestIncomingCommitsBehindTheQuitDialogFollowThePreview(t *testing.T) {
	m := newModel(t)
	fetchBatch(t, m, "/r/api")
	setRow(m, 0, domain.StatusRunning, nil)
	previewLines(m, 96, 1, nil, updatable("api"), divergedRepo())
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if id, _, ok := m.incomingTarget(); !ok || id != divergedRepo().ID {
		t.Errorf("incoming target %q (%v), want %q", id, ok, divergedRepo().ID)
	}
}

// TestFooterShowsTheProgressBehindTheQuitDialog checks that the footer shows
// the progress of the batch while the quit confirmation covers the
// operations view, which then no longer shows it.
func TestFooterShowsTheProgressBehindTheQuitDialog(t *testing.T) {
	m := newModel(t)
	fetchBatch(t, m, "/r/api", "/r/frontend")
	setRow(m, 0, domain.StatusSucceeded, nil)
	keys(m, "b")
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if f := hintText(m.footerLine()); !strings.Contains(f, "keep running") || !strings.Contains(f, "1/2") {
		t.Errorf("the footer must show the quit hints and the progress of the batch: %q", f)
	}
}

// TestKeysOfThePanelActInTheZoom checks that the zoomed box is no dead end:
// the keys that do not scroll act as in the panel, and J keeps the zoom.
func TestKeysOfThePanelActInTheZoom(t *testing.T) {
	m := stepModel(t)
	m.repo("/r/dotfiles").Availability = domain.NotARepository
	m.app.GitClient = launcher.NewGitClient(config.GitClient{Command: []string{"true"}}, "")
	keys(m, "c", "i", "?")
	if m.mode != modeHelp {
		t.Fatalf("? must open the help from the zoom: mode %v", m.mode)
	}
	keys(m, "esc", "y")
	if m.mode != modeCopy || !m.zoom {
		t.Fatalf("y must open the copy menu from the zoom: mode %v, zoom %v", m.mode, m.zoom)
	}
	keys(m, "esc", "o")
	if !strings.HasPrefix(m.message, "no launchers for files") {
		t.Errorf("o must act in the zoom: message %q", m.message)
	}
	m.boxTop = 3
	keys(m, "J")
	if !m.zoom || m.boxTop != 0 || m.current().ID != "/r/frontend" {
		t.Errorf("J must keep the zoom at the top of the next repository: zoom %v, top %d, %q", m.zoom, m.boxTop, m.current().ID)
	}
	if cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil {
		t.Errorf("Enter must open the Git client from the zoom: message %q", m.message)
	}
	if f := hintText(m.footerLine()); !strings.Contains(f, "J/K repository") || !strings.Contains(f, "Enter true") {
		t.Errorf("the footer of the zoom must name the keys that act there: %q", f)
	}
}

// refreshed presses r and returns how many inspections it started.
func refreshed(m *Model) int {
	before := m.pendingInspect()
	keys(m, "r")
	return m.pendingInspect() - before
}

// TestRefreshInspectsAllRepositories checks that r in the table inspects
// every repository of the inventory, whatever the view shows of them, so
// that the table, the family rows, and the counters are all current.
func TestRefreshInspectsAllRepositories(t *testing.T) {
	const want = "refreshing 3 repositories"
	for name, setup := range map[string]func(m *Model){
		"collapsed families": func(m *Model) { m.tree = true },
		"no match":           func(m *Model) { m.filter.Text = "nomatch" },
		"some matches":       func(m *Model) { m.filter.Text = "api" },
		"a chosen family":    func(m *Model) { m.familyIdx = slices.Index(m.families, "Work") + 1 },
	} {
		m := stepModel(t)
		setup(m)
		m.recompute()
		if n := refreshed(m); n != 3 || m.message != want {
			t.Errorf("%s: r inspected %d, message %q, want 3 and %q", name, n, m.message, want)
		}
	}
}

// TestRefreshKeepsTheView checks that r changes nothing of what the table
// shows: marks, cursor, filter, and the expansion of families.
func TestRefreshKeepsTheView(t *testing.T) {
	m := stepModel(t)
	m.tree = true
	m.recompute()
	m.marks["/r/frontend"] = true
	m.setExpanded("Personal", true)
	m.recompute()
	cursor, rows := m.currentRow(), slices.Clone(m.rows)
	refreshed(m)
	if m.currentRow() != cursor || !slices.Equal(m.rows, rows) || len(m.marks) != 1 || !m.marks["/r/frontend"] ||
		!m.isExpanded("Personal") || m.isExpanded("Work") || m.filter.Text != "" {
		t.Errorf("r changed the view: cursor %v, rows %v, marks %v", m.currentRow(), m.rows, m.marks)
	}
}

func TestRefreshWithoutRepositories(t *testing.T) {
	m := newModel(t)
	m.Update(inventoryMsg{result: inventory.Result{}})
	if n := refreshed(m); n != 0 || m.message != "no repositories to refresh" {
		t.Errorf("r inspected %d, message %q", n, m.message)
	}
}

// TestRefreshInThePanel checks that r inspects the repository of the
// focused panel again and keeps the focus on its item.
func TestRefreshInThePanel(t *testing.T) {
	m, r := itemsModel(t)
	keys(m, "c", "j")
	before := m.inspections.Pending()
	keys(m, "r")
	if m.inspections.Pending() <= before || m.message != "refreshing "+r.Name {
		t.Errorf("r must inspect %s again: pending %d, message %q", r.Name, m.inspections.Pending(), m.message)
	}
	if m.mode != modeDetail || focusedKey(m) != "untracked:notes.md" {
		t.Errorf("r must keep the focus: mode %v, %q", m.mode, focusedKey(m))
	}
}

// TestFileBoxTitleNamesThePath checks that the title of the box of a file
// names its path, so that it stays visible while the zoomed box scrolls.
func TestFileBoxTitleNamesThePath(t *testing.T) {
	m, _ := itemsModel(t)
	keys(m, "c")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "File src/app.go") {
		t.Errorf("the title must name the path:\n%s", v)
	}
}

// TestCommitBoxShowsAllAndScrolls checks that the commit box leaves out
// neither files nor lines of the message, and scrolls instead.
func TestCommitBoxShowsAllAndScrolls(t *testing.T) {
	m, r := focusModel(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 24})
	keys(m, "c")
	d := domain.CommitDetails{ID: out1.ID, Author: "Ann", Message: "outgoing work\n" + strings.Repeat("\nbody", 30) + "\nmessage end"}
	for i := range 60 {
		d.Files = append(d.Files, domain.FileChange{Path: fmt.Sprintf("f%02d.go", i), Status: "M", Added: 1})
	}
	m.commits[commitKey{r.StoreID, out1.ID}] = commitEntry{details: d}
	v := ansi.Strip(m.View())
	if regexp.MustCompile(`… and \d+ more`).MatchString(v) || !strings.Contains(v, "more lines · PgDn scrolls") {
		t.Errorf("a long commit box must scroll instead of leaving files out:\n%s", v)
	}
	seen := v
	for range 20 {
		keys(m, "pgdown")
		seen += ansi.Strip(m.View())
	}
	for _, want := range []string{"message end", "f00.go", "f59.go"} {
		if !strings.Contains(seen, want) {
			t.Errorf("scrolling the commit box must show %q", want)
		}
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "f59.go") || strings.Contains(v, "more lines") {
		t.Errorf("the end of the commit box must show its last file and no hint:\n%s", v)
	}
}

// TestStepToTheNextRepositorySkipsRowsAndStopsAtTheEnds checks that J and
// K skip family rows and unavailable repositories and stop at the first
// and the last repository.
func TestStepToTheNextRepositorySkipsRowsAndStopsAtTheEnds(t *testing.T) {
	m := stepModel(t)
	m.repo("/r/dotfiles").Availability = domain.NotARepository
	keys(m, "c", "J")
	if m.current().ID != "/r/frontend" || focusedKey(m) != "change:f.go" {
		t.Fatalf("J must skip the unavailable dotfiles: %q %q", m.current().ID, focusedKey(m))
	}
	keys(m, "J")
	if m.current().ID != "/r/frontend" || m.message != "last repository" || m.mode != modeDetail {
		t.Errorf("J at the last repository: %q, message %q, mode %v", m.current().ID, m.message, m.mode)
	}
	m.tree = true
	m.expanded = map[domain.FamilyID]bool{"Work": true, "Personal": true}
	m.recompute()
	m.moveRepoCursor(slices.IndexFunc(m.rows, func(r repoRow) bool { return r.id == "/r/api" }))
	keys(m, "esc", "c", "K")
	if m.current().ID != "/r/api" || m.message != "first repository" {
		t.Errorf("K must skip family rows and stop at the first repository: %q, message %q", m.current().ID, m.message)
	}
}

// TestFocusedChangeShowsItsDiff checks that focusing a change reads its
// diff, one file at a time, and that the box shows it without the escape
// sequences of its content, with tabs expanded, and with what was not
// shown.
func TestFocusedChangeShowsItsDiff(t *testing.T) {
	m, _ := itemsModel(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	keys(m, "c")
	p := m.diffRead.pending
	if p == nil {
		t.Fatal("focusing a change must read its diff")
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "loading") {
		t.Errorf("the box must show that the diff is loading:\n%s", v)
	}
	const evil = "\x1b]0;pwned\x07\x1b[2J"
	setDiff(m, p.key, diffEntry{diff: domain.Diff{Lines: []string{"diff --git a/src/app.go b/src/app.go",
		"index 1111111..2222222 100644", "--- a/src/app.go", "+++ b/src/app.go",
		"@@ -1 +1,2 @@", " line one", "+line two" + evil, "-gone\ttab"}, Truncated: true}})
	v := m.View()
	for _, bad := range []string{"\x07", "\x1b]", "\x1b[2J", "\t"} {
		if strings.Contains(v, bad) {
			t.Errorf("the box contains %q", bad)
		}
	}
	plain := ansi.Strip(v)
	// Without colors, the markers stay beside the line numbers of the new file.
	for _, want := range []string{"1  line one", "2 +line two", "  -gone   tab", "cut at 2000 lines or 1 MiB"} {
		if !strings.Contains(plain, want) {
			t.Errorf("the box lacks %q:\n%s", want, plain)
		}
	}
	for _, header := range []string{"diff --git", "index 1111111", "--- a/src", "+++ b/src", "@@"} {
		if strings.Contains(plain, header) {
			t.Errorf("the box shows the header %q:\n%s", header, plain)
		}
	}

	keys(m, "j")
	q := m.diffRead.pending
	if q == nil || q.key == p.key {
		t.Fatalf("focusing another change must replace the request: %+v", q)
	}
	for _, c := range []struct {
		entry diffEntry
		want  string
	}{
		{diffEntry{diff: domain.Diff{Binary: true}}, "binary file"},
		{diffEntry{diff: domain.Diff{Unread: "untracked directory; the Git client lists its files"}}, "untracked directory"},
		{diffEntry{err: errors.New("bad object")}, "diff unavailable: bad object"},
		{diffEntry{diff: domain.Diff{}}, "no difference to HEAD"},
		{diffEntry{diff: domain.Diff{Lines: []string{"diff --git a/x b/x", "old mode 100644", "new mode 100755"}}},
			"mode 100644 → 100755"},
		{diffEntry{diff: domain.Diff{Lines: []string{"diff --git a/x b/y", "similarity index 100%", "rename from x",
			"rename to y"}}}, "no changes to the content"},
	} {
		setDiff(m, q.key, c.entry)
		if v := ansi.Strip(m.View()); !strings.Contains(v, c.want) {
			t.Errorf("the box lacks %q:\n%s", c.want, v)
		}
	}
	keys(m, "]")
	if p := m.diffRead.pending; p == nil || p.key.item != "commit:"+out1.ID {
		t.Errorf("a commit must read its own diff: %+v", p)
	}
	keys(m, "]")
	if p := m.diffRead.pending; focusedKey(m) != "branch:wip" || p != nil {
		t.Errorf("a branch must not read a diff, and the request of the commit must end: %q %+v", focusedKey(m), p)
	}
}

// setDiff stores the diff of a changed file as a finished read does.
func setDiff(m *Model, k diffKey, e diffEntry) { m.storeDiff(k, e) }

// TestDiffShowsNoHeadersOfASecondFile checks that the header of a second
// file diff, which Git writes for a heavily changed rename or a change of
// the type, is left out like the first.
func TestDiffShowsNoHeadersOfASecondFile(t *testing.T) {
	m, r := itemsModel(t)
	c := r.Changes.Value.Entries[0]
	setDiff(m, diffKeyOf(r, c), diffEntry{diff: domain.Diff{Lines: []string{"diff --git a/new b/new", "new file mode 100644",
		"--- /dev/null", "+++ b/new", "@@ -0,0 +1 @@", "+x", "diff --git a/old b/old", "deleted file mode 100644",
		"--- a/old", "+++ /dev/null", "@@ -1 +0,0 @@", "-y"}}})
	v := ansi.Strip(strings.Join(m.diffLines(r, c, 40), "\n"))
	for _, header := range []string{"diff --git", "file mode", "--- ", "+++ "} {
		if strings.Contains(v, header) {
			t.Errorf("the diff shows the header %q:\n%s", header, v)
		}
	}
	if !strings.Contains(v, "+x") || !strings.Contains(v, "-y") {
		t.Errorf("the diff lacks its lines:\n%s", v)
	}
}

// TestDiffOfCRLFLines checks that a carriage return at the end of a line is
// not shown as a replacement character, and that a change of the line end
// alone is marked, since the lines look the same otherwise.
func TestDiffOfCRLFLines(t *testing.T) {
	m, r := itemsModel(t)
	c := r.Changes.Value.Entries[0]
	setDiff(m, diffKeyOf(r, c), diffEntry{diff: domain.Diff{Lines: []string{"@@ -1,2 +1,3 @@", " a\r", "-b\r", "+b", "+c\r"}}})
	var got []string
	for _, l := range m.diffLines(r, c, 30)[1:] {
		got = append(got, strings.TrimRight(ansi.Strip(l), " "))
	}
	if want := []string{"1  a", "  -b␍", "2 +b", "3 +c"}; !slices.Equal(got, want) {
		t.Errorf("lines %q, want %q", got, want)
	}
}

// TestDiffCountsBlankContextLines checks that a blank context line without
// its leading space still counts as a line of the new file.
func TestDiffCountsBlankContextLines(t *testing.T) {
	m, r := itemsModel(t)
	c := r.Changes.Value.Entries[0]
	setDiff(m, diffKeyOf(r, c), diffEntry{diff: domain.Diff{Lines: []string{"@@ -1,3 +1,3 @@", " x", "", "-y", "+z"}}})
	if got := strings.TrimRight(ansi.Strip(m.diffLines(r, c, 30)[4]), " "); got != "3 +z" {
		t.Errorf("the added line is %q, want it numbered 3", got)
	}
}

// TestDiffTintNeedsDistinctColors checks that the markers stay where the
// terminal shows the tints of added and removed lines alike, as some themes
// do in 256 colors, and give way where it tells them apart. Two of the 256
// colors that hardly differ, such as the grey 253 and the color 188 of
// catppuccin-latte, count as alike.
func TestDiffTintNeedsDistinctColors(t *testing.T) {
	with256Colors(t)
	m, r := itemsModel(t)
	c := r.Changes.Value.Entries[0]
	setDiff(m, diffKeyOf(r, c), diffEntry{diff: domain.Diff{Lines: []string{"@@ -1 +1 @@", "-old", "+new"}}})
	for preset, want := range map[string]string{"one-dark": "  -old", "catppuccin-latte": "  -old", "headquarters-light": "  old"} {
		m.theme = newTheme(config.ThemePresets[preset])
		if got := strings.TrimRight(ansi.Strip(m.diffLines(r, c, 30)[1]), " "); got != want {
			t.Errorf("%s in 256 colors: %q, want %q", preset, got, want)
		}
	}
}

// TestRenderedDiffFollowsItsContentAndWidth checks that the lines of a diff
// are rendered again for a new read of it and for another width.
func TestRenderedDiffFollowsItsContentAndWidth(t *testing.T) {
	m, r := itemsModel(t)
	c := r.Changes.Value.Entries[0]
	k := diffKeyOf(r, c)
	setDiff(m, k, diffEntry{diff: domain.Diff{Lines: []string{"@@ -1 +1 @@ f", "+first"}}})
	if got := ansi.Strip(strings.Join(m.diffLines(r, c, 30), "\n")); !strings.Contains(got, "first") {
		t.Fatalf("lines %q", got)
	}
	setDiff(m, k, diffEntry{diff: domain.Diff{Lines: []string{"@@ -1 +1 @@ f", "+second"}}})
	if got := ansi.Strip(strings.Join(m.diffLines(r, c, 30), "\n")); !strings.Contains(got, "second") {
		t.Errorf("a new read must be rendered: %q", got)
	}
	if got := ansi.StringWidth(m.diffLines(r, c, 40)[0]); got != 40 {
		t.Errorf("the rule must follow the width: %d cells, want 40", got)
	}
}

// TestDiffHunkHeaderIsARule checks that a hunk header is a rule over the
// width of the box with the context of the hunk; the line numbers stand
// beside the lines.
func TestDiffHunkHeaderIsARule(t *testing.T) {
	m, r := itemsModel(t)
	c := r.Changes.Value.Entries[0]
	for _, tt := range []struct{ header, want string }{
		{"@@ -12,3 +42,5 @@ func foo() {", "── func foo() { " + strings.Repeat("─", 24)},
		{"@@ -1 +1 @@", strings.Repeat("─", 40)},
	} {
		setDiff(m, diffKeyOf(r, c), diffEntry{diff: domain.Diff{Lines: []string{tt.header, " x"}}})
		if got := ansi.Strip(m.diffLines(r, c, 40)[0]); got != tt.want {
			t.Errorf("hunk header %q: %q, want %q", tt.header, got, tt.want)
		}
	}
}

// TestDiffLinesAreTinted checks that added and removed lines have a tinted
// background over the width of the box where the theme has #rrggbb colors,
// and only colored text otherwise, and that the markers + and - give way to
// the tint, while the line numbers of the new file stand beside the lines.
func TestDiffLinesAreTinted(t *testing.T) {
	withColors(t)
	m, r := itemsModel(t)
	c := r.Changes.Value.Entries[0]
	setDiff(m, diffKeyOf(r, c), diffEntry{diff: domain.Diff{Lines: []string{"@@ -9,2 +9,2 @@", "+new", "-old", " same"}}})
	const bg = "\x1b[48;"
	for _, preset := range []string{"", "ansi"} {
		if preset != "" {
			m.theme = newTheme(config.ThemePresets[preset])
		}
		lines := m.diffLines(r, c, 30)
		want := []string{" 9 new", "   old", "10 same"}
		if preset != "" {
			want = []string{" 9 +new", "   -old", "10  same"}
		}
		for i, w := range want {
			if got := strings.TrimRight(ansi.Strip(lines[i+1]), " "); got != w {
				t.Errorf("preset %q, line %d: %q, want %q", preset, i+1, got, w)
			}
		}
		for i, l := range lines[1:3] {
			if tinted := strings.Contains(l, bg) || strings.Contains(l, ";48;"); tinted != (preset == "") {
				t.Errorf("preset %q, line %d %q: tinted %v", preset, i+1, l, tinted)
			}
			if preset == "" && ansi.StringWidth(l) != 30 {
				t.Errorf("preset %q, line %d: width %d, want the box width 30", preset, i+1, ansi.StringWidth(l))
			}
		}
		if strings.Contains(lines[3], bg) {
			t.Errorf("preset %q: an unchanged line is tinted: %q", preset, lines[3])
		}
	}
}

// Characters of several code points, which the terminal draws as one: a
// sign with a variation selector, a hand with a skin tone, and a family of
// three people joined by zero-width joiners. Each takes two cells.
const (
	warningSign = "\u26a0\ufe0f"
	tonedHand   = "\U0001f44d\U0001f3fd"
	family      = "\U0001f468\u200d\U0001f469\u200d\U0001f467"
)

// TestTintedDiffLineOfClustersFillsTheBox checks that a tinted line with a
// character of several code points is as wide as the box and stays whole:
// measured by code points, the tint ended before the edge or beyond it,
// where the panel then cut the line.
func TestTintedDiffLineOfClustersFillsTheBox(t *testing.T) {
	withColors(t)
	m, r := itemsModel(t)
	c := r.Changes.Value.Entries[0]
	for _, text := range []string{"x " + warningSign + " y", "x " + tonedHand + " y", "x " + family + " y"} {
		setDiff(m, diffKeyOf(r, c), diffEntry{diff: domain.Diff{Lines: []string{"@@ -1 +1 @@", "+" + text}}})
		l := m.diffLines(r, c, 30)[1]
		if got := strings.TrimRight(ansi.Strip(l), " "); got != "1 "+text {
			t.Errorf("line %q, want %q", got, "1 "+text)
		}
		if got := ansi.StringWidth(l); got != 30 {
			t.Errorf("%q: width %d, want the box width 30", text, got)
		}
	}
}

// TestDiffLineOfClustersIsCutAtTheEdge checks that a line that is too long
// ends with an ellipsis in the last cell of the box, also behind a
// character of several code points.
func TestDiffLineOfClustersIsCutAtTheEdge(t *testing.T) {
	m, r := itemsModel(t)
	c := r.Changes.Value.Entries[0]
	for _, cluster := range []string{warningSign, tonedHand, family} {
		setDiff(m, diffKeyOf(r, c), diffEntry{diff: domain.Diff{Lines: []string{"@@ -1 +1 @@", " " + cluster + strings.Repeat("a", 40)}}})
		l := ansi.Strip(m.diffLines(r, c, 30)[1])
		// The number and its blank, the marker, the character, and the
		// ellipsis leave 24 cells.
		if want := "1  " + cluster + strings.Repeat("a", 24) + "…"; l != want || ansi.StringWidth(l) != 30 {
			t.Errorf("line %q in %d cells, want %q in 30", l, ansi.StringWidth(l), want)
		}
	}
}

// longDiffModel returns the model of itemsModel in a terminal of 140×24
// cells with the focus on a changed file whose diff has 100 added lines,
// "+line 00" to "+line 99", more than the box shows.
func longDiffModel(t *testing.T) *Model {
	t.Helper()
	m, _ := itemsModel(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 24})
	keys(m, "c")
	var lines []string
	for i := range 100 {
		lines = append(lines, fmt.Sprintf("+line %02d", i))
	}
	setDiff(m, m.diffRead.pending.key, diffEntry{diff: domain.Diff{Lines: lines}})
	return m
}

// TestCutBoxPointsAtPgDn checks that a box longer than its place ends with
// the number of the lines below and the key that scrolls, that the footer
// offers the keys, and that neither does for a box that fits.
func TestCutBoxPointsAtPgDn(t *testing.T) {
	m := longDiffModel(t)
	v := ansi.Strip(m.View())
	g := regexp.MustCompile(`\+line (\d\d)[^\n]*\n[^\n]*… (\d+) more lines · PgDn scrolls`).FindStringSubmatch(v)
	if g == nil {
		t.Fatalf("a cut box must end with the number of the lines left out:\n%s", v)
	}
	if last, n := atoi(t, g[1]), atoi(t, g[2]); last+n != 99 {
		t.Errorf("the last shown line is %d and %d more are left out; want 99 in all", last, n)
	}
	if f := hintText(m.footerLine()); !strings.Contains(f, "PgDn/PgUp scroll") {
		t.Errorf("the footer of a cut box must offer PgDn and PgUp: %q", f)
	}
	for range 20 {
		keys(m, "pgdown")
	}
	if v, f := ansi.Strip(m.View()), hintText(m.footerLine()); strings.Contains(v, "more lines") || !strings.Contains(f, "PgDn/PgUp scroll") {
		t.Errorf("the end of the box must not point further down, and the footer must keep the keys: footer %q\n%s", f, v)
	}
	keys(m, "i")
	if v := ansi.Strip(m.View()); strings.Contains(v, "more lines") {
		t.Errorf("the zoomed box must not point at PgDn:\n%s", v)
	}
	keys(m, "i")
	setDiff(m, diffKeyOf(m.current(), *m.focus.change()), diffEntry{diff: domain.Diff{Lines: []string{"+line 00", "+line 01"}}})
	if v, f := ansi.Strip(m.View()), hintText(m.footerLine()); strings.Contains(v, "more lines") || strings.Contains(f, "PgDn/PgUp") {
		t.Errorf("a box that fits must not point at PgDn: footer %q\n%s", f, v)
	}
}

// TestBoxScrollsBesideThePanel checks that PgDn and PgUp scroll the box of
// the focused item beside the panel, while j and k still move the focus.
func TestBoxScrollsBesideThePanel(t *testing.T) {
	m := longDiffModel(t)
	keys(m, "pgdown")
	v := ansi.Strip(m.View())
	if strings.Contains(v, "+line 00") || !strings.Contains(v, "+line 20") || !strings.Contains(v, "── Changes") {
		t.Fatalf("PgDn must scroll the box beside the panel:\n%s", v)
	}
	if focusedKey(m) != "change:src/app.go" {
		t.Errorf("PgDn must not move the focus: %q", focusedKey(m))
	}
	keys(m, "pgup")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "+line 00") {
		t.Errorf("PgUp must scroll back:\n%s", v)
	}
	keys(m, "j")
	if focusedKey(m) != "untracked:notes.md" {
		t.Errorf("j must still move the focus: %q", focusedKey(m))
	}
}

// TestBoxScrollsHalfPagesAndStopsAtItsEnds checks that Ctrl+D and Ctrl+U
// scroll half a page and that scrolling stops at both ends of the box.
func TestBoxScrollsHalfPagesAndStopsAtItsEnds(t *testing.T) {
	m := longDiffModel(t)
	keys(m, "pgdown")
	page := m.boxTop
	keys(m, "pgup", "ctrl+d")
	if half := m.boxTop; half <= 0 || half >= page {
		t.Errorf("Ctrl+D scrolled %d lines, PgDn %d; want half a page", half, page)
	}
	keys(m, "ctrl+u", "ctrl+u", "pgup")
	if v := ansi.Strip(m.View()); m.boxTop != 0 || !strings.Contains(v, "+line 00") {
		t.Errorf("scrolling up must stop at the start: top %d\n%s", m.boxTop, v)
	}
	for range 30 {
		keys(m, "pgdown")
	}
	end := m.boxTop
	keys(m, "ctrl+d")
	if v := ansi.Strip(m.View()); m.boxTop != end || !strings.Contains(v, "+line 99") {
		t.Errorf("scrolling down must stop at the end: top %d, was %d\n%s", m.boxTop, end, v)
	}
}

// TestBoxScrollResetsWithTheItem checks that the box of another item, or
// of another repository, starts at its top.
func TestBoxScrollResetsWithTheItem(t *testing.T) {
	m := longDiffModel(t)
	keys(m, "pgdown", "j", "k")
	if v := ansi.Strip(m.View()); m.boxTop != 0 || !strings.Contains(v, "+line 00") {
		t.Errorf("returning to the file must show the top of its diff: top %d\n%s", m.boxTop, v)
	}
	s := stepModel(t)
	keys(s, "c")
	s.boxTop = 5
	keys(s, "J")
	if s.boxTop != 0 {
		t.Errorf("J must show the top of the box of the next repository: top %d", s.boxTop)
	}
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// TestZoomedBoxScrolls checks that i gives the box of the focused item the
// whole main area, that the keys then scroll it, and that i, Esc, and q
// return.
func TestZoomedBoxScrolls(t *testing.T) {
	m, _ := itemsModel(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 24})
	keys(m, "c")
	var lines []string
	for i := range 100 {
		lines = append(lines, fmt.Sprintf("+line %02d", i))
	}
	setDiff(m, m.diffRead.pending.key, diffEntry{diff: domain.Diff{Lines: lines}})
	keys(m, "z")
	if m.zoom {
		t.Fatal("z must not zoom; i hides the detail panel as in the table")
	}
	keys(m, "i")
	v := ansi.Strip(m.View())
	if strings.Contains(v, "── Changes") || !strings.Contains(v, "src/app.go") || strings.Contains(v, "+line 99") {
		t.Fatalf("i must give the box the whole main area:\n%s", v)
	}
	if f := hintText(m.footerLine()); !strings.Contains(f, "i/Esc/q back") {
		t.Errorf("the footer of the zoomed box must name the ways back: %q", f)
	}
	keys(m, "G")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "+line 99") || strings.Contains(v, "+line 00") {
		t.Errorf("G must scroll the zoomed box to its end:\n%s", v)
	}
	keys(m, "g")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "src/app.go") {
		t.Errorf("g must scroll the zoomed box to its start:\n%s", v)
	}
	for i, back := range []string{"i", "esc", "q"} {
		if i > 0 {
			keys(m, "i")
		}
		keys(m, back)
		if v := ansi.Strip(m.View()); m.zoom || !strings.Contains(v, "── Changes") || m.mode != modeDetail {
			t.Errorf("%s must return to the panel: mode %v\n%s", back, m.mode, v)
		}
	}
}

// TestDiffsOfLinkedWorktreesAreApart checks that two worktrees of one store
// with the same changed path read their own diffs.
func TestDiffsOfLinkedWorktreesAreApart(t *testing.T) {
	m := stepModel(t)
	front := m.repo("/r/frontend")
	front.StoreID = m.repo("/r/api").StoreID
	front.Changes = domain.KnownValue(domain.ChangeList{Entries: []domain.Change{{Index: '.', Worktree: 'M', Path: "a.go"}}})
	m.repo("/r/dotfiles").Availability = domain.NotARepository
	keys(m, "c")
	setDiff(m, m.diffRead.pending.key, diffEntry{diff: domain.Diff{Lines: []string{"+api change"}}})
	keys(m, "J")
	if v := ansi.Strip(m.View()); m.current().ID != "/r/frontend" || strings.Contains(v, "+api change") || !strings.Contains(v, "loading") {
		t.Errorf("the other worktree must read its own diff:\n%s", v)
	}
}

// TestZoomEndsWhenItsItemIsGone checks that the zoomed box closes when its
// item is gone after an inspection and the focus moves to another one.
func TestZoomEndsWhenItsItemIsGone(t *testing.T) {
	m, r := itemsModel(t)
	keys(m, "c", "i")
	r.Changes = domain.KnownValue(domain.ChangeList{Entries: []domain.Change{{Index: '?', Worktree: '?', Path: "notes.md"}}})
	m.Update(tickMsg{})
	if m.zoom || focusedKey(m) != "untracked:notes.md" {
		t.Errorf("zoom %v, focus %q; want the panel with the focus on the remaining change", m.zoom, focusedKey(m))
	}
}

func focused(m *Model) string { return m.focus.commitID() }

func TestDetailFocusMovesOverCommitLines(t *testing.T) {
	m, _ := focusModel(t)
	keys(m, "c")
	if m.mode != modeDetail || focused(m) != out1.ID {
		t.Fatalf("c must focus the newest outgoing commit, the first list: mode %v, commit %q", m.mode, focused(m))
	}
	// The lists follow the order of the panel: outgoing, incoming, recent.
	for _, step := range []struct {
		key  string
		want domain.CommitSummary
	}{
		{"j", in1}, {"j", in2}, {"j", old1}, {"k", in2}, {"G", old2}, {"j", old2}, {"g", out1}, {"k", out1},
		{"]", in1}, {"]", old1}, {"]", old1}, {"[", in1}, {"[", out1}, {"tab", in1}, {"shift+tab", out1},
	} {
		if step.key == "shift+tab" {
			m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
		} else {
			keys(m, step.key)
		}
		if focused(m) != step.want.ID {
			t.Fatalf("after %s: focus on %q, want %q", step.key, focused(m), step.want.Subject)
		}
	}
	f := hintText(m.footerLine())
	for _, want := range []string{"j/k move", "[/] section", "Enter git show", "y copy", "Esc back"} {
		if !strings.Contains(f, want) {
			t.Errorf("footer %q lacks %q", f, want)
		}
	}
	keys(m, "?")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Items of the detail panel") {
		t.Errorf("the help must list the keys of the focused panel:\n%s", v)
	}
	keys(m, "esc")
	if m.mode != modeDetail {
		t.Fatalf("closing the help must return to the focused panel, mode %v", m.mode)
	}
	for _, k := range []string{"esc", "c", "q"} {
		keys(m, "c", k)
		if m.mode != modeNormal || m.focus != nil {
			t.Errorf("%s must return to the table: mode %v", k, m.mode)
		}
	}
	keys(m, "c", "j", "esc", "j")
	if m.current().Name != "dotfiles" {
		t.Errorf("after leaving the panel, j moves in the table again: %s", m.current().Name)
	}
}

func TestDetailFocusNeedsCommits(t *testing.T) {
	m := newModel(t)
	keys(m, "c")
	if m.mode != modeNormal || m.message != "nothing to inspect" {
		t.Errorf("without items, c must stay in the table: mode %v, message %q", m.mode, m.message)
	}
	m.tree = true
	m.recompute()
	m.moveRepoCursor(0)
	keys(m, "c")
	if m.mode != modeNormal || m.message != "select a repository to inspect its details" {
		t.Errorf("on a family row, c must stay in the table: mode %v, message %q", m.mode, m.message)
	}
}

func TestFocusedDetailPanelScrolls(t *testing.T) {
	m, _ := focusModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 18})
	if v := ansi.Strip(m.View()); strings.Contains(v, "older two") {
		t.Fatalf("the test needs a panel that drops the oldest commit:\n%s", v)
	}
	keys(m, "c", "G")
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "older two") || strings.Contains(v, "outgoing work") {
		t.Errorf("the focused panel must scroll to the selected commit:\n%s", v)
	}
	keys(m, "esc")
	if v := ansi.Strip(m.View()); strings.Contains(v, "older two") {
		t.Errorf("the unfocused panel must keep its drop order:\n%s", v)
	}
	keys(m, "c")
	for _, width := range []int{80, 120, 160} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
		v := m.View()
		for i, l := range strings.Split(v, "\n") {
			if w := lipgloss.Width(l); w > width {
				t.Errorf("width %d: line %d is %d cells wide", width, i, w)
			}
		}
		if strings.Count(v, "\n") != m.height-1 {
			t.Errorf("width %d renders %d lines, want %d", width, strings.Count(v, "\n")+1, m.height)
		}
	}
}

func TestDetailFocusFollowsTheCommit(t *testing.T) {
	m, r := focusModel(t)
	keys(m, "c", "j", "j")
	in0 := testCommit('0', "incoming newest")
	commitLists(m, []domain.CommitSummary{in0, in1, in2}, []domain.CommitSummary{out1}, []domain.CommitSummary{out1, old1, old2})
	m.Update(tickMsg{})
	if focused(m) != in2.ID {
		t.Fatalf("the focus must stay on its commit when the list changes: %q", focused(m))
	}
	commitLists(m, []domain.CommitSummary{in0, in1}, []domain.CommitSummary{out1}, []domain.CommitSummary{out1, old1, old2})
	m.Update(tickMsg{})
	if focused(m) != in0.ID {
		t.Fatalf("a commit that is gone moves the focus to the top of its section: %q", focused(m))
	}
	commitLists(m, nil, nil, []domain.CommitSummary{old1, old2})
	m.Update(tickMsg{})
	if focused(m) != old1.ID {
		t.Fatalf("an empty section moves the focus to the first commit: %q", focused(m))
	}
	r.Availability = domain.NotARepository
	m.Update(tickMsg{})
	if m.mode != modeNormal || m.focus != nil {
		t.Fatalf("without commits, the focus returns to the table: mode %v", m.mode)
	}
}

func TestCommitBoxShowsLoadingAndErrors(t *testing.T) {
	m, r := focusModel(t)
	keys(m, "c")
	if m.commitRead.pending == nil {
		t.Fatal("focusing a commit must read its details")
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "Commit "+out1.ShortID) || !strings.Contains(v, "loading…") {
		t.Errorf("the commit box must show that it is loading:\n%s", v)
	}
	if strings.Contains(v, "Repositories") {
		t.Errorf("the commit box replaces the table:\n%s", v)
	}
	m.commits[commitKey{r.StoreID, out1.ID}] = commitEntry{err: errors.New("bad object")}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "unavailable: bad object") {
		t.Errorf("the commit box must show a read error:\n%s", v)
	}
	m.commits[commitKey{r.StoreID, out1.ID}] = commitEntry{details: domain.CommitDetails{ID: out1.ID, Author: "Ann",
		Message: "outgoing work\n\nwith a body", Unread: "changes unavailable: objects missing from the partial clone"}}
	v = ansi.Strip(m.View())
	if !strings.Contains(v, "with a body") || !strings.Contains(v, "changes unavailable: objects missing from the partial clone") {
		t.Errorf("the commit box must show the message and why the changes were not read:\n%s", v)
	}
	if strings.Contains(v, "0 files") {
		t.Errorf("unread changes must not be counted as no files:\n%s", v)
	}
	if !strings.Contains(v, "authored") {
		t.Errorf("the time of the box is the author time and must be labeled so:\n%s", v)
	}
}

// waitingJob is a read that runs until it is cancelled.
var waitingJob = jobs.Job{Kind: jobs.KindDetail, Run: func(ctx context.Context) (any, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}}

// TestSingleReadStartsOneReadAtATime checks that a repeated start of the
// pending key submits nothing and that the start of another key cancels the
// pending read and removes its route.
func TestSingleReadStartsOneReadAtATime(t *testing.T) {
	m := newModel(t)
	var s singleRead[string]
	s.start(m, "a", waitingJob, m.applyCommit)
	first := s.pending
	if first == nil || first.key != "a" || m.routes[first.batch] == nil {
		t.Fatalf("start must submit the read and route its events: %+v", first)
	}
	s.start(m, "a", waitingJob, m.applyCommit)
	if s.pending != first {
		t.Errorf("a start of the pending key must submit nothing: %+v", s.pending)
	}
	s.start(m, "b", waitingJob, m.applyCommit)
	if p := s.pending; p == nil || p.key != "b" || p.batch == first.batch || m.routes[p.batch] == nil {
		t.Errorf("a start of another key must submit its read: %+v", p)
	}
	if m.routes[first.batch] != nil {
		t.Error("a start of another key must cancel the pending read and remove its route")
	}
	s.end(m)
}

// TestSingleReadFinishesOnTheFinalEvent checks that finish ignores events
// that are not final and that the final event ends the read, removes its
// route, and returns its key.
func TestSingleReadFinishesOnTheFinalEvent(t *testing.T) {
	m := newModel(t)
	var s singleRead[string]
	if _, done := s.finish(m, jobs.Event{Result: domain.OperationResult{Status: domain.StatusSucceeded}}); done {
		t.Error("finish without a pending read must report false")
	}
	s.start(m, "a", waitingJob, m.applyCommit)
	p := s.pending
	ev := jobs.Event{BatchID: p.batch, Result: domain.OperationResult{Status: domain.StatusRunning}}
	if _, done := s.finish(m, ev); done || s.pending != p {
		t.Fatalf("an event that is not final must leave the read pending: %v, %+v", done, s.pending)
	}
	ev.Result.Status = domain.StatusFailed
	key, done := s.finish(m, ev)
	if !done || key != "a" || s.pending != nil {
		t.Errorf("the final event must end the read and return its key: %v, %q, %+v", done, key, s.pending)
	}
	if m.routes[p.batch] != nil {
		t.Error("the final event must remove the route of the read")
	}
	m.app.Scheduler.Cancel(p.batch)
}

// TestSingleReadEndCancelsThePendingRead checks that end cancels the pending
// read and removes its route.
func TestSingleReadEndCancelsThePendingRead(t *testing.T) {
	m := newModel(t)
	var s singleRead[string]
	s.end(m)
	s.start(m, "a", waitingJob, m.applyCommit)
	p := s.pending
	s.end(m)
	if s.pending != nil || m.routes[p.batch] != nil {
		t.Errorf("end must cancel the read and remove its route: %+v", s.pending)
	}
}

// readCommit delivers d and err as the result of the pending commit read
// and reports whether a read was pending.
func readCommit(m *Model, d domain.CommitDetails, err error) bool {
	p := m.commitRead.pending
	if p == nil {
		return false
	}
	status := domain.StatusSucceeded
	if err != nil {
		status = domain.StatusFailed
	}
	d.ID = p.key.commit
	m.Update(eventsMsg{events: []jobs.Event{{BatchID: p.batch,
		Result:  domain.OperationResult{Status: status, Error: err},
		Payload: app.CommitPayload{Commit: p.key.commit, Details: d}}}})
	return true
}

// TestRefreshReadsTheFocusedCommitAgainWhileShowingIt checks that a
// refresh reads the focused commit again, because its refs may have moved,
// and that the box keeps the details it has until the new ones arrive.
func TestRefreshReadsTheFocusedCommitAgainWhileShowingIt(t *testing.T) {
	m, _ := focusModel(t)
	keys(m, "c")
	if !readCommit(m, domain.CommitDetails{Author: "Ann", Message: "outgoing work", Refs: "HEAD -> main"}, nil) {
		t.Fatal("focusing a commit must read its details")
	}
	keys(m, "r")
	if p := m.commitRead.pending; p == nil || p.key.commit != out1.ID {
		t.Fatalf("a refresh must read the focused commit again: pending %+v", p)
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "HEAD -> main") || strings.Contains(v, "loading…") {
		t.Errorf("the box must show the previous details while it reads them again:\n%s", v)
	}
}

// TestRefreshMarksOnlyTheCommitsOfRefreshedStoresStale checks that a
// refresh marks the commits of the refreshed stores stale, leaves those of
// other stores fresh, and still deletes failed reads.
func TestRefreshMarksOnlyTheCommitsOfRefreshedStoresStale(t *testing.T) {
	m, r := focusModel(t)
	other := domain.StoreID("/r/frontend/.git")
	m.commits[commitKey{r.StoreID, old1.ID}] = commitEntry{details: domain.CommitDetails{ID: old1.ID}}
	m.commits[commitKey{r.StoreID, old2.ID}] = commitEntry{err: errors.New("bad object")}
	m.commits[commitKey{other, old1.ID}] = commitEntry{details: domain.CommitDetails{ID: old1.ID}}
	m.refresh([]domain.RepositoryID{r.ID})
	if e, ok := m.commits[commitKey{r.StoreID, old1.ID}]; !ok || !e.stale {
		t.Errorf("a read commit of a refreshed store must be kept and marked stale: %+v, %v", e, ok)
	}
	if _, ok := m.commits[commitKey{r.StoreID, old2.ID}]; ok {
		t.Error("a failed read of a refreshed store must be deleted")
	}
	if e := m.commits[commitKey{other, old1.ID}]; e.stale {
		t.Error("a commit of a store that was not refreshed must stay fresh")
	}
}

// TestStaleCommitIsReadOnce checks that a commit read again after a
// refresh is cached again, so that moving away and back reads nothing.
func TestStaleCommitIsReadOnce(t *testing.T) {
	m, r := focusModel(t)
	keys(m, "c")
	readCommit(m, domain.CommitDetails{Message: "outgoing work"}, nil)
	keys(m, "r")
	readCommit(m, domain.CommitDetails{Message: "outgoing work"}, nil)
	for _, c := range []domain.CommitSummary{in1, in2, old1, old2} {
		m.commits[commitKey{r.StoreID, c.ID}] = commitEntry{details: domain.CommitDetails{ID: c.ID}}
	}
	keys(m, "j", "k")
	if focusedKey(m) != "commit:"+out1.ID {
		t.Fatalf("j and k must return to the commit: %q", focusedKey(m))
	}
	if p := m.commitRead.pending; p != nil {
		t.Errorf("a commit read again after a refresh must not be read once more: pending %+v", p)
	}
}

// TestRefreshRestartsAPendingCommitRead checks that a read pending when its
// store is refreshed starts again, because it may have read the refs
// before they moved.
func TestRefreshRestartsAPendingCommitRead(t *testing.T) {
	m, _ := focusModel(t)
	keys(m, "c")
	before := m.commitRead.pending
	if before == nil {
		t.Fatal("focusing a commit must read its details")
	}
	keys(m, "r")
	if p := m.commitRead.pending; p == nil || p.batch == before.batch || p.key != before.key {
		t.Errorf("a refresh must restart the pending read of the focused commit: before %+v, after %+v", before, p)
	}
}

// TestFailedReadAfterRefreshReplacesTheStaleDetails checks that a read
// that fails after a refresh shows the error and not the stale refs.
func TestFailedReadAfterRefreshReplacesTheStaleDetails(t *testing.T) {
	m, _ := focusModel(t)
	keys(m, "c")
	readCommit(m, domain.CommitDetails{Message: "outgoing work", Refs: "HEAD -> main"}, nil)
	keys(m, "r")
	if !readCommit(m, domain.CommitDetails{}, errors.New("bad object")) {
		t.Fatal("a refresh must read the focused commit again")
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "unavailable: bad object") || strings.Contains(v, "HEAD -> main") {
		t.Errorf("a failed read must replace the stale details:\n%s", v)
	}
}

// TestCommitBoxShowsTheAuthorAndADifferingCommitter checks that the box
// shows the full commit ID and the author with the email and the author
// time, and the committer and the commit time only where they differ, as
// after a rebase or a merge on a forge.
func TestCommitBoxShowsTheAuthorAndADifferingCommitter(t *testing.T) {
	m, r := focusModel(t)
	keys(m, "c")
	at := time.Date(2026, 11, 5, 18, 33, 0, 0, time.UTC)
	d := domain.CommitDetails{ID: out1.ID, Author: "Ann", AuthorEmail: "ann@example.com", AuthorTime: at,
		Committer: "Ann", CommitterEmail: "ann@example.com", CommitTime: at, Message: "outgoing work"}
	box := func(d domain.CommitDetails) string {
		m.commits[commitKey{r.StoreID, out1.ID}] = commitEntry{details: d}
		return ansi.Strip(m.View())
	}
	v := box(d)
	for _, want := range []string{"commit    " + out1.ID, "author    Ann <ann@example.com>", "authored  "} {
		if !strings.Contains(v, want) {
			t.Errorf("the commit box lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "committer") || strings.Contains(v, "committed") {
		t.Errorf("a committer that is the author at the author time must not be repeated:\n%s", v)
	}

	d.Committer, d.CommitterEmail = "Bot", "bot@example.com"
	if v := box(d); !strings.Contains(v, "committer Bot <bot@example.com>") || strings.Contains(v, "committed") {
		t.Errorf("another committer must be shown, the same time not:\n%s", v)
	}
	d.Committer, d.CommitterEmail, d.CommitTime = "Ann", "ann@example.com", at.Add(time.Hour)
	if v := box(d); strings.Contains(v, "committer") || !strings.Contains(v, "committed ") {
		t.Errorf("another commit time must be shown, the same committer not:\n%s", v)
	}
	d.Committer, d.CommitterEmail = "", "ci@example.com"
	if v := box(d); !strings.Contains(v, "committer  <ci@example.com>") {
		t.Errorf("a committer with another email must be shown, also without a name:\n%s", v)
	}

	// The author is offered as name and email only if it has both, so that
	// no entry repeats another or starts with a space.
	titles := func() []string {
		var out []string
		for _, it := range m.commitCopyItems() {
			out = append(out, it.title+"="+it.value)
		}
		return out
	}
	d.Author = ""
	box(d)
	if got := titles(); slices.Contains(got, "Author= <ann@example.com>") || !slices.Contains(got, "Author email=ann@example.com") {
		t.Errorf("without a name: %q", got)
	}
	d.Author, d.AuthorEmail = "Ann", ""
	box(d)
	if got := titles(); slices.Contains(got, "Author=Ann") || !slices.Contains(got, "Author name=Ann") {
		t.Errorf("without an email: %q", got)
	}
}

// TestQuitDialogReturnsToTheTableWhenTheFocusIsGone checks that closing the
// quit dialog does not return to the focused panel or one of its overlays
// after the focus was left while the dialog was open.
func TestQuitDialogReturnsToTheTableWhenTheFocusIsGone(t *testing.T) {
	for _, overlay := range []string{"", "y", "o"} {
		m, r := focusModel(t)
		m.app.Launchers = launcher.NewCustom([]config.Launcher{shellLauncher})
		offline(m)
		if n, ok := m.ops.Fetch(m.repos, []domain.Repository{*r}); !ok {
			t.Fatal(n.Text)
		}
		keys(m, "c")
		if overlay != "" {
			keys(m, overlay)
		}
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
		if !m.confirmQuit {
			t.Fatalf("a running fetch must ask before quitting: mode %v", m.mode)
		}
		r.Availability = domain.NotARepository
		m.Update(tickMsg{})
		keys(m, "esc")
		if m.confirmQuit || m.mode != modeNormal || m.focus != nil {
			t.Errorf("overlay %q: closing the dialog must return to the table: mode %v", overlay, m.mode)
		}
	}
}

func TestCommitViewerHandover(t *testing.T) {
	m, r := focusModel(t)
	m.app.CommitViewer = launcher.NewCommitViewer([]string{"true", "{commit}"})
	offline(m)
	if n, ok := m.ops.Fetch(m.repos, []domain.Repository{*r}); !ok {
		t.Fatal(n.Text)
	}
	keys(m, "c", "enter")
	if m.message != "a fetch is in progress for api" {
		t.Errorf("a busy store must refuse the viewer: message %q", m.message)
	}
	setRow(m, 0, domain.StatusSucceeded, nil)
	if cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil || m.ops.StoreActivity(r.StoreID) != "an interactive session" {
		t.Errorf("Enter must hand the terminal to the viewer: message %q", m.message)
	}
	m.app.CommitViewer = launcher.NewCommitViewer([]string{"nope-xyz", "{commit}"})
	m.ops.EndHandover(r.StoreID)
	keys(m, "enter")
	if !m.messageErr || !strings.Contains(m.message, "[commit_viewer].command") {
		t.Errorf("an unavailable viewer must be reported: %q", m.message)
	}
}

// TestEnterOpensTheGitClientAtTheFocusedItem checks that Enter on a file or
// a branch of the focused panel starts the Git client with the arguments of
// its context, and in the table without them.
func TestEnterOpensTheGitClientAtTheFocusedItem(t *testing.T) {
	m, r := itemsModel(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tig"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m.app.GitClient = launcher.NewGitClient(config.GitClient{Command: []string{filepath.Join(dir, "tig")}}, "")
	keys(m, "c")
	for _, step := range []struct {
		keys []string
		want []string
	}{
		{nil, []string{"status"}}, {[]string{"j"}, []string{"status"}}, {[]string{"j", "j"}, []string{"refs"}}, {[]string{"esc"}, []string{}},
	} {
		keys(m, step.keys...)
		if got := m.gitClientCommand(r).Args[1:]; !slices.Equal(got, step.want) {
			t.Errorf("on %q: arguments %q, want %q", focusedKey(m), got, step.want)
		}
	}
}

// TestEnterHintOnAFile checks that the footer of a focused file names the
// Git client for Enter, not the commit viewer.
func TestEnterHintOnAFile(t *testing.T) {
	m, _ := itemsModel(t)
	keys(m, "c")
	if f := hintText(m.footerLine()); strings.Contains(f, "git show") || !strings.Contains(f, "Enter "+m.app.GitClient.Name()) {
		t.Errorf("footer on a file %q: want Enter for the Git client", f)
	}
}

func TestCommitCopy(t *testing.T) {
	m, r := focusModel(t)
	var copied []string
	m.clipboard = func(_ context.Context, text string) (string, error) {
		copied = append(copied, text)
		return "fake-copy", nil
	}
	keys(m, "c", "y")
	v := ansi.Strip(m.View())
	for _, want := range []string{"Copy ─ " + out1.ShortID, "Commit ID", out1.ID, "Short ID", "Subject", "outgoing work"} {
		if !strings.Contains(v, want) {
			t.Errorf("the commit copy menu lacks %q:\n%s", want, v)
		}
	}
	for i, want := range []string{out1.ID, out1.ShortID, "outgoing work"} {
		if i > 0 {
			keys(m, "y")
		}
		for range i {
			keys(m, "j")
		}
		if cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
			m.Update(cmd())
		}
		if m.mode != modeDetail || len(copied) != i+1 || copied[i] != want {
			t.Fatalf("entry %d: mode %v, copied %q", i, m.mode, copied)
		}
	}

	// The author is offered once the details are read.
	if v := ansi.Strip(m.View()); !strings.Contains(v, "loading…") {
		t.Fatalf("the details must not be read yet:\n%s", v)
	}
	keys(m, "y")
	if v := ansi.Strip(m.View()); strings.Contains(v, "Author") {
		t.Errorf("the author must not be offered before the details are read:\n%s", v)
	}
	keys(m, "esc")
	m.commits[commitKey{r.StoreID, out1.ID}] = commitEntry{details: domain.CommitDetails{ID: out1.ID, Author: "Ann",
		AuthorEmail: "ann@example.com", Message: "outgoing work"}}
	keys(m, "y")
	v = ansi.Strip(m.View())
	// The values start in one column, after the longest title.
	for _, want := range []string{"Author        Ann <ann@example.com>", "Author name   Ann", "Author email  ann@example.com",
		"Commit ID     " + out1.ID} {
		if !strings.Contains(v, want) {
			t.Errorf("the commit copy menu lacks %q:\n%s", want, v)
		}
	}
	keys(m, "esc")
	for i, want := range []string{"Ann <ann@example.com>", "Ann", "ann@example.com"} {
		keys(m, "y")
		// The author entries follow the IDs, the subject, the web URL, the
		// reference, the message, and its body.
		for range 7 + i {
			keys(m, "j")
		}
		if cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
			m.Update(cmd())
		}
		if got := copied[len(copied)-1]; m.mode != modeDetail || got != want {
			t.Fatalf("author entry %d: mode %v, copied %q, want %q", i, m.mode, got, want)
		}
	}
}

// TestLauncherKeyStartsIt checks that a launcher's key in the open menu
// starts it like Enter, detached or in the terminal.
func TestLauncherKeyStartsIt(t *testing.T) {
	exe, out := recorder(t)
	m, r := launcherModel(t,
		config.Launcher{Name: "Shell", Key: "s", Command: []string{"true"}},
		config.Launcher{Name: "Open", Key: "b", Command: []string{exe, "{web_url}"}, Detach: true})
	keys(m, "o", "b")
	if m.mode != modeNormal || m.messageErr || m.message != "started Open" {
		t.Errorf("b must start the detached launcher: mode %v, message %q", m.mode, m.message)
	}
	if got := waitForFile(t, out); got != "https://host/o/api" {
		t.Errorf("arguments %q", got)
	}
	keys(m, "o", "s")
	if m.mode != modeNormal || m.ops.StoreActivity(r.StoreID) != "an interactive session" {
		t.Errorf("s must hand the terminal to the launcher: mode %v, message %q", m.mode, m.message)
	}
}

// TestLaunchersForTheHostOfTheRepository checks that the menu offers a
// launcher with hosts only for a repository on one of them, also on an SSH
// alias, that a shared key starts the one offered, and that a repository
// without a remote gets only launchers without hosts.
func TestLaunchersForTheHostOfTheRepository(t *testing.T) {
	pr := config.Launcher{Name: "Pull request", Key: "p", Command: []string{"true"}, Detach: true,
		Hosts: []string{"github.com", "github-work"}}
	mr := config.Launcher{Name: "Merge request", Key: "p", Command: []string{"true"}, Detach: true,
		Hosts: []string{"gitlab.com"}}
	for _, c := range []struct{ url, want, other string }{
		{"git@github.com:o/api.git", "Pull request", "Merge request"},
		{"https://GitLab.com/g/api.git", "Merge request", "Pull request"},
		{"git@github-work:o/api.git", "Pull request", "Merge request"},
	} {
		m, r := launcherModel(t, shellLauncher, pr, mr)
		r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: c.url}})
		r.PrimaryRemote = &r.Remotes.Value[0]
		keys(m, "o")
		if v := ansi.Strip(m.View()); !strings.Contains(v, c.want) || strings.Contains(v, c.other) {
			t.Errorf("%s: the menu must offer %q, not %q:\n%s", c.url, c.want, c.other, v)
		}
		keys(m, "p")
		if m.messageErr || m.message != "started "+c.want {
			t.Errorf("%s: p must start %q: message %q", c.url, c.want, m.message)
		}
	}
	m, r := launcherModel(t, shellLauncher, pr, mr)
	r.Remotes = domain.KnownValue([]domain.Remote{})
	r.PrimaryRemote = nil
	keys(m, "o")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Shell") || strings.Contains(v, "request") {
		t.Errorf("without a remote, only launchers without hosts must be offered:\n%s", v)
	}

	// When launchers exist only for other hosts, the message names the host
	// instead of asking for launchers.
	m, r = launcherModel(t, pr, mr)
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "git@bitbucket.org:o/api.git"}})
	r.PrimaryRemote = &r.Remotes.Value[0]
	keys(m, "o")
	if m.mode == modeLaunchers || m.message != "no launchers for host bitbucket.org" {
		t.Errorf("mode %v, message %q", m.mode, m.message)
	}
}

// TestLauncherBranchPlaceholders checks the values of {branch}, {remote},
// and {upstream}, and that a launcher whose placeholder has no value names
// the reason and does not run.
func TestLauncherBranchPlaceholders(t *testing.T) {
	exe, out := recorder(t)
	rec := config.Launcher{Name: "Rec", Key: "r", Command: []string{exe, "{branch}", "{remote}", "{upstream}"}, Detach: true}
	m, r := launcherModel(t, rec)
	r.Head = domain.KnownValue(domain.HeadState{Branch: "feature/x"})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/feature/x"})
	keys(m, "o", "r")
	if got := waitForFile(t, out); m.messageErr || got != "feature/x origin origin/feature/x" {
		t.Fatalf("arguments %q, message %q", got, m.message)
	}

	branchOnly := config.Launcher{Name: "Branch", Key: "b", Command: []string{"true", "{branch}"}, Detach: true}
	m, r = launcherModel(t, branchOnly)
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main", Unborn: true})
	keys(m, "o", "b")
	if m.messageErr || m.message != "started Branch" {
		t.Errorf("an unborn HEAD must give the branch it will create: message %q", m.message)
	}

	for _, c := range []struct {
		name   string
		change func(r *domain.Repository)
		want   string
	}{
		{"detached", func(r *domain.Repository) { r.Head = domain.KnownValue(domain.HeadState{Detached: true}) },
			"Rec: detached HEAD"},
		{"no remote", func(r *domain.Repository) {
			r.Remotes, r.PrimaryRemote = domain.KnownValue([]domain.Remote{}), nil
		}, "Rec: no remote configured"},
		{"no upstream", func(r *domain.Repository) { r.Upstream = domain.KnownValue(domain.UpstreamState{}) },
			"Rec: no upstream"},
		{"gone", func(r *domain.Repository) {
			r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/x", Gone: true})
		}, "Rec: upstream gone"},
		{"control character", func(r *domain.Repository) {
			r.PrimaryRemote = &domain.Remote{Name: "or\x1bigin", URL: "git@host:o/api.git"}
		},
			"Rec: the remote name contains control characters"},
		// A leading dash would make the value an option of the program.
		{"branch option", func(r *domain.Repository) { r.Head = domain.KnownValue(domain.HeadState{Branch: "--output=x"}) },
			"Rec: the branch starts with '-'"},
		{"remote option", func(r *domain.Repository) { r.PrimaryRemote = &domain.Remote{Name: "-x", URL: "git@host:o/api.git"} },
			"Rec: the remote name starts with '-'"},
		{"upstream option", func(r *domain.Repository) {
			r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "-x"})
		}, "Rec: the upstream starts with '-'"},
	} {
		m, r := launcherModel(t, rec)
		r.Head = domain.KnownValue(domain.HeadState{Branch: "feature/x"})
		r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/feature/x"})
		c.change(r)
		keys(m, "o", "r")
		if m.mode != modeLaunchers || !m.messageErr || m.message != c.want {
			t.Errorf("%s: mode %v, message %q, want %q", c.name, m.mode, m.message, c.want)
		}
	}
}

// TestLauncherValuesDecideEveryPlaceholder checks that the view gives every
// placeholder that the configuration accepts a value or the reason why it
// has none, on a repository alone and on a commit with a selected file. A
// placeholder that it left out would reach the program as an empty
// argument.
func TestLauncherValuesDecideEveryPlaceholder(t *testing.T) {
	plain, r := launcherModel(t)
	onCommit, c := commitFileModel(t, []domain.FileChange{{Path: "a.go", Status: "M"}})
	c.Head = domain.KnownValue(domain.HeadState{Branch: "feature/x"})
	c.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/feature/x"})
	if err := os.WriteFile(filepath.Join(c.Location.WorktreeRoot, "a.go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	keys(onCommit, "l")
	for name, tc := range map[string]struct {
		m *Model
		r *domain.Repository
	}{"repository": {plain, r}, "commit with a file": {onCommit, c}} {
		v, missing := tc.m.launcherValues(tc.r)
		for _, ph := range config.LauncherPlaceholders {
			if _, ok := v[ph]; !ok {
				t.Errorf("%s: %s has neither a value nor a decision that it has none", name, ph)
			}
		}
		for ph := range v {
			if !slices.Contains(config.LauncherPlaceholders, ph) {
				t.Errorf("%s: %s has a value but is no placeholder of the configuration", name, ph)
			}
		}
		for ph := range missing {
			if !slices.Contains(config.LauncherPlaceholders, ph) {
				t.Errorf("%s: %s has a reason but is no placeholder of the configuration", name, ph)
			}
		}
	}
	// On a commit with a file in the worktree, every placeholder has a value.
	v, missing := onCommit.launcherValues(c)
	for _, ph := range config.LauncherPlaceholders {
		if v[ph] == "" || missing[ph] != "" {
			t.Errorf("%s = %q, reason %q; want a value on a commit with a file", ph, v[ph], missing[ph])
		}
	}
}

// launcherNames returns the names of the entries of the launcher menu.
func launcherNames(m *Model) []string {
	var names []string
	for _, l := range m.menuLaunchers() {
		names = append(names, l.Name)
	}
	return names
}

// TestFileLaunchersOnlyOnFiles checks that a launcher with {file} is offered
// only in the menu of a focused file, after the repository launchers.
func TestFileLaunchersOnlyOnFiles(t *testing.T) {
	edit := config.Launcher{Name: "Edit", Key: "e", Command: []string{"true", "{file}"}, Detach: true}
	m, r := launcherModel(t, edit, shellLauncher)
	addItems(r)
	if got := launcherNames(m); !slices.Equal(got, []string{"Shell"}) {
		t.Errorf("table: menu %q, want only the repository launcher", got)
	}
	keys(m, "c")
	for _, step := range []struct {
		key  string
		want []string
	}{
		{"", []string{"Shell", "Edit"}}, {"j", []string{"Shell", "Edit"}}, {"j", []string{"Shell"}}, {"j", []string{"Shell"}},
	} {
		if step.key != "" {
			keys(m, step.key)
		}
		if got := launcherNames(m); !slices.Equal(got, step.want) {
			t.Errorf("on %q: menu %q, want %q", focusedKey(m), got, step.want)
		}
	}

	m, r = launcherModel(t)
	addItems(r)
	keys(m, "c", "o")
	if want := "no launchers for files; add [[launchers]] to the configuration"; m.mode != modeDetail || m.message != want {
		t.Errorf("on a file without launchers: mode %v, message %q", m.mode, m.message)
	}
}

// commitFileModel focuses the commit out1 of launcherModel, whose details list
// files, in a worktree that is a temporary directory.
func commitFileModel(t *testing.T, files []domain.FileChange, ls ...config.Launcher) (*Model, *domain.Repository) {
	t.Helper()
	m, r := launcherModel(t, ls...)
	keys(m, "c")
	m.commits[commitKey{r.StoreID, out1.ID}] = commitEntry{details: domain.CommitDetails{ID: out1.ID, Parents: []string{"aaaaaaa"},
		Message: "outgoing work\n\nbody\n", Author: "Ann", AuthorEmail: "ann@example.com", Files: files}}
	if m.focus.commitID() != out1.ID {
		t.Fatalf("focus %q, want the commit %s", focusedKey(m), out1.ID)
	}
	return m, r
}

// TestCopyThePathOfAFileOfACommit checks that the copy menu of a commit
// offers the paths of the file selected with l, and keeps its keys unique.
func TestCopyThePathOfAFileOfACommit(t *testing.T) {
	m, r := commitFileModel(t, []domain.FileChange{{Path: "src/a.go", Status: "M"}, {Path: "b.go", Status: "A"}})
	if _, ok := copyItemOf(m, "p"); ok {
		t.Error("without a selected file, the copy menu must not offer a path")
	}
	keys(m, "l")
	if it, ok := copyItemOf(m, "p"); !ok || it.value != "src/a.go" || it.title != "Path" {
		t.Errorf("p = %+v, want the path relative to the worktree", it)
	}
	if it, ok := copyItemOf(m, "f"); !ok || it.value != filepath.Join(r.Location.WorktreeRoot, "src/a.go") || it.title != "Absolute path" {
		t.Errorf("f = %+v, want the absolute path", it)
	}
	if it, ok := copyItemOf(m, "a"); !ok || it.value != "Ann <ann@example.com>" {
		t.Errorf("a must stay the author: %+v", it)
	}
	seen := map[string]bool{}
	for _, it := range m.menuCopyItems(r) {
		if seen[it.key] {
			t.Errorf("the key %s is used twice", it.key)
		}
		seen[it.key] = true
	}
}

// TestFileLaunchersOnAFileOfACommit checks that the launcher menu of a
// commit adds the file launchers after the commit launchers once a file is
// selected.
func TestFileLaunchersOnAFileOfACommit(t *testing.T) {
	edit := config.Launcher{Name: "Edit", Key: "e", Command: []string{"true", "{file}"}, Detach: true}
	m, _ := commitFileModel(t, []domain.FileChange{{Path: "a.go", Status: "M"}}, edit, commitPageLauncher, shellLauncher)
	if got, want := launcherNames(m), []string{"Shell", "Commit page"}; !slices.Equal(got, want) {
		t.Errorf("without a selected file: menu %q, want %q", got, want)
	}
	keys(m, "l")
	if got, want := launcherNames(m), []string{"Shell", "Commit page", "Edit"}; !slices.Equal(got, want) {
		t.Errorf("with a selected file: menu %q, want %q", got, want)
	}
}

// TestFileLauncherOnAFileOfACommitNeedsTheWorktreeFile checks that {file}
// of a file of a commit is the file in the worktree, and that a launcher
// names the reason if the worktree lacks it, such as after a deletion or a
// later rename.
func TestFileLauncherOnAFileOfACommitNeedsTheWorktreeFile(t *testing.T) {
	exe, out := recorder(t)
	rec := config.Launcher{Name: "Rec", Key: "r", Command: []string{exe, "{file}"}, Detach: true}
	const missing = "Rec: the file is not in the worktree"
	for _, c := range []struct {
		name    string
		file    domain.FileChange
		present bool
	}{
		{"present", domain.FileChange{Path: "src/app.go", Status: "M"}, true},
		{"deleted by the commit", domain.FileChange{Path: "gone.go", Status: "D"}, false},
		{"renamed by the commit", domain.FileChange{Path: "new.go", Status: "R"}, true},
		{"renamed again since", domain.FileChange{Path: "new.go", Status: "R"}, false},
	} {
		m, r := commitFileModel(t, []domain.FileChange{c.file}, rec)
		path := filepath.Join(r.Location.WorktreeRoot, c.file.Path)
		if c.present {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		os.Remove(out)
		keys(m, "l", "o")
		if len(m.menuLaunchers()) != 1 {
			t.Fatalf("%s: menu %q, want the file launcher", c.name, launcherNames(m))
		}
		if reason := launcherReason(m.menuLaunchers()[0], func() map[string]string { _, mi := m.launcherValues(r); return mi }()); (reason == "") != c.present {
			t.Errorf("%s: reason in the menu %q", c.name, reason)
		}
		keys(m, "r")
		if !c.present {
			if m.mode != modeLaunchers || !m.messageErr || m.message != missing {
				t.Errorf("%s: mode %v, message %q, want %q", c.name, m.mode, m.message, missing)
			}
			continue
		}
		if got := waitForFile(t, out); m.messageErr || got != path {
			t.Errorf("%s: message %q, argument %q, want %q", c.name, m.message, got, path)
		}
	}
}

// TestLauncherMenuChecksTheFileWhenItOpens checks that the launcher menu
// looks for the worktree file of a file of a commit when it opens, not in
// every frame, where a hanging network mount would block the interface, and
// that starting the launcher checks it again.
func TestLauncherMenuChecksTheFileWhenItOpens(t *testing.T) {
	exe, _ := recorder(t)
	rec := config.Launcher{Name: "Rec", Key: "r", Command: []string{exe, "{file}"}, Detach: true}
	m, r := commitFileModel(t, []domain.FileChange{{Path: "app.go", Status: "M"}}, rec)
	path := filepath.Join(r.Location.WorktreeRoot, "app.go")
	if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	keys(m, "l", "o")
	const missing = "the file is not in the worktree"
	if v := ansi.Strip(m.View()); m.mode != modeLaunchers || strings.Contains(v, missing) {
		t.Fatalf("the menu must offer the launcher:\n%s", v)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if v := ansi.Strip(m.View()); strings.Contains(v, missing) {
		t.Errorf("drawing the menu must not look into the file system:\n%s", v)
	}
	keys(m, "r")
	if !m.messageErr || m.message != "Rec: "+missing {
		t.Errorf("starting the launcher must check the file again: %q", m.message)
	}
}

// TestLauncherMenuFollowsAnInspection checks that the open launcher menu
// takes the result of an inspection of its repository, which can give a
// placeholder the value it lacked when the menu opened.
func TestLauncherMenuFollowsAnInspection(t *testing.T) {
	branch := config.Launcher{Name: "Branch", Key: "b", Command: []string{"true", "{branch}"}, Detach: true}
	m, r := launcherModel(t, branch)
	r.Head.Valid = false
	_, reason := branchValue(r)
	keys(m, "o")
	if v := ansi.Strip(m.View()); m.mode != modeLaunchers || reason == "" || !strings.Contains(v, reason) {
		t.Fatalf("before the inspection, the menu must name why {branch} has no value (%q):\n%s", reason, v)
	}
	r.Head.Valid = true
	r.Inspected.Generation++
	m.Update(tickMsg{})
	if v := ansi.Strip(m.View()); strings.Contains(v, reason) {
		t.Errorf("after the inspection, the menu must offer the launcher:\n%s", v)
	}
}

// TestCopyTheWebAddressOfACommit checks that the copy menu of a commit
// offers its web page, the value of {commit_url}, or the reason of the
// launcher menu.
func TestCopyTheWebAddressOfACommit(t *testing.T) {
	m, r := commitFileModel(t, nil)
	want := "https://host/o/api/commit/" + out1.ID
	if it, ok := copyItemOf(m, "w"); !ok || it.value != want || it.reason != "" {
		t.Errorf("w = %+v, want %s", it, want)
	}
	if v, _ := m.launcherValues(r); v[config.PlaceholderCommitURL] != want {
		t.Errorf("{commit_url} = %q, want the same as the copy menu", v[config.PlaceholderCommitURL])
	}
	for name, c := range map[string]struct {
		remotes domain.Known[[]domain.Remote]
		reason  string
	}{
		"no remote":       {domain.KnownValue([]domain.Remote{}), "no remote configured"},
		"unknown remotes": {domain.Known[[]domain.Remote]{}, "remotes unknown"},
		"no web address":  {domain.KnownValue([]domain.Remote{{Name: "origin", URL: "/srv/git/api.git"}}), "no web URL for this remote"},
	} {
		r.Remotes, r.PrimaryRemote = c.remotes, nil
		if c.remotes.Valid && len(c.remotes.Value) > 0 {
			r.PrimaryRemote = &r.Remotes.Value[0]
		}
		if it, ok := copyItemOf(m, "w"); !ok || it.value != "" || it.reason != c.reason {
			t.Errorf("%s: w = %+v, want the reason %q", name, it, c.reason)
		}
	}
}

// focusBranch moves the focus of the panel to the listed branch.
func focusBranch(t *testing.T, m *Model) {
	t.Helper()
	keys(m, "c")
	for i := 0; i < 20 && m.focus != nil && m.focus.item.branch == nil; i++ {
		keys(m, "j")
	}
	if m.focus == nil || m.focus.item.branch == nil {
		t.Fatal("no branch to focus")
	}
}

// TestCopyTheUpstreamAndCommitOfABranch checks that the copy menu of a
// branch offers its upstream and the full ID of its latest commit, or the
// reasons why there are none.
func TestCopyTheUpstreamAndCommitOfABranch(t *testing.T) {
	for _, c := range []struct {
		name             string
		branch           domain.BranchState
		upstream, commit string // a value, or the reason after "!"
	}{
		{"with upstream", domain.BranchState{Name: "wip", Upstream: "origin/wip", Ahead: 2, CommitID: strings.Repeat("9", 40)},
			"origin/wip", strings.Repeat("9", 40)},
		{"no upstream", domain.BranchState{Name: "spike", CommitID: strings.Repeat("8", 40)}, "!no upstream", strings.Repeat("8", 40)},
		{"gone", domain.BranchState{Name: "old", Upstream: "origin/old", Gone: true, CommitID: strings.Repeat("7", 40)},
			"!upstream gone", strings.Repeat("7", 40)},
		{"missing", domain.BranchState{Name: "release", Pinned: true, Missing: true}, "!no upstream", "!the branch is missing"},
	} {
		m, r := itemsModel(t)
		r.Branches = domain.KnownValue([]domain.BranchState{c.branch})
		focusBranch(t, m)
		for key, want := range map[string]string{"u": c.upstream, "c": c.commit} {
			it, ok := copyItemOf(m, key)
			value, reason := want, ""
			if strings.HasPrefix(want, "!") {
				value, reason = "", want[1:]
			}
			if !ok || it.value != value || it.reason != reason {
				t.Errorf("%s: %s = %+v, want value %q, reason %q", c.name, key, it, value, reason)
			}
		}
		if it, ok := copyItemOf(m, "b"); !ok || it.value != c.branch.Name {
			t.Errorf("%s: b = %+v, want the name", c.name, it)
		}
	}
}

// TestCopyKeysAreUniquePerMenu checks the keys of the copy menus of a commit
// with all its entries and of a branch.
func TestCopyKeysAreUniquePerMenu(t *testing.T) {
	m, r := commitFileModel(t, []domain.FileChange{{Path: "a.go", Status: "M"}})
	keys(m, "l")
	check := func(what string) {
		seen := map[string]bool{}
		for _, it := range m.menuCopyItems(r) {
			if seen[it.key] {
				t.Errorf("%s: the key %s is used twice", what, it.key)
			}
			seen[it.key] = true
		}
	}
	check("commit")
	m, r = itemsModel(t)
	focusBranch(t, m)
	check("branch")
}

// TestFileLauncherGetsTheAbsolutePath checks the value of {file}, and that
// a launcher on a deleted file or on a path with control characters names
// the reason and does not run.
// TestPathLaunchersRefuseControlCharacters checks that {path} and
// {workspace} are never passed with a control character of a directory
// name, as no other placeholder is, while a launcher without them runs.
func TestPathLaunchersRefuseControlCharacters(t *testing.T) {
	exe, out := recorder(t)
	for name, c := range map[string]struct {
		placeholder string
		set         func(r *domain.Repository, dir string)
		reason      string
	}{
		"path":      {"{path}", func(r *domain.Repository, dir string) { r.Location.WorktreeRoot = dir }, "the path contains control characters"},
		"workspace": {"{workspace}", func(r *domain.Repository, dir string) { r.Workspace = dir }, "the workspace contains control characters"},
	} {
		rec := config.Launcher{Name: "Rec", Key: "r", Command: []string{exe, c.placeholder}, Detach: true}
		// The recorder writes its working directory, which stays the
		// repository for a launcher without the placeholder.
		pwd := filepath.Join(t.TempDir(), "pwd")
		if err := os.WriteFile(pwd, []byte("#!/bin/sh\npwd > "+out+".tmp && mv "+out+".tmp "+out+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		plain := config.Launcher{Name: "Plain", Key: "p", Command: []string{pwd}, Detach: true}
		m, r := launcherModel(t, rec, plain)
		dir := filepath.Join(t.TempDir(), "a\x1bb")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		c.set(r, dir)
		os.Remove(out)
		keys(m, "o", "r")
		if want := "Rec: " + c.reason; m.mode != modeLaunchers || !m.messageErr || m.message != want {
			t.Errorf("%s: mode %v, message %q, want %q", name, m.mode, m.message, want)
		}
		keys(m, "p")
		if got := waitForFile(t, out); got != r.Location.WorktreeRoot {
			t.Errorf("%s: a launcher without the placeholder must run in the repository: %q", name, got)
		}
	}
}

func TestFileLauncherGetsTheAbsolutePath(t *testing.T) {
	exe, out := recorder(t)
	rec := config.Launcher{Name: "Rec", Key: "r", Command: []string{exe, "{file}"}, Detach: true}
	for _, c := range []struct {
		name   string
		change domain.Change
		want   string // the argument, or the message if the launcher must not run
	}{
		{"modified", domain.Change{Index: 'M', Worktree: 'M', Path: "src/app.go"}, "src/app.go"},
		{"untracked", domain.Change{Index: '?', Worktree: '?', Path: "-notes.md"}, "-notes.md"},
		{"renamed", domain.Change{Index: 'R', Worktree: '.', Path: "new.go", OrigPath: "old.go"}, "new.go"},
		{"deleted by them", domain.Change{Index: 'U', Worktree: 'D', Path: "x.go", Conflict: true}, "x.go"},
		{"deleted by us", domain.Change{Index: 'D', Worktree: 'U', Path: "x.go", Conflict: true}, "x.go"},
		{"both deleted", domain.Change{Index: 'D', Worktree: 'D', Path: "x.go", Conflict: true}, "Rec: the file is deleted"},
		{"deleted", domain.Change{Index: '.', Worktree: 'D', Path: "x.go"}, "Rec: the file is deleted"},
		{"added and deleted", domain.Change{Index: 'A', Worktree: 'D', Path: "x.go"}, "Rec: the file is deleted"},
		// The index lacks the path, so its letters say nothing about the
		// worktree: git rm --cached keeps the file, maybe ignored or beyond
		// the listed entries.
		{"staged deletion", domain.Change{Index: 'D', Worktree: '.', Path: "x.go"}, "x.go"},
		{"control character", domain.Change{Index: '?', Worktree: '?', Path: "a\x1bb"}, "Rec: the file path contains control characters"},
	} {
		m, r := launcherModel(t, rec)
		r.Changes = domain.KnownValue(domain.ChangeList{Entries: []domain.Change{c.change}})
		os.Remove(out)
		keys(m, "c", "o", "r")
		if strings.HasPrefix(c.want, "Rec: ") {
			if m.mode != modeLaunchers || !m.messageErr || m.message != c.want {
				t.Errorf("%s: mode %v, message %q, want %q", c.name, m.mode, m.message, c.want)
			}
			continue
		}
		if got, want := waitForFile(t, out), filepath.Join(r.Location.WorktreeRoot, c.want); m.messageErr || got != want {
			t.Errorf("%s: argument %q, want %q; message %q", c.name, got, want, m.message)
		}
	}
}

// TestBranchLaunchersOnAFocusedBranch checks that {branch} and {upstream}
// are those of a focused branch, and those of the checked-out branch
// elsewhere.
func TestBranchLaunchersOnAFocusedBranch(t *testing.T) {
	exe, out := recorder(t)
	rec := config.Launcher{Name: "Rec", Key: "r", Command: []string{exe, "{branch}", "{upstream}"}, Detach: true}
	setup := func(change func(b *domain.BranchState)) (*Model, *domain.Repository) {
		m, r := launcherModel(t, rec)
		addItems(r)
		r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
		r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main"})
		change(&r.Branches.Value[0])
		return m, r
	}
	toBranch := func(m *Model) {
		if m.mode != modeDetail {
			keys(m, "c")
		}
		for i := 0; i < 5 && !strings.HasPrefix(focusedKey(m), "branch:"); i++ {
			keys(m, "j")
		}
	}
	m, _ := setup(func(*domain.BranchState) {})
	for _, step := range []struct {
		move func(m *Model)
		want string
	}{
		{func(m *Model) { keys(m, "c") }, "main origin/main"}, {toBranch, "wip origin/wip"}, {func(m *Model) { keys(m, "esc") }, "main origin/main"},
	} {
		step.move(m)
		os.Remove(out)
		keys(m, "o", "r")
		if got := waitForFile(t, out); m.messageErr || got != step.want {
			t.Errorf("on %q: arguments %q, want %q; message %q", focusedKey(m), got, step.want, m.message)
		}
	}
	for _, c := range []struct {
		name   string
		change func(b *domain.BranchState)
		want   string
	}{
		{"no upstream", func(b *domain.BranchState) { b.Upstream, b.UpstreamRef = "", "" }, "Rec: no upstream"},
		{"gone", func(b *domain.BranchState) { b.Gone = true }, "Rec: upstream gone"},
		{"branch option", func(b *domain.BranchState) { b.Name = "-x" }, "Rec: the branch starts with '-'"},
	} {
		m, _ := setup(c.change)
		toBranch(m)
		keys(m, "o", "r")
		if m.mode != modeLaunchers || !m.messageErr || m.message != c.want {
			t.Errorf("%s: mode %v, message %q, want %q", c.name, m.mode, m.message, c.want)
		}
	}
}

// TestUnavailableLauncherChosenByKey checks that a key of an entry that
// cannot run moves the cursor to it, keeps the menu open, and reports the
// reason, as Enter does.
func TestUnavailableLauncherChosenByKey(t *testing.T) {
	m, r := launcherModel(t, shellLauncher,
		config.Launcher{Name: "Browser", Key: "b", Command: []string{"true", "{web_url}"}, Detach: true})
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "/srv/git/api.git"}})
	r.PrimaryRemote = &r.Remotes.Value[0]
	keys(m, "o", "b")
	if m.mode != modeLaunchers || m.overlayIdx != 1 || !m.messageErr || m.message != "Browser: no web URL for this remote" {
		t.Errorf("mode %v, cursor %d, message %q", m.mode, m.overlayIdx, m.message)
	}
}

// TestLauncherMenuKeyWithoutEntry checks that a key that no entry has does
// nothing.
func TestLauncherMenuKeyWithoutEntry(t *testing.T) {
	m, _ := launcherModel(t, shellLauncher, config.Launcher{Name: "Files", Key: "f", Command: []string{"true"}})
	keys(m, "o")
	before := m.message
	keys(m, "x")
	if m.mode != modeLaunchers || m.overlayIdx != 0 || m.message != before {
		t.Errorf("a key without an entry must do nothing: mode %v, cursor %d, message %q", m.mode, m.overlayIdx, m.message)
	}
}

// copyByKey opens the copy menu, presses key, and delivers the result of
// the copy command.
func copyByKey(m *Model, key string) {
	keys(m, "y")
	if cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}); cmd != nil {
		m.Update(cmd())
	}
}

// TestCopyMenuKeys checks that the fixed keys of the copy menu of a
// repository copy their values.
func TestCopyMenuKeys(t *testing.T) {
	m, copied := copyModel(t, copyRepo(), nil)
	for _, tc := range []struct{ key, want string }{
		{"p", "/r/api"}, {"b", "main"}, {"u", "git@host:o/api.git"}, {"w", "https://host/o/api"},
	} {
		copyByKey(m, tc.key)
		if n := len(*copied); n == 0 || (*copied)[n-1] != tc.want || m.mode != modeNormal {
			t.Errorf("%s: copied %q, mode %v; want %q", tc.key, *copied, m.mode, tc.want)
		}
	}
}

// TestCommitCopyMenuKeys checks the fixed keys of the copy menu of a
// commit, and that the key of an entry that is not shown yet does nothing.
func TestCommitCopyMenuKeys(t *testing.T) {
	m, r := focusModel(t)
	var copied []string
	m.clipboard = func(_ context.Context, text string) (string, error) {
		copied = append(copied, text)
		return "fake-copy", nil
	}
	keys(m, "c")
	keys(m, "y", "a")
	if m.mode != modeCopy || len(copied) != 0 {
		t.Fatalf("a before the details are read must do nothing: mode %v, copied %q", m.mode, copied)
	}
	keys(m, "esc")
	m.commits[commitKey{r.StoreID, out1.ID}] = commitEntry{details: domain.CommitDetails{ID: out1.ID, Author: "Ann",
		AuthorEmail: "ann@example.com", Message: "outgoing work", AuthorTime: time.Date(2026, 11, 5, 12, 0, 0, 0, time.Local)}}
	for _, tc := range []struct{ key, want string }{
		{"c", out1.ID}, {"s", out1.ShortID}, {"t", "outgoing work"}, {"r", out1.ShortID + " (outgoing work, 2026-11-05)"},
		{"a", "Ann <ann@example.com>"}, {"n", "Ann"}, {"e", "ann@example.com"},
	} {
		copyByKey(m, tc.key)
		if n := len(copied); n == 0 || copied[n-1] != tc.want || m.mode != modeDetail {
			t.Errorf("%s: copied %q, mode %v; want %q", tc.key, copied, m.mode, tc.want)
		}
	}
}

// focusCommit focuses the commit out1 of focusModel with the given details
// read, and records what is copied, text of several lines apart.
func focusCommit(t *testing.T, d domain.CommitDetails) (m *Model, r *domain.Repository, copied, lines *[]string) {
	t.Helper()
	m, r = focusModel(t)
	keys(m, "c")
	d.ID = out1.ID
	m.commits[commitKey{r.StoreID, out1.ID}] = commitEntry{details: d}
	copied, lines = new([]string), new([]string)
	record := func(to *[]string) func(context.Context, string) (string, error) {
		return func(_ context.Context, text string) (string, error) {
			*to = append(*to, text)
			return "fake-copy", nil
		}
	}
	m.clipboard, m.clipboardLines = record(copied), record(lines)
	return m, r, copied, lines
}

// copyItemOf returns the entry of the copy menu of the focused item with
// key.
func copyItemOf(m *Model, key string) (copyItem, bool) {
	items := m.menuCopyItems(m.current())
	i := slices.IndexFunc(items, func(it copyItem) bool { return it.key == key })
	if i < 0 {
		return copyItem{}, false
	}
	return items[i], true
}

// TestCommitCopyMessage checks that the message of a commit is copied as a
// whole and as its body, which follows the first blank line and keeps its
// own.
func TestCommitCopyMessage(t *testing.T) {
	for _, tc := range []struct{ name, message, body string }{
		{"blank lines", "subject\n\nfirst\n\n\tsecond\nthird", "first\n\n\tsecond\nthird"},
		{"subject of two lines", "sub\nject\n\nbody", "body"},
		{"indented after blank lines", "subject\n \n\n  - item\nend", "  - item\nend"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _, lines := focusCommit(t, domain.CommitDetails{Message: tc.message})
			copyByKey(m, "m")
			copyByKey(m, "b")
			if !slices.Equal(*lines, []string{tc.message, tc.body}) || m.mode != modeDetail {
				t.Errorf("copied %q, mode %v; want %q and %q", *lines, m.mode, tc.message, tc.body)
			}
		})
	}
}

// TestCommitCopyMessageNeedsTheDetails checks that the message is not
// offered before the details that hold it are read.
func TestCommitCopyMessageNeedsTheDetails(t *testing.T) {
	m, r, _, _ := focusCommit(t, domain.CommitDetails{Message: "subject\n\nbody"})
	for _, read := range []bool{true, false} {
		if !read {
			delete(m.commits, commitKey{r.StoreID, out1.ID})
		}
		for _, key := range []string{"m", "b"} {
			if _, ok := copyItemOf(m, key); ok != read {
				t.Errorf("details read %v: entry %s offered %v", read, key, ok)
			}
		}
	}
}

// TestCommitCopyWithoutBody checks that the body of a commit that has none
// names the reason.
func TestCommitCopyWithoutBody(t *testing.T) {
	m, _, _, lines := focusCommit(t, domain.CommitDetails{Message: "subject\nof two lines"})
	copyByKey(m, "b")
	if len(*lines) != 0 || m.mode != modeCopy || !m.messageErr || !strings.Contains(m.message, "the commit has no body") {
		t.Errorf("copied %q, mode %v, message %q", *lines, m.mode, m.message)
	}
}

// TestCopyOfSeveralLinesShowsTheirNumber checks that the menu and the
// status line name the number of lines instead of the text, and a text of
// one line like any other value.
func TestCopyOfSeveralLinesShowsTheirNumber(t *testing.T) {
	m, _, _, _ := focusCommit(t, domain.CommitDetails{Message: "subject\n\nonly line"})
	keys(m, "y")
	v := ansi.Strip(m.View())
	if l := lineWith(t, v, ansi.Strip(m.keycap("m"))+" Message "); !strings.Contains(l, "3 lines") || strings.Contains(l, "subject") {
		t.Errorf("menu line of the message: %q", l)
	}
	if l := lineWith(t, v, ansi.Strip(m.keycap("b"))+" Body "); !strings.Contains(l, "only line") {
		t.Errorf("menu line of the body: %q", l)
	}
	keys(m, "esc")
	copyByKey(m, "m")
	if want := "copied message, 3 lines (fake-copy)"; m.message != want {
		t.Errorf("status line %q, want %q", m.message, want)
	}
	copyByKey(m, "b")
	if want := "copied message body only line (fake-copy)"; m.message != want {
		t.Errorf("status line %q, want %q", m.message, want)
	}
}

// TestCopyAllowsLineBreaksInTheMessageOnly checks that a message with an
// escape sequence is refused, and that the other values of a commit are
// still refused with a line break.
func TestCopyAllowsLineBreaksInTheMessageOnly(t *testing.T) {
	m, _, copied, lines := focusCommit(t, domain.CommitDetails{Message: "subject\n\n\x1b[201~rm", Author: "Ann\nrm"})
	for _, key := range []string{"m", "b", "n"} {
		copyByKey(m, key)
		if !m.messageErr || !strings.Contains(m.message, "control characters") {
			t.Errorf("%s: message %q", key, m.message)
		}
		keys(m, "esc")
	}
	if len(*copied)+len(*lines) != 0 {
		t.Errorf("copied %q and %q", *copied, *lines)
	}
}

// textDiff returns the diff of a text file that adds n lines.
func textDiff(path string, n int) []string {
	lines := []string{"diff --git a/" + path + " b/" + path, "--- a/" + path, "+++ b/" + path, fmt.Sprintf("@@ -0,0 +1,%d @@", n)}
	for i := range n {
		lines = append(lines, fmt.Sprintf("+%s %d", path, i))
	}
	return lines
}

// binaryDiff returns the diff of a binary file.
func binaryDiff(path string) []string {
	return []string{"diff --git a/" + path + " b/" + path, "index 1111111..2222222 100644", "Binary files a/" + path + " and b/" + path + " differ"}
}

// TestCommitCopyDiff checks that the diff of a commit is copied as Git
// wrote it, with the line end that git apply needs, and that of the
// selected file alone.
func TestCommitCopyDiff(t *testing.T) {
	m, r, _, lines := focusCommit(t, domain.CommitDetails{Files: []domain.FileChange{{Path: "a.txt"}, {Path: "b.txt"}}})
	a, b := textDiff("a.txt", 1), textDiff("b.txt", 2)
	b[4] += "\r"
	setDiff(m, commitDiffKey(r, out1.ID), diffEntry{diff: domain.Diff{Lines: slices.Concat(a, b)}})
	copyByKey(m, "d")
	if want := "copied diff, 11 lines (fake-copy)"; m.message != want {
		t.Errorf("status line %q, want %q", m.message, want)
	}
	keys(m, "l", "l")
	copyByKey(m, "d")
	if want := "copied file diff, 6 lines (fake-copy)"; m.message != want {
		t.Errorf("status line %q, want %q", m.message, want)
	}
	want := []string{strings.Join(a, "\n") + "\n" + strings.Join(b, "\n") + "\n", strings.Join(b, "\n") + "\n"}
	if !slices.Equal(*lines, want) {
		t.Errorf("copied %q, want %q", *lines, want)
	}
}

// TestChangeCopyDiff checks that the diff of a changed file is copied.
func TestChangeCopyDiff(t *testing.T) {
	m, r := itemsModel(t)
	var copied string
	m.clipboardLines = func(_ context.Context, text string) (string, error) {
		copied = text
		return "fake-copy", nil
	}
	keys(m, "c")
	d := textDiff("src/app.go", 3)
	setDiff(m, diffKeyOf(r, r.Changes.Value.Entries[0]), diffEntry{diff: domain.Diff{Lines: d}})
	copyByKey(m, "d")
	if want := strings.Join(d, "\n") + "\n"; copied != want {
		t.Errorf("copied %q, want %q", copied, want)
	}
}

// TestCopyDiffNeedsTheDiff checks that the diff is not offered before it is
// read.
func TestCopyDiffNeedsTheDiff(t *testing.T) {
	m, r, _, _ := focusCommit(t, domain.CommitDetails{})
	if _, ok := copyItemOf(m, "d"); ok {
		t.Error("the diff must not be offered before it is read")
	}
	setDiff(m, commitDiffKey(r, out1.ID), diffEntry{diff: domain.Diff{Lines: textDiff("a.txt", 1)}})
	if _, ok := copyItemOf(m, "d"); !ok {
		t.Error("the diff must be offered once it is read")
	}
}

// TestCopyDiffGoneWhileTheMenuIsOpen checks that Enter copies no other
// entry when an inspection has dropped the diff that was selected.
func TestCopyDiffGoneWhileTheMenuIsOpen(t *testing.T) {
	m, r, copied, lines := focusCommit(t, domain.CommitDetails{Message: "subject", Author: "Ann", AuthorEmail: "ann@example.com"})
	setDiff(m, commitDiffKey(r, out1.ID), diffEntry{diff: domain.Diff{Lines: textDiff("a.txt", 1)}})
	keys(m, "y", "k")
	m.current().Inspected.Generation++
	if cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
		m.Update(cmd())
	}
	if len(*copied)+len(*lines) != 0 || m.mode != modeCopy {
		t.Errorf("copied %q and %q, mode %v", *copied, *lines, m.mode)
	}
}

// TestCopyDiffRefusesACutDiff checks that a cut diff is never copied, since
// nothing in the text says that it is incomplete, but a file of the commit
// that lies before the cut is.
func TestCopyDiffRefusesACutDiff(t *testing.T) {
	m, r, _, _ := focusCommit(t, domain.CommitDetails{Files: []domain.FileChange{{Path: "a.txt"}, {Path: "b.txt"}, {Path: "c.txt"}}})
	setDiff(m, commitDiffKey(r, out1.ID), diffEntry{diff: domain.Diff{Truncated: true,
		Lines: slices.Concat(textDiff("a.txt", 1), textDiff("b.txt", 1))}})
	for _, tc := range []struct{ name, reason string }{
		{"commit", "the diff was cut"}, {"file before the cut", ""}, {"cut file", "the diff was cut"}, {"file after the cut", "the diff was cut"},
	} {
		if it, ok := copyItemOf(m, "d"); !ok || it.reason != tc.reason {
			t.Errorf("%s: offered %v, reason %q, want %q", tc.name, ok, it.reason, tc.reason)
		}
		keys(m, "l")
	}
}

// TestCopyDiffNamesWhyThereIsNone checks the reasons of a diff without text
// to copy, and that a binary file does not hide the text of other files.
func TestCopyDiffNamesWhyThereIsNone(t *testing.T) {
	for _, tc := range []struct {
		name   string
		entry  diffEntry
		reason string
	}{
		{"failed", diffEntry{err: errors.New("reading the diff failed: boom\nmore")}, "reading the diff failed: boom"},
		{"not read", diffEntry{diff: domain.Diff{Unread: "untracked directory"}}, "untracked directory"},
		{"no changes", diffEntry{}, "no changes"},
		{"binary", diffEntry{diff: domain.Diff{Binary: true, Lines: binaryDiff("a.png")}}, "binary file"},
		{"binary and text", diffEntry{diff: domain.Diff{Binary: true, Lines: append(binaryDiff("a.png"), textDiff("b.txt", 1)...)}}, ""},
		{"escape sequence", diffEntry{diff: domain.Diff{Lines: append(textDiff("a.txt", 1), "+\x1b[31m")}}, "the value contains control characters"},
	} {
		m, r, _, _ := focusCommit(t, domain.CommitDetails{Files: []domain.FileChange{{Path: "a.png", Binary: true}, {Path: "b.txt"}}})
		setDiff(m, commitDiffKey(r, out1.ID), tc.entry)
		if it, ok := copyItemOf(m, "d"); !ok || it.reason != tc.reason {
			t.Errorf("%s: offered %v, reason %q, want %q", tc.name, ok, it.reason, tc.reason)
		}
		if tc.name == "binary and text" {
			keys(m, "l")
			if it, _ := copyItemOf(m, "d"); it.reason != "binary file" {
				t.Errorf("selected binary file: reason %q", it.reason)
			}
		}
	}
}

// TestUnavailableCopyEntryChosenByKey checks that the key of an entry that
// cannot be copied keeps the menu open and reports the reason.
func TestUnavailableCopyEntryChosenByKey(t *testing.T) {
	r := copyRepo()
	r.Head.Value = domain.HeadState{CommitID: "abc", Detached: true}
	m, copied := copyModel(t, r, nil)
	copyByKey(m, "b")
	if len(*copied) != 0 || m.mode != modeCopy || m.overlayIdx != 1 || !m.messageErr || !strings.Contains(m.message, "detached HEAD") {
		t.Errorf("copied %q, mode %v, cursor %d, message %q", *copied, m.mode, m.overlayIdx, m.message)
	}
}

// TestMenusShowKeysAsKeycaps checks that the sort, launcher, and copy menus
// show an entry's key as a keycap in a column before its title, and that an
// entry without a key keeps its title in that column.
func TestMenusShowKeysAsKeycaps(t *testing.T) {
	m, _ := launcherModel(t, shellLauncher, config.Launcher{Name: "Files", Key: "f", Command: []string{"true"}})
	keys(m, "o")
	v := ansi.Strip(m.View())
	shell, files := lineWith(t, v, "Shell"), lineWith(t, v, "Files")
	if !strings.Contains(files, ansi.Strip(m.keycap("f"))+" Files") || colOf(shell, "Shell") != colOf(files, "Files") {
		t.Errorf("launcher menu: the key must be a keycap before the title, and titles aligned:\n%s\n%s", files, shell)
	}
	keys(m, "esc", "y")
	v = ansi.Strip(m.View())
	for _, want := range []string{ansi.Strip(m.keycap("p")) + " Path", ansi.Strip(m.keycap("w")) + " Web URL"} {
		if !strings.Contains(v, want) {
			t.Errorf("copy menu lacks %q:\n%s", want, v)
		}
	}
	keys(m, "esc", "s")
	v = ansi.Strip(m.View())
	for _, want := range []string{ansi.Strip(m.keycap("n")) + " name", ansi.Strip(m.keycap("h")) + " health"} {
		if !strings.Contains(v, want) {
			t.Errorf("sort menu lacks %q:\n%s", want, v)
		}
	}
}

// TestCommitCopyReference checks the reference of the focused commit in the
// form of git log --format=reference, which needs the author date of the
// details.
func TestCommitCopyReference(t *testing.T) {
	// Noon in the local time zone, so that the date is the same in every zone
	// the tests run in.
	authored := time.Date(2026, 11, 5, 12, 0, 0, 0, time.Local)
	reference := func(m *Model) (string, bool) {
		for _, it := range m.commitCopyItems() {
			if it.title == "Reference" {
				return it.value, true
			}
		}
		return "", false
	}
	read := func(m *Model, r *domain.Repository, committed time.Time) {
		m.commits[commitKey{r.StoreID, out1.ID}] = commitEntry{details: domain.CommitDetails{ID: out1.ID, Author: "Ann",
			AuthorEmail: "ann@example.com", AuthorTime: authored, CommitTime: committed, Message: "outgoing work"}}
	}

	t.Run("copied once the details are read", func(t *testing.T) {
		m, r := focusModel(t)
		var copied []string
		m.clipboard = func(_ context.Context, text string) (string, error) {
			copied = append(copied, text)
			return "fake-copy", nil
		}
		keys(m, "c")
		read(m, r, authored)
		keys(m, "y")
		if v := ansi.Strip(m.View()); !strings.Contains(v, "Reference") {
			t.Fatalf("the commit copy menu lacks the reference:\n%s", v)
		}
		// The reference follows the subject and the web URL, so the entries
		// that do not need the details keep their places.
		keys(m, "j", "j", "j", "j")
		if cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
			m.Update(cmd())
		}
		if want := out1.ShortID + " (outgoing work, 2026-11-05)"; len(copied) != 1 || copied[0] != want {
			t.Errorf("copied %q, want %q", copied, want)
		}
	})

	t.Run("not offered while the details are read", func(t *testing.T) {
		m, _ := focusModel(t)
		keys(m, "c")
		if v, ok := reference(m); ok {
			t.Errorf("the reference must wait for the author date of the details, got %q", v)
		}
	})

	t.Run("dated by the author, not the commit", func(t *testing.T) {
		m, r := focusModel(t)
		keys(m, "c")
		// A rebase two days later keeps the author date.
		read(m, r, authored.AddDate(0, 0, 2))
		if v, _ := reference(m); !strings.HasSuffix(v, ", 2026-11-05)") {
			t.Errorf("the reference must carry the author date: %q", v)
		}
	})
}

// TestFrameAllocationsDoNotGrowWithTheInventory checks that a frame builds
// the cells of the rows on screen only: Bubble Tea renders after every
// message, so a frame that grows with the inventory slows down a large
// one. Allocations, unlike times, are the same on every machine (ADR 0008).
func TestFrameAllocationsDoNotGrowWithTheInventory(t *testing.T) {
	frame := func(t *testing.T, n int, tree bool) float64 {
		m := newModel(t)
		m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
		rs := make([]domain.Repository, n)
		for i := range rs {
			rs[i] = repo(fmt.Sprintf("repo-%04d", i), domain.FamilyID(fmt.Sprintf("family-%d", i%10)), i%3 == 0)
		}
		m.Update(inventoryMsg{result: inventory.Result{Repositories: rs}})
		for i := range m.repos {
			r := &m.repos[i]
			r.Availability = domain.Available
			r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
			r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Behind: i % 3})
			r.Stashes = domain.KnownValue(i % 2)
		}
		if tree {
			keys(m, "v")
			for _, f := range m.families {
				m.expanded[f] = true
			}
			m.recompute()
		}
		m.View()
		return testing.AllocsPerRun(3, func() { m.View() })
	}
	for _, tree := range []bool{false, true} {
		t.Run(fmt.Sprintf("tree=%v", tree), func(t *testing.T) {
			small, large := frame(t, 100, tree), frame(t, 2000, tree)
			if perRepo := (large - small) / 1900; perRepo > 0.5 {
				t.Errorf("a frame allocates %.1f times per repository (%.0f for 100, %.0f for 2000 repositories)",
					perRepo, small, large)
			}
		})
	}
}

// TestDetailPanelTakesTheSpaceThatSymbolTitlesFree checks that the table
// beside the detail panel is only as wide as the columns it shows: the count
// columns use their symbols, and the panel takes the rest (#113).
func TestDetailPanelTakesTheSpaceThatSymbolTitlesFree(t *testing.T) {
	m := newModel(t)
	r := repo("a-repository-with-a-rather-long-name", "Work", false)
	m.Update(inventoryMsg{result: inventory.Result{Repositories: []domain.Repository{r}}})
	for _, width := range []int{150, 170, 190} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			tb := m.measureTable()
			tableBox := repoPanelWidth(t, m)
			cols := columns(tableBox-2, tb.natural, m.icons, m.hideFamily(), tb.spread)
			need := tableWidth(cols) + 2
			if tableBox > need {
				t.Errorf("table box %d cells, content needs %d: the panel must take the rest", tableBox, need)
			}
		})
	}
}

// filterModel returns a model whose repositories are on the branches
// feature/login (api), feature/logout (frontend), and main (dotfiles, notes),
// with notes in a family whose name has a space.
func filterModel(t *testing.T) *Model {
	t.Helper()
	m := newModel(t)
	m.Update(inventoryMsg{result: inventory.Result{Repositories: []domain.Repository{
		repo("api", "Work", true), repo("frontend", "Work", false), repo("dotfiles", "Personal", false),
		repo("notes", "Side Projects", false),
	}}})
	for i, b := range map[string]string{"api": "feature/login", "frontend": "feature/logout", "dotfiles": "main", "notes": "main"} {
		for j := range m.repos {
			if m.repos[j].Name == i {
				m.repos[j].Inspection.Head = domain.KnownValue(domain.HeadState{Branch: b, CommitID: "c"})
			}
		}
	}
	return m
}

func typeFilter(m *Model, text string) {
	keys(m, "/")
	for _, r := range text {
		keys(m, string(r))
	}
}

func TestFilterPromptSuggestsTokens(t *testing.T) {
	for _, tc := range []struct {
		text      string
		want, not []string
	}{
		{"", []string{"name", "branch:", "family:", "is:", "path:"}, []string{"name or path"}},
		{"api ", []string{"branch:", "family:", "is:", "path:"}, nil},
		{"pa", []string{"path:"}, []string{"branch:", "is:"}},
		{"fa", []string{"family:"}, []string{"branch:", "is:"}},
		{"is:st", []string{" stale", " stashed"}, []string{"dirty"}},
		{"family:", []string{" Work", " Personal"}, []string{"Side Projects"}},
		{"family:per", []string{" Personal"}, []string{"Work"}},
		{"branch:", []string{" feature/login", " feature/logout", " main"}, nil},
		{"branch:log", []string{" feature/login", " feature/logout"}, []string{"main"}},
	} {
		m := filterModel(t)
		typeFilter(m, tc.text)
		f := ansi.Strip(m.footerLine())
		for _, w := range tc.want {
			if !strings.Contains(f, w) {
				t.Errorf("%q: footer %q lacks %q", tc.text, f, w)
			}
		}
		for _, n := range tc.not {
			if strings.Contains(f, n) {
				t.Errorf("%q: footer %q must not suggest %q", tc.text, f, n)
			}
		}
		if strings.Count(f, " main") > 1 {
			t.Errorf("%q: a branch of several repositories is suggested once: %q", tc.text, f)
		}
	}
}

func TestFilterPromptTabCompletes(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"is:dir", "is:dirty "},
		{"api is:dir", "api is:dirty "},
		{"fam", "family:"},
		{"family:pe", "family:Personal "},
		{"branch:log", "branch:feature/log"},
		{"branch:feature/logi", "branch:feature/login "},
		{"is:s", "is:s"},
		{"is:con", "is:conflict "},
		{"is:op", "is:operation "},
		{"is:det", "is:detached "},
		{"is:unk", "is:unknown "},
		{"xyz", "xyz"},
		{"", ""},
	} {
		m := filterModel(t)
		typeFilter(m, tc.text)
		keys(m, "tab")
		if m.mode != modeFilter || m.filter.Text != tc.want {
			t.Errorf("%q + Tab: mode=%v text=%q, want %q", tc.text, m.mode, m.filter.Text, tc.want)
		}
	}
}

// TestFilterPromptIsAField checks that the filter text is shown in a field
// with a minimum width, which sets it apart from the key hints: in the
// selection colors, or between brackets without colors.
func TestFilterPromptIsAField(t *testing.T) {
	m := filterModel(t)
	typeFilter(m, "api")
	// At 120 columns, the text and cursor have 15 cells.
	if f := ansi.Strip(m.footerLine()); !strings.HasPrefix(f, " [/api█"+strings.Repeat(" ", 11)+"]  ") {
		t.Errorf("footer = %q", f)
	}
	withColors(t)
	m.theme = newTheme(config.DefaultTheme())
	if f := m.footerLine(); !strings.Contains(f, m.theme.keycap.Render("api")) {
		t.Errorf("the text must be on the selection background: %q", f)
	}
}

func TestFilterPromptTruncatesSuggestions(t *testing.T) {
	m := filterModel(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	typeFilter(m, "is:")
	f := ansi.Strip(m.footerLine())
	if !regexp.MustCompile(`\+\d+`).MatchString(f) {
		t.Errorf("suggestions that do not fit must be counted: %q", f)
	}
	for _, k := range []string{"Tab", "Enter", "Esc"} {
		if !strings.Contains(f, k) {
			t.Errorf("the key hint %s must stay visible: %q", k, f)
		}
	}
}

// TestFilterPromptSuggestsCommonStatesFirst checks that the states used most
// keep their place where only a few suggestions fit, and the others follow.
func TestFilterPromptSuggestsCommonStatesFirst(t *testing.T) {
	m := filterModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	typeFilter(m, "is:")
	if f, want := ansi.Strip(m.footerLine()), fmt.Sprintf("dirty clean behind ahead +%d ", len(app.StateKeywords)-4); !strings.Contains(f, want) {
		t.Errorf("footer = %q, want %q", f, want)
	}
	if got := app.StateKeywords[len(app.StateKeywords)-4:]; !slices.Equal(got, []string{"is:conflict", "is:operation", "is:detached", "is:unknown"}) {
		t.Errorf("last states = %q", got)
	}
}

// TestUnknownFilterInTheTable checks that the dashboard offers is:unknown,
// as --fail-on unknown does.
func TestUnknownFilterInTheTable(t *testing.T) {
	m := filterModel(t)
	m.repos[0].Inspected.Err = errors.New("x")
	typeFilter(m, "is:unknown")
	keys(m, "enter")
	if m.messageErr || !strings.Contains(names(m), m.repos[0].Name) {
		t.Errorf("message = %q, rows = %q, want %s", m.message, names(m), m.repos[0].Name)
	}
}

func TestFilterPromptReportsInvalidTokens(t *testing.T) {
	m := filterModel(t)
	typeFilter(m, "is:dirt")
	if f := ansi.Strip(m.footerLine()); strings.Contains(f, "unknown") {
		t.Errorf("the token being typed must not be checked: %q", f)
	}
	keys(m, " ")
	if f := ansi.Strip(m.footerLine()); !strings.Contains(f, `unknown state "is:dirt"`) {
		t.Errorf("a finished invalid token must be reported: %q", f)
	}
	keys(m, "enter")
	if m.mode != modeNormal || !m.messageErr || !strings.Contains(m.message, `"is:dirt"`) {
		t.Errorf("Enter with an invalid filter: mode=%v err=%v message=%q", m.mode, m.messageErr, m.message)
	}

	m = filterModel(t)
	typeFilter(m, "is:dirty")
	keys(m, "enter")
	if m.messageErr || strings.Contains(m.message, "unknown") {
		t.Errorf("a valid filter must not report an error: %q", m.message)
	}
}

// withColors renders with true colors for the rest of the test; tests
// otherwise run without a terminal and therefore without colors.
func withColors(t *testing.T) {
	t.Helper()
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
}

// with256Colors renders with 256 colors for the rest of the test, as in a
// terminal without true colors.
func with256Colors(t *testing.T) {
	t.Helper()
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
}

// background256 finds the number of the 256 colors that rendered text has
// as its background.
var background256 = regexp.MustCompile(`48;5;(\d+)`)

// bandTheme returns the ansi preset with a band of 256 colors, whose
// sequence the tests look for.
func bandTheme() config.Theme {
	c := config.ThemePresets["ansi"]
	c.Band = "235"
	return c
}

// TestBadgePadsTextByOneCell checks that a badge pads its symbol and word by
// one cell on each side and has a background.
func TestBadgePadsTextByOneCell(t *testing.T) {
	withColors(t)
	th := newTheme(bandTheme())
	b := th.badge("✓ clean", tierQuiet, th.clean)
	if b.text != " ✓ clean " {
		t.Errorf("badge text = %q, want one cell of padding on each side", b.text)
	}
	if _, ok := b.style.GetBackground().(lipgloss.NoColor); ok {
		t.Error("a badge needs a background")
	}
}

// TestBadgeWithoutColorIsBracketed checks that brackets replace the padding
// without colors, so a badge keeps its width.
func TestBadgeWithoutColorIsBracketed(t *testing.T) {
	th := newTheme(bandTheme())
	b := th.badge("✓ clean", tierQuiet, th.clean)
	if b.text != "[✓ clean]" {
		t.Errorf("badge text = %q, want brackets", b.text)
	}
}

// TestBadgeTintMixesStateIntoBand checks the background of soft and quiet
// badges: a mix of state color and band for #rrggbb colors, the band for
// other colors, and brackets without a band.
func TestBadgeTintMixesStateIntoBand(t *testing.T) {
	withColors(t)
	hex := bandTheme()
	hex.Dirty, hex.Band = "#ff0000", "#000000"
	th := newTheme(hex)
	bg, ok := th.badge("● dirty", tierSoft, th.dirty).style.GetBackground().(lipgloss.Color)
	if !ok || bg == "#ff0000" || bg == "#000000" || !strings.HasPrefix(string(bg), "#") {
		t.Errorf("tint = %v, want a mix of state color and band", bg)
	}
	ansiTheme := bandTheme()
	th = newTheme(ansiTheme)
	if bg := th.badge("● dirty", tierSoft, th.dirty).style.GetBackground(); bg != lipgloss.Color(config.ResolveColor(ansiTheme.Band)) {
		t.Errorf("background = %v, want the band %s", bg, ansiTheme.Band)
	}
	noBand := bandTheme()
	noBand.Band = "default"
	th = newTheme(noBand)
	if b := th.badge("● dirty", tierSoft, th.dirty); b.text != "[● dirty]" {
		t.Errorf("without a band, badge text = %q, want brackets", b.text)
	}
}

// TestBadgeTiers checks that a solid badge has the state color as its
// background, as text in the surface color or inverted on the terminal
// background, and that only quiet badges are not bold.
func TestBadgeTiers(t *testing.T) {
	withColors(t)
	for _, surface := range []string{"default", "#101010"} {
		c := bandTheme()
		c.Surface = surface
		th := newTheme(c)
		s := th.badge("✗ error", tierSolid, th.err).style
		filled := s.GetBackground() == th.err.GetForeground() && s.GetForeground() == th.surface
		inverted := s.GetReverse() && s.GetForeground() == th.err.GetForeground()
		if !(filled || inverted) || !s.GetBold() {
			t.Errorf("surface %s: solid badge %v must show the error color as background and be bold", surface, s)
		}
	}
	th := newTheme(bandTheme())
	if !th.badge("● dirty", tierSoft, th.dirty).style.GetBold() || th.badge("✓ clean", tierQuiet, th.clean).style.GetBold() {
		t.Error("soft badges are bold, quiet badges are not")
	}
}

// TestPanelSeparatorIsTheBand checks the column between panels side by
// side: a space on the band with fixed colors, so that it does not show the
// terminal's background; a rule without a surface or without colors; and
// the terminal's background with a surface but no band.
func TestPanelSeparatorIsTheBand(t *testing.T) {
	m := newModel(t)
	fixed := config.ThemePresets["gruvbox-light"]
	m.theme = newTheme(fixed)
	if got := m.panelSeparator(); got != "│" {
		t.Errorf("without colors: separator %q, want a rule", got)
	}
	withColors(t)
	m.theme = newTheme(fixed)
	if got, want := m.panelSeparator(), lipgloss.NewStyle().Background(lipgloss.Color(fixed.Band)).Render(" "); got != want {
		t.Errorf("fixed colors: separator %q, want a space on the band %q", got, want)
	}
	m.theme = newTheme(config.ThemePresets["ansi"])
	if got := ansi.Strip(m.panelSeparator()); got != "│" {
		t.Errorf("without a surface: separator %q, want a rule", got)
	}
	noBand := fixed
	noBand.Band = "default"
	m.theme = newTheme(noBand)
	if got := m.panelSeparator(); got != " " {
		t.Errorf("surface without band: separator %q, want the terminal's background", got)
	}
}

// roundedTheme returns bandTheme with the caps of the nerd icon set.
func roundedTheme() theme {
	th := newTheme(bandTheme())
	ic := iconSet("nerd")
	th.capLeft, th.capRight = ic.capLeft, ic.capRight
	return th
}

// TestRoundedBadgeHasCapsInItsFillColor checks that the caps of the nerd
// icon set replace the padding of a badge in its background color, so the
// badge keeps its width.
func TestRoundedBadgeHasCapsInItsFillColor(t *testing.T) {
	withColors(t)
	th := roundedTheme()
	b := th.badge("● dirty", tierSoft, th.dirty)
	ss := th.rounded(b)
	if len(ss) != 3 || ss[0].text != "\ue0b6" || ss[1].text != "● dirty" || ss[2].text != "\ue0b4" {
		t.Fatalf("rounded badge = %q, want caps around the text", plain(ss))
	}
	if ansi.StringWidth(plain(ss)) != ansi.StringWidth(b.text) {
		t.Errorf("rounded width %d, want %d", ansi.StringWidth(plain(ss)), ansi.StringWidth(b.text))
	}
	for _, c := range []seg{ss[0], ss[2]} {
		if c.style.GetForeground() != b.style.GetBackground() {
			t.Errorf("cap color = %v, want the badge background %v", c.style.GetForeground(), b.style.GetBackground())
		}
		if _, ok := c.style.GetBackground().(lipgloss.NoColor); !ok {
			t.Errorf("a cap takes the background of its line, got %v", c.style.GetBackground())
		}
	}
	if ss[1].style.GetBackground() != b.style.GetBackground() {
		t.Error("the text of a rounded badge keeps its background")
	}
}

// TestRoundedInvertedBadgeHasCapsInItsTextColor checks the caps of an
// inverted solid badge, which its text color fills.
func TestRoundedInvertedBadgeHasCapsInItsTextColor(t *testing.T) {
	withColors(t)
	th := roundedTheme()
	b := th.badge("✗ error", tierSolid, th.err)
	if !b.style.GetReverse() {
		t.Fatal("the ansi preset inverts solid badges")
	}
	if ss := th.rounded(b); len(ss) != 3 || ss[0].style.GetForeground() != th.err.GetForeground() {
		t.Errorf("caps of an inverted badge = %v, want the error color", ss)
	}
}

// TestRoundedKeepsPaddingWithoutCapsOrFill checks that only the nerd icon
// set rounds, and only padded text with a color to fill with.
func TestRoundedKeepsPaddingWithoutCapsOrFill(t *testing.T) {
	withColors(t)
	th := newTheme(bandTheme())
	b := th.badge("✓ clean", tierQuiet, th.clean)
	if ss := th.rounded(b); len(ss) != 1 || ss[0].text != " ✓ clean " {
		t.Errorf("without caps, rounded = %q, want the padded badge", plain(ss))
	}
	th = roundedTheme()
	for _, s := range []seg{
		{" 1 dirty 0 ", th.dim},
		{"[✓ clean]", th.plain},
		{"main", th.branch},
	} {
		if ss := th.rounded(s); len(ss) != 1 || ss[0].text != s.text {
			t.Errorf("rounded(%q) = %q, want it unchanged", s.text, plain(ss))
		}
	}
	lipgloss.SetColorProfile(termenv.Ascii)
	th = roundedTheme()
	if ss := th.rounded(th.badge("✓ clean", tierQuiet, th.clean)); plain(ss) != "[✓ clean]" {
		t.Errorf("without colors, rounded = %q, want brackets", plain(ss))
	}
}

// TestEveryIconSetOfTheConfigurationHasSymbols checks that the symbol sets
// agree with the names that the configuration accepts: a name without
// symbols would silently get the default set.
func TestEveryIconSetOfTheConfigurationHasSymbols(t *testing.T) {
	for _, name := range config.IconSets {
		set, ok := iconSets[name]
		if !ok || set.clean == "" || len(set.spinner) == 0 {
			t.Errorf("icon set %q of the configuration has no symbols", name)
		}
	}
	if len(iconSets) != len(config.IconSets) {
		t.Errorf("%d icon sets have symbols, the configuration names %v", len(iconSets), config.IconSets)
	}
}

// TestNerdIconsRoundEveryCapOnItsBackground checks that the nerd icon set
// rounds the header, the panel titles, the badges of the detail panel, and
// the keycaps of the footer and the help view, that every cap sits on the
// background of its line, so that its corners do not show the terminal
// background, that the dimmed view behind a dialog keeps no caps without
// their colors, and that rounding changes no width.
func TestNerdIconsRoundEveryCapOnItsBackground(t *testing.T) {
	withColors(t)
	views := map[string]string{}
	for _, icons := range []string{"unicode", "nerd"} {
		m := newModel(t)
		m.app.Config.UI.Icons = icons
		m.restyle()
		m.message = "saved"
		views[icons] = m.View()
		keys(m, "?")
		views[icons+" help"] = m.View()
	}
	for _, v := range []string{"", " help"} {
		nerd, unicode := views["nerd"+v], views["unicode"+v]
		if strings.Count(nerd, "\ue0b6") < 4 || strings.Count(nerd, "\ue0b6") != strings.Count(nerd, "\ue0b4") {
			t.Errorf("view%s: %d left and %d right caps, want pairs", v, strings.Count(nerd, "\ue0b6"), strings.Count(nerd, "\ue0b4"))
		}
		if strings.Contains(unicode, "\ue0b6") {
			t.Errorf("view%s: the unicode icon set must not round", v)
		}
		nl, ul := strings.Split(nerd, "\n"), strings.Split(unicode, "\n")
		if len(nl) != len(ul) {
			t.Fatalf("view%s: %d lines, want %d", v, len(nl), len(ul))
		}
		for i := range nl {
			if ansi.StringWidth(nl[i]) != ansi.StringWidth(ul[i]) {
				t.Errorf("view%s line %d: width %d, want %d", v, i, ansi.StringWidth(nl[i]), ansi.StringWidth(ul[i]))
			}
			if bare := capsWithoutBackground(nl[i]); bare > 0 {
				t.Errorf("view%s line %d: %d caps on the terminal background: %q", v, i, bare, nl[i])
			}
		}
	}
}

// capsWithoutBackground counts the caps in a rendered line that are drawn
// without a background color.
func capsWithoutBackground(l string) int {
	n, bg := 0, false
	for len(l) > 0 {
		if strings.HasPrefix(l, "\x1b[") {
			end := strings.IndexByte(l, 'm')
			params := strings.Split(l[2:end], ";")
			for i := 0; i < len(params); i++ {
				switch params[i] {
				case "", "0", "49":
					bg = false
				case "48":
					bg = true
					if i+1 < len(params) && params[i+1] == "5" {
						i += 2
					} else {
						i += 4
					}
				case "38":
					if i+1 < len(params) && params[i+1] == "5" {
						i += 2
					} else {
						i += 4
					}
				default:
					if v := params[i]; len(v) == 2 && v[0] == '4' || len(v) == 3 && v[:2] == "10" {
						bg = true
					}
				}
			}
			l = l[end+1:]
			continue
		}
		if (strings.HasPrefix(l, "\ue0b6") || strings.HasPrefix(l, "\ue0b4")) && !bg {
			n++
		}
		_, size := utf8.DecodeRuneInString(l)
		l = l[size:]
	}
	return n
}

// TestPanelsHaveNoBorders checks that the repository and detail panels are
// drawn without borders, wide and stacked, while dialogs keep theirs.
func TestPanelsHaveNoBorders(t *testing.T) {
	m := newModel(t)
	for _, width := range []int{100, 160} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		if main := strings.Join(m.mainArea(22), "\n"); strings.ContainsAny(ansi.Strip(main), "╭╮╰╯") {
			t.Errorf("width %d: panels must have no borders:\n%s", width, ansi.Strip(main))
		}
	}
	keys(m, "?")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "╭") || !strings.Contains(v, "╯") {
		t.Errorf("dialogs keep their border:\n%s", v)
	}
}

// TestPanelTitleLine checks that a panel starts with its title, followed by
// the position in the table.
func TestPanelTitleLine(t *testing.T) {
	m := newModel(t)
	main := m.mainArea(22)
	if l := ansi.Strip(main[0]); !strings.HasPrefix(l, "  Repositories  ") || !strings.Contains(l, "1 of 3") {
		t.Errorf("title line = %q", l)
	}
	if l := strings.TrimSpace(ansi.Strip(main[1])); l != "" {
		t.Errorf("a blank line must follow the title line: %q", l)
	}
	if l := ansi.Strip(main[2]); !strings.Contains(l, "Repository") || !strings.Contains(l, "Age") {
		t.Errorf("the table header must follow the blank line: %q", l)
	}
}

// TestInactivePanelTitleIsInTheSelectedForeground checks that the title of
// an inactive panel, a pill on the selection background like a keycap, has
// the selected foreground as its text color, which is meant for that
// background, and not the inactive-border color of the rules.
func TestInactivePanelTitleIsInTheSelectedForeground(t *testing.T) {
	withColors(t)
	m := newModel(t)
	th := config.ThemePresets["ansi"]
	th.Rule, th.SelectedForeground, th.SelectedBackground = "#111111", "#abcdef", "#222222"
	m.theme = newTheme(th)
	p := m.pill("Details", false)
	if !strings.Contains(p, "38;2;171;205;239") || !strings.Contains(p, "48;2;34;34;34") || strings.Contains(p, "38;2;17;17;17") {
		t.Errorf("an inactive title must be in the selected foreground on the selection background: %q", p)
	}
}

// TestPanelTitleNamesTheSortOrder checks that the title line names a sort
// order other than name before the position.
func TestPanelTitleNamesTheSortOrder(t *testing.T) {
	m := newModel(t)
	for _, c := range []struct{ key, want string }{
		{"h", " by health · 1 of 3"},
		{"c", " by latest commit · 1 of 3"},
	} {
		keys(m, "s", c.key)
		if l := ansi.Strip(m.mainArea(22)[0]); !strings.Contains(l, c.want) {
			t.Errorf("sort %s: title line = %q, want %q", c.key, l, c.want)
		}
	}
}

// TestPanelTitleNamesTheSortOrderAfterTheTree checks that the tree names the
// sort order after the view.
func TestPanelTitleNamesTheSortOrderAfterTheTree(t *testing.T) {
	m := newModel(t)
	keys(m, "v", "s", "h")
	if l := ansi.Strip(m.mainArea(22)[0]); !strings.Contains(l, " tree · by health · ") {
		t.Errorf("title line = %q", l)
	}
}

// TestPanelTitleOmitsTheNameOrder checks that sorting by name, which is
// evident, is not named.
func TestPanelTitleOmitsTheNameOrder(t *testing.T) {
	m := newModel(t)
	keys(m, "s", "h", "s", "n")
	if l := ansi.Strip(m.mainArea(22)[0]); strings.Contains(l, "by ") {
		t.Errorf("sorting by name must not be named: %q", l)
	}
}

// TestTableRowsFollowTheSpacing checks the rows of the table: the height
// without header, footer, panel title, its blank line, and table header.
func TestTableRowsFollowTheSpacing(t *testing.T) {
	m := newModel(t)
	for _, c := range []struct{ height, rows int }{{30, 30 - 2 - 3}, {20, 20 - 2 - 3}} {
		m.Update(tea.WindowSizeMsg{Width: 160, Height: c.height})
		if got := m.tableRows(); got != c.rows {
			t.Errorf("height %d: table rows = %d, want %d", c.height, got, c.rows)
		}
		if n := len(strings.Split(m.View(), "\n")); n != c.height {
			t.Errorf("height %d: the view has %d lines", c.height, n)
		}
	}
}

// detailsVisible reports whether the view shows the detail panel of the
// selected test repository, whose path only the panel names.
func detailsVisible(m *Model) bool {
	return strings.Contains(ansi.Strip(m.View()), m.current().Path)
}

// repoName matches the names that manyRepos gives.
var repoName = regexp.MustCompile(`repo\d\d`)

// manyRepos replaces the inventory of m with n repositories.
func manyRepos(m *Model, n int) {
	var repos []domain.Repository
	for i := range n {
		repos = append(repos, repo(fmt.Sprintf("repo%02d", i), "Work", false))
	}
	m.Update(inventoryMsg{result: inventory.Result{Repositories: repos}})
}

// TestIHidesTheStackedDetailPanel checks that i gives the table the full
// height of the stacked layout and shows the panel again.
func TestIHidesTheStackedDetailPanel(t *testing.T) {
	m := newModel(t)
	manyRepos(m, 40)
	if !detailsVisible(m) {
		t.Fatalf("the detail panel must be visible at the start:\n%s", ansi.Strip(m.View()))
	}
	keys(m, "i")
	v := ansi.Strip(m.View())
	if detailsVisible(m) {
		t.Fatalf("i must hide the detail panel:\n%s", v)
	}
	if n := len(strings.Split(v, "\n")); n != 30 {
		t.Errorf("the view has %d lines, want 30", n)
	}
	// Header, footer, panel title, its blank line, and the table header
	// leave 25 of 30 lines to the repositories.
	if n := len(repoName.FindAllString(v, -1)); n != 25 {
		t.Errorf("the hidden panel must leave 25 rows to the table, got %d:\n%s", n, v)
	}
	keys(m, "i")
	if !detailsVisible(m) {
		t.Errorf("a second i must show the detail panel:\n%s", ansi.Strip(m.View()))
	}
}

// TestConfiguredDetailPanel checks that detail_panel = false starts with
// the detail panel hidden, that i shows it, and that a reload keeps the
// choice made with i unless the configured default changes.
func TestConfiguredDetailPanel(t *testing.T) {
	cfg := config.Default()
	cfg.UI.DetailPanel = false
	a := app.New("/none", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	manyRepos(m, 3)
	if detailsVisible(m) {
		t.Fatalf("detail_panel = false must start with the detail panel hidden:\n%s", ansi.Strip(m.View()))
	}
	keys(m, "i")
	if !detailsVisible(m) {
		t.Fatalf("i must show the detail panel:\n%s", ansi.Strip(m.View()))
	}

	reload := func(shown bool) {
		c := config.Default()
		c.UI.DetailPanel = shown
		m.Update(inventoryMsg{loaded: &app.Loaded{Config: c, Git: a.Git},
			result: inventory.Result{Repositories: []domain.Repository{repo("repo00", "Work", false)}}})
	}
	reload(false)
	if !detailsVisible(m) {
		t.Fatal("an unchanged detail_panel = false must keep the panel shown with i")
	}
	reload(true)
	keys(m, "i")
	reload(true)
	if detailsVisible(m) {
		t.Fatal("an unchanged detail_panel = true must keep the panel hidden with i")
	}
	keys(m, "i")
	reload(false)
	if detailsVisible(m) {
		t.Fatal("a change to detail_panel = false must hide the shown panel")
	}
	reload(true)
	if !detailsVisible(m) {
		t.Fatal("a change to detail_panel = true must show the hidden panel")
	}
}

// TestIHidesTheDetailPanelBesideTheTable checks that, beside the table, the
// hidden panel leaves the repository panel the full width while the table
// keeps its width and spread and the selection ends at its edge.
func TestIHidesTheDetailPanelBesideTheTable(t *testing.T) {
	withColors(t)
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
	header := func() string { return strings.TrimSpace(ansi.Strip(m.mainArea(m.mainHeight())[2])) }
	shown, spread := header(), m.measureTable().spread
	keys(m, "i")
	if detailsVisible(m) {
		t.Fatalf("i must hide the detail panel:\n%s", ansi.Strip(m.View()))
	}
	main := m.mainArea(m.mainHeight())
	// Beside the table, the line also holds the title of a panel section.
	if got := header(); got == "" || !strings.HasPrefix(shown, got) {
		t.Errorf("the table must keep its columns:\nshown  %q\nhidden %q", shown, got)
	}
	if got := m.measureTable().spread; got != spread {
		t.Errorf("spread = %d, want %d as with the panel", got, spread)
	}
	if got := ansi.StringWidth(main[0]); got != 200 {
		t.Errorf("the repository panel must take the full width, title line is %d wide", got)
	}
	edge := m.tableNeed(m.measureTable(), 200)
	// Cut keeps empty styled segments at the edge, so only a cell printed
	// on the selected background counts.
	bg := regexp.MustCompile(`48;[0-9;]*m`).FindString(m.theme.selected.Render("x"))
	highlighted := regexp.MustCompile(regexp.QuoteMeta(bg) + `[^\x1b]`)
	for _, l := range main {
		if strings.Contains(ansi.Strip(l), m.icons.cursor) {
			if rest := ansi.Cut(l, edge, 200); bg == "" || highlighted.MatchString(rest) {
				t.Errorf("the selection must end at the table edge (%d): %q", edge, ansi.Strip(l))
			}
			return
		}
	}
	t.Fatal("no selected row")
}

// TestTableRowsFollowTheHiddenDetailPanel checks the rows of the table and
// the page size of PgDn with the panel hidden and shown, in both layouts.
func TestTableRowsFollowTheHiddenDetailPanel(t *testing.T) {
	m := newModel(t)
	manyRepos(m, 40)
	for _, c := range []struct{ width, height, shown, hidden int }{
		{80, 24, 10, 19}, {120, 40, 26, 35}, {160, 30, 25, 25},
	} {
		m.Update(tea.WindowSizeMsg{Width: c.width, Height: c.height})
		for _, hidden := range []bool{false, true} {
			want := c.shown
			if hidden {
				keys(m, "i")
				want = c.hidden
			}
			if got := m.tableRows(); got != want {
				t.Errorf("%dx%d, hidden %v: table rows = %d, want %d", c.width, c.height, hidden, got, want)
			}
			keys(m, "g")
			m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
			if m.cursor != want-1 {
				t.Errorf("%dx%d, hidden %v: PgDn moved to row %d, want %d", c.width, c.height, hidden, m.cursor, want-1)
			}
		}
		keys(m, "i")
	}
}

// TestTogglingTheDetailPanelKeepsTheCursorVisible checks that the cursor
// row stays visible when showing the panel shrinks the table, and that
// hiding it fills the grown table instead of leaving rows empty.
func TestTogglingTheDetailPanelKeepsTheCursorVisible(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	manyRepos(m, 40)
	keys(m, "i", "G")
	keys(m, "k", "k", "k", "k", "k", "k", "k", "k")
	name := m.current().Name
	keys(m, "i")
	if !strings.Contains(ansi.Strip(strings.Join(m.mainArea(m.mainHeight()), "\n")), name) {
		t.Errorf("showing the panel must keep the cursor row %s visible:\n%s", name, ansi.Strip(m.View()))
	}
	keys(m, "G", "i")
	v := ansi.Strip(m.View())
	if n := len(repoName.FindAllString(v, -1)); n != 19 {
		t.Errorf("hiding the panel must fill the table with 19 rows, got %d:\n%s", n, v)
	}
}

// TestFocusShowsTheHiddenDetailPanel checks that c, Tab, and Shift+Tab show
// the hidden panel for the inspection of its commits, and that Esc returns
// to the table with the panel hidden again, in both layouts.
func TestFocusShowsTheHiddenDetailPanel(t *testing.T) {
	// The focused panel scrolls to its commits, and the small stacked panel
	// drops the path, so its commit sections or its fetch line mark it.
	sections := regexp.MustCompile(`── (Incoming|Outgoing|Recent) |(?m)^ fetched `)
	panel := func(m *Model) bool { return sections.MatchString(ansi.Strip(m.View())) }
	for _, width := range []int{140, 120} {
		m, _ := focusModel(t)
		m.Update(tea.WindowSizeMsg{Width: width, Height: 40})
		keys(m, "i")
		for _, k := range []string{"c", "tab", "shift+tab"} {
			if k == "shift+tab" {
				m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
			} else {
				keys(m, k)
			}
			if m.mode != modeDetail || !panel(m) {
				t.Errorf("width %d: %s must show the panel with the focus: mode %v\n%s",
					width, k, m.mode, ansi.Strip(m.View()))
			}
			keys(m, "esc")
			if m.mode != modeNormal || panel(m) {
				t.Errorf("width %d: Esc after %s must return to the table with the panel hidden: mode %v\n%s",
					width, k, m.mode, ansi.Strip(m.View()))
			}
		}
	}
}

// TestReloadKeepsTheDetailPanelHidden checks that R does not show the
// hidden panel; only a new start does.
func TestReloadKeepsTheDetailPanelHidden(t *testing.T) {
	m := newModel(t)
	keys(m, "i", "R")
	m.Update(inventoryMsg{result: inventory.Result{Repositories: []domain.Repository{repo("api", "Work", true)}}})
	if detailsVisible(m) {
		t.Errorf("R must keep the detail panel hidden:\n%s", ansi.Strip(m.View()))
	}
}

// TestDialogsOverlayTheTableWithoutTheDetailPanel checks that a dialog
// still overlays the main area while the panel is hidden.
func TestDialogsOverlayTheTableWithoutTheDetailPanel(t *testing.T) {
	for _, width := range []int{80, 160} {
		m := newModel(t)
		m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		keys(m, "i", "s")
		lines := strings.Split(m.View(), "\n")
		if len(lines) != 24 || !strings.Contains(ansi.Strip(m.View()), "Sort by") {
			t.Errorf("width %d: the sort dialog must overlay the %d lines:\n%s", width, len(lines), ansi.Strip(m.View()))
		}
		for i, l := range lines {
			if got := ansi.StringWidth(l); got != width {
				t.Errorf("width %d: line %d is %d wide", width, i, got)
			}
		}
	}
}

// TestEveryLineFillsTheWidth checks that every line of the view is exactly
// as wide as the terminal, with and without colors, stacked and side by side,
// with the detail panel shown and hidden.
func TestEveryLineFillsTheWidth(t *testing.T) {
	for _, colors := range []bool{false, true} {
		if colors {
			withColors(t)
		}
		m := newModel(t)
		for _, hidden := range []bool{false, true} {
			if hidden {
				keys(m, "i")
			}
			for _, width := range []int{60, 129, 130, 200} {
				m.Update(tea.WindowSizeMsg{Width: width, Height: 20})
				for i, l := range strings.Split(m.View(), "\n") {
					if got := ansi.StringWidth(l); got != width {
						t.Errorf("colors %v, hidden %v, width %d, line %d is %d wide: %q",
							colors, hidden, width, i, got, ansi.Strip(l))
					}
				}
			}
		}
	}
}

// TestPanelsHaveTheSurface checks that the surface color fills the panels,
// also behind styled text.
func TestPanelsHaveTheSurface(t *testing.T) {
	withColors(t)
	m := newModel(t)
	c := bandTheme()
	c.Surface = "#101010"
	m.theme = newTheme(c)
	for i, l := range m.mainArea(22) {
		// Section titles are bands, which reach over the padding.
		if !strings.Contains(l, "48;2;16;16;16") && !strings.Contains(l, "48;5;235m ") {
			t.Errorf("line %d lacks the surface: %q", i, l)
		}
	}
}

// TestPanelsAndBandsHaveTheForeground checks that text without a color of
// its own has the foreground color on the panels and bands, so that it does
// not depend on the terminal's foreground.
func TestPanelsAndBandsHaveTheForeground(t *testing.T) {
	withColors(t)
	m := newModel(t)
	c := bandTheme()
	c.Surface, c.Band, c.Foreground = "#101010", "#202020", "#eeeeee"
	m.theme = newTheme(c)
	lines := append(m.mainArea(22), m.headerLine(), m.footerLine())
	for i, l := range lines {
		if !strings.Contains(l, "38;2;238;238;238") {
			t.Errorf("line %d lacks the foreground: %q", i, l)
		}
	}
}

// TestHealthSymbolFollowsTheTreeGuide checks that in the tree the health
// symbol stands between the tree guide and the name, so the left edge
// belongs to the family rows.
func TestHealthSymbolFollowsTheTreeGuide(t *testing.T) {
	m := expandedModel(t, "Work")
	if v := ansi.Strip(m.View()); !regexp.MustCompile(`[├└]─ ✗ api `).MatchString(v) {
		t.Errorf("the health symbol must follow the tree guide:\n%s", v)
	}
}

// TestFamilyRowIsABand checks that a family row has the band as background
// across the table, and that the table header has no background.
func TestFamilyRowIsABand(t *testing.T) {
	withColors(t)
	m := expandedModel(t, "Work")
	m.theme = newTheme(bandTheme())
	band := "48;5;235"
	var family, header string
	for _, l := range m.mainArea(20) {
		switch s := ansi.Strip(l); {
		case strings.Contains(s, "Work") && family == "":
			family = l
		case strings.Contains(s, "Repository") && strings.Contains(s, "Age"):
			header = l
		}
	}
	if !strings.HasPrefix(family, "\x1b["+band) {
		t.Errorf("the family row must be a band that reaches over the padding of the panel: %q", family)
	}
	if strings.Contains(header, "48;5;") {
		t.Errorf("the table header must have no background: %q", header)
	}
}

// statusRepo returns an inspected repository on main with origin/main as
// its upstream.
func statusRepo(u domain.UpstreamState) domain.Repository {
	r := repo("svc", "Work", false)
	r.Availability = domain.Available
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	u.Configured, u.Ref = true, "origin/main"
	r.Upstream = domain.KnownValue(u)
	r.Operation = domain.KnownValue(domain.NoOperation)
	return r
}

// TestSectionTitleIsABand checks that a section title is a band with the
// title in capitals, and a rule without colors or without a band.
func TestSectionTitleIsABand(t *testing.T) {
	m := newModel(t)
	r := statusRepo(domain.UpstreamState{})
	if l := ansi.Strip(m.detailLines(&r, 60).fit(100)[0]); !strings.HasPrefix(l, "── Status ─") {
		t.Errorf("without colors the title is a rule: %q", l)
	}
	withColors(t)
	m.theme = newTheme(bandTheme())
	l := m.detailLines(&r, 60).fit(100)[0]
	if s := ansi.Strip(l); strings.Contains(s, "─") || !strings.HasPrefix(s, "Status ") || ansi.StringWidth(l) != 60 {
		t.Errorf("the title must be a band across the panel: %q", s)
	}
	if !strings.Contains(l, "48;5;235") {
		t.Errorf("the title needs the band as background: %q", l)
	}
	noBand := bandTheme()
	noBand.Band = "default"
	m.theme = newTheme(noBand)
	if l := ansi.Strip(m.detailLines(&r, 60).fit(100)[0]); !strings.HasPrefix(l, "── Status ─") {
		t.Errorf("without a band the title is a rule: %q", l)
	}
}

// TestSectionTitleWithoutABandIsInTheForeground checks that the title of a
// rule is in the foreground color: the selected foreground is meant for the
// band and, in the ANSI presets, is bright white, which a light terminal
// background hides.
func TestSectionTitleWithoutABandIsInTheForeground(t *testing.T) {
	withColors(t)
	m := newModel(t)
	r := statusRepo(domain.UpstreamState{})
	th := config.ThemePresets["ansi"]
	th.Foreground, th.SelectedForeground = "#123456", "#abcdef"
	m.theme = newTheme(th)
	l := m.detailLines(&r, 60).fit(100)[0]
	if !strings.HasPrefix(ansi.Strip(l), "── Status ─") {
		t.Fatalf("without a band the title is a rule: %q", ansi.Strip(l))
	}
	if !strings.Contains(l, "38;2;18;52;86") || strings.Contains(l, "38;2;171;205;239") {
		t.Errorf("the title of a rule must be in the foreground, not the selected foreground: %q", l)
	}
}

// TestRelationIsABadge checks that the relation to the upstream has its own
// line with a badge, and that the branch line names only the branch and its
// upstream.
func TestRelationIsABadge(t *testing.T) {
	m := newModel(t)
	for _, c := range []struct {
		u    domain.UpstreamState
		want string
	}{
		{domain.UpstreamState{Ahead: 2, Behind: 5}, "relation  [↑2 ↓5 diverged]"},
		{domain.UpstreamState{Behind: 3}, "relation  [↓3 behind]"},
		{domain.UpstreamState{Ahead: 1}, "relation  [↑1 ahead]"},
		{domain.UpstreamState{}, "relation  [✓ up to date]"},
	} {
		r := statusRepo(c.u)
		v := ansi.Strip(strings.Join(m.detailLines(&r, 60).fit(100), "\n"))
		if !strings.Contains(v, c.want) || !strings.Contains(v, "branch    main → origin/main\n") {
			t.Errorf("%+v: want %q and a branch line without relation:\n%s", c.u, c.want, v)
		}
	}
}

// TestWorktreeBadges checks that a clean worktree and an operation in
// progress are badges, while counts stay text.
func TestWorktreeBadges(t *testing.T) {
	m := newModel(t)
	r := statusRepo(domain.UpstreamState{})
	if v := ansi.Strip(strings.Join(m.detailLines(&r, 60).fit(100), "\n")); !strings.Contains(v, "worktree  [✓ clean]") {
		t.Errorf("a clean worktree is a badge:\n%s", v)
	}
	r.Worktree = domain.KnownValue(domain.WorktreeState{Modified: 1, UntrackedChecked: true})
	r.Operation = domain.KnownValue(domain.Rebasing)
	v := ansi.Strip(strings.Join(m.detailLines(&r, 60).fit(100), "\n"))
	if !strings.Contains(v, "worktree  [● dirty] ●1 modified") || !strings.Contains(v, "operation [↻ rebasing in progress]") {
		t.Errorf("a dirty worktree is a badge followed by its counts, an operation is a badge:\n%s", v)
	}
	r.Worktree = domain.KnownValue(domain.WorktreeState{Conflicts: 2, Modified: 1, UntrackedChecked: true})
	if v := ansi.Strip(strings.Join(m.detailLines(&r, 60).fit(100), "\n")); !strings.Contains(v, "worktree  [✘ 2 conflicts] ●1 modified") ||
		strings.Contains(v, "✘2") {
		t.Errorf("conflicts are a badge with their count, which is not repeated:\n%s", v)
	}
	withColors(t)
	m.theme = newTheme(bandTheme())
	if s := m.worktreeSegs(r.Worktree.Value)[0].style; !s.GetReverse() && s.GetBackground() != m.theme.err.GetForeground() {
		t.Errorf("conflicts are a solid badge: %v", s)
	}
}

// TestHeaderAndFooterAreBands checks that header and footer have the band
// as background and that the application name has the header colors.
func TestHeaderAndFooterAreBands(t *testing.T) {
	withColors(t)
	m := newModel(t)
	m.theme = newTheme(bandTheme())
	for name, l := range map[string]string{"header": m.headerLine(), "footer": m.footerLine()} {
		if !strings.Contains(l, "48;5;235") {
			t.Errorf("the %s must be a band: %q", name, l)
		}
	}
	if h := m.headerLine(); !strings.Contains(h, "48;5;24m headquarters ") {
		t.Errorf("the application name needs the header colors: %q", h)
	}
}

// TestFooterKeysAreKeycaps checks that keys are keycaps on the selection
// background, followed by their description and separated by spacing.
func TestFooterKeysAreKeycaps(t *testing.T) {
	m := newModel(t)
	if f := ansi.Strip(m.footerLine()); !strings.Contains(f, "[Enter] lazygit   ") || strings.Contains(f, "│") {
		t.Errorf("footer = %q", f)
	}
	withColors(t)
	m.theme = newTheme(bandTheme())
	if f := m.footerLine(); !strings.Contains(f, "48;5;237m Enter ") || strings.Contains(f, "1;97;48;5;237m Enter") {
		t.Errorf("keys must be keycaps: %q", f)
	}
}

// TestActivityIsInTheFooter checks that loading and batch progress appear
// at the right of the footer, not in the header.
func TestActivityIsInTheFooter(t *testing.T) {
	m := newModel(t)
	m.message = ""
	m.loadingInventory = true
	if h, f := ansi.Strip(m.headerLine()), ansi.Strip(m.footerLine()); strings.Contains(h, "loading") || !strings.Contains(f, "loading inventory") {
		t.Errorf("activity belongs in the footer:\nheader %q\nfooter %q", h, f)
	}
	m.loadingInventory = false
	fetchBatch(t, m, "/r/api", "/r/frontend")
	if f := ansi.Strip(m.footerLine()); !strings.Contains(f, "fetch") || !strings.Contains(f, "0/2") {
		t.Errorf("the footer must show the batch progress: %q", f)
	}
}

// hintText returns a rendered footer without styles, without the brackets
// of keycaps and badges, and with runs of spaces collapsed, so that key
// hints read as "key description".
func hintText(l string) string {
	l = regexp.MustCompile(`\[(\[/\]|[^\[\]]+)\]`).ReplaceAllString(ansi.Strip(l), "$1")
	return strings.Join(strings.Fields(l), " ")
}

// TestSectionTitlesAlignWithLabels checks that a section title band starts
// in the column of the labels below it.
func TestSectionTitlesAlignWithLabels(t *testing.T) {
	withColors(t)
	m := newModel(t)
	r := statusRepo(domain.UpstreamState{})
	r.ID, r.Name = "/r/api", "api"
	m.repos[m.index["/r/api"]] = r
	col := map[string]int{}
	for _, l := range m.detailsBox(60, 20) {
		s := ansi.Strip(l)
		for _, w := range []string{"Status", "branch"} {
			if i := strings.Index(s, w); i >= 0 {
				col[w] = ansi.StringWidth(s[:i])
			}
		}
	}
	if len(col) != 2 || col["Status"] != col["branch"] {
		t.Errorf("the section title must start in the label column: %v", col)
	}
}

// TestStatusLineOrder checks the order of the status lines: branch,
// relation, worktree, then the fetch age.
func TestStatusLineOrder(t *testing.T) {
	m := newModel(t)
	r := statusRepo(domain.UpstreamState{})
	v := ansi.Strip(strings.Join(m.detailLines(&r, 60).fit(100), "\n"))
	last := -1
	for _, label := range []string{"branch ", "relation ", "worktree ", "fetched "} {
		i := strings.Index(v, "\n"+label)
		if i <= last {
			t.Fatalf("%q must follow the previous status line:\n%s", label, v)
		}
		last = i
	}
}

// TestFocusedCommitIsNotCutOff checks that the highlighted commit of the
// focused detail panel fits the panel instead of being cut off with an
// ellipsis.
func TestFocusedCommitIsNotCutOff(t *testing.T) {
	m, _ := focusModel(t)
	keys(m, "c")
	for _, l := range m.mainArea(m.mainHeight()) {
		if s := strings.TrimRight(ansi.Strip(l), " "); strings.Contains(s, in1.Subject) && strings.HasSuffix(s, "…") {
			t.Errorf("the focused commit must not be cut off: %q", s)
		}
	}
}

// TestCommitBoxShowsTheFileStatus checks that every changed file starts
// with its status letter.
func TestCommitBoxShowsTheFileStatus(t *testing.T) {
	m, r := focusModel(t)
	keys(m, "c")
	m.commits[commitKey{r.StoreID, out1.ID}] = commitEntry{details: domain.CommitDetails{ID: out1.ID, Author: "Ann", Message: "outgoing work",
		Added: 3, Deleted: 1, Files: []domain.FileChange{{Path: "a.go", Status: "A", Added: 3}, {Path: "b.go", Status: "D", Deleted: 1}}}}
	v := ansi.Strip(m.View())
	for _, want := range []string{"A  +3 −0", "D  +0 −1"} {
		if !strings.Contains(v, want) {
			t.Errorf("the commit box lacks %q:\n%s", want, v)
		}
	}
}

// TestDialogKeepsTheSurface checks that the view behind a dialog and the
// dialog itself keep the surface color, so that opening a dialog does not
// change the background.
func TestDialogKeepsTheSurface(t *testing.T) {
	withColors(t)
	m := newModel(t)
	c := bandTheme()
	c.Surface = "#101010"
	m.theme = newTheme(c)
	keys(m, "?")
	for i, l := range m.overlay(m.mainArea(22), m.modal(22)) {
		if !strings.Contains(l, "48;2;16;16;16") {
			t.Errorf("line %d lacks the surface: %q", i, l)
		}
	}
}

// TestDialogOverAWideCharacterKeepsTheColumns checks that the view behind a
// dialog keeps its width and its columns when an edge of the dialog splits
// a character of two cells: a blank stands for the half beside the dialog.
func TestDialogOverAWideCharacterKeepsTheColumns(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 20, Height: 30})
	// The dialog covers the cells 8 to 11.
	modal := []string{"MMMM"}
	for name, c := range map[string]struct{ background, want string }{
		"left edge":  {"aaaaaaa世bbbbbbbbbbb", "aaaaaaa MMMMbbbbbbbb"},
		"right edge": {"aaaaaaaaaaa世bbbbbbb", "aaaaaaaaMMMM bbbbbbb"},
	} {
		got := ansi.Strip(m.overlay([]string{c.background}, modal)[0])
		if got != c.want || ansi.StringWidth(got) != 20 {
			t.Errorf("%s: line %q in %d cells, want %q in 20", name, got, ansi.StringWidth(got), c.want)
		}
	}
}

// TestTreeCountsCollapsedRepositories checks that the tree names the
// number of matching repositories, also of collapsed families.
func TestTreeCountsCollapsedRepositories(t *testing.T) {
	m := expandedModel(t)
	if l := ansi.Strip(m.mainArea(22)[0]); !strings.Contains(l, "tree · 3 repos") || strings.Contains(l, " of ") {
		t.Errorf("title line = %q", l)
	}
}

// TestListTitleCountsNoMatches checks that the list names zero matching
// repositories before the total, as the tree does, when a filter hides
// all of them.
func TestListTitleCountsNoMatches(t *testing.T) {
	m := filterModel(t)
	typeFilter(m, "xyz")
	keys(m, "enter")
	if l := ansi.Strip(m.mainArea(22)[0]); !strings.Contains(l, "0 repos · 4 total") {
		t.Errorf("title line = %q", l)
	}
}

// TestPanelTitleNamesTheFilter checks that the text filter is named in the
// title line of the repository panel, after the position and the total,
// and not in the header.
func TestPanelTitleNamesTheFilter(t *testing.T) {
	m := filterModel(t)
	typeFilter(m, "is:dirty")
	keys(m, "enter")
	if l := ansi.Strip(m.mainArea(22)[0]); !strings.Contains(l, "1 of 1 · 4 total  ") || !strings.Contains(l, "  [filter is:dirty]") {
		t.Errorf("the panel title must name the filter: %q", l)
	}
	if h := ansi.Strip(m.headerLine()); strings.Contains(h, "is:dirty") {
		t.Errorf("the header must not repeat the filter: %q", h)
	}
}

// TestFilterBadgeEndsAtTheTableEdge checks that the filter badge ends at
// the right edge of the table, above the end of the Commit column, in
// every layout, so that hiding the detail panel does not move it.
func TestFilterBadgeEndsAtTheTableEdge(t *testing.T) {
	m := filterModel(t)
	typeFilter(m, "is:dirty")
	keys(m, "enter")
	for _, tc := range []struct {
		name  string
		width int
		keys  []string
	}{
		{"stacked", 120, nil},
		{"side by side", 160, nil},
		{"details hidden", 160, []string{"i"}},
	} {
		m.Update(tea.WindowSizeMsg{Width: tc.width, Height: 30})
		keys(m, tc.keys...)
		badge, table := badgeAndTableEnd(t, m)
		if badge != table {
			t.Errorf("%s: the badge ends in column %d, the table in column %d", tc.name, badge, table)
		}
	}
	// The last case left the panel hidden.
	keys(m, "i")
	shown, _ := badgeAndTableEnd(t, m)
	keys(m, "i")
	hidden, _ := badgeAndTableEnd(t, m)
	if shown != hidden {
		t.Errorf("hiding the detail panel moves the badge from column %d to %d", shown, hidden)
	}
}

// TestFilterBadgeWithoutInformationFollowsThePill checks that without
// information in the title line, the badge follows the pill after two
// columns and needs no room for a gap after the information.
func TestFilterBadgeWithoutInformationFollowsThePill(t *testing.T) {
	m := newModel(t)
	m.Update(inventoryMsg{result: inventory.Result{}})
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 30})
	m.filter.Text = "api"
	if l := ansi.Strip(m.mainArea(22)[0]); !strings.HasPrefix(l, "  Repositories   [filter api]") {
		t.Errorf("title line = %q", l)
	}
}

// TestFilterBadgeReachesPastANarrowTable checks that a badge too wide to end
// at the table edge beside the title line reaches further right instead of
// being shortened while the panel has room.
func TestFilterBadgeReachesPastANarrowTable(t *testing.T) {
	m := filterModel(t)
	text := "is:dirty" + strings.Repeat(" api", 12)
	typeFilter(m, text)
	keys(m, "enter")
	l := ansi.Strip(m.mainArea(22)[0])
	badge, table := badgeAndTableEnd(t, m)
	if !strings.Contains(l, "[filter "+text+"]") || badge <= table {
		t.Errorf("the badge must reach past the table edge in full: badge ends %d, table %d: %q", badge, table, l)
	}
}

// badgeAndTableEnd returns the columns in which the filter badge in the
// title line and the Commit title of the table header end.
func badgeAndTableEnd(t *testing.T, m *Model) (badge, table int) {
	t.Helper()
	lines := m.mainArea(22)
	title := ansi.Strip(lines[0])
	i := strings.Index(title, "[filter ")
	j := strings.Index(title[max(i, 0):], "]")
	if i < 0 || j < 0 {
		t.Fatalf("no filter badge in %q", title)
	}
	badge = ansi.StringWidth(title[:i+j+1])
	for _, l := range lines[1:] {
		// The table ends with the Age column, whose title is shorter than
		// the column.
		if l = ansi.Strip(l); strings.Contains(l, "Age") {
			return badge, ansi.StringWidth(l[:strings.Index(l, "Age")]) + colSpecs[colCommit].cap
		}
	}
	t.Fatalf("no table header in %q", lines)
	return 0, 0
}

// TestPanelTitleWithoutRoomForTheFilterKeepsThePill checks that a panel too
// narrow for the shortest badge keeps its title instead of a cut badge.
func TestPanelTitleWithoutRoomForTheFilterKeepsThePill(t *testing.T) {
	m := filterModel(t)
	typeFilter(m, "is:dirty")
	keys(m, "enter")
	m.Update(tea.WindowSizeMsg{Width: 14, Height: 30})
	if l := ansi.Strip(m.mainArea(22)[0]); !strings.HasPrefix(l, "  Repos") || strings.Contains(l, "[filter") {
		t.Errorf("title line = %q", l)
	}
}

// TestFooterMessageKeepsAMargin checks that a message keeps one column of
// space to the right edge, like the filter in the header.
func TestFooterMessageKeepsAMargin(t *testing.T) {
	m := newModel(t)
	m.message = "done"
	if f := ansi.Strip(m.footerLine()); !strings.HasSuffix(f, "done] ") {
		t.Errorf("footer = %q", f)
	}
}

// TestCleanupDetailShowsTheShortIDInTheWarningColor checks that short
// commit IDs have the warning color as in the detail panel.
func TestCleanupDetailShowsTheShortIDInTheWarningColor(t *testing.T) {
	withColors(t)
	m := newModel(t)
	m.theme = newTheme(bandTheme())
	c := app.CleanupCandidate{Repository: m.repos[0], Branch: "old", CommitID: "c0ffee1234", Subject: "old work"}
	id := m.theme.warn.Render(shortID(c.CommitID))
	if l := strings.Join(m.cleanupDetail(c, 80), "\n"); !strings.Contains(l, id) {
		t.Errorf("the short ID %q must have the warning color: %q", id, l)
	}
}

// TestSolidBadgeInTheDefaultColorStaysVisible checks that a solid badge in
// the terminal's default color is inverted instead of drawn in the surface
// color on the surface.
func TestSolidBadgeInTheDefaultColorStaysVisible(t *testing.T) {
	withColors(t)
	c := bandTheme()
	c.Surface, c.Error = "#101010", "default"
	th := newTheme(c)
	if s := th.badge("✗ error", tierSolid, th.err).style; !s.GetReverse() {
		t.Errorf("solid badge %v must be inverted", s)
	}
}

// TestSelectionDiffersFromSurfaceIn256Colors checks that a selected row
// stands out from the surface in every preset with fixed colors where the
// terminal shows 256 colors. Lip Gloss leaves the choice of the color to
// termenv, which knows one grey only, so that a surface and a selection
// that are both dark, or both light, became one color. Two colors that
// hardly differ, such as neighboring greys, do not stand out either.
func TestSelectionDiffersFromSurfaceIn256Colors(t *testing.T) {
	with256Colors(t)
	for _, name := range slices.Sorted(maps.Keys(config.ThemePresets)) {
		preset := config.ThemePresets[name]
		if _, ok := rgb(config.ResolveColor(preset.Surface)); !ok {
			continue
		}
		th := newTheme(preset)
		selected, surface := background256.FindStringSubmatch(th.selection("x")), background256.FindStringSubmatch(th.paint("x"))
		if selected == nil || surface == nil || selected[1] == surface[1] {
			t.Errorf("%s: the selection has the background %v on the surface %v", name, selected, surface)
		}
		if alike(config.ResolveColor(preset.SelectedBackground), config.ResolveColor(preset.Surface)) {
			t.Errorf("%s: the selection %v hardly differs from the surface %v", name, selected, surface)
		}
	}
}

// TestThemeColorsUseTheGreysOfThe256Colors checks that a dark surface is
// the grey nearest to it, not the darkest of the greys.
func TestThemeColorsUseTheGreysOfThe256Colors(t *testing.T) {
	with256Colors(t)
	th := newTheme(config.ThemePresets["headquarters-dark"])
	if got := th.paint("x"); !strings.Contains(got, "48;5;234") {
		t.Errorf("the surface #151823 is drawn as %q, want the grey 234", got)
	}
}

// TestThemeColorsStayAsConfiguredInTrueColor checks that only a terminal
// with 256 colors gets the colors of a theme mapped.
func TestThemeColorsStayAsConfiguredInTrueColor(t *testing.T) {
	withColors(t)
	th := newTheme(config.ThemePresets["headquarters-dark"])
	if got := th.paint("x"); !strings.Contains(got, "48;2;21;24;35") {
		t.Errorf("the surface #151823 is drawn as %q", got)
	}
}

// TestBadgeTintIsMixedBeforeItIsMappedTo256Colors checks that a soft badge
// keeps its tint in 256 colors: the #rrggbb colors are mixed, and the mix
// becomes one of the 256, since two of the 256 colors cannot be mixed.
func TestBadgeTintIsMixedBeforeItIsMappedTo256Colors(t *testing.T) {
	with256Colors(t)
	c := bandTheme()
	c.Dirty, c.Band = "#ff0000", "#000000"
	th := newTheme(c)
	tint, _ := mix(c.Dirty, c.Band, 0.25)
	want := shown(tint)
	if bg := th.badge("● dirty", tierSoft, th.dirty).style.GetBackground(); bg != want || bg == th.band || strings.HasPrefix(string(want), "#") {
		t.Errorf("tint = %v on the band %v, want %v, one of the 256 colors", bg, th.band, want)
	}
}

// TestHelpKeysAreKeycaps checks that the help view shows keys as keycaps,
// like the footer, and symbols of the legends as text.
func TestHelpKeysAreKeycaps(t *testing.T) {
	m := newModel(t)
	keys(m, "?")
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "[j / ↓]") || strings.Contains(v, "[✓]") {
		t.Errorf("keys must be keycaps, symbols not:\n%s", v)
	}
}

// TestPanelsAreSeparatedWithoutSurface checks that side by side panels are
// separated by a rule when no surface sets them apart, and by an empty
// column otherwise.
func TestPanelsAreSeparatedWithoutSurface(t *testing.T) {
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 24})
	for i, l := range m.mainArea(22) {
		if !strings.Contains(ansi.Strip(l), "│") {
			t.Errorf("without a surface, line %d lacks the rule: %q", i, ansi.Strip(l))
		}
	}
	withColors(t)
	m.theme = newTheme(config.DefaultTheme())
	for i, l := range m.mainArea(22) {
		if strings.Contains(ansi.Strip(l), "│") {
			t.Errorf("with a surface, line %d must have no rule: %q", i, ansi.Strip(l))
		}
	}
}

// TestHintsKeepApartFromTheActivity checks that hints that give way leave
// whole hints and one column of space before the activity.
func TestHintsKeepApartFromTheActivity(t *testing.T) {
	m := newModel(t)
	m.message, m.loadingInventory = "", true
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 24})
	f := ansi.Strip(m.footerLine())
	i := strings.Index(f, m.spinnerFrame())
	if strings.Contains(f, "…") || i < 1 || f[i-1] != ' ' {
		t.Errorf("footer = %q", f)
	}
}

// TestFamilySummaryColorsOnlySymbolsAndCounts checks that the summary of a
// family shows symbols and counts in their state color without bold and
// the words dim.
func TestFamilySummaryColorsOnlySymbolsAndCounts(t *testing.T) {
	withColors(t)
	m := newModel(t)
	m.theme = newTheme(bandTheme())
	ss := m.familySummary([]healthLevel{healthError, healthDirty})
	if got := plain(ss); got != "✗1 error  ●1 dirty" {
		t.Fatalf("summary = %q", got)
	}
	for _, s := range ss {
		switch {
		case strings.ContainsAny(s.text, "abcdefghijklmnopqrstuvwxyz"):
			if s.style.GetForeground() != m.theme.dim.GetForeground() {
				t.Errorf("word %q must be dim", s.text)
			}
		case strings.TrimSpace(s.text) != "":
			if s.style.GetForeground() == m.theme.dim.GetForeground() || s.style.GetBold() {
				t.Errorf("symbol and count %q must have the state color without bold", s.text)
			}
		}
	}
}

// TestQuickFilterKeyIsNotBold checks that the key of a header counter is
// set apart from its bold label and count.
func TestQuickFilterKeyIsNotBold(t *testing.T) {
	withColors(t)
	m := newModel(t)
	m.theme = newTheme(bandTheme())
	c := m.counter(m.quickFilters()[0], 1, false)
	if h := m.headerLine(); !strings.Contains(h, c.style.Bold(false).Render(" 1 ")) || !strings.Contains(h, c.style.Render("dirty 1 ")) {
		t.Errorf("the key must not be bold: %q", h)
	}
}

// incomingFor caches n incoming commits of r as read.
func incomingFor(m *Model, r domain.Repository, n int) {
	var cs []domain.CommitSummary
	for i := range n {
		cs = append(cs, testCommit(byte('a'+i), fmt.Sprintf("change %d", i)))
	}
	rng, _ := app.IncomingOf(&r)
	m.incoming[incomingKey{r.ID, rng}] = incomingEntry{n: m.incomingCount(), commits: cs}
}

// TestUpdatePreviewKeepsItsHeightWithIncomingCommits checks that the
// incoming commits below the list take the same room for every row, with
// few, many, or no incoming commits.
func TestUpdatePreviewKeepsItsHeightWithIncomingCommits(t *testing.T) {
	m := newModel(t)
	few, many, current := updatable("few"), updatable("many"), updatable("current")
	few.Upstream.Value.Behind, many.Upstream.Value.Behind, current.Upstream.Value.Behind = 1, 3, 0
	incomingFor(m, few, 1)
	incomingFor(m, many, 3)
	n := -1
	for sel := range 3 {
		lines := previewLines(m, 96, sel, nil, few, many, current)
		if n >= 0 && len(lines) != n {
			t.Fatalf("row %d: %d lines, want %d:\n%s", sel, len(lines), n, strings.Join(lines, "\n"))
		}
		n = len(lines)
	}
}

// openMixedPreview opens the update confirmation in a terminal of height
// lines for updates repositories that are 3 commits behind, one of them 13,
// and blocked repositories with local changes.
func openMixedPreview(t *testing.T, height, updates, blocked int) *Model {
	t.Helper()
	m := newModel(t)
	m.Update(tea.WindowSizeMsg{Width: 150, Height: height})
	m.app.Config.UI.IncomingCommits = 10
	var repos []domain.Repository
	for i := range updates {
		r := updatable(fmt.Sprintf("update-%02d", i))
		r.Upstream.Value.Behind = 3
		if i == 1 {
			r.Upstream.Value.Behind = 13
		}
		incomingFor(m, r, min(r.Upstream.Value.Behind, 10))
		repos = append(repos, r)
	}
	for i := range blocked {
		r := updatable(fmt.Sprintf("blocked-%02d", i))
		r.Worktree.Value.Modified = 1
		incomingFor(m, r, 2)
		repos = append(repos, r)
	}
	ok, skip := app.PlanUpdate(repos, func(domain.StoreID) string { return "" })
	m.preview = &updatePreview{ok: ok, skip: skip}
	m.mode, m.overlayIdx = modeUpdatePreview, 0
	return m
}

// dialogLines returns the plain lines of the open dialog and the rows that
// the terminal has for them.
func dialogLines(m *Model) (lines []string, rows int) {
	_, rows, _, lines, _ = m.dialog(m.mainHeight())
	for i, l := range lines {
		lines[i] = ansi.Strip(l)
	}
	return lines, rows
}

// TestUpdatePreviewCountsTheGroups checks that the confirmation says how
// many rows are updated, blocked, and up to date, also when the list is too
// long to show every group, and that it leaves out groups without rows.
func TestUpdatePreviewCountsTheGroups(t *testing.T) {
	m := openMixedPreview(t, 24, 30, 20)
	lines, _ := dialogLines(m)
	if len(linesWith(lines, "Blocked 20")) != 0 {
		t.Fatalf("the test needs a list that hides the blocked group:\n%s", strings.Join(lines, "\n"))
	}
	if lines[1] != "30 to update · 20 blocked" {
		t.Errorf("counts = %q", lines[1])
	}

	m = newModel(t)
	m.app.Config.UI.IncomingCommits = 0
	current := updatable("current")
	current.Upstream.Value.Behind = 0
	kept := keptBranch(current, "release", 1, 2, "diverged", "diverged from origin/release")
	lines = previewLines(m, 96, 0, []app.BranchUpdate{kept}, updatable("api"), current)
	if lines[1] != "1 to update · 1 blocked · 1 up to date" {
		t.Errorf("counts with a pinned branch = %q", lines[1])
	}
}

// TestUpdatePreviewAsksForThePinnedBranches checks that the question names
// the pinned branches besides the repositories, so that its numbers add up
// to the counts of the groups.
func TestUpdatePreviewAsksForThePinnedBranches(t *testing.T) {
	api, web := updatable("api"), updatable("web")
	ready := app.BranchUpdate{Repository: api, Branch: "master", Upstream: "origin/master", Behind: 2}
	kept := keptBranch(web, "release", 1, 2, "diverged", "diverged from origin/release")
	for _, tc := range []struct {
		branches []app.BranchUpdate
		want     string
	}{
		{nil, "Fetch and update 2 repositories?"},
		{[]app.BranchUpdate{kept}, "Fetch and update 2 repositories and 1 pinned branch?"},
		{[]app.BranchUpdate{ready, kept}, "Fetch and update 2 repositories and 2 pinned branches?"},
	} {
		lines := previewLines(newModel(t), 96, 0, tc.branches, api, web)
		if lines[0] != tc.want {
			t.Errorf("question = %q, want %q", lines[0], tc.want)
		}
		if len(tc.branches) == 2 && lines[1] != "3 to update · 1 blocked" {
			t.Errorf("counts = %q, want the 2 repositories and 2 branches of the question", lines[1])
		}
	}
}

// TestUpdatePreviewPrefersTheListToTheRoomOfCommits checks that the room
// for the incoming commits shrinks before rows of the list are hidden, that
// it keeps three lines, and that the dialog fits its terminal and keeps its
// height while the selection moves.
func TestUpdatePreviewPrefersTheListToTheRoomOfCommits(t *testing.T) {
	m := openMixedPreview(t, 33, 5, 4)
	n := -1
	for sel := range 9 {
		m.overlayIdx = sel
		lines, rows := dialogLines(m)
		for _, name := range []string{"update-", "blocked-"} {
			want := map[string]int{"update-": 5, "blocked-": 4}[name]
			if got := len(slices.DeleteFunc(slices.Clone(lines), func(l string) bool { return !strings.HasPrefix(l, name) })); got != want {
				t.Fatalf("row %d: %d rows %s, want %d:\n%s", sel, got, name, want, strings.Join(lines, "\n"))
			}
		}
		if len(lines) > rows || n >= 0 && len(lines) != n {
			t.Fatalf("row %d: %d lines in %d rows, want %d:\n%s", sel, len(lines), rows, n, strings.Join(lines, "\n"))
		}
		n = len(lines)
	}

	m = openMixedPreview(t, 33, 30, 20)
	if lines, _ := dialogLines(m); len(linesWith(lines, "  change ")) != 3 {
		t.Errorf("a long list must leave room for three commits:\n%s", strings.Join(lines, "\n"))
	}
}

// TestConfirmationsKeepTheGroupTitleWhenScrolled checks that the rows of a
// confirmation stay under the title of their group in a long list.
func TestConfirmationsKeepTheGroupTitleWhenScrolled(t *testing.T) {
	var rows []app.CleanupCandidate
	for i := range 40 {
		c := cleanupDetailRows()[2]
		c.Branch = fmt.Sprintf("feature/%02d", i)
		rows = append(rows, c)
	}
	for _, tt := range []struct {
		name, title, row string
		m                *Model
	}{
		{"update", "Update 30 ", "update-20 ", openMixedPreview(t, 33, 30, 20)},
		{"cleanup", "Keep 40 ", "feature/20 ", cleanupModel(t, 150, 33, rows...)},
	} {
		tt.m.overlayIdx = 20
		lines, _ := dialogLines(tt.m)
		title := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, tt.title) })
		row := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, tt.row) })
		if title < 0 || row < title {
			t.Errorf("%s: title at %d, selected row at %d:\n%s", tt.name, title, row, strings.Join(lines, "\n"))
		}
	}
}

// TestUpdatePreviewGroupsTheRows checks that the rows are grouped by what
// the update does with them, repositories before branches, and that the
// selection follows the shown order.
func TestUpdatePreviewGroupsTheRows(t *testing.T) {
	m := newModel(t)
	m.app.Config.UI.IncomingCommits = 0
	api, current := updatable("api"), updatable("current")
	current.Upstream.Value.Behind = 0
	eligible := app.BranchUpdate{Repository: api, Branch: "develop", Upstream: "origin/develop", Behind: 1}
	kept := keptBranch(api, "release", 1, 2, "diverged", "diverged from origin/release")
	lines := previewLines(m, 96, 2, []app.BranchUpdate{eligible, kept}, api, divergedRepo(), current)
	at := func(re string) int {
		return slices.IndexFunc(lines, regexp.MustCompile(re).MatchString)
	}
	order := []int{at(`^── Update 2 ─`), at(`^api +↓2`), at(`^api +develop`), at(`^── Blocked 2 ─`), at(`^billing `),
		at(`^api +release`), at(`^── Up to date 1 ─`), at(`^current `)}
	for i, n := range order {
		if n < 0 || i > 0 && n <= order[i-1] {
			t.Fatalf("line %d of the order is at %d:\n%s", i, n, strings.Join(lines, "\n"))
		}
	}
	if got := linesWith(lines, "reason"); len(got) != 1 || !strings.Contains(got[0], "diverged from origin/main") {
		t.Errorf("the third row is billing, whose reason must show:\n%s", strings.Join(lines, "\n"))
	}
}

// TestCleanupPreviewGroupsTheRows checks that the branches to delete and
// to keep are groups with their number.
func TestCleanupPreviewGroupsTheRows(t *testing.T) {
	m := cleanupModel(t, 120, 40, cleanupDetailRows()...)
	v := strings.Split(ansi.Strip(m.View()), "\n")
	at := func(s string) int { return slices.IndexFunc(v, func(l string) bool { return strings.Contains(l, s) }) }
	order := []int{at("│ ── Delete 2 ─"), at("feature/tier-badges "), at("chore/old-script "), at("│ ── Keep 1 ─"), at("feature/partner-api ")}
	for i, n := range order {
		if n < 0 || i > 0 && n <= order[i-1] {
			t.Fatalf("line %d of the order is at %d:\n%s", i, n, strings.Join(v, "\n"))
		}
	}
}

// TestConfirmationRowsLookLikeTheTable checks that names keep the text
// color, counts and branches have their colors, and ages are dim.
func TestConfirmationRowsLookLikeTheTable(t *testing.T) {
	withColors(t)
	m := newModel(t)
	m.theme = newTheme(bandTheme())
	th := m.theme
	// in reports whether text is part of a segment in the color of st.
	in := func(row string, st lipgloss.Style, text string) bool {
		seq, _, _ := strings.Cut(st.Render("x"), "x")
		return regexp.MustCompile(regexp.QuoteMeta(seq) + "[^\x1b]*" + regexp.QuoteMeta(text)).MatchString(row)
	}
	m.app.Config.UI.IncomingCommits = 0
	ok, skip := app.PlanUpdate([]domain.Repository{updatable("api"), divergedRepo()}, func(domain.StoreID) string { return "" })
	m.preview = &updatePreview{ok: ok, skip: skip}
	m.mode, m.overlayIdx = modeUpdatePreview, 1
	_, lines := m.viewUpdatePreview(96, 40)
	row := strings.Join(linesWith(lines, "api"), "")
	if in(row, th.behind, "api") || !in(row, th.behind, "↓2") || !in(row, th.dim, "2h ago") {
		t.Errorf("update row = %q", row)
	}
	m = cleanupModel(t, 120, 40, cleanupDetailRows()...)
	m.theme = newTheme(bandTheme())
	m.overlayIdx = 2
	_, lines = m.viewCleanupPreview(116, 36)
	row = strings.Join(linesWith(lines, "chore/old-script"), "")
	if in(row, th.key, "loyalty") || !in(row, th.branch, "chore/old-script") || !in(row, th.dim, "3h") {
		t.Errorf("cleanup row = %q", row)
	}
}

// TestConfirmationsTitleEveryColumn checks the header line of the lists.
func TestConfirmationsTitleEveryColumn(t *testing.T) {
	m := newModel(t)
	m.app.Config.UI.IncomingCommits = 0
	r := updatable("api")
	lines := previewLines(m, 96, 0, []app.BranchUpdate{keptBranch(r, "release", 1, 2, "diverged", "diverged")}, r)
	if !slices.ContainsFunc(lines, regexp.MustCompile(`^Repository +Branch +Commits +Fetched +Reason$`).MatchString) {
		t.Errorf("update header:\n%s", strings.Join(lines, "\n"))
	}
	c := cleanupModel(t, 120, 40, append(cleanupDetailRows(), app.CleanupCandidate{Reason: app.Reason{Label: "no remote", Text: "no remote"}})...)
	l := cleanupLine(t, c, "Server")
	if !regexp.MustCompile(`│ Repository +Branch +Server +Merge +Age +Reason`).MatchString(l) {
		t.Errorf("cleanup header = %q", l)
	}
	// The reason of a repository that cannot be planned is in the branch
	// column.
	if strings.Index(cleanupLine(t, c, "no remote"), "no remote") != strings.Index(l, "Branch") {
		t.Errorf("the reason of a repository row must start in the branch column:\n%s", ansi.Strip(c.View()))
	}
}

// TestConfirmationsAskWithOneLineOfExplanation checks that the question is
// followed by one dim line, then the list.
func TestConfirmationsAskWithOneLineOfExplanation(t *testing.T) {
	m := newModel(t)
	m.app.Config.UI.IncomingCommits = 0
	lines := previewLines(m, 96, 0, nil, updatable("api"))
	if !strings.HasPrefix(lines[0], "Fetch and update 1 ") || lines[2] != "" || !strings.HasPrefix(lines[3], "Repository") {
		t.Errorf("update head:\n%s", strings.Join(lines, "\n"))
	}
	c := cleanupModel(t, 120, 40, cleanupDetailRows()...)
	_, body := c.viewCleanupPreview(116, 36)
	if !strings.HasPrefix(ansi.Strip(body[0]), "Delete 2 merged") || body[2] != "" || !strings.HasPrefix(ansi.Strip(body[3]), "Repository") {
		t.Errorf("cleanup head:\n%s", strings.Join(body, "\n"))
	}
}

// TestCleanupDetailShortIDsHaveTheWarningColor checks every short ID of the
// detail block.
func TestCleanupDetailShortIDsHaveTheWarningColor(t *testing.T) {
	withColors(t)
	m := cleanupModel(t, 120, 40, cleanupDetailRows()...)
	m.theme = newTheme(bandTheme())
	v := strings.Join(m.cleanupDetail(cleanupDetailRows()[0], 96), "\n")
	for _, id := range []string{"3f2a91c", "9b1e2d4"} {
		if strings.Count(v, m.theme.warn.Render(id)) < 1 || strings.Count(v, id) != strings.Count(v, m.theme.warn.Render(id)) {
			t.Errorf("every %s must have the warning color: %q", id, v)
		}
	}
}

// sgrPattern matches one SGR escape sequence.
var sgrPattern = regexp.MustCompile(`^\x1b\[[0-9;]*m`)

// cellStyles returns for every cell of s the SGR sequences in effect.
func cellStyles(s string) []string {
	var out []string
	cur := ""
	for s != "" {
		if seq := sgrPattern.FindString(s); seq != "" {
			if seq == "\x1b[0m" || seq == "\x1b[m" {
				cur = ""
			} else {
				cur += seq
			}
			s = s[len(seq):]
			continue
		}
		r := []rune(s)[0]
		out = append(out, cur)
		s = s[len(string(r)):]
	}
	return out
}

// sgrOf returns the SGR sequences with which style starts its text.
func sgrOf(style lipgloss.Style) string {
	return strings.Join(cellStyles(style.Render("x")), "")
}

// barStatuses counts batch rows by status for the progress bar tests.
func barStatuses(ok, failed, skipped, running, queued int) map[domain.OperationStatus]int {
	return map[domain.OperationStatus]int{domain.StatusSucceeded: ok, domain.StatusFailed: failed,
		domain.StatusSkipped: skipped, domain.StatusRunning: running, domain.StatusQueued: queued}
}

// TestProgressBarShowsTheOutcomeInOrder checks that the bar shows completed,
// failed, skipped, running, and queued rows in this order, in proportion to
// their number, across the whole width. Only outcomes have state colors;
// running rows are dim, so that they do not compete with them.
func TestProgressBarShowsTheOutcomeInOrder(t *testing.T) {
	withColors(t)
	m := newModel(t)
	th := m.theme
	cells := cellStyles(m.progressBar(barStatuses(3, 1, 1, 2, 5), 24))
	if len(cells) != 24 {
		t.Fatalf("the bar must be 24 cells wide, got %d", len(cells))
	}
	want := []struct {
		n      int
		styles []lipgloss.Style
	}{
		{6, []lipgloss.Style{th.success}}, {2, []lipgloss.Style{th.err}}, {2, []lipgloss.Style{th.warn}},
		{4, []lipgloss.Style{th.dim, th.glow}}, {10, []lipgloss.Style{th.faint}},
	}
	i := 0
	for _, part := range want {
		for range part.n {
			if !slices.ContainsFunc(part.styles, func(s lipgloss.Style) bool { return sgrOf(s) == cells[i] }) {
				t.Fatalf("cell %d has %q, want one of the styles of its part", i, cells[i])
			}
			i++
		}
	}
}

// TestProgressBarShowsEveryOutcome checks that a status with few rows still
// gets one cell, so that a single failure stays visible in a narrow bar.
func TestProgressBarShowsEveryOutcome(t *testing.T) {
	withColors(t)
	m := newModel(t)
	cells := cellStyles(m.progressBar(barStatuses(199, 1, 0, 0, 0), 12))
	if len(cells) != 12 {
		t.Fatalf("the bar must be 12 cells wide, got %d", len(cells))
	}
	if n := strings.Count(strings.Join(cells, "|")+"|", sgrOf(m.theme.err)+"|"); n != 1 {
		t.Errorf("one failure among 200 rows must take one cell, got %d", n)
	}
}

// TestProgressBarLightRunsOverTheRunningRows checks that one cell of the
// running rows lights up and that the light moves with the spinner.
func TestProgressBarLightRunsOverTheRunningRows(t *testing.T) {
	withColors(t)
	m := newModel(t)
	glow := sgrOf(m.theme.glow)
	seen := map[int]bool{}
	for f := range 20 {
		m.frame = f
		for i, c := range cellStyles(m.progressBar(barStatuses(2, 0, 0, 6, 4), 12)) {
			if c == glow {
				if i < 2 || i >= 8 {
					t.Fatalf("frame %d: the light must stay on the running cells 2 to 7, got %d", f, i)
				}
				seen[i] = true
			}
		}
		if slices.Contains(cellStyles(m.progressBar(barStatuses(2, 0, 0, 0, 10), 12)), glow) {
			t.Fatalf("frame %d: without running rows, no cell may light up", f)
		}
	}
	if len(seen) < 6 {
		t.Errorf("the light must pass every running cell, got %v", seen)
	}
}

// TestProgressBarWithoutColorsShowsTheTrack checks that without colors the
// rest of the bar has its own symbol, so that the progress stays visible.
func TestProgressBarWithoutColorsShowsTheTrack(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	m := newModel(t)
	if got, want := m.progressBar(barStatuses(3, 0, 0, 0, 9), 12), strings.Repeat(m.icons.barFull, 3)+strings.Repeat(m.icons.barEmpty, 9); got != want {
		t.Errorf("bar = %q, want %q", got, want)
	}
}

// TestProgressBarWithoutColorsTellsRunningRows checks that without colors
// the running rows have a symbol of their own, distinct from finished and
// queued rows, in every icon set, so that a batch that has just started
// does not look finished (#338).
func TestProgressBarWithoutColorsTellsRunningRows(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	m := newModel(t)
	for name, ic := range iconSets {
		if ic.barRunning == "" || ic.barRunning == ic.barFull || ic.barRunning == ic.barEmpty {
			t.Errorf("%s: running symbol %q must differ from %q and %q", name, ic.barRunning, ic.barFull, ic.barEmpty)
		}
		m.icons = ic
		want := strings.Repeat(ic.barFull, 3) + strings.Repeat(ic.barRunning, 2) + strings.Repeat(ic.barEmpty, 7)
		if got := m.progressBar(barStatuses(3, 0, 0, 2, 7), 12); got != want {
			t.Errorf("%s: bar = %q, want %q", name, got, want)
		}
	}
}

// TestOperationsHeadShowsPositionAndPercentage checks that the head of the
// operations view counts the finished rows and leaves the counts per status
// to the group titles.
func TestOperationsHeadShowsPositionAndPercentage(t *testing.T) {
	m := newModel(t)
	fetchBatch(t, m, "/r/api", "/r/frontend", "/r/dotfiles", "x")
	setRow(m, 0, domain.StatusSucceeded, nil)
	setRow(m, 1, domain.StatusFailed, errors.New("boom"))
	_, lines := m.viewOperations(96, 40)
	head := ansi.Strip(lines[0])
	if !strings.HasSuffix(strings.TrimSpace(head), "2/4 · 50%") || strings.Contains(head, "ok") || strings.Contains(head, "failed") {
		t.Errorf("head = %q, want the bar and 2/4 · 50%%", head)
	}
}

// TestFooterLeavesTheProgressToTheOperationsView checks that the footer
// shows the progress of a batch, except while the operations view shows it.
func TestFooterLeavesTheProgressToTheOperationsView(t *testing.T) {
	m := newModel(t)
	fetchBatch(t, m, "/r/api", "/r/frontend")
	setRow(m, 0, domain.StatusSucceeded, nil)
	if f := hintText(m.footerLine()); !strings.Contains(f, "1/2") {
		t.Fatalf("the footer must show the progress of the batch: %q", f)
	}
	keys(m, "b")
	if f := hintText(m.footerLine()); m.mode != modeOperations || strings.Contains(f, "1/2") {
		t.Errorf("the operations view shows the progress; the footer must not repeat it: %q", f)
	}
}

// TestMarkDiffersFromRowSymbols checks that in every icon set the mark
// differs from the symbols that a row shows next to it.
func TestMarkDiffersFromRowSymbols(t *testing.T) {
	for name, ic := range iconSets {
		for _, s := range []string{ic.clean, ic.staged, ic.modified, ic.deleted, ic.conflict, ic.untracked,
			ic.ahead, ic.behind, ic.upToDate, ic.detached, ic.noUpstream, ic.unavailable, ic.failed,
			ic.mismatch, ic.queued, ic.branches, ic.attention, ic.stash, ic.cursor, ic.collapsed, ic.expanded,
			ic.operation, ic.noCommits, ic.gone, ic.stale} {
			if ic.mark == s {
				t.Errorf("%s: the mark %q is also a row symbol", name, ic.mark)
			}
		}
	}
}

// TestFooterOffersCleanupWithMarks checks that the footer names d beside
// the other keys of marks, and not without marks.
func TestFooterOffersCleanupWithMarks(t *testing.T) {
	m := newModel(t)
	m.width = 200
	if f := footerHints(m); strings.Contains(f, "[d]") {
		t.Errorf("without marks: %q", f)
	}
	keys(m, " ")
	if f := footerHints(m); !strings.Contains(f, "[u] update marked   [d] delete merged   [A] clear marks") {
		t.Errorf("with marks: %q", f)
	}
}

// TestFooterOffersLaunchers checks that a repository row names o when its
// launcher menu has entries, as the focused panel does.
func TestFooterOffersLaunchers(t *testing.T) {
	gitlab := config.Launcher{Name: "MR", Command: []string{"true", "{web_url}"}, Hosts: []string{"gitlab.com"}}
	for name, c := range map[string]struct {
		ls   []config.Launcher
		want bool
	}{
		"a launcher":                 {[]config.Launcher{shellLauncher}, true},
		"no launcher":                {nil, false},
		"only for another host":      {[]config.Launcher{gitlab}, false},
		"only for commits and files": {[]config.Launcher{commitPageLauncher}, false},
	} {
		m, _ := launcherModel(t, c.ls...)
		m.width = 200
		if f := footerHints(m); strings.Contains(f, "[o] launch") != c.want {
			t.Errorf("%s: footer %q, want o: %v", name, f, c.want)
		}
	}
	m, _ := launcherModel(t, shellLauncher)
	m.width = 200
	m.tree = true
	m.recompute()
	onFamily(t, m, "Work")
	if f := footerHints(m); strings.Contains(f, "[o]") {
		t.Errorf("family row: %q", f)
	}
}

// TestFooterGivesWayWithDAndOFirst checks that d and o give way before every
// other hint, so that they never take the room of a hint shown before.
func TestFooterGivesWayWithDAndOFirst(t *testing.T) {
	m, _ := launcherModel(t, shellLauncher)
	keys(m, " ", "k")
	others := []string{"[f] fetch marked", "[u] update marked", "[A] clear marks", "[Enter] lazygit", "[y] copy", "[/] filter", "[?] keys"}
	shown := 0
	footerVariants(t, m, 60, func(desc string) {
		f := footerHints(m)
		if !strings.Contains(f, "[d] delete merged") && !strings.Contains(f, "[o] launch") {
			return
		}
		shown++
		for _, h := range others {
			if !strings.Contains(f, h) {
				t.Errorf("%s: d or o is shown while %s gave way: %q", desc, h, f)
			}
		}
	})
	if shown == 0 {
		t.Error("d and o must be shown where the footer is wide enough")
	}
}

// TestFooterKeepsTheMarkKeysDuringABatch checks that with marks the footer
// leads with their keys, so that clearing them stays visible at 120
// columns while the progress of a batch takes the right side.
func TestFooterKeepsTheMarkKeysDuringABatch(t *testing.T) {
	m := newModel(t)
	keys(m, " ")
	fetchBatch(t, m, "/r/frontend", "/r/dotfiles")
	setRow(m, 0, domain.StatusRunning, nil)
	m.setMessage("fetching 2 repositories")
	if f := hintText(m.footerLine()); !strings.Contains(f, "A clear marks") || !strings.Contains(f, "0/2") {
		t.Errorf("footer = %q, want the key to clear marks beside the progress", f)
	}
}

// TestTabMovesTheFocusIntoTheCommitSections checks that Tab and Shift+Tab
// focus the commits of the detail panel from the table, from the first and
// the last section, and leave the family filter alone.
func TestTabMovesTheFocusIntoTheCommitSections(t *testing.T) {
	m, _ := focusModel(t)
	keys(m, "tab")
	if m.mode != modeDetail || focused(m) != out1.ID || m.filter.Family != "" {
		t.Fatalf("Tab must focus the newest outgoing commit, the first list: mode %v, commit %q, family %q", m.mode, focused(m), m.filter.Family)
	}
	keys(m, "esc")
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.mode != modeDetail || focused(m) != old1.ID {
		t.Fatalf("Shift+Tab must focus the first commit of the last section: mode %v, commit %q", m.mode, focused(m))
	}
}

// TestTabLeavesTheCommitSectionsAtTheirEnds checks that Tab after the last
// section and Shift+Tab before the first return to the table, while ] and
// [ stop there.
func TestTabLeavesTheCommitSectionsAtTheirEnds(t *testing.T) {
	m, _ := focusModel(t)
	keys(m, "c", "]", "]", "]")
	if m.mode != modeDetail || focused(m) != old1.ID {
		t.Fatalf("] must stop in the last section: mode %v, commit %q", m.mode, focused(m))
	}
	keys(m, "tab")
	if m.mode != modeNormal || m.focus != nil {
		t.Fatalf("Tab in the last section must return to the table: mode %v", m.mode)
	}
	keys(m, "c", "[")
	if m.mode != modeDetail || focused(m) != out1.ID {
		t.Fatalf("[ must stop in the first section: mode %v, commit %q", m.mode, focused(m))
	}
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.mode != modeNormal || m.focus != nil {
		t.Fatalf("Shift+Tab in the first section must return to the table: mode %v", m.mode)
	}
}

// mainLines returns the lines of the main area of a view as plain text.
func mainLines(m *Model) []string {
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	return lines[1 : len(lines)-1]
}

// cursorLine returns the line of the main area that holds the cursor of
// the repositories.
func cursorLine(t *testing.T, m *Model) string {
	t.Helper()
	for _, l := range mainLines(m) {
		if strings.HasPrefix(l, " "+m.icons.cursor) {
			return l
		}
	}
	t.Fatalf("no line has the cursor of the repositories:\n%s", ansi.Strip(m.View()))
	return ""
}

// TestFocusKeepsTheRepositoriesBesideThePanel checks that from 150 columns
// the focused panel keeps the repositories as a rail of health symbols and
// names at the left, followed by the panel and the box of the item.
func TestFocusKeepsTheRepositoriesBesideThePanel(t *testing.T) {
	m, _ := itemsModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	keys(m, "c")
	lines := mainLines(m)
	rail, panel, box := strings.Index(lines[0], "Repositories"), strings.Index(lines[0], " api "), strings.Index(lines[0], "File src/app.go")
	if rail < 0 || panel < rail || box < panel {
		t.Fatalf("the title line must name the repositories, the panel, and the box from left to right:\n%s", lines[0])
	}
	v := strings.Join(lines, "\n")
	for _, name := range []string{"dotfiles", "frontend"} {
		if !strings.Contains(v, name) {
			t.Errorf("the rail must list %s:\n%s", name, v)
		}
	}
	for _, title := range []string{"Branch ", "Family", "State"} {
		if strings.Contains(v, title) {
			t.Errorf("the rail must not show the column %q:\n%s", title, v)
		}
	}
	if l := cursorLine(t, m); !strings.Contains(l, "api") {
		t.Errorf("the cursor of the rail must be on api: %q", l)
	}
	if !regexp.MustCompile(regexp.QuoteMeta(m.icons.unavailable) + ` dotfiles`).MatchString(v) {
		t.Errorf("the rail must show the health symbol before the name:\n%s", v)
	}
	if !strings.Contains(lines[0], "Repositories   1 of 3") {
		t.Errorf("the title of the rail must name the position: %q", lines[0])
	}
	// The rail ends where the panel starts, on every line.
	for _, l := range lines {
		if w := ansi.StringWidth(l); w != 160 {
			t.Fatalf("a line of the main area is %d cells wide, want 160: %q", w, l)
		}
	}
}

// TestBoxTakesThePlaceOfTheTableBelowTheRailWidth checks that a terminal
// narrower than 150 columns has no room for the rail.
func TestBoxTakesThePlaceOfTheTableBelowTheRailWidth(t *testing.T) {
	m, _ := itemsModel(t)
	m.Update(tea.WindowSizeMsg{Width: 149, Height: 40})
	keys(m, "c")
	// The box stands below the line that names the repository.
	if v, l := strings.Join(mainLines(m), "\n"), mainLines(m)[1]; strings.Contains(v, "Repositories") || !strings.HasPrefix(l, "  File src/app.go") {
		t.Errorf("below 150 columns, the box must take the place of the table: %q", l)
	}
}

// TestStepMovesTheCursorOfTheRail checks that J and K move the cursor of
// the rail, and that the table returns with it.
func TestStepMovesTheCursorOfTheRail(t *testing.T) {
	m := stepModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	// J skips dotfiles, which has nothing to focus.
	m.repo("/r/dotfiles").Availability = domain.NotARepository
	keys(m, "c", "J")
	if l := cursorLine(t, m); !strings.Contains(l, "frontend") || !strings.Contains(mainLines(m)[0], "3 of 3") {
		t.Errorf("J must move the cursor of the rail to frontend, the third row: %q\n%s", l, mainLines(m)[0])
	}
	keys(m, "K")
	if l := cursorLine(t, m); !strings.Contains(l, "api") {
		t.Errorf("K must move the cursor of the rail back to api: %q", l)
	}
	keys(m, "J", "esc")
	if l, v := cursorLine(t, m), ansi.Strip(m.View()); !strings.Contains(l, "frontend") || !strings.Contains(v, "Branch") {
		t.Errorf("leaving the focus must show the table with the cursor on frontend: %q\n%s", l, v)
	}
}

// TestRailShowsFamiliesAndMarks checks that the rail of the tree keeps the
// family rows and counts the position among the repositories, and that a
// mark stays visible.
func TestRailShowsFamiliesAndMarks(t *testing.T) {
	m := stepModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	m.tree = true
	m.expanded = map[domain.FamilyID]bool{"Work": true, "Personal": true}
	m.recompute()
	m.moveRepoCursor(slices.IndexFunc(m.rows, func(r repoRow) bool { return r.id == "/r/frontend" }))
	keys(m, " ", "c")
	if m.focus == nil {
		t.Fatal("c must focus the panel of frontend")
	}
	lines := mainLines(m)
	v := strings.Join(lines, "\n")
	if !strings.Contains(v, "Personal (1)") || !strings.Contains(v, "Work (2)") {
		t.Errorf("the rail of the tree must keep the family rows:\n%s", v)
	}
	if l := cursorLine(t, m); !strings.Contains(l, m.icons.mark) || !strings.Contains(l, "frontend") {
		t.Errorf("the rail must show the mark of frontend: %q", l)
	}
	if !strings.Contains(lines[0], "Repositories   3 of 3") {
		t.Errorf("the title must count the position among the repositories, not the rows: %q", lines[0])
	}
}

// TestRailShowsNoControlCharactersOfNames checks that the name of a
// repository reaches the rail without its control characters.
func TestRailShowsNoControlCharactersOfNames(t *testing.T) {
	m, _ := itemsModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	m.repo("/r/frontend").Name = "front\x1b]0;pwned\x07end"
	keys(m, "c")
	if v := m.View(); strings.Contains(v, "\x07") || strings.Contains(v, "\x1b]") {
		t.Errorf("the rail must not pass control characters on:\n%q", v)
	}
}

// TestContextLineNamesTheRepositoryAndItsNeighbors checks that without the
// rail a line above the box names the repository of the focused panel,
// its position, and the repositories that K and J lead to.
func TestContextLineNamesTheRepositoryAndItsNeighbors(t *testing.T) {
	m := stepModel(t)
	m.repo("/r/dotfiles").Availability = domain.NotARepository
	keys(m, "c")
	l := mainLines(m)[0]
	if !strings.HasPrefix(l, " api ") || !strings.Contains(l, "1 of 3") || !strings.Contains(l, "[J] frontend") || strings.Contains(l, "[K]") {
		t.Errorf("the line must name api, its position, and frontend after J, but nothing after K: %q", l)
	}
	keys(m, "J")
	l = mainLines(m)[0]
	if !strings.HasPrefix(l, " frontend ") || !strings.Contains(l, "3 of 3") || !strings.Contains(l, "[K] api") || strings.Contains(l, "[J]") {
		t.Errorf("the line must name frontend, its position, and api after K, but nothing after J: %q", l)
	}
	if n := len(strings.Split(m.View(), "\n")); n != m.height {
		t.Errorf("the view has %d lines, want %d", n, m.height)
	}
}

// TestContextLineStandsWhereTheRailIsMissing checks that the line stands
// above the zoomed box at every width, but neither beside the rail nor
// above the table.
func TestContextLineStandsWhereTheRailIsMissing(t *testing.T) {
	m, _ := itemsModel(t)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	if l := mainLines(m)[0]; !strings.HasPrefix(l, "  Repositories") {
		t.Errorf("the table needs no line above it: %q", l)
	}
	keys(m, "c")
	if l := mainLines(m)[0]; !strings.HasPrefix(l, "  Repositories") {
		t.Errorf("beside the rail, no line must name the repository again: %q", l)
	}
	keys(m, "i")
	lines := mainLines(m)
	if !strings.HasPrefix(lines[0], " api ") || !strings.Contains(lines[0], "1 of 3") || !strings.HasPrefix(lines[1], "  File src/app.go") {
		t.Errorf("the zoomed box must stand below a line that names the repository:\n%s\n%s", lines[0], lines[1])
	}
	if n := len(strings.Split(m.View(), "\n")); n != m.height {
		t.Errorf("the zoomed view has %d lines, want %d", n, m.height)
	}
}

// TestContextLineShowsNoControlCharactersOfNames checks that the names of
// the repository and of its neighbors reach the line without their control
// characters.
func TestContextLineShowsNoControlCharactersOfNames(t *testing.T) {
	m := stepModel(t)
	const evil = "\x1b]0;pwned\x07"
	m.repo("/r/api").Name = "a" + evil + "pi"
	m.repo("/r/dotfiles").Name = "dot" + evil + "files"
	keys(m, "c")
	if l := mainLines(m)[0]; !strings.Contains(l, "[J] dot") {
		t.Fatalf("the line must name the next repository: %q", l)
	}
	if v := m.View(); strings.Contains(v, "\x07") || strings.Contains(v, "\x1b]") {
		t.Errorf("the line must not pass control characters on:\n%q", v)
	}
}

// TestBoxScrollsAtOnceAfterItBecameShorter checks that a scroll position
// beyond the end of the box, as after its diff became shorter, does not
// swallow the first key that scrolls up.
func TestBoxScrollsAtOnceAfterItBecameShorter(t *testing.T) {
	m := longDiffModel(t)
	for range 20 {
		keys(m, "pgdown")
	}
	end := m.boxTop
	m.boxTop = 10 * end
	keys(m, "pgup")
	if m.boxTop >= end {
		t.Errorf("PgUp must scroll up from the end of the box at once: top %d, end %d", m.boxTop, end)
	}
	m.zoom, m.boxTop = true, 1<<20
	keys(m, "k")
	if _, rows := m.boxSize(); m.boxTop != len(m.boxLines(m.width-2))-rows-1 {
		t.Errorf("k must scroll the zoomed box up by one line from its end: top %d", m.boxTop)
	}
}

// TestZoomKeepsTheScrollPosition checks that zooming and leaving the zoom
// keep the place that was being read.
func TestZoomKeepsTheScrollPosition(t *testing.T) {
	m := longDiffModel(t)
	keys(m, "pgdown")
	top := m.boxTop
	keys(m, "i")
	if !m.zoom || m.boxTop != top {
		t.Errorf("i must keep the scroll position: zoom %v, top %d, want %d", m.zoom, m.boxTop, top)
	}
	keys(m, "j", "i")
	if m.zoom || m.boxTop != top+1 {
		t.Errorf("leaving the zoom must keep the scroll position: zoom %v, top %d, want %d", m.zoom, m.boxTop, top+1)
	}
}

// TestFocusFitsAShortTerminal checks that the focused panel never renders
// more lines than the terminal has, also where the line of the repository
// leaves the box no room.
func TestFocusFitsAShortTerminal(t *testing.T) {
	for _, width := range []int{110, 140, 160} {
		for height := 3; height <= 12; height++ {
			m, _ := itemsModel(t)
			m.Update(tea.WindowSizeMsg{Width: width, Height: height})
			keys(m, "c")
			want := max(height, 6) // the main area has at least four lines
			if n := len(strings.Split(m.View(), "\n")); n != want {
				t.Errorf("%d×%d: the focused view has %d lines, want %d", width, height, n, want)
			}
			keys(m, "i")
			if n := len(strings.Split(m.View(), "\n")); n != want {
				t.Errorf("%d×%d: the zoomed view has %d lines, want %d", width, height, n, want)
			}
		}
	}
}

// commitDiffModel returns the model of focusModel with the focus on the
// outgoing commit out1, whose details are read and list two files.
func commitDiffModel(t *testing.T) (*Model, *domain.Repository) {
	t.Helper()
	m, r := focusModel(t)
	keys(m, "c")
	if focusedKey(m) != "commit:"+out1.ID {
		t.Fatalf("c must focus the outgoing commit: %q", focusedKey(m))
	}
	m.commits[commitKey{r.StoreID, out1.ID}] = commitEntry{details: domain.CommitDetails{ID: out1.ID, Author: "Ann",
		Message: "outgoing work", Parents: []string{"aaaaaaa"}, Added: 2, Files: []domain.FileChange{{Path: "a.txt", Status: "M", Added: 1},
			{Path: "b.txt", Status: "A", Added: 1}}}}
	return m, r
}

// twoFileDiff is the diff of a commit that changes a.txt and adds b.txt.
var twoFileDiff = []string{
	"diff --git a/a.txt b/a.txt", "index 1111111..2222222 100644", "--- a/a.txt", "+++ b/a.txt",
	"@@ -1 +1,2 @@", " a", "+b",
	"diff --git a/b.txt b/b.txt", "new file mode 100644", "index 0000000..3333333", "--- /dev/null", "+++ b/b.txt",
	"@@ -0,0 +1 @@", "+first of b",
}

// TestFocusedCommitRequestsItsDiff checks that focusing a commit reads its
// diff, one commit at a time, and not again once it is read.
func TestFocusedCommitRequestsItsDiff(t *testing.T) {
	m, _ := commitDiffModel(t)
	p := m.diffRead.pending
	if p == nil || p.key.item != "commit:"+out1.ID {
		t.Fatalf("focusing a commit must read its diff: %+v", p)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "loading diff…") {
		t.Errorf("the box must show that the diff is loading:\n%s", v)
	}
	keys(m, "j")
	q := m.diffRead.pending
	if q == nil || q.key == p.key || q.key.item != "commit:"+in1.ID {
		t.Fatalf("focusing another commit must replace the request: %+v", q)
	}
	setDiff(m, q.key, diffEntry{diff: domain.Diff{Lines: twoFileDiff}})
	m.diffRead.pending = nil
	keys(m, "r")
	m.Update(tickMsg{})
	if m.diffRead.pending != nil {
		t.Errorf("a diff that is read must not be read again: %+v", m.diffRead.pending)
	}
}

// TestCommitBoxShowsTheDiffByFile checks that the box of a commit shows
// its diff below the list of files, a section per file titled with its
// path, with the line numbers of the new file and without the header lines
// of the diff.
func TestCommitBoxShowsTheDiffByFile(t *testing.T) {
	m, _ := commitDiffModel(t)
	setDiff(m, m.diffRead.pending.key, diffEntry{diff: domain.Diff{Lines: twoFileDiff}})
	v := ansi.Strip(m.View())
	changes, a, b := strings.Index(v, "── Changes"), strings.Index(v, "── a.txt ─"), strings.Index(v, "── b.txt ─")
	if changes < 0 || a < changes || b < a {
		t.Fatalf("the files of the diff must follow the list of files, each with its title:\n%s", v)
	}
	for _, want := range []string{"1  a", "2 +b", "1 +first of b"} {
		if !strings.Contains(v, want) {
			t.Errorf("the box lacks %q:\n%s", want, v)
		}
	}
	// The first hunk follows the title of its file without a rule of its
	// own, which would double the title.
	if !regexp.MustCompile(`── a\.txt ─+[^\n]*\n 1  a`).MatchString(v) {
		t.Errorf("the first line of a.txt must follow its title:\n%s", v)
	}
	for _, header := range []string{"diff --git", "index 1111111", "--- a/", "+++ b/", "/dev/null", "new file mode", "@@", "loading diff"} {
		if strings.Contains(v, header) {
			t.Errorf("the box shows %q:\n%s", header, v)
		}
	}
}

// TestCommitDiffTitlesOfFilesWithoutHunks checks that a rename names both
// paths, and that a file without hunks, such as a change of the mode alone,
// an empty new file, or a binary file, still has its title.
func TestCommitDiffTitlesOfFilesWithoutHunks(t *testing.T) {
	m, _ := commitDiffModel(t)
	setDiff(m, m.diffRead.pending.key, diffEntry{diff: domain.Diff{Binary: true, Lines: []string{
		"diff --git a/old name.txt b/new name.txt", "similarity index 100%", "rename from old name.txt", "rename to new name.txt",
		"diff --git a/run.sh b/run.sh", "old mode 100644", "new mode 100755",
		"diff --git a/empty b/empty", "new file mode 100644", "index 0000000..e69de29",
		"diff --git a/image.bin b/image.bin", "index 1111111..2222222 100644", "Binary files a/image.bin and b/image.bin differ",
		"diff --git a/sp ace.txt b/sp ace.txt", "index 1111111..2222222 100644", "--- a/sp ace.txt\t", "+++ b/sp ace.txt\t",
		"@@ -1 +1 @@", "-x", "+y",
	}}})
	v := ansi.Strip(m.View())
	for _, want := range []string{"── old name.txt → new name.txt ─", "── run.sh ─", "mode 100644 → 100755", "── empty ─",
		"── image.bin ─", "binary file; its changes are not shown", "── sp ace.txt ─", "1 +y"} {
		if !strings.Contains(v, want) {
			t.Errorf("the box lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "Binary files") || strings.Contains(v, "rename from") {
		t.Errorf("the box shows header lines of the diff:\n%s", v)
	}
}

// TestCommitDiffShowsNoControlCharacters checks that neither a line nor a
// path of the diff of a commit passes an escape sequence on.
func TestCommitDiffShowsNoControlCharacters(t *testing.T) {
	m, _ := commitDiffModel(t)
	const evil = "\x1b]0;pwned\x07\x1b[2J"
	setDiff(m, m.diffRead.pending.key, diffEntry{diff: domain.Diff{Lines: []string{
		"diff --git a/e" + evil + "vil b/e" + evil + "vil", "--- a/e" + evil + "vil", "+++ b/e" + evil + "vil",
		"@@ -1 +1 @@ ctx" + evil, "+line" + evil + "\tend"}}})
	v := m.View()
	for _, bad := range []string{"\x07", "\x1b]", "\x1b[2J", "\t"} {
		if strings.Contains(v, bad) {
			t.Errorf("the box contains %q", bad)
		}
	}
	if p := ansi.Strip(v); !strings.Contains(p, "vil ─") || !strings.Contains(p, "1 +line") {
		t.Errorf("the box must still show the file and its line:\n%s", p)
	}
}

// TestCommitDiffStates checks what the box of a commit says instead of a
// diff, and that a cut diff points at the commit viewer.
func TestCommitDiffStates(t *testing.T) {
	m, r := commitDiffModel(t)
	k := m.diffRead.pending.key
	for _, c := range []struct {
		entry diffEntry
		want  string
	}{
		{diffEntry{err: errors.New("bad object")}, "diff unavailable: bad object"},
		{diffEntry{diff: domain.Diff{Unread: "diff not read in a partial clone; needs Git 2.44"}}, "diff not read in a partial clone"},
		{diffEntry{diff: domain.Diff{}}, "no changes"},
		{diffEntry{diff: domain.Diff{Lines: twoFileDiff, Truncated: true}}, "cut at 2000 lines or 1 MiB; Enter shows all of it"},
	} {
		setDiff(m, k, c.entry)
		if v := ansi.Strip(m.View()); !strings.Contains(v, c.want) || strings.Contains(v, "loading diff") {
			t.Errorf("the box lacks %q:\n%s", c.want, v)
		}
	}
	e := m.commits[commitKey{r.StoreID, out1.ID}]
	e.details.Parents = []string{"aaaaaaa", "bbbbbbb"}
	m.commits[commitKey{r.StoreID, out1.ID}] = e
	setDiff(m, k, diffEntry{diff: domain.Diff{}})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "no changes against the first parent") {
		t.Errorf("a merge without changes must name the first parent:\n%s", v)
	}
}

// TestCommitBoxNamesUnreadChangesOnce checks that a commit whose changes
// the details could not read names the reason once and shows no diff.
func TestCommitBoxNamesUnreadChangesOnce(t *testing.T) {
	m, r := commitDiffModel(t)
	m.commits[commitKey{r.StoreID, out1.ID}] = commitEntry{details: domain.CommitDetails{ID: out1.ID, Author: "Ann",
		Message: "outgoing work", Unread: "changes unavailable: objects missing from the partial clone"}}
	setDiff(m, m.diffRead.pending.key, diffEntry{diff: domain.Diff{Unread: "diff unavailable: objects missing from the partial clone"}})
	v := ansi.Strip(m.View())
	if strings.Count(v, "objects missing from the partial clone") != 1 || strings.Contains(v, "loading diff") {
		t.Errorf("the reason must stand once, without a diff:\n%s", v)
	}
}

// TestCutCommitDiffDoesNotJudgeItsLastFile checks that a file whose lines
// were cut off is not said to have no changed lines.
func TestCutCommitDiffDoesNotJudgeItsLastFile(t *testing.T) {
	m, _ := commitDiffModel(t)
	lines := append(slices.Clone(twoFileDiff), "diff --git a/c.txt b/c.txt", "index 1111111..2222222 100644", "--- a/c.txt", "+++ b/c.txt")
	setDiff(m, m.diffRead.pending.key, diffEntry{diff: domain.Diff{Lines: lines, Truncated: true}})
	if v := ansi.Strip(m.View()); strings.Contains(v, "no lines changed") || !strings.Contains(v, "── c.txt ─") || !strings.Contains(v, "diff cut at") {
		t.Errorf("the last file of a cut diff must keep its title without a verdict:\n%s", v)
	}
}

// TestCommitDiffTitleOfAQuotedPathWithoutHunks checks the title of a file
// whose path Git quotes and whose diff names it in the first line alone.
func TestCommitDiffTitleOfAQuotedPathWithoutHunks(t *testing.T) {
	m, _ := commitDiffModel(t)
	setDiff(m, m.diffRead.pending.key, diffEntry{diff: domain.Diff{Lines: []string{
		`diff --git "a/we\tird" "b/we\tird"`, "old mode 100644", "new mode 100755"}}})
	if v := ansi.Strip(m.View()); !strings.Contains(v, `── we\tird ─`) {
		t.Errorf("the title must name the path without quotes and prefixes:\n%s", v)
	}
}

// TestLongRenameTitleKeepsBothPaths checks that a rename too long for the
// title shortens both paths instead of dropping the old one.
func TestLongRenameTitleKeepsBothPaths(t *testing.T) {
	m, _ := commitDiffModel(t)
	dir := strings.Repeat("dir/", 30)
	old, renamed := dir+"old_name.go", dir+"new_name.go"
	setDiff(m, m.diffRead.pending.key, diffEntry{diff: domain.Diff{Lines: []string{
		"diff --git a/" + old + " b/" + renamed, "similarity index 100%", "rename from " + old, "rename to " + renamed}}})
	if v := ansi.Strip(m.View()); !regexp.MustCompile(`── \S*old_name\.go → \S*new_name\.go ─`).MatchString(v) {
		t.Errorf("the title must keep both names of the rename:\n%s", v)
	}
}

// TestDeletedFileOfACommitDiffKeepsTheGutter checks that the lines of a
// deleted file, which have no numbers, start in the column of the lines of
// the other files.
func TestDeletedFileOfACommitDiffKeepsTheGutter(t *testing.T) {
	m, _ := commitDiffModel(t)
	setDiff(m, m.diffRead.pending.key, diffEntry{diff: domain.Diff{Lines: append(slices.Clone(twoFileDiff),
		"diff --git a/gone.txt b/gone.txt", "deleted file mode 100644", "index 1111111..0000000", "--- a/gone.txt", "+++ /dev/null",
		"@@ -1 +0,0 @@", "-bye")}})
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "\n   -bye") || !strings.Contains(v, "\n 2 +b") {
		t.Errorf("the removed line must start in the column of the numbered lines:\n%s", v)
	}
}

// TestUnreadCommitRequestsNoDiff checks that no diff is read for a commit
// whose changes the details could not read, since the box would not show
// it.
func TestUnreadCommitRequestsNoDiff(t *testing.T) {
	m, r := focusModel(t)
	m.commits[commitKey{r.StoreID, out1.ID}] = commitEntry{details: domain.CommitDetails{ID: out1.ID, Author: "Ann",
		Message: "outgoing work", Unread: "changes not read in a partial clone; needs Git 2.44"}}
	keys(m, "c")
	if focusedKey(m) != "commit:"+out1.ID || m.diffRead.pending != nil {
		t.Errorf("an unread commit must not read its diff: focus %q, request %+v", focusedKey(m), m.diffRead.pending)
	}
	m.commits[commitKey{r.StoreID, in1.ID}] = commitEntry{err: errors.New("bad object")}
	keys(m, "j")
	if focusedKey(m) != "commit:"+in1.ID || m.diffRead.pending != nil {
		t.Errorf("a commit whose details failed must not read its diff: focus %q, request %+v", focusedKey(m), m.diffRead.pending)
	}
}

// TestCommitDiffsOfOneRepositoryAreKept checks that reading the diff of a
// commit forgets the commit diffs of other repositories, so that stepping
// through many repositories does not keep all their diffs.
func TestCommitDiffsOfOneRepositoryAreKept(t *testing.T) {
	m, r := commitDiffModel(t)
	first, second := commitDiffKey(r, out1.ID), commitDiffKey(r, in1.ID)
	other := diffKey{repo: "/r/frontend", item: "commit:" + old1.ID}
	file := diffKey{repo: "/r/frontend", item: "change:f.go"}
	for _, k := range []diffKey{other, file, first, second} {
		setDiff(m, k, diffEntry{diff: domain.Diff{Lines: twoFileDiff}})
	}
	for k, want := range map[diffKey]bool{first: true, second: true, file: true, other: false} {
		if _, ok := m.diffs[k]; ok != want {
			t.Errorf("diff %+v kept: %v, want %v", k, ok, want)
		}
	}
}

// markedWords returns the parts of the lines of a diff that wordChanges
// marks, per line index, joined by "|"; a line without marks has no entry.
func markedWords(lines []string) map[int]string {
	out := map[int]string{}
	for i, mask := range wordChanges(lines) {
		body := []rune(strings.TrimSuffix(lines[i][1:], "\r"))
		var parts []string
		for j := 0; j < len(body); j++ {
			if !mask[j] {
				continue
			}
			k := j
			for k < len(body) && mask[k] {
				k++
			}
			parts = append(parts, string(body[j:k]))
			j = k
		}
		out[i] = strings.Join(parts, "|")
	}
	return out
}

// TestWordChangesMarkTheChangedWords checks which words of a removed and an
// added line are marked: those that differ, also in several places of a
// line.
func TestWordChangesMarkTheChangedWords(t *testing.T) {
	got := markedWords([]string{"@@ -1,2 +1,2 @@", "-foo bar baz", "-call(a, b, c)", "+foo qux baz", "+call(x, b, y)"})
	want := map[int]string{1: "bar", 3: "qux", 2: "a|c", 4: "x|y"}
	if !maps.Equal(got, want) {
		t.Errorf("marks = %v, want %v", got, want)
	}
}

// TestWordChangesLeaveUnrelatedLinesAlone checks that lines with less than
// half of their words in common are not compared, since nearly all of them
// would be marked.
func TestWordChangesLeaveUnrelatedLinesAlone(t *testing.T) {
	if got := markedWords([]string{"@@ -1 +1 @@", "-alpha beta gamma delta", "+one two three delta"}); len(got) != 0 {
		t.Errorf("unrelated lines are marked: %v", got)
	}
}

// TestWordChangesPairLinesInOrder checks that removed lines are paired
// with the added lines that follow them, one by one, and that a line
// without a partner has no marks.
func TestWordChangesPairLinesInOrder(t *testing.T) {
	got := markedWords([]string{"@@ -1,2 +1,3 @@", "-a = 1", "-b = 2", "+a = 10", "+b = 20", "+b = 30", " ctx", "+c = 3", " ctx", "-d = 4"})
	want := map[int]string{1: "1", 3: "10", 2: "2", 4: "20"}
	if !maps.Equal(got, want) {
		t.Errorf("marks = %v, want %v", got, want)
	}
}

// TestWordChangesStayWithinAHunk checks that lines are not paired across a
// hunk header or the header of a file, whose lines also start with - and +.
func TestWordChangesStayWithinAHunk(t *testing.T) {
	got := markedWords([]string{"diff --git a/x b/x", "--- a/x", "+++ b/x", "@@ -1 +0,0 @@", "-keep this line", "@@ -9,0 +8 @@", "+keep that line",
		"diff --git a/y b/y", "--- a/y", "+++ b/y", "@@ -1 +1 @@", "-y one", "+y two"})
	want := map[int]string{11: "one", 12: "two"}
	if !maps.Equal(got, want) {
		t.Errorf("marks = %v, want %v", got, want)
	}
}

// TestWordChangesIgnoreALineEndAlone checks that a line whose line end
// alone changed, which ␍ marks, has no marked words.
func TestWordChangesIgnoreALineEndAlone(t *testing.T) {
	if got := markedWords([]string{"@@ -1 +1 @@", "-same text\r", "+same text"}); len(got) != 0 {
		t.Errorf("a changed line end marks words: %v", got)
	}
}

// TestWordChangesSkipVeryLongLines checks that a line of more than
// maxWordTokens tokens, such as of a minified file, is not compared.
func TestWordChangesSkipVeryLongLines(t *testing.T) {
	long := strings.Repeat("w ", maxWordTokens)
	if got := markedWords([]string{"@@ -1 +1 @@", "-" + long + "a", "+" + long + "b"}); len(got) != 0 {
		t.Errorf("a very long line is compared: %d lines marked", len(got))
	}
	short := strings.Repeat("w ", 10)
	if got := markedWords([]string{"@@ -1 +1 @@", "-" + short + "a", "+" + short + "b"}); len(got) != 2 {
		t.Errorf("a short line must be compared: %v", got)
	}
}

// sgrRuns splits a rendered line into its runs of text with the parameters
// of the sequence that styles them.
func sgrRuns(rendered string) (runs []struct{ params, text string }) {
	for _, g := range regexp.MustCompile(`\x1b\[([0-9;]*)m([^\x1b]*)`).FindAllStringSubmatch(rendered, -1) {
		if g[2] != "" {
			runs = append(runs, struct{ params, text string }{g[1], g[2]})
		}
	}
	return runs
}

// wordDiffLines renders the diff of the first change of the model of
// itemsModel, two lines that differ in one word, 30 cells wide.
func wordDiffLines(t *testing.T, m *Model, r *domain.Repository, lines ...string) []string {
	t.Helper()
	c := r.Changes.Value.Entries[0]
	setDiff(m, diffKeyOf(r, c), diffEntry{diff: domain.Diff{Lines: append([]string{"@@ -1 +1 @@"}, lines...)}})
	return m.diffLines(r, c, 30)[1:]
}

// TestChangedWordsStandOutOnTheTint checks that a changed word of a tinted
// line stands on a background of its own, and the rest on the tint of the
// line, across the width of the box.
func TestChangedWordsStandOutOnTheTint(t *testing.T) {
	withColors(t)
	m, r := itemsModel(t)
	for i, l := range wordDiffLines(t, m, r, "-foo bar baz", "+foo qux baz") {
		word := []string{"bar", "qux"}[i]
		runs := sgrRuns(l)
		if len(runs) < 4 || runs[1].text != "foo " || runs[2].text != word || !strings.HasPrefix(runs[3].text, " baz") {
			t.Fatalf("line %d: runs %q, want the number, %q, %q, and the rest", i, runs, "foo ", word)
		}
		if runs[2].params == runs[1].params || runs[1].params != runs[3].params || !strings.Contains(runs[2].params, "48;") {
			t.Errorf("line %d: the changed word must have a background of its own: %q", i, runs)
		}
		if ansi.StringWidth(l) != 30 {
			t.Errorf("line %d: width %d, want the box width 30", i, ansi.StringWidth(l))
		}
	}
}

// TestChangedWordMarksAWholeCluster checks that a mark that covers a part of
// a character of several code points marks all of it: a change of the
// style within it would split what the terminal draws as one character,
// and the panel would measure the parts.
func TestChangedWordMarksAWholeCluster(t *testing.T) {
	style := lipgloss.NewStyle()
	// The second person of the family, the fourth code point of the line.
	mask := []bool{false, false, false, true, false, false, false}
	var got []string
	for _, s := range markedSegs("a"+family+"b", mask, 0, style, style.Bold(true), 80, false) {
		got = append(got, s.text)
	}
	if want := []string{"a", family, "b"}; !slices.Equal(got, want) {
		t.Errorf("segments %q, want %q", got, want)
	}
}

// TestChangedWordsAreReversedWithoutATint checks that a theme without
// tints shows a changed word in reverse video beside the markers, and that
// nothing marks it without colors, where + and - carry the change alone.
func TestChangedWordsAreReversedWithoutATint(t *testing.T) {
	m, r := itemsModel(t)
	plain := wordDiffLines(t, m, r, "-foo bar baz", "+foo qux baz")
	if strings.Contains(plain[1], "\x1b") || !strings.Contains(plain[1], "+foo qux baz") {
		t.Errorf("without colors, the line must be plain text: %q", plain[1])
	}
	withColors(t)
	m.theme = newTheme(config.ThemePresets["ansi"])
	lines := wordDiffLines(t, m, r, "-foo bar baz", "+foo qux baz")
	if got := strings.TrimRight(ansi.Strip(lines[1]), " "); got != "1 +foo qux baz" {
		t.Errorf("the markers must stay without a tint: %q", got)
	}
	reversed := ""
	for _, run := range sgrRuns(lines[1]) {
		if slices.Contains(strings.Split(run.params, ";"), "7") {
			reversed += run.text
		}
	}
	if reversed != "qux" {
		t.Errorf("reversed %q, want the changed word alone: %q", reversed, lines[1])
	}
}

// TestChangedWordsKeepTheirPlaceAndTheWidth checks that the mark follows
// its word through the expansion of tabs, that a long line is still cut at
// the edge, and that no escape sequence of the content passes.
func TestChangedWordsKeepTheirPlaceAndTheWidth(t *testing.T) {
	withColors(t)
	m, r := itemsModel(t)
	const evil = "\x1b]0;pwned\x07"
	lines := wordDiffLines(t, m, r, "-\tfoo\tbar "+evil+strings.Repeat("x", 40), "+\tfoo\tqux "+evil+strings.Repeat("x", 40))
	l := lines[1]
	if strings.Contains(l, "\x07") || strings.Contains(l, "\x1b]") || strings.Contains(l, "\t") {
		t.Errorf("the line passes control characters on: %q", l)
	}
	if got := ansi.Strip(l); !strings.HasPrefix(got, "1     foo qux ") || !strings.HasSuffix(got, "…") || ansi.StringWidth(l) != 30 {
		t.Errorf("the line must expand its tabs and end at the edge: %q, width %d", got, ansi.StringWidth(l))
	}
	runs := sgrRuns(l)
	if i := slices.IndexFunc(runs, func(r struct{ params, text string }) bool { return r.text == "qux" }); i < 1 || runs[i].params == runs[i-1].params {
		t.Errorf("the changed word must keep its mark behind the tabs: %q", runs)
	}
}

// TestWordChangesDoNotCountPunctuation checks that lines that share only
// brackets and commas, as unrelated lines of code do, are not compared.
func TestWordChangesDoNotCountPunctuation(t *testing.T) {
	if got := markedWords([]string{"@@ -1 +1 @@", "-foo(a, b);", "+bar(c, d);"}); len(got) != 0 {
		t.Errorf("lines without a common word are marked: %v", got)
	}
	// Lines without words are still compared; the removed line has
	// nothing that the added one lacks.
	if got, want := markedWords([]string{"@@ -1 +1 @@", "-})", "+});"}), map[int]string{1: "", 2: ";"}; !maps.Equal(got, want) {
		t.Errorf("marks = %v, want %v", got, want)
	}
}

// TestWordChangesPairAcrossTheNoteOfAMissingNewline checks that the note
// that Git writes after the last line of a file without a newline does not
// part a removed line from the added line that replaces it.
func TestWordChangesPairAcrossTheNoteOfAMissingNewline(t *testing.T) {
	got := markedWords([]string{"@@ -1 +1 @@", "-foo bar baz", `\ No newline at end of file`, "+foo qux baz", `\ No newline at end of file`})
	if want := map[int]string{1: "bar", 3: "qux"}; !maps.Equal(got, want) {
		t.Errorf("marks = %v, want %v", got, want)
	}
}

// TestLineEndChangesPairAcrossTheNoteOfAMissingNewline checks that a change
// of the line end alone is marked when the old version ends without a
// newline, so that the note stands between the two lines (ADR 0105).
func TestLineEndChangesPairAcrossTheNoteOfAMissingNewline(t *testing.T) {
	got := lineEndChanges([]string{"@@ -1 +1 @@", "-foo\r", `\ No newline at end of file`, "+foo"})
	if want := map[int]bool{1: true, 3: true}; !maps.Equal(got, want) {
		t.Errorf("marks = %v, want %v", got, want)
	}
}

// TestWordChangesKeepCombiningMarksWithTheirWord checks that a word with
// a combining mark is one token, so that no style changes between a letter
// and its accent.
func TestWordChangesKeepCombiningMarksWithTheirWord(t *testing.T) {
	got := markedWords([]string{"@@ -1 +1 @@", "-café x y", "+cafè x y"})
	if want := map[int]string{1: "café", 2: "cafè"}; !maps.Equal(got, want) {
		t.Errorf("marks = %v, want %v", got, want)
	}
}

// TestWordChangesBoundTheirWork checks that lines whose differing parts
// are long, as in rewritten rows of generated data, are not compared: the
// table of the comparison has the product of their tokens as cells.
func TestWordChangesBoundTheirWork(t *testing.T) {
	row := func(prefix string, n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "%s%d,", prefix, i)
		}
		return b.String()
	}
	// 400 tokens a line, not above maxWordTokens, and half of the words in
	// common, so that only the size of the differing parts, 200 tokens
	// each, rules the comparison out.
	a, b := row("a", 100)+row("k", 99)+"same ", row("b", 100)+row("k", 99)+"same "
	if n := len(wordTokens(a)); n != maxWordTokens {
		t.Fatalf("the line has %d tokens, want %d", n, maxWordTokens)
	}
	if got := markedWords([]string{"@@ -1 +1 @@", "-" + a, "+" + b}); len(got) != 0 {
		t.Errorf("lines with long differing parts are compared: %d lines marked", len(got))
	}
	// Short differing parts in lines as long are compared.
	a, b = row("k", 199)+"old ", row("k", 199)+"new "
	if got, want := markedWords([]string{"@@ -1 +1 @@", "-" + a, "+" + b}), map[int]string{1: "old", 2: "new"}; !maps.Equal(got, want) {
		t.Errorf("marks = %v, want %v", got, want)
	}
}

// TestWordChangesJoinNeighboringWords checks that the blanks between
// changed words are marked with them, so that a changed phrase is one mark
// instead of a row of single words.
func TestWordChangesJoinNeighboringWords(t *testing.T) {
	got := markedWords([]string{"@@ -1 +1 @@", "-keep one two keep keep keep", "+keep three four five keep keep keep"})
	if want := map[int]string{1: "one two", 2: "three four five"}; !maps.Equal(got, want) {
		t.Errorf("marks = %v, want %v", got, want)
	}
}

// TestRendererLineKeepsColors checks that the color sequences of a renderer
// pass, with 256 colors, true colors, and attributes, and its text.
func TestRendererLineKeepsColors(t *testing.T) {
	in := "\x1b[38;5;81mfoo\x1b[48;2;1;2;3mbar\x1b[1;4mbaz\x1b[38:2::9:8:7mqux"
	if got, want := sanitizeRendererLine(in, 80, "", ""), in+"\x1b[0m"; got != want {
		t.Errorf("line %q, want %q", got, want)
	}
	if got := sanitizeRendererLine("plain text", 80, "", ""); got != "plain text" {
		t.Errorf("a line without sequences must stay as it is: %q", got)
	}
}

// TestRendererLineDropsEverythingButColors checks that no other sequence
// and no control character of a renderer reaches the terminal: hyperlinks,
// cursor movement, private modes, character sets, device control strings,
// C1 controls, and a sequence that the end of the line cuts off.
func TestRendererLineDropsEverythingButColors(t *testing.T) {
	in := "\x1b]8;;http://example.com\x1b\\link\x1b]8;;\x07 \x1b[2J\x1b[10;10Ha\x1b[?25lb\x1b[>4;2mc\x1b(Bd\x1bPq#0\x1b\\e\x07f\u009b31mg\x1b[31mh\x1b[38;5"
	got := sanitizeRendererLine(in, 80, "", "")
	if strings.ContainsAny(ansi.Strip(got), "\x1b\x07\u009b") {
		t.Errorf("the line passes control characters on: %q", got)
	}
	for _, seq := range regexp.MustCompile(`\x1b[^m]{0,12}`).FindAllString(got, -1) {
		if !regexp.MustCompile(`^\x1b\[[0-9;:]*$`).MatchString(seq) {
			t.Errorf("the line passes the sequence %q on: %q", seq, got)
		}
	}
	plain := ansi.Strip(got)
	for _, want := range []string{"link ", "ab", "cd", "gh"} {
		if !strings.Contains(plain, want) {
			t.Errorf("the line lacks the text %q: %q", want, plain)
		}
	}
	if strings.Contains(plain, "http") || strings.Contains(plain, "q#0") {
		t.Errorf("the line shows the content of a dropped sequence: %q", plain)
	}
}

// TestRendererLineKeepsThePanelBehindIt checks that a reset stands alone, so
// that the panel can put its surface behind what follows, and that the
// default background and foreground become the colors of the panel.
func TestRendererLineKeepsThePanelBehindIt(t *testing.T) {
	if got, want := sanitizeRendererLine("\x1b[0;31mred\x1b[mplain\x1b[1;0;4mx", 80, "", ""),
		"\x1b[0m\x1b[31mred\x1b[0mplain\x1b[1m\x1b[0m\x1b[4mx\x1b[0m"; got != want {
		t.Errorf("line %q, want %q", got, want)
	}
	if got, want := sanitizeRendererLine("\x1b[49;39;1mx", 80, "48;5;235", "38;5;250"), "\x1b[48;5;235;38;5;250;1mx\x1b[0m"; got != want {
		t.Errorf("line %q, want %q", got, want)
	}
	if got, want := sanitizeRendererLine("\x1b[49mx", 80, "", ""), "\x1b[49mx\x1b[0m"; got != want {
		t.Errorf("without a panel color, the default stays: %q, want %q", got, want)
	}
}

// TestRendererLineFillsToTheEdge checks that "erase to the end of the line",
// with which a renderer gives a line its background up to the edge, becomes
// blanks, and that the other erase sequences are dropped.
func TestRendererLineFillsToTheEdge(t *testing.T) {
	for _, erase := range []string{"\x1b[K", "\x1b[0K"} {
		if got, want := sanitizeRendererLine("\x1b[42mab"+erase, 6, "", ""), "\x1b[42mab    \x1b[0m"; got != want {
			t.Errorf("%q: line %q, want %q", erase, got, want)
		}
	}
	if got, want := sanitizeRendererLine("\x1b[42mab\x1b[1K\x1b[2K", 6, "", ""), "\x1b[42mab\x1b[0m"; got != want {
		t.Errorf("line %q, want %q", got, want)
	}
}

// TestRendererLineExpandsTabsAndEndsAtTheEdge checks that tabs become blanks
// up to the next stop, and that the line is cut at the width, before a
// wide character that does not fit.
func TestRendererLineExpandsTabsAndEndsAtTheEdge(t *testing.T) {
	if got := sanitizeRendererLine("a\tb\x1b[31m\tc", 80, "", ""); ansi.Strip(got) != "a   b   c" {
		t.Errorf("tabs must reach the stops of four cells: %q", ansi.Strip(got))
	}
	for in, want := range map[string]string{"abcdefgh": "abcde", "日本語x": "日本", "ab\x1b[31mcdefgh": "abcde"} {
		got := sanitizeRendererLine(in, 5, "", "")
		if p := ansi.Strip(got); p != want || ansi.StringWidth(got) > 5 {
			t.Errorf("%q: line %q, want %q in at most 5 cells", in, p, want)
		}
	}
}

// TestTabStopsCountCells checks that a tab reaches the next stop of four
// cells, not of four code points, and that the context of a hunk, a line
// of a diff, and a line of a diff renderer agree on it.
func TestTabStopsCountCells(t *testing.T) {
	style := lipgloss.NewStyle()
	for in, want := range map[string]string{"a\tb": "a   b", "世\tb": "世  b", "e\u0301\tb": "e\u0301   b", warningSign + "\tb": warningSign + "  b"} {
		for name, got := range map[string]string{
			"expandTabs":           expandTabs(in),
			"markedSegs":           plain(markedSegs(in, nil, 0, style, style, 80, false)),
			"sanitizeRendererLine": sanitizeRendererLine(in, 80, "", ""),
		} {
			if got != want {
				t.Errorf("%s(%q) = %q, want %q", name, in, got, want)
			}
		}
	}
}

// TestRendererLineMeasuresClusters checks that a line of a diff renderer
// with a character of several code points is filled up to the edge, where
// the renderer erases to the end of the line.
func TestRendererLineMeasuresClusters(t *testing.T) {
	for _, cluster := range []string{warningSign, tonedHand, family} {
		got := sanitizeRendererLine("\x1b[42mx "+cluster+" y\x1b[K", 30, "", "")
		if w := ansi.StringWidth(got); w != 30 || !strings.HasPrefix(ansi.Strip(got), "x "+cluster+" y ") {
			t.Errorf("line %q in %d cells, want 30", ansi.Strip(got), w)
		}
	}
}

// diffRendererModel returns the model of itemsModel with colors and a diff
// renderer configured, the focus on the changed file src/app.go, and its
// diff read: one hunk that adds "plain b".
func diffRendererModel(t *testing.T) (*Model, *domain.Repository) {
	t.Helper()
	withColors(t)
	m, r := itemsModel(t)
	m.app.DiffRenderer = launcher.NewDiffRenderer(config.DiffRenderer{Command: []string{"sh"}})
	if m.app.DiffRenderer.Err != nil {
		t.Fatal(m.app.DiffRenderer.Err)
	}
	keys(m, "c")
	setDiff(m, m.diffRead.pending.key, diffEntry{diff: domain.Diff{Lines: []string{"@@ -1 +1,2 @@", " a", "+plain b"}}})
	m.diffRead.pending = nil
	m.Update(tickMsg{})
	return m, r
}

// rendered stores lines as the output of the pending renderer request.
func rendered(t *testing.T, m *Model, lines ...string) {
	t.Helper()
	p := m.rendererRead.pending
	if p == nil {
		t.Fatal("no renderer request is pending")
	}
	m.forget(p.batch)
	m.rendererRead.pending = nil
	m.storeRendered(rendererOutput{key: p.key.out, lines: lines})
}

// TestDiffRendererIsRequestedForTheBox checks that a configured renderer is
// requested once the diff of a file or a commit is read, for the content
// width of the box, and that it is told whether the diff is that of one
// file.
func TestDiffRendererIsRequestedForTheBox(t *testing.T) {
	m, r := diffRendererModel(t)
	p := m.rendererRead.pending
	w, _ := m.boxSize()
	if p == nil || p.key.out.width != w-2 || !p.key.file || p.key.out.diff.item != "change:src/app.go" {
		t.Fatalf("the renderer must be requested for the file and the width %d of the box: %+v", w-2, p)
	}
	keys(m, "]")
	if m.rendererRead.pending != nil {
		t.Fatalf("a commit whose diff is not read yet must not request the renderer: %+v", m.rendererRead.pending)
	}
	m.commits[commitKey{r.StoreID, out1.ID}] = commitEntry{details: domain.CommitDetails{ID: out1.ID, Author: "Ann", Message: "outgoing work",
		Parents: []string{"aaaaaaa"}, Files: []domain.FileChange{{Path: "a.txt", Status: "M", Added: 1}}}}
	setDiff(m, m.diffRead.pending.key, diffEntry{diff: domain.Diff{Lines: twoFileDiff}})
	m.diffRead.pending = nil
	m.Update(tickMsg{})
	if p := m.rendererRead.pending; p == nil || p.key.file || p.key.out.diff.item != "commit:"+out1.ID {
		t.Errorf("the renderer must be requested for the diff of the commit, not as one file: %+v", p)
	}
}

// TestBoxShowsTheOutputOfTheDiffRenderer checks that the box waits for the
// renderer and then shows its lines in place of the diff that headquarters
// draws, without the sequences that are no colors.
func TestBoxShowsTheOutputOfTheDiffRenderer(t *testing.T) {
	m, _ := diffRendererModel(t)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "loading diff…") || strings.Contains(v, "plain b") {
		t.Errorf("the box must wait for the renderer:\n%s", v)
	}
	rendered(t, m, "\x1b[32mRENDERED one\x1b[0m", "\x1b]0;pwned\x07RENDERED two")
	v := m.View()
	if p := ansi.Strip(v); !strings.Contains(p, "RENDERED one") || !strings.Contains(p, "RENDERED two") || strings.Contains(p, "plain b") ||
		strings.Contains(p, "loading diff") {
		t.Errorf("the box must show the lines of the renderer alone:\n%s", p)
	}
	if strings.Contains(v, "\x07") || strings.Contains(v, "\x1b]") {
		t.Errorf("the box passes a sequence of the renderer on that is no color")
	}
	m.Update(tickMsg{})
	if m.rendererRead.pending != nil {
		t.Errorf("output that is there must not be requested again: %+v", m.rendererRead.pending)
	}
}

// TestDiffRendererFollowsTheWidth checks that another width of the box, as
// in the zoom, requests the renderer again and shows the output of the old
// width until then.
func TestDiffRendererFollowsTheWidth(t *testing.T) {
	m, _ := diffRendererModel(t)
	narrow := m.rendererRead.pending.key.out.width
	rendered(t, m, "RENDERED narrow")
	keys(m, "i")
	p := m.rendererRead.pending
	if p == nil || p.key.out.width <= narrow {
		t.Fatalf("the zoom must request the renderer for its width: %+v, was %d", p, narrow)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "RENDERED narrow") || strings.Contains(v, "loading diff") {
		t.Errorf("the output of the old width must stay until the new one is there:\n%s", v)
	}
	rendered(t, m, "RENDERED wide")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "RENDERED wide") || strings.Contains(v, "RENDERED narrow") {
		t.Errorf("the box must show the output of the new width:\n%s", v)
	}
}

// TestAnotherItemEndsTheRendererRequest checks that the request of an item
// ends when the focus moves on.
func TestAnotherItemEndsTheRendererRequest(t *testing.T) {
	m, _ := diffRendererModel(t)
	first := m.rendererRead.pending.key
	keys(m, "j")
	if p := m.rendererRead.pending; p != nil && p.key == first {
		t.Errorf("the request of the file must end with its focus: %+v", p)
	}
}

// TestFailedDiffRendererFallsBack checks that headquarters draws the diff
// itself, below a line with the reason, when the renderer fails or its
// program cannot start.
func TestFailedDiffRendererFallsBack(t *testing.T) {
	m, _ := diffRendererModel(t)
	p := m.rendererRead.pending
	m.forget(p.batch)
	m.rendererRead.pending = nil
	m.storeRendered(rendererOutput{key: p.key.out, err: errors.New("delta: bad option\nmore")})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "diff renderer failed: delta: bad option") || strings.Contains(v, "more\n") || !strings.Contains(v, "plain b") {
		t.Errorf("a failed renderer must name the reason above the plain diff:\n%s", v)
	}
	m.Update(tickMsg{})
	if m.rendererRead.pending != nil {
		t.Errorf("a failed renderer must not be requested again for the same diff: %+v", m.rendererRead.pending)
	}

	m, _ = diffRendererModel(t)
	m.forget(m.rendererRead.pending.batch)
	m.rendererRead.pending = nil
	m.app.DiffRenderer = launcher.NewDiffRenderer(config.DiffRenderer{Command: []string{filepath.Join(t.TempDir(), "nope")}})
	m.Update(tickMsg{})
	if v := ansi.Strip(m.View()); m.rendererRead.pending != nil || !strings.Contains(v, "cannot start the diff renderer") || !strings.Contains(v, "plain b") {
		t.Errorf("a renderer that cannot start must name the reason above the plain diff: request %+v\n%s", m.rendererRead.pending, v)
	}
}

// TestDiffRendererIsNotRunWithoutColorsOrLines checks that the renderer is not
// started without colors, where nothing of its output but text would
// pass, and for a diff without lines to draw.
func TestDiffRendererIsNotRunWithoutColorsOrLines(t *testing.T) {
	m, _ := itemsModel(t)
	m.app.DiffRenderer = launcher.NewDiffRenderer(config.DiffRenderer{Command: []string{"sh"}})
	keys(m, "c")
	setDiff(m, m.diffRead.pending.key, diffEntry{diff: domain.Diff{Lines: []string{"@@ -1 +1,2 @@", " a", "+plain b"}}})
	m.diffRead.pending = nil
	m.Update(tickMsg{})
	if v := ansi.Strip(m.View()); m.rendererRead.pending != nil || !strings.Contains(v, "plain b") {
		t.Errorf("without colors, headquarters must draw the diff: request %+v\n%s", m.rendererRead.pending, v)
	}
	for name, d := range map[string]domain.Diff{"binary": {Binary: true, Lines: []string{"Binary files a/x and b/x differ"}}, "empty": {},
		"unread": {Unread: "untracked directory; the Git client lists its files"}} {
		m, r := diffRendererModel(t)
		m.forget(m.rendererRead.pending.batch)
		m.rendererRead.pending = nil
		setDiff(m, diffKeyOf(r, r.Changes.Value.Entries[0]), diffEntry{diff: d})
		m.Update(tickMsg{})
		if m.rendererRead.pending != nil {
			t.Errorf("%s: the renderer must not run for a diff without lines to draw: %+v", name, m.rendererRead.pending)
		}
		if v := ansi.Strip(m.View()); strings.Contains(v, "loading diff") {
			t.Errorf("%s: the box must not wait for a renderer:\n%s", name, v)
		}
	}
}

// TestCommitViewerGetsTheDiffRenderer checks that Enter on a commit asks
// for the renderer with the width of the terminal, not of the box, and
// without colors not at all.
func TestCommitViewerGetsTheDiffRenderer(t *testing.T) {
	m, _ := diffRendererModel(t)
	m.dark = true
	if got, want := m.fullscreenRun(), (launcher.DiffRendererRun{Width: m.width, Dark: true, Fullscreen: true}); got == nil || *got != want {
		t.Errorf("run = %+v, want %+v", got, want)
	}
	m.theme.noColor = true
	if got := m.fullscreenRun(); got != nil {
		t.Errorf("without colors, the renderer must not draw: %+v", got)
	}
}

// TestCutsAreNamedBelowTheOutputOfTheDiffRenderer checks that a diff that
// was cut, and output of the renderer that was cut, are named below it.
func TestCutsAreNamedBelowTheOutputOfTheDiffRenderer(t *testing.T) {
	m, r := diffRendererModel(t)
	m.forget(m.rendererRead.pending.batch)
	m.rendererRead.pending = nil
	setDiff(m, diffKeyOf(r, r.Changes.Value.Entries[0]), diffEntry{diff: domain.Diff{Lines: []string{"@@ -1 +1 @@", "+plain b"}, Truncated: true}})
	m.Update(tickMsg{})
	p := m.rendererRead.pending
	m.forget(p.batch)
	m.rendererRead.pending = nil
	m.storeRendered(rendererOutput{key: p.key.out, lines: []string{"RENDERED"}, cut: true})
	v := ansi.Strip(m.View())
	for _, want := range []string{"RENDERED", "diff cut at 2000 lines or 1 MiB", "output of the diff renderer cut at 8 MiB"} {
		if !strings.Contains(v, want) {
			t.Errorf("the box lacks %q:\n%s", want, v)
		}
	}
}

// TestRendererLineDropsCarriageReturns checks that the carriage return of a
// line with Windows line ends is not shown, also where the renderer closes
// its colors after it.
func TestRendererLineDropsCarriageReturns(t *testing.T) {
	if got := ansi.Strip(sanitizeRendererLine("\x1b[32m+foo\r\x1b[0m", 80, "", "")); got != "+foo" {
		t.Errorf("line %q, want +foo", got)
	}
}

// TestRendererLineKnowsEveryResetAndTheEndOfAString checks that a reset
// written with several zeros stands alone as the reset that the panel
// looks for, and that a string sequence without its end does not swallow
// the escape character of the sequence after it.
func TestRendererLineKnowsEveryResetAndTheEndOfAString(t *testing.T) {
	if got, want := sanitizeRendererLine("\x1b[01;32m+a\x1b[00m rest", 80, "", ""), "\x1b[01;32m+a\x1b[0m rest\x1b[0m"; got != want {
		t.Errorf("line %q, want %q", got, want)
	}
	if got, want := sanitizeRendererLine("\x1b]8;;http://x\x1b[31mred", 80, "", ""), "\x1b[31mred\x1b[0m"; got != want {
		t.Errorf("line %q, want %q", got, want)
	}
}

// fileSelectionModel returns the model of commitDiffModel with the diff of
// the focused commit read: lines, of the files listed.
func fileSelectionModel(t *testing.T, files []domain.FileChange, diff domain.Diff) (*Model, *domain.Repository) {
	t.Helper()
	m, r := commitDiffModel(t)
	e := m.commits[commitKey{r.StoreID, out1.ID}]
	e.details.Files = files
	m.commits[commitKey{r.StoreID, out1.ID}] = e
	setDiff(m, m.diffRead.pending.key, diffEntry{diff: diff})
	m.diffRead.pending = nil
	return m, r
}

// twoFiles are the files of twoFileDiff as the details of a commit list
// them.
var twoFiles = []domain.FileChange{{Path: "a.txt", Status: "M", Added: 1}, {Path: "b.txt", Status: "A", Added: 1}}

// shownFiles reports which of the sections a.txt and b.txt of twoFileDiff
// the view shows.
func shownFiles(m *Model) (a, b bool) {
	v := ansi.Strip(m.View())
	return strings.Contains(v, "── a.txt ─"), strings.Contains(v, "── b.txt ─")
}

// TestFileOfACommitIsSelected checks that l shows the diff of the next file
// of the focused commit alone and stops at the last, and that h returns,
// before the first file to the diff of the whole commit.
func TestFileOfACommitIsSelected(t *testing.T) {
	m, _ := fileSelectionModel(t, twoFiles, domain.Diff{Lines: twoFileDiff})
	for _, c := range []struct {
		key  string
		a, b bool
	}{{"l", true, false}, {"l", false, true}, {"l", false, true}, {"h", true, false}, {"h", true, true}, {"h", true, true},
		{"right", true, false}, {"left", true, true}} {
		keys(m, c.key)
		if a, b := shownFiles(m); a != c.a || b != c.b {
			t.Fatalf("after %s the box shows a.txt: %v, b.txt: %v, want %v, %v:\n%s", c.key, a, b, c.a, c.b, ansi.Strip(m.View()))
		}
	}
	keys(m, "l")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "2 +b") || strings.Contains(v, "first of b") {
		t.Errorf("the box must show the lines of a.txt alone:\n%s", v)
	}
}

// TestSelectedFileIsMarked checks that the list of files marks the file
// whose diff the box shows, and no file while it shows the whole diff.
func TestSelectedFileIsMarked(t *testing.T) {
	withColors(t)
	m, _ := fileSelectionModel(t, twoFiles, domain.Diff{Lines: twoFileDiff})
	a, b := m.theme.selected.Render("a.txt"), m.theme.selected.Render("b.txt")
	if v := m.View(); strings.Contains(v, a) || strings.Contains(v, b) {
		t.Fatalf("without a selected file, none must be marked")
	}
	keys(m, "l", "l")
	if v := m.View(); strings.Contains(v, a) || !strings.Contains(v, b) {
		t.Errorf("b.txt alone must be marked:\n%s", ansi.Strip(v))
	}
}

// TestAnotherItemEndsTheFileSelection checks that the selection of a file
// belongs to its commit: another commit or repository shows its whole
// diff, and so does the commit on the way back.
func TestAnotherItemEndsTheFileSelection(t *testing.T) {
	m, r := fileSelectionModel(t, twoFiles, domain.Diff{Lines: twoFileDiff})
	keys(m, "l", "j", "k")
	if a, b := shownFiles(m); !a || !b {
		t.Errorf("another commit must end the selection:\n%s", ansi.Strip(m.View()))
	}
	other := m.repo("/r/dotfiles")
	other.Availability, other.Head = domain.Available, domain.KnownValue(domain.HeadState{Branch: "main"})
	addItems(other)
	keys(m, "l", "J")
	if m.current().ID == r.ID {
		t.Fatal("J must select another repository")
	}
	keys(m, "K")
	if a, b := shownFiles(m); m.current().ID != r.ID || !a || !b {
		t.Errorf("another repository must end the selection:\n%s", ansi.Strip(m.View()))
	}
}

// TestSelectedRenameIsFoundByItsNewPath checks that a renamed file, which
// the list of files names by its new path, shows its diff with both paths
// in the title.
func TestSelectedRenameIsFoundByItsNewPath(t *testing.T) {
	lines := append([]string{"diff --git a/old name.txt b/new name.txt", "similarity index 90%", "rename from old name.txt",
		"rename to new name.txt", "--- a/old name.txt\t", "+++ b/new name.txt\t", "@@ -1 +1 @@", "-x", "+renamed line"}, twoFileDiff...)
	m, _ := fileSelectionModel(t, append([]domain.FileChange{{Path: "new name.txt", Status: "R", Added: 1, Deleted: 1}}, twoFiles...),
		domain.Diff{Lines: lines})
	keys(m, "l")
	v := ansi.Strip(m.View())
	if a, b := shownFiles(m); a || b || !strings.Contains(v, "── old name.txt → new name.txt ─") || !strings.Contains(v, "renamed line") {
		t.Errorf("the box must show the diff of the rename alone:\n%s", v)
	}
}

// TestSelectedFileShowsBothDiffsOfAChangeOfTheType checks that a change of
// the type, which is two file diffs for one entry of the list of files,
// shows both.
func TestSelectedFileShowsBothDiffsOfAChangeOfTheType(t *testing.T) {
	lines := append(slices.Clone(twoFileDiff), "diff --git a/link b/link", "deleted file mode 100644", "index 1111111..0000000",
		"--- a/link", "+++ /dev/null", "@@ -1 +0,0 @@", "-was a file",
		"diff --git a/link b/link", "new file mode 120000", "index 0000000..2222222", "--- /dev/null", "+++ b/link",
		"@@ -0,0 +1 @@", "+is a link")
	m, _ := fileSelectionModel(t, append(slices.Clone(twoFiles), domain.FileChange{Path: "link", Status: "T", Added: 1, Deleted: 1}),
		domain.Diff{Lines: lines})
	keys(m, "l", "l", "l")
	v := ansi.Strip(m.View())
	if a, b := shownFiles(m); a || b || !strings.Contains(v, "was a file") || !strings.Contains(v, "is a link") {
		t.Errorf("the box must show both diffs of link alone:\n%s", v)
	}
}

// TestSelectedFileOfACutDiff checks that only the file whose lines were cut
// off says so, and that a file behind the cut says that the commit viewer
// shows it.
func TestSelectedFileOfACutDiff(t *testing.T) {
	lines := append(slices.Clone(twoFileDiff), "diff --git a/c.txt b/c.txt", "index 1111111..2222222 100644", "--- a/c.txt", "+++ b/c.txt",
		"@@ -1 +1,2 @@", " c")
	files := append(slices.Clone(twoFiles), domain.FileChange{Path: "c.txt", Status: "M", Added: 1}, domain.FileChange{Path: "d.txt", Status: "M", Added: 1})
	m, _ := fileSelectionModel(t, files, domain.Diff{Lines: lines, Truncated: true})
	for _, c := range []struct {
		file         string
		cut, behind  bool
		shown, other string
	}{{"a.txt", false, false, "2 +b", "first of b"}, {"b.txt", false, false, "first of b", "2 +b"},
		{"c.txt", true, false, "── c.txt ─", "first of b"}, {"d.txt", false, true, "", "── c.txt ─"}} {
		keys(m, "l")
		v := ansi.Strip(m.View())
		if strings.Contains(v, "diff cut at") != c.cut || strings.Contains(v, "the diff was cut before this file; Enter shows all of it") != c.behind ||
			!strings.Contains(v, c.shown) || strings.Contains(v, c.other) {
			t.Errorf("%s: cut named: %v, want %v; behind the cut: %v:\n%s", c.file, strings.Contains(v, "diff cut at"), c.cut, c.behind, v)
		}
	}
}

// TestSelectedFileWithAQuotedPath checks that a file is found whose path
// Git quotes in the diff, with escapes, while the list of files has its
// bytes.
func TestSelectedFileWithAQuotedPath(t *testing.T) {
	lines := append(slices.Clone(twoFileDiff), `diff --git "a/we\tird \"q\" \\ \303\244" "b/we\tird \"q\" \\ \303\244"`,
		"index 1111111..2222222 100644", `--- "a/we\tird \"q\" \\ \303\244"`, `+++ "b/we\tird \"q\" \\ \303\244"`, "@@ -1 +1,2 @@", " w", "+weird line")
	m, _ := fileSelectionModel(t, append(slices.Clone(twoFiles), domain.FileChange{Path: "we\tird \"q\" \\ ä", Status: "M", Added: 1}),
		domain.Diff{Lines: lines})
	keys(m, "l", "l", "l")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "weird line") || strings.Contains(v, "first of b") {
		t.Errorf("the box must show the diff of the quoted path alone:\n%s", v)
	}
}

// TestStepToAFileShowsTheListOfFiles checks that selecting a file moves a
// scrolled box to the list of the files, where the selected file is
// marked above its diff.
func TestStepToAFileShowsTheListOfFiles(t *testing.T) {
	m, r := fileSelectionModel(t, twoFiles, domain.Diff{Lines: twoFileDiff})
	e := m.commits[commitKey{r.StoreID, out1.ID}]
	e.details.Message = "subject\n" + strings.Repeat("body\n", 80) + "message end"
	m.commits[commitKey{r.StoreID, out1.ID}] = e
	if v := ansi.Strip(m.View()); strings.Contains(v, "── Changes") {
		t.Fatalf("the list of files must start below the box:\n%s", v)
	}
	keys(m, "l")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "── Changes") || !strings.Contains(v, "── a.txt ─") || strings.Contains(v, "subject") {
		t.Errorf("the box must start at the list of files:\n%s", v)
	}
}

// TestFileSelectionNeedsACommitWithFiles checks that h and l do nothing on
// a changed file and on a commit whose details are not read.
func TestFileSelectionNeedsACommitWithFiles(t *testing.T) {
	m, _ := itemsModel(t)
	keys(m, "c")
	before := m.View()
	keys(m, "l", "h")
	if m.View() != before {
		t.Errorf("l and h must not change the box of a file:\n%s", ansi.Strip(m.View()))
	}
	m, r := fileSelectionModel(t, twoFiles, domain.Diff{Lines: twoFileDiff})
	k := commitKey{r.StoreID, out1.ID}
	e := m.commits[k]
	delete(m.commits, k)
	keys(m, "l")
	m.commits[k] = e
	if a, b := shownFiles(m); !a || !b {
		t.Errorf("l must not select a file of a commit whose files are not read:\n%s", ansi.Strip(m.View()))
	}
}

// TestFileIsSelectedInTheZoom checks that h and l select a file in the
// zoomed box too.
func TestFileIsSelectedInTheZoom(t *testing.T) {
	m, _ := fileSelectionModel(t, twoFiles, domain.Diff{Lines: twoFileDiff})
	keys(m, "i", "l", "l")
	if a, b := shownFiles(m); a || !b || !m.zoom {
		t.Errorf("the zoomed box must show b.txt alone:\n%s", ansi.Strip(m.View()))
	}
	keys(m, "h", "h")
	if a, b := shownFiles(m); !a || !b || !m.zoom {
		t.Errorf("the zoomed box must show the whole diff again:\n%s", ansi.Strip(m.View()))
	}
}

// TestFooterOffersTheFilesOfACommit checks that the footer names h and l
// on a commit and not on a changed file.
func TestFooterOffersTheFilesOfACommit(t *testing.T) {
	m, _ := fileSelectionModel(t, twoFiles, domain.Diff{Lines: twoFileDiff})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "[h/l] file") {
		t.Errorf("the footer must offer the files of the commit:\n%s", v)
	}
	m, _ = itemsModel(t)
	keys(m, "c")
	if v := ansi.Strip(m.View()); strings.Contains(v, "[h/l]") {
		t.Errorf("the footer must not offer files on a changed file:\n%s", v)
	}
}

// TestDiffRendererDrawsTheSelectedFile checks that the renderer is
// requested for the diff of the selected file of a commit, again for
// another file, and that the box shows its output for that file alone.
func TestDiffRendererDrawsTheSelectedFile(t *testing.T) {
	withColors(t)
	m, _ := fileSelectionModel(t, twoFiles, domain.Diff{Lines: twoFileDiff})
	m.app.DiffRenderer = launcher.NewDiffRenderer(config.DiffRenderer{Command: []string{"sh"}})
	m.Update(tickMsg{})
	whole := m.rendererRead.pending
	if whole == nil {
		t.Fatal("the renderer must be requested for the commit")
	}
	rendered(t, m, "RENDERED whole")
	keys(m, "l")
	first := m.rendererRead.pending
	if first == nil || first.key.out.diff == whole.key.out.diff || first.key.file {
		t.Fatalf("a selected file must request the renderer for its diff: %+v", first)
	}
	if v := ansi.Strip(m.View()); strings.Contains(v, "RENDERED whole") || !strings.Contains(v, "loading diff…") {
		t.Errorf("the box must wait for the diff of the file:\n%s", v)
	}
	rendered(t, m, "RENDERED a")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "RENDERED a") {
		t.Errorf("the box must show the output for the file:\n%s", v)
	}
	keys(m, "l")
	if second := m.rendererRead.pending; second == nil || second.key.out.diff == first.key.out.diff {
		t.Errorf("another file must request the renderer again: %+v", second)
	}
}

// changesRow returns the row of the view that holds the title of the list
// of files of the commit box, or -1.
func changesRow(m *Model) int {
	return slices.IndexFunc(strings.Split(ansi.Strip(m.View()), "\n"), func(l string) bool { return strings.Contains(l, "── Changes") })
}

// TestListOfFilesStaysInPlaceBetweenFiles checks that the list of files of
// a commit that does not fit its box stays at the top of the box while the
// files are stepped through, also when the diff of a file is shorter than
// the box, and that the box of a commit that fits is not scrolled at all.
func TestListOfFilesStaysInPlaceBetweenFiles(t *testing.T) {
	long := []string{"diff --git a/a.txt b/a.txt", "index 1111111..2222222 100644", "--- a/a.txt", "+++ b/a.txt", "@@ -1 +1,121 @@", " a"}
	for i := 0; i < 120; i++ {
		long = append(long, fmt.Sprintf("+added %d", i))
	}
	long = append(long, twoFileDiff[7:]...)
	m, r := fileSelectionModel(t, twoFiles, domain.Diff{Lines: long})
	e := m.commits[commitKey{r.StoreID, out1.ID}]
	e.details.Message = "subject\n" + strings.Repeat("body\n", 80) + "message end"
	m.commits[commitKey{r.StoreID, out1.ID}] = e
	keys(m, "l")
	first := changesRow(m)
	if v := ansi.Strip(m.View()); first < 0 || strings.Contains(v, "message end") || !strings.Contains(v, "+added 0") {
		t.Fatalf("the box must start at the list of files, above the diff of a.txt:\n%s", v)
	}
	keys(m, "l")
	if v := ansi.Strip(m.View()); changesRow(m) != first || strings.Contains(v, "message end") || !strings.Contains(v, "first of b") {
		t.Errorf("the list of files must stay in row %d above the short diff of b.txt, is in %d:\n%s", first, changesRow(m), v)
	}
	keys(m, "h")
	if changesRow(m) != first {
		t.Errorf("the list of files must stay in row %d on the way back, is in %d", first, changesRow(m))
	}

	m, _ = fileSelectionModel(t, twoFiles, domain.Diff{Lines: twoFileDiff})
	whole := changesRow(m)
	keys(m, "l")
	if v := ansi.Strip(m.View()); changesRow(m) != whole || !strings.Contains(v, "outgoing work") {
		t.Errorf("the box of a commit that fits must not be scrolled, the list is in row %d, was in %d:\n%s", changesRow(m), whole, v)
	}
}

// TestLastOperationIsColoredByItsStatus checks that the error view colors
// the last operation of a repository as the operations view does, so that
// a cancelled one does not look like a success.
func TestLastOperationIsColoredByItsStatus(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	m := newModel(t)
	th := m.theme
	if th.dim.Render("x") == th.success.Render("x") {
		t.Fatal("the test needs colors")
	}
	r := m.repos[0]
	fetchBatch(t, m, r.ID)
	setRow(m, 0, domain.StatusCancelled, nil)
	want := renderLines(th.dim, "", "last fetch: cancelled", 80)
	if got := m.errorLines(m.repo(r.ID), 80); !slices.Contains(got, want[0]) {
		t.Errorf("a cancelled operation must be dim:\n%q\nwant %q", got, want[0])
	}
}

// TestBatchCountsBranchesApart checks that the operations view and the quit
// confirmation count the rows of branches as branches.
func TestBatchCountsBranchesApart(t *testing.T) {
	m := newModel(t)
	offline(m)
	r := m.repos[0]
	if n, ok := m.ops.ConfirmCleanup(m.repos, []app.CleanupCandidate{
		{Repository: r, Branch: "old", CommitID: "c1"}, {Repository: r, Branch: "older", CommitID: "c2"}}); !ok {
		t.Fatal(n.Text)
	}
	m.mode = modeOperations
	if v := ansi.Strip(m.View()); !strings.Contains(v, "branch cleanup ─ 2 branches ─") {
		t.Errorf("the title must count branches:\n%s", v)
	}
	keys(m, "q", "q")
	if v := ansi.Strip(m.View()); !m.confirmQuit || !strings.Contains(v, "has 2 unfinished branches.") {
		t.Errorf("the quit confirmation must count branches:\n%s", v)
	}
}

// TestRowCountNamesRepositoriesAndBranches checks the count of a batch
// with both kinds of rows, as an update with a pinned branch has.
func TestRowCountNamesRepositoriesAndBranches(t *testing.T) {
	rows := []app.BatchRow{{}, {Branch: "release"}, {Branch: "next"}}
	for _, c := range []struct {
		rows []app.BatchRow
		adj  string
		want string
	}{
		{rows, "", "1 repository and 2 branches"},
		{rows, "unfinished ", "1 unfinished repository and 2 branches"},
		{rows[:1], "", "1 repository"},
		{rows[1:], "unfinished ", "2 unfinished branches"},
		{nil, "unfinished ", "0 unfinished repositories"},
	} {
		if got := rowCount(c.rows, c.adj); got != c.want {
			t.Errorf("rowCount(%d rows, %q) = %q, want %q", len(c.rows), c.adj, got, c.want)
		}
	}
}

// TestRepeatedReloadFailureShowsOneError checks that a failed reload
// replaces the error of an earlier one, and that a successful reload
// removes it.
func TestRepeatedReloadFailureShowsOneError(t *testing.T) {
	m := newModel(t)
	m.Update(reloadFailedMsg{err: errors.New("first error")})
	m.Update(reloadFailedMsg{err: errors.New("second error")})
	m.Update(reloadFailedMsg{err: errors.New("second error")})
	// The toast names the error too; only the warnings are checked.
	warnings := func() string {
		_, body := m.viewError(100, 30)
		return ansi.Strip(strings.Join(body, "\n"))
	}
	if v := warnings(); strings.Contains(v, "first error") || strings.Count(v, "second error") != 1 {
		t.Errorf("the warnings must hold the last error of a reload once:\n%s", v)
	}
	m.Update(inventoryMsg{result: inventory.Result{Repositories: slices.Clone(m.repos)}})
	if v := warnings(); strings.Contains(v, "second error") {
		t.Errorf("a successful reload must remove the error:\n%s", v)
	}
}
