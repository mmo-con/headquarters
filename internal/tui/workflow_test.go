package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/config"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	"github.com/mmo-con/headquarters/internal/launcher"
	tu "github.com/mmo-con/headquarters/internal/testutil"
)

// pump forwards scheduler events to the model until no inspection, batch, or
// confirmed update is pending, like waitEvents does in the running program.
func pump(t *testing.T, m *Model) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for m.pendingInspect() > 0 || m.ops.Running() || m.cleanupLoading() {
		m.Update(eventsMsg{events: tu.Next(t, deadline, "jobs", m.app.Scheduler.Events.Next)})
	}
}

func row(t *testing.T, m *Model, id domain.RepositoryID) (int, app.BatchRow) {
	t.Helper()
	for i, r := range m.ops.Batch().Rows {
		if r.Job.RepositoryID == id {
			return i, r
		}
	}
	t.Fatalf("%s is not part of the batch", id)
	return 0, app.BatchRow{}
}

// TestFetchUpdateAndWorklistWithRealRepositories drives the user interface
// through fetch, safe update, a lazygit visit that resolves a blocker, and
// the continued update.
func TestFetchUpdateAndWorklistWithRealRepositories(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	quiet := tu.InitRepo(t, filepath.Join(base, "quiet-origin"))
	for _, name := range []string{"behind", "dirty"} {
		tu.Git(t, base, "clone", "-q", origin, name)
	}
	tu.Git(t, base, "clone", "-q", quiet, "current")
	behind, dirty, current := filepath.Join(base, "behind"), filepath.Join(base, "dirty"), filepath.Join(base, "current")
	tu.Commit(t, origin, "new.txt", "new\n", "upstream change")
	tu.WriteFile(t, filepath.Join(dirty, "README"), "local edit\n")

	cfg := config.Default()
	for _, p := range []string{behind, dirty, current} {
		cfg.Repositories = append(cfg.Repositories, config.Repository{Path: p, Enabled: true, Family: "Work"})
	}
	cfg.GitClient.Command = []string{"true"} // stands in for lazygit; the handover itself is not executed
	a := app.New("", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)
	ids := map[string]domain.RepositoryID{}
	for _, r := range m.repos {
		ids[filepath.Base(r.Path)] = r.ID
		if !r.IsAvailable() || r.Inspected.Err != nil {
			t.Fatalf("%s: %v %v", r.Path, r.Availability, r.Inspected.Err)
		}
	}

	keys(m, "F")
	if m.mode != modeNormal || m.ops.Batch() == nil || m.ops.Batch().Op != domain.OperationFetch || len(m.ops.Batch().Rows) != 3 {
		t.Fatalf("F must fetch all visible repositories without a confirmation: mode=%v", m.mode)
	}
	pump(t, m)
	for _, r := range m.ops.Batch().Rows {
		if r.Result.Status != domain.StatusSucceeded {
			t.Fatalf("fetch %s: %s %v", r.Job.RepositoryID, r.Result.Status, r.Result.Error)
		}
	}
	if b := m.repo(ids["behind"]).Upstream.Value.Behind; b != 1 {
		t.Fatalf("after fetch the repository must be reinspected: behind=%d", b)
	}

	// The update fetches again, so it applies upstream commits that were not
	// known when it was confirmed.
	tu.Commit(t, origin, "newer.txt", "newer\n", "upstream change after the fetch")
	keys(m, "U")
	if m.mode != modeUpdatePreview || len(m.preview.ok) != 1 || len(m.preview.skip) != 2 {
		t.Fatalf("confirmation: ok=%d skip=%d", len(m.preview.ok), len(m.preview.skip))
	}
	if v := m.View(); strings.Contains(v, "git ") || !strings.Contains(v, "Fetch and update 3 repositories?") {
		t.Fatalf("the confirmation must describe the update instead of Git commands:\n%s", v)
	}
	keys(m, "y")
	if m.mode != modeOperations || m.ops.Batch().Op != domain.OperationFetch || !m.ops.UpdatePending() {
		t.Fatalf("a confirmed update must fetch first: mode=%v", m.mode)
	}
	pump(t, m)
	if m.ops.Batch().Op != domain.OperationUpdate {
		t.Fatalf("the update must start after the fetch: %s", m.ops.Batch().Op)
	}
	if len(m.ops.Batch().Rows) != 2 {
		t.Fatalf("the worklist must hold the update and the blocked repository, not the current one: %d rows", len(m.ops.Batch().Rows))
	}
	if _, r := row(t, m, ids["behind"]); r.Result.Status != domain.StatusSucceeded {
		t.Fatalf("update: %s %v", r.Result.Status, r.Result.Error)
	}
	if tu.Git(t, behind, "rev-parse", "HEAD") != tu.Git(t, origin, "rev-parse", "HEAD") {
		t.Fatal("behind was not fast-forwarded")
	}
	idx, r := row(t, m, ids["dirty"])
	if r.Result.Status != domain.StatusSkipped || !strings.Contains(r.Result.Error.Error(), "local changes") {
		t.Fatalf("blocked row: %s %v", r.Result.Status, r.Result.Error)
	}

	keys(m, "u")
	if m.mode != modeUpdatePreview || len(m.preview.ok) != 0 {
		t.Fatalf("an unresolved blocker must stay blocked in the continued preview: ok=%d", len(m.preview.ok))
	}
	keys(m, "esc")

	m.opSelected = idx
	cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	store := m.repo(ids["dirty"]).StoreID
	if cmd == nil || m.visit == nil || m.ops.StoreActivity(store) != "an interactive session" {
		t.Fatal("Enter must hand the selected row over to lazygit")
	}
	if m.app.Scheduler.Locks.TryLock(store) {
		t.Fatal("the store must be locked during the handover")
	}
	tu.Git(t, dirty, "checkout", "--", "README") // the user discards the change in lazygit
	m.Update(handoverDoneMsg{label: "lazygit", repo: ids["dirty"], store: store})
	pump(t, m)
	if fu, ok := m.followUp(m.ops.Batch().Rows[idx]); fu != "now eligible" || !ok {
		t.Fatalf("follow-up = %q", fu)
	}

	keys(m, "u", "y")
	pump(t, m)
	if _, r := row(t, m, ids["dirty"]); r.Result.Status != domain.StatusSucceeded {
		t.Fatalf("continued update: %s %v", r.Result.Status, r.Result.Error)
	}
	if tu.Git(t, dirty, "rev-parse", "HEAD") != tu.Git(t, origin, "rev-parse", "HEAD") {
		t.Fatal("dirty was not fast-forwarded after the blocker was resolved")
	}
	keys(m, "u")
	if m.message != "nothing left to update" {
		t.Fatalf("message = %q", m.message)
	}
}

// TestFetchLeavesTheTableActive checks that f and F start the fetch without
// opening the operations view, also when it fails: the footer shows the
// progress, the message the result, and b opens the view during and after
// the batch (ADR 0088).
func TestFetchLeavesTheTableActive(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Git(t, base, "clone", "-q", origin, "api")
	broken := tu.InitRepo(t, filepath.Join(base, "broken"))
	tu.Git(t, broken, "remote", "add", "origin", filepath.Join(base, "missing"))

	cfg := config.Default()
	for _, name := range []string{"api", "broken"} {
		cfg.Repositories = append(cfg.Repositories, config.Repository{Path: filepath.Join(base, name), Enabled: true})
	}
	a := app.New("", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)
	if r := m.current(); r == nil || r.Name != "api" {
		t.Fatalf("the cursor must start on api: %v", r)
	}

	keys(m, "f")
	if m.mode != modeNormal || m.ops.Batch() == nil || m.ops.Batch().Op != domain.OperationFetch || len(m.ops.Batch().Rows) != 1 {
		t.Fatalf("f must fetch the repository under the cursor and leave the table active: mode=%v", m.mode)
	}
	if f := hintText(m.footerLine()); !strings.Contains(f, "fetch") || !strings.Contains(f, " 0/1") {
		t.Fatalf("the footer must show the progress of the fetch: %q", f)
	}
	keys(m, "b")
	if m.mode != modeOperations {
		t.Fatalf("b must open the operations view during the batch: mode=%v", m.mode)
	}
	keys(m, "esc")
	pump(t, m)
	if m.mode != modeNormal || m.messageErr || m.message != "fetch finished: 1 succeeded" {
		t.Fatalf("the finished fetch must report its result in a message: mode=%v %q", m.mode, m.message)
	}

	keys(m, "F")
	if m.mode != modeNormal || len(m.ops.Batch().Rows) != 2 {
		t.Fatalf("F must fetch the visible repositories and leave the table active: mode=%v", m.mode)
	}
	pump(t, m)
	if m.mode != modeNormal || !m.messageErr || !strings.Contains(m.message, "1 failed (details in the operations view)") {
		t.Fatalf("a failed fetch must not open the operations view but point to it: mode=%v %q", m.mode, m.message)
	}
	keys(m, "b")
	if m.mode != modeOperations || len(m.ops.Batch().Rows) != 2 {
		t.Fatalf("b must open the operations view after the batch: mode=%v", m.mode)
	}
}

func TestActionsOnUnavailableRepositories(t *testing.T) {
	m := newModel(t)
	cases := []struct {
		keys []string
		want string
	}{
		{[]string{"enter"}, "api is not a repository"},
		{[]string{"o", "enter"}, "api is not a repository"},
		{[]string{"f"}, "no available repositories to fetch"},
	}
	for _, tc := range cases {
		m.mode, m.message = modeNormal, ""
		keys(m, tc.keys...)
		if m.message != tc.want || !m.messageErr {
			t.Errorf("%v: message = %q", tc.keys, m.message)
		}
	}
	for _, r := range m.repos {
		if m.ops.StoreActivity(r.StoreID) != "" {
			t.Fatalf("store of %s must stay free", r.Name)
		}
	}
	if m.ops.Batch() != nil {
		t.Fatal("nothing may be started for unavailable repositories")
	}
}

// TestConfirmedUpdateFetchesFirst checks that a confirmed update fetches its
// repositories, updates with the fetched state without opening a view, and
// skips a repository whose fetch failed even though it looked eligible.
func TestConfirmedUpdateFetchesFirst(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Commit(t, origin, "second.txt", "second\n", "second")
	for _, name := range []string{"behind", "broken"} {
		tu.Git(t, base, "clone", "-q", origin, name)
	}
	behind, broken := filepath.Join(base, "behind"), filepath.Join(base, "broken")
	tu.Git(t, broken, "reset", "-q", "--hard", "HEAD~1")
	tu.Git(t, broken, "remote", "set-url", "origin", filepath.Join(base, "gone"))
	tu.Commit(t, origin, "third.txt", "third\n", "third")
	brokenHead := tu.Git(t, broken, "rev-parse", "HEAD")

	cfg := config.Default()
	for _, p := range []string{behind, broken} {
		cfg.Repositories = append(cfg.Repositories, config.Repository{Path: p, Enabled: true})
	}
	a := app.New("", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)

	keys(m, "U")
	if len(m.preview.ok) != 1 || m.preview.ok[0].Repository.Path != broken {
		t.Fatalf("before the fetch only broken is known to be behind: ok=%+v", m.preview.ok)
	}
	brokenID := m.preview.ok[0].Repository.ID
	keys(m, "y")
	if m.mode != modeOperations || m.preview != nil || m.ops.Batch().Op != domain.OperationFetch || !m.ops.UpdatePending() {
		t.Fatalf("the update must fetch first: mode=%v", m.mode)
	}
	// Leaving the operations view must keep it closed when the update
	// starts, so that no key meant for another view acts on it.
	keys(m, "esc")
	pump(t, m)
	if m.mode != modeNormal || m.ops.Batch().Op != domain.OperationUpdate {
		t.Fatalf("the update must start on its own without opening a view: mode=%v op=%s", m.mode, m.ops.Batch().Op)
	}
	if tu.Git(t, behind, "rev-parse", "HEAD") != tu.Git(t, origin, "rev-parse", "HEAD") {
		t.Fatal("behind must be fast-forwarded to the fetched state")
	}
	_, r := row(t, m, brokenID)
	if r.Result.Status != domain.StatusSkipped || !strings.HasPrefix(r.Result.Error.Error(), "fetch failed") {
		t.Fatalf("a failed fetch must skip the repository: %s %v", r.Result.Status, r.Result.Error)
	}
	if tu.Git(t, broken, "rev-parse", "HEAD") != brokenHead {
		t.Fatal("a repository whose fetch failed must not be updated")
	}
}

// TestDetailPanelShowsRecentCommits checks that the recent commits of the
// selected repository are read in the background, cached for its HEAD, and
// shortened oldest first when the panel is small.
func TestDetailPanelShowsRecentCommits(t *testing.T) {
	tu.IsolateGit(t)
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	for _, s := range []string{"first", "second", "third", "fourth"} {
		tu.Commit(t, repo, s+".txt", s+"\n", "commit "+s)
	}
	cfg := config.Default()
	cfg.Repositories = []config.Repository{{Path: repo, Enabled: true}}
	a := app.New("", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)
	if m.historyRead.pending == nil && len(m.history) == 0 {
		t.Fatal("the selected repository's history must be requested")
	}
	deadline := time.Now().Add(30 * time.Second)
	for m.historyRead.pending != nil {
		m.Update(eventsMsg{events: tu.Next(t, deadline, "the recent commits", m.app.Scheduler.Events.Next)})
	}
	r := m.current()
	v := strings.Join(m.detailLines(r, 80).fit(100), "\n")
	for _, want := range []string{"Recent", "commit fourth", "commit third", "commit second"} {
		if !strings.Contains(v, want) {
			t.Fatalf("the detail panel must show %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "commit first") {
		t.Fatalf("the detail panel must show only the configured number of commits:\n%s", v)
	}

	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	if m.historyRead.pending != nil {
		t.Fatal("a cached history must not be read again while HEAD is unchanged")
	}

	// The repository section gives way first, then the oldest commit.
	full := len(m.detailLines(r, 80).fit(100))
	lines := m.detailLines(r, 80).fit(full - 1)
	if small := strings.Join(lines, "\n"); strings.Contains(small, "── Repository") || !strings.Contains(small, "commit second") {
		t.Fatalf("the repository section must give way before the commits:\n%s", small)
	}
	small := strings.Join(m.detailLines(r, 80).fit(len(lines)-1), "\n")
	if strings.Contains(small, "commit second") || !strings.Contains(small, "commit third") || !strings.Contains(small, "── Status") {
		t.Fatalf("the oldest commit must be dropped first:\n%s", small)
	}

	keys(m, "i")
	m.history = map[domain.RepositoryID]historyEntry{}
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	if m.historyRead.pending == nil {
		t.Fatal("the recent commits must be read while the detail panel is hidden")
	}
	deadline = time.Now().Add(30 * time.Second)
	for m.historyRead.pending != nil {
		m.Update(eventsMsg{events: tu.Next(t, deadline, "the recent commits", m.app.Scheduler.Events.Next)})
	}
	keys(m, "i")

	m.app.Config.UI.RecentCommits = 1
	m.history = map[domain.RepositoryID]historyEntry{}
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	if m.historyRead.pending != nil {
		t.Fatal("one commit comes from the inspection and needs no Git process")
	}
	if v := strings.Join(m.detailLines(r, 80).fit(100), "\n"); !strings.Contains(v, "── Recent") || !strings.Contains(v, "commit fourth") {
		t.Fatalf("one commit is the latest commit:\n%s", v)
	}

	m.app.Config.UI.RecentCommits = 0
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	if m.historyRead.pending != nil {
		t.Fatal("a list that is turned off needs no Git process")
	}
	if v := strings.Join(m.detailLines(r, 80).fit(100), "\n"); strings.Contains(v, "── Recent") || strings.Contains(v, "commit fourth") {
		t.Fatalf("with 0, the recent commits are left out:\n%s", v)
	}
	unknown := *r
	unknown.LastCommit = domain.Known[*domain.CommitSummary]{}
	if v := strings.Join(m.detailLines(&unknown, 80).fit(100), "\n"); strings.Contains(v, "Recent ?") {
		t.Fatalf("a list that is turned off is not unknown:\n%s", v)
	}
}

// drainIncoming applies events until the pending incoming, outgoing, and
// history requests are done.
func drainIncoming(t *testing.T, m *Model) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for m.incomingRead.pending != nil || m.outgoingRead.pending != nil || m.unpublishedRead.pending != nil || m.historyRead.pending != nil {
		m.Update(eventsMsg{events: tu.Next(t, deadline, "commit lists", m.app.Scheduler.Events.Next)})
	}
}

// selectRepo moves the cursor to the repository and loads what its detail
// panel needs.
func selectRepo(t *testing.T, m *Model, id domain.RepositoryID) {
	t.Helper()
	for i, r := range m.rows {
		if r.id == id {
			m.moveRepoCursor(i)
			m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
			drainIncoming(t, m)
			return
		}
	}
	t.Fatalf("%s is not shown", id)
}

func modTime(t *testing.T, path string) time.Time {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.ModTime()
}

// panelSection returns the lines of a titled section of the detail panel.
func panelSection(m *Model, title string) string {
	var out []string
	in := false
	for _, l := range strings.Split(ansi.Strip(strings.Join(m.detailLines(m.current(), 100).fit(100), "\n")), "\n") {
		switch {
		case strings.HasPrefix(l, "── "):
			in = strings.HasPrefix(l, "── "+title+" ")
		case strings.TrimSpace(l) == "":
			// A blank line ends a section; the line of unknown sections
			// after it belongs to none.
			in = false
		}
		if in {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// TestIncomingCommitsWithRealRepositories checks the incoming commits in the
// detail panel, the update confirmation, and the operations view, read from
// local refs without fetching.
func TestIncomingCommitsWithRealRepositories(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	for _, name := range []string{"behind", "current", "diverged"} {
		tu.Git(t, base, "clone", "-q", origin, name)
	}
	standalone := tu.InitRepo(t, filepath.Join(base, "standalone"))
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		tu.Commit(t, origin, n+".txt", n+"\n", "upstream "+n)
	}
	behind, diverged := filepath.Join(base, "behind"), filepath.Join(base, "diverged")
	tu.Git(t, behind, "fetch", "-q")
	tu.Git(t, diverged, "fetch", "-q")
	tu.Commit(t, diverged, "local.txt", "local\n", "local work")
	tu.Commit(t, origin, "6.txt", "6\n", "upstream 6 unfetched")
	fetchHead := filepath.Join(behind, ".git", "FETCH_HEAD")
	fetchedAt := modTime(t, fetchHead)
	tracking := tu.Git(t, behind, "rev-parse", "origin/main")

	cfg := config.Default()
	cfg.UI.IncomingCommits = 3
	for _, p := range []string{behind, filepath.Join(base, "current"), diverged, standalone} {
		cfg.Repositories = append(cfg.Repositories, config.Repository{Path: p, Enabled: true})
	}
	a := app.New("", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)
	ids := map[string]domain.RepositoryID{}
	for _, r := range m.repos {
		ids[filepath.Base(r.Path)] = r.ID
	}

	selectRepo(t, m, ids["behind"])
	s := panelSection(m, "Incoming")
	for _, want := range []string{"upstream 5", "upstream 4", "upstream 3", "… and 2 more"} {
		if !strings.Contains(s, want) {
			t.Fatalf("a repository behind its upstream must list %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "upstream 2") || strings.Contains(s, "unfetched") {
		t.Fatalf("the list must be truncated and contain only fetched commits:\n%s", s)
	}
	if v := ansi.Strip(strings.Join(m.detailLines(m.current(), 100).fit(100), "\n")); strings.Index(v, "── Incoming commits") > strings.Index(v, "── Recent commits") {
		t.Fatalf("incoming commits must come before the recent commits:\n%s", v)
	}
	if modTime(t, fetchHead) != fetchedAt || tu.Git(t, behind, "rev-parse", "origin/main") != tracking {
		t.Fatal("loading incoming commits must not fetch")
	}

	selectRepo(t, m, ids["diverged"])
	if s := panelSection(m, "Incoming"); !strings.Contains(s, "upstream 5") || !strings.Contains(s, "… and 2 more") || strings.Contains(s, "local work") {
		t.Fatalf("a diverged repository must list only the upstream commits:\n%s", s)
	}
	for _, name := range []string{"current", "standalone"} {
		selectRepo(t, m, ids[name])
		if s := panelSection(m, "Incoming"); s != "" || m.incomingRead.pending != nil {
			t.Fatalf("%s has no incoming commits and needs no Git process:\n%s", name, s)
		}
	}

	m.repo(ids["standalone"]).Upstream = domain.Known[domain.UpstreamState]{}
	selectRepo(t, m, ids["behind"])
	keys(m, "U")
	drainIncoming(t, m)
	v := ansi.Strip(m.View())
	for _, want := range [][]string{{"│ behind ", m.icons.behind + "5", "just now"},
		{"│ diverged ", m.icons.behind + "5", "diverged"}, {"│ standalone ", m.icons.behind + "?", "state unknown"}} {
		if row := lineWith(t, v, want[0]); !strings.Contains(row, want[1]+" ") || !strings.Contains(row, " "+want[2]) {
			t.Fatalf("the confirmation must show the incoming count per repository and an unknown state as unknown:\n%s", v)
		}
	}
	if !strings.Contains(v, "upstream 5") || !strings.Contains(v, "… and 2 more") {
		t.Fatalf("the confirmation must list the incoming commits of the selected repository:\n%s", v)
	}

	keys(m, "y")
	pump(t, m)
	if tu.Git(t, behind, "rev-parse", "HEAD") != tu.Git(t, origin, "rev-parse", "HEAD") {
		t.Fatal("behind was not fast-forwarded")
	}
	m.opSelected, _ = row(t, m, ids["behind"])
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drainIncoming(t, m)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "upstream 6 unfetched") || !strings.Contains(v, "… and 3 more") {
		t.Fatalf("the operations view must list the commits the update applied:\n%s", v)
	}
}

// TestOutgoingCommitsWithRealRepositories checks the outgoing commits in the
// detail panel: listed for a branch that is ahead or diverged, between the
// incoming and the recent commits, not repeated among the recent commits,
// and dropped in a defined order when the panel is small.
func TestOutgoingCommitsWithRealRepositories(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Commit(t, origin, "b1.txt", "b1\n", "base one")
	tu.Commit(t, origin, "b2.txt", "b2\n", "base two")
	names := []string{"ahead", "one", "diverged", "current", "behind", "gone"}
	path := map[string]string{}
	for _, name := range names {
		tu.Git(t, base, "clone", "-q", origin, name)
		path[name] = filepath.Join(base, name)
	}
	path["standalone"] = tu.InitRepo(t, filepath.Join(base, "standalone"))
	for _, name := range []string{"ahead", "diverged"} {
		for _, n := range []string{"1", "2", "3", "4"} {
			tu.Commit(t, path[name], "l"+n+".txt", n+"\n", "local "+n)
		}
	}
	tu.Commit(t, path["one"], "only.txt", "only\n", "local only")
	gone := path["gone"]
	tu.Git(t, gone, "checkout", "-q", "-b", "feature")
	tu.Commit(t, gone, "f.txt", "f\n", "feature work")
	tu.Git(t, gone, "push", "-q", "-u", "origin", "feature")
	tu.Commit(t, gone, "g.txt", "g\n", "more feature work")
	tu.Git(t, gone, "push", "-q", "origin", "--delete", "feature")
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		tu.Commit(t, origin, "u"+n+".txt", n+"\n", "upstream "+n)
	}
	tu.Git(t, path["behind"], "fetch", "-q")
	tu.Git(t, path["diverged"], "fetch", "-q")

	cfg := config.Default()
	cfg.UI.IncomingCommits, cfg.UI.OutgoingCommits, cfg.UI.RecentCommits = 3, 3, 6
	for _, name := range append(names, "standalone") {
		cfg.Repositories = append(cfg.Repositories, config.Repository{Path: path[name], Enabled: true})
	}
	a := app.New("", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)
	ids := map[string]domain.RepositoryID{}
	for _, r := range m.repos {
		ids[filepath.Base(r.Path)] = r.ID
	}
	panel := func(n int) string {
		return ansi.Strip(strings.Join(m.detailLines(m.current(), 100).fit(n), "\n"))
	}

	selectRepo(t, m, ids["ahead"])
	s := panelSection(m, "Outgoing")
	for _, want := range []string{"local 4", "local 3", "local 2", "… and 1 more"} {
		if !strings.Contains(s, want) {
			t.Fatalf("a repository ahead of its upstream must list %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "base two") || panelSection(m, "Incoming") != "" {
		t.Fatalf("only the commits the upstream lacks are outgoing:\n%s", panel(100))
	}
	if r := panelSection(m, "Recent"); strings.Contains(r, "local 4") || !strings.Contains(r, "base two") {
		t.Fatalf("recent commits listed as outgoing must not be repeated:\n%s", r)
	}

	selectRepo(t, m, ids["one"])
	if s, r := panelSection(m, "Outgoing"), panelSection(m, "Recent"); !strings.Contains(s, "local only") || strings.Contains(s, "more") ||
		strings.Contains(r, "local only") || !strings.Contains(r, "base two") {
		t.Fatalf("a commit is listed once, as outgoing:\n%s", panel(100))
	}
	m.app.Config.UI.RecentCommits = 1
	if v := panel(100); strings.Contains(v, "Recent") || !strings.Contains(v, "local only") {
		t.Fatalf("without remaining recent commits, the section is omitted:\n%s", v)
	}
	m.app.Config.UI.RecentCommits = 6

	selectRepo(t, m, ids["diverged"])
	v := panel(100)
	if in, out, rec := strings.Index(v, "── Incoming "), strings.Index(v, "── Outgoing "), strings.Index(v, "── Recent "); out < 0 || !(out < in && in < rec) {
		t.Fatalf("outgoing commits must come before the incoming and the recent commits:\n%s", v)
	}
	if s := panelSection(m, "Outgoing"); !strings.Contains(s, "local 4") || strings.Contains(s, "upstream") {
		t.Fatalf("a diverged repository must list only the local commits as outgoing:\n%s", s)
	}
	// Shrinking the panel line by line drops the repository section first,
	// then the oldest recent commit, then incoming commits down to the
	// newest, then outgoing ones, in the reverse order of the risk.
	full := len(m.detailLines(m.current(), 100).fit(100))
	droppedAt := map[string]int{}
	for n := full; n > 0; n-- {
		v := panel(n)
		for _, s := range []string{"── Repository", "base one", "upstream 4", "local 2", "upstream 5", "local 4"} {
			if _, ok := droppedAt[s]; !ok && !strings.Contains(v, s) {
				droppedAt[s] = n
			}
		}
	}
	order := []string{"── Repository", "base one", "upstream 4", "local 2"}
	for i := 1; i < len(order); i++ {
		if !(droppedAt[order[i-1]] > droppedAt[order[i]]) {
			t.Errorf("%q must be dropped before %q: at %d and %d lines", order[i-1], order[i], droppedAt[order[i-1]], droppedAt[order[i]])
		}
	}
	for _, newest := range []string{"upstream 5", "local 4"} {
		if droppedAt[newest] >= droppedAt["local 2"] {
			t.Errorf("the newest commit %q must stay longer than older ones: dropped at %d lines", newest, droppedAt[newest])
		}
	}

	if r := m.repo(ids["gone"]); !r.Upstream.Value.Gone {
		t.Fatalf("the upstream of gone must be gone: %+v", r.Upstream.Value)
	}
	for _, name := range []string{"current", "behind", "standalone", "gone"} {
		selectRepo(t, m, ids[name])
		if s := panelSection(m, "Outgoing"); s != "" || m.outgoingRead.pending != nil {
			t.Fatalf("%s has no outgoing commits and needs no Git process:\n%s", name, s)
		}
	}

	m.app.Config.UI.OutgoingCommits = 0
	m.outgoing = map[outgoingKey]incomingEntry{}
	selectRepo(t, m, ids["ahead"])
	if s := panelSection(m, "Outgoing"); s != "" || m.outgoingRead.pending != nil {
		t.Fatalf("with outgoing_commits = 0, no list is shown and no Git process runs:\n%s", s)
	}
}

// TestUnpublishedCommitsWithRealRepositories checks the unpublished commits
// in the detail panel (#334): for a checked-out branch without upstream or
// with a gone one, the commits that no remote-tracking ref has stand in the
// place of the outgoing ones, with a count of those not listed, and recent
// commits do not repeat them. A refresh reads them again, since a fetch or
// a push moves the remote-tracking refs while HEAD stays, and the list
// stays visible until then. A repository without a remote has no such
// list.
func TestUnpublishedCommitsWithRealRepositories(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Commit(t, origin, "b1.txt", "b1\n", "base one")
	tu.Commit(t, origin, "b2.txt", "b2\n", "base two")
	path := map[string]string{}
	for _, name := range []string{"local", "gone"} {
		tu.Git(t, base, "clone", "-q", origin, name)
		path[name] = filepath.Join(base, name)
	}
	path["standalone"] = tu.InitRepo(t, filepath.Join(base, "standalone"))
	local := path["local"]
	tu.Git(t, local, "switch", "-q", "-c", "feature")
	for _, n := range []string{"1", "2", "3", "4"} {
		tu.Commit(t, local, "l"+n+".txt", n+"\n", "local "+n)
	}
	gone := path["gone"]
	tu.Git(t, gone, "switch", "-q", "-c", "topic")
	tu.Commit(t, gone, "t1.txt", "t1\n", "topic one")
	tu.Git(t, gone, "push", "-q", "-u", "origin", "topic")
	tu.Commit(t, gone, "t2.txt", "t2\n", "topic two")
	tu.Git(t, gone, "push", "-q", "origin", "--delete", "topic")
	tu.Git(t, gone, "fetch", "-q", "--prune")

	cfg := config.Default()
	cfg.UI.OutgoingCommits, cfg.UI.RecentCommits = 3, 6
	for _, name := range []string{"local", "gone", "standalone"} {
		cfg.Repositories = append(cfg.Repositories, config.Repository{Path: path[name], Enabled: true})
	}
	a := app.New("", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)
	ids := map[string]domain.RepositoryID{}
	for _, r := range m.repos {
		ids[filepath.Base(r.Path)] = r.ID
	}

	selectRepo(t, m, ids["local"])
	s := panelSection(m, "Unpublished")
	for _, want := range []string{"local 4", "local 3", "local 2", "… and 1 more"} {
		if !strings.Contains(s, want) {
			t.Fatalf("a branch without upstream must list %q as unpublished:\n%s", want, s)
		}
	}
	if strings.Contains(s, "base two") || panelSection(m, "Outgoing") != "" {
		t.Fatalf("only the commits that no remote has are unpublished:\n%s", s)
	}
	if r := panelSection(m, "Recent"); strings.Contains(r, "local 4") || !strings.Contains(r, "base two") {
		t.Fatalf("recent commits listed as unpublished must not be repeated:\n%s", r)
	}

	keys(m, "c")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "unpublished · 1 of 3") {
		t.Fatalf("the focused commit must name its list:\n%s", v)
	}
	keys(m, "esc")

	selectRepo(t, m, ids["gone"])
	if s := panelSection(m, "Unpublished"); !strings.Contains(s, "topic two") || !strings.Contains(s, "topic one") || strings.Contains(s, "base two") {
		t.Fatalf("a branch whose upstream is gone must list the commits that no remote has:\n%s", s)
	}

	selectRepo(t, m, ids["standalone"])
	if s := panelSection(m, "Unpublished"); s != "" || m.unpublishedRead.pending != nil {
		t.Fatalf("a repository without a remote has no unpublished commits and needs no Git process:\n%s", s)
	}

	selectRepo(t, m, ids["local"])
	if m.unpublishedRead.pending != nil {
		t.Fatal("a cached list must not be read again")
	}
	tu.Git(t, local, "push", "-q", "origin", "feature:elsewhere")
	keys(m, "r")
	if m.unpublishedRead.pending == nil {
		t.Fatal("a refresh must read the unpublished commits again")
	}
	if s := panelSection(m, "Unpublished"); !strings.Contains(s, "local 4") {
		t.Fatalf("the list must stay visible until it is read again:\n%s", s)
	}
	pump(t, m)
	drainIncoming(t, m)
	if s, r := panelSection(m, "Unpublished"), panelSection(m, "Recent"); s != "" || !strings.Contains(r, "local 4") {
		t.Fatalf("commits that a remote has since are no longer unpublished:\n%s\n%s", s, r)
	}

	// A read that is pending when the store is refreshed may have read the
	// refs before they moved, so it is replaced by a new one.
	m.dropUnpublished()
	m.Update(tickMsg{})
	before := m.unpublishedRead.pending
	if before == nil {
		t.Fatal("a list that is not cached must be read")
	}
	keys(m, "r")
	if p := m.unpublishedRead.pending; p == nil || p.batch == before.batch {
		t.Fatal("a refresh must replace a pending read of the unpublished commits")
	}
	pump(t, m)
	drainIncoming(t, m)
}

// TestUnpublishedCommitsWhenCountingFails checks that a failed count of the
// unpublished commits beyond the limit keeps the commits that were read and
// says that more are not counted, with the reason, instead of hiding the
// list behind the error.
func TestUnpublishedCommitsWhenCountingFails(t *testing.T) {
	tu.IsolateGit(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "git")
	script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in *\" rev-list --count \"*\" --remotes \"*) echo 'too slow' >&2; exit 1 ;; esac\nexec '%s' \"$@\"\n", real)
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Git(t, base, "clone", "-q", origin, "local")
	local := filepath.Join(base, "local")
	tu.Git(t, local, "switch", "-q", "-c", "feature")
	for _, n := range []string{"1", "2", "3", "4"} {
		tu.Commit(t, local, "l"+n+".txt", n+"\n", "local "+n)
	}

	cfg := config.Default()
	cfg.UI.OutgoingCommits = 3
	cfg.Repositories = []config.Repository{{Path: local, Enabled: true}}
	a := app.New("", cfg, git.New(exe))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)
	selectRepo(t, m, m.repos[0].ID)

	s := panelSection(m, "Unpublished")
	for _, want := range []string{"local 4", "local 3", "local 2", "… and more; counting unpublished commits failed: too slow"} {
		if !strings.Contains(s, want) {
			t.Fatalf("a failed count must keep the commits and name the reason, %q missing:\n%s", want, s)
		}
	}
	if strings.Contains(s, "unavailable") {
		t.Fatalf("the commits that were read are available:\n%s", s)
	}
}

// TestInteractiveFetchRetry checks that t hands a failed fetch over to the
// terminal and that the failure is forgotten once the user fetched there.
func TestInteractiveFetchRetry(t *testing.T) {
	tu.IsolateGit(t)
	path := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "api"))
	cfg := config.Default()
	cfg.Repositories = []config.Repository{{Path: path, Enabled: true}}
	a := app.New("", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)
	r := m.repos[0]

	offline(m)
	if n, ok := m.ops.Fetch(m.repos, []domain.Repository{r}); !ok {
		t.Fatal(n.Text)
	}
	m.mode, m.opSelected = modeOperations, 0
	keys(m, "t")
	if m.message != "select a failed fetch to retry it in the terminal" || m.ops.StoreActivity(r.StoreID) != "a fetch" {
		t.Fatalf("a running fetch must not be retried: message = %q", m.message)
	}

	setRow(m, 0, domain.StatusFailed, errors.New("authentication failed"))
	if _, ok := m.ops.LastResult(r.ID); !ok {
		t.Fatal("the failed fetch must be remembered")
	}
	keys(m, "t")
	if m.ops.StoreActivity(r.StoreID) != "an interactive session" {
		t.Fatalf("t must hand the failed fetch over to the terminal: message = %q", m.message)
	}
	m.Update(handoverDoneMsg{label: "git fetch", repo: r.ID, store: r.StoreID, fetch: true})
	pump(t, m)
	if m.message != "git fetch finished" || m.ops.StoreActivity(r.StoreID) != "" {
		t.Fatalf("message = %q, activity = %q", m.message, m.ops.StoreActivity(r.StoreID))
	}
	if _, ok := m.ops.LastResult(r.ID); ok {
		t.Fatal("a fetch in the terminal must replace the failed result")
	}
}

func TestLauncherMenu(t *testing.T) {
	m := newModel(t)
	api := m.current()
	api.Availability = domain.Available
	m.app.Launchers = launcher.NewCustom([]config.Launcher{
		{Name: "shell", Command: []string{"true"}}, {Name: "broken", Command: []string{"nope-xyz"}},
	})
	choose := func(item int) {
		m.mode, m.message, m.messageErr = modeNormal, "", false
		keys(m, "o")
		for range item {
			keys(m, "j")
		}
		keys(m, "enter")
	}

	// An item that cannot run keeps the menu open, as in the copy menu.
	choose(1)
	if !m.messageErr || !strings.HasPrefix(m.message, "broken: ") || m.mode != modeLaunchers {
		t.Errorf("broken launcher: message = %q", m.message)
	}

	offline(m)
	if n, ok := m.ops.Fetch(m.repos, []domain.Repository{*api}); !ok {
		t.Fatal(n.Text)
	}
	choose(0)
	if m.message != "a fetch is in progress for api" || m.ops.StoreActivity(api.StoreID) != "a fetch" {
		t.Errorf("a busy store must refuse the handover: message = %q", m.message)
	}
	setRow(m, 0, domain.StatusSucceeded, nil)
	choose(0)
	if m.messageErr || m.ops.StoreActivity(api.StoreID) != "an interactive session" {
		t.Errorf("the launcher must get the terminal: message = %q", m.message)
	}
}

func TestFailedTerminalRestoreQuits(t *testing.T) {
	m := newModel(t)
	store := m.current().StoreID
	m.ops.BeginHandover(store)
	_, cmd := m.Update(handoverDoneMsg{label: "lazygit", store: store, err: errors.New("tty lost"), fatal: true})
	if err := m.Err(); err == nil || err.Error() != "restoring the terminal after lazygit failed: tty lost" {
		t.Fatalf("Err() = %v", err)
	}
	if cmd == nil {
		t.Fatal("the program must quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok || m.ops.StoreActivity(store) != "" {
		t.Fatal("the program must quit and release the store")
	}
}

// TestDeleteMergedBranchesWithRealRepositories drives the preview and the
// deletion of merged branches: a merged and a rebase-merged branch are
// deleted, and a branch whose upstream was deleted without a merge is listed
// with its reason.
func TestDeleteMergedBranchesWithRealRepositories(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	up := filepath.Join(base, "up.git")
	tu.Git(t, "", "init", "-q", "--bare", up)
	clone := filepath.Join(base, "clone")
	tu.Git(t, "", "clone", "-q", up, clone)
	tu.Commit(t, clone, "a", "a\n", "init")
	tu.Git(t, clone, "push", "-q", "origin", "main")
	tu.Git(t, clone, "remote", "set-head", "origin", "--auto")
	for _, b := range []string{"done", "rebased", "dropped"} {
		tu.Git(t, clone, "switch", "-q", "-c", b, "main")
		tu.Commit(t, clone, b, b+"\n", b+" work")
		tu.Git(t, clone, "push", "-q", "-u", "origin", b)
	}
	tu.Git(t, clone, "switch", "-q", "main")
	tu.Git(t, clone, "merge", "-q", "--no-ff", "-m", "merge done", "done")
	tu.Git(t, clone, "push", "-q", "origin", "main")
	srv := filepath.Join(base, "server")
	tu.Git(t, "", "clone", "-q", up, srv)
	tu.Git(t, srv, "cherry-pick", "origin/rebased")
	tu.Git(t, srv, "push", "-q", "origin", "main", ":done", ":rebased", ":dropped")
	tu.Git(t, clone, "fetch", "-q", "--prune")

	cfg := config.Default()
	cfg.Repositories = []config.Repository{{Path: clone, Enabled: true, Family: "Work"}}
	client, version, err := git.Open(context.Background(), "git")
	if err != nil {
		t.Fatal(err)
	}
	// Older Git keeps the rebase-merged branch, with a reason naming 2.38.
	mergeTree := version.AtLeast(git.Version{Major: 2, Minor: 38})
	a := app.New("", cfg, client)
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)

	keys(m, "d")
	batch := m.cleanup.batch
	keys(m, "esc")
	if m.mode != modeNormal || m.cleanup != nil || m.routes[batch] != nil || m.ops.Batch() != nil {
		t.Fatal("Esc must close the preview, stop reading, and delete nothing")
	}

	keys(m, "d")
	if m.mode != modeCleanupPreview || !m.cleanupLoading() {
		t.Fatalf("d must open the preview and read the branches: mode=%v", m.mode)
	}
	keys(m, "enter")
	if m.mode != modeCleanupPreview || m.ops.Batch() != nil {
		t.Fatal("the preview must not be confirmed before the branches are read")
	}
	pump(t, m)
	v := ansi.Strip(m.View())
	// The reason is truncated after the columns; the merge column tells
	// the cases apart.
	head, dropped := "Delete 2 merged branches", "not merged"
	if !mergeTree {
		head, dropped = "Delete 1 merged branch", "unchecked"
	}
	if !strings.Contains(v, head) || !strings.Contains(v, "done") || !strings.Contains(v, "rebased") ||
		!strings.Contains(v, "dropped") || !strings.Contains(v, dropped) {
		t.Fatalf("preview:\n%s", v)
	}

	if mergeTree {
		// The rows are done and rebased, then dropped; the detail block
		// describes the selected row from the real repository.
		keys(m, "j")
		v := ansi.Strip(m.View())
		if !regexp.MustCompile(`origin/main had all its changes at [0-9a-f]{7}, by content`).MatchString(v) || !strings.Contains(v, "rebased work") ||
			!strings.Contains(v, "delete: compare-and-delete at") {
			t.Fatalf("detail of rebased:\n%s", v)
		}
		keys(m, "k")
	}

	keys(m, "y")
	if m.mode != modeOperations || m.ops.Batch() == nil || m.ops.Batch().Op != domain.OperationCleanup {
		t.Fatalf("a confirmed preview must start the deletion: mode=%v", m.mode)
	}
	pump(t, m)
	status := map[string]domain.OperationStatus{}
	for _, r := range m.ops.Batch().Rows {
		status[r.Branch] = r.Result.Status
	}
	rebased, deleted := domain.StatusSucceeded, []string{"done", "rebased"}
	if !mergeTree {
		rebased, deleted = domain.StatusSkipped, []string{"done"}
	}
	if len(status) != 3 || status["done"] != domain.StatusSucceeded || status["rebased"] != rebased ||
		status["dropped"] != domain.StatusSkipped {
		t.Fatalf("rows = %v", status)
	}
	for _, b := range deleted {
		if out, _ := tu.TryGit(clone, "rev-parse", "--verify", "-q", "refs/heads/"+b); out != "" {
			t.Fatalf("%s must be deleted", b)
		}
	}
	tu.Git(t, clone, "rev-parse", "--verify", "-q", "refs/heads/dropped")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "rebased") || !strings.Contains(v, "dropped") {
		t.Fatalf("the operations view must name the branches:\n%s", v)
	}
}

func TestCleanupPreviewHintsAtMissingFetch(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	up := filepath.Join(base, "up.git")
	tu.Git(t, "", "init", "-q", "--bare", up)
	clone := filepath.Join(base, "clone")
	tu.Git(t, "", "clone", "-q", up, clone)
	tu.Commit(t, clone, "a", "a\n", "init")
	tu.Git(t, clone, "push", "-q", "origin", "main")
	tu.Git(t, clone, "remote", "set-head", "origin", "--auto")
	tu.Git(t, clone, "fetch", "-q")
	local := tu.InitRepo(t, filepath.Join(base, "local"))

	cfg := config.Default()
	cfg.Repositories = []config.Repository{{Path: clone, Enabled: true}, {Path: local, Enabled: true}}
	client, _, err := git.Open(context.Background(), "git")
	if err != nil {
		t.Fatal(err)
	}
	a := app.New("", cfg, client)
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)

	// The hint names the key with the same targets as the one that opened
	// the preview; the cursor is on the clone.
	for key, fetch := range map[string]string{"d": "f", "D": "F"} {
		keys(m, key)
		pump(t, m)
		hint := "1 repository was not fetched since start; press " + fetch + " first"
		if v := ansi.Strip(m.View()); !strings.Contains(v, hint) {
			t.Fatalf("after %s, a repository fetched only before the start must be named, one without a remote not, with %s:\n%s", key, fetch, v)
		}
		keys(m, "esc")
	}

	keys(m, "F")
	pump(t, m)
	keys(m, "D")
	pump(t, m)
	if v := ansi.Strip(m.View()); strings.Contains(v, "not fetched since start") {
		t.Fatalf("no hint after a fetch:\n%s", v)
	}
}

// TestUpdateFastForwardsPinnedBranchesWithRealRepositories checks that the
// update confirmation lists a pinned branch that is not checked out, and
// that the confirmed update fast-forwards it in the same batch although the
// worktree has local changes.
func TestUpdateFastForwardsPinnedBranchesWithRealRepositories(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprintf("branches enabled %v", enabled), func(t *testing.T) {
			tu.IsolateGit(t)
			base := tu.Canonical(t, t.TempDir())
			origin := tu.InitRepo(t, filepath.Join(base, "origin"))
			tu.Git(t, base, "clone", "-q", origin, "clone")
			clone := filepath.Join(base, "clone")
			tu.Git(t, clone, "switch", "-q", "-c", "feature")
			tu.Commit(t, origin, "new.txt", "new\n", "upstream change")
			tu.Git(t, clone, "fetch", "-q")
			tu.Commit(t, origin, "newer.txt", "newer\n", "upstream change after the fetch")
			tu.WriteFile(t, filepath.Join(clone, "README"), "local edit\n")
			before := tu.Git(t, clone, "rev-parse", "main")

			cfg := config.Default()
			cfg.Branches.Enabled = enabled
			cfg.Repositories = []config.Repository{{Path: clone, Enabled: true}}
			a := app.New("", cfg, git.New("git"))
			t.Cleanup(a.Close)
			m := New(a, testVersion)
			m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
			m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
			pump(t, m)

			keys(m, "U")
			v := ansi.Strip(m.View())
			if listed := strings.Contains(v, "main") && strings.Contains(v, "↓1"); listed != enabled {
				t.Fatalf("pinned branch listed = %v:\n%s", listed, v)
			}
			if enabled && !strings.Contains(v, "Pinned branches that are not checked out") {
				t.Fatalf("the confirmation must explain the branch rows:\n%s", v)
			}
			keys(m, "y")
			pump(t, m)
			if !enabled {
				b := m.ops.Batch()
				if len(b.Rows) != 1 || b.Rows[0].Branch != "" || tu.Git(t, clone, "rev-parse", "main") != before {
					t.Fatalf("without branch state, only the blocked repository is listed: %+v", b.Rows)
				}
				return
			}
			b := m.ops.Batch()
			if b.Op != domain.OperationUpdate || len(b.Rows) != 2 {
				t.Fatalf("batch = %s %+v", b.Op, b.Rows)
			}
			if got, want := tu.Git(t, clone, "rev-parse", "main"), tu.Git(t, origin, "rev-parse", "main"); got != want {
				t.Fatalf("main = %s, want the fetched %s", got, want)
			}
			if head := tu.Git(t, clone, "symbolic-ref", "--short", "HEAD"); head != "feature" {
				t.Fatalf("HEAD = %s", head)
			}
			if !strings.Contains(ansi.Strip(m.View()), "main") {
				t.Fatalf("the operations view must name the branch:\n%s", ansi.Strip(m.View()))
			}
			if len(m.repo(m.repos[0].ID).Branches.Value) != 0 {
				t.Fatalf("after the update main needs no attention: %+v", m.repo(m.repos[0].ID).Branches.Value)
			}
		})
	}
}

// TestUpdateReasonsWithRealRepositories checks the labels in the rows of the
// update confirmation and the full text of the selected row, including the
// error of a failed inspection.
func TestUpdateReasonsWithRealRepositories(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	for _, name := range []string{"corrupt", "detached", "diverged"} {
		tu.Git(t, base, "clone", "-q", origin, name)
	}
	tu.Commit(t, origin, "up.txt", "up\n", "upstream work")
	for _, name := range []string{"detached", "diverged"} {
		tu.Git(t, filepath.Join(base, name), "fetch", "-q")
	}
	tu.Commit(t, filepath.Join(base, "diverged"), "local.txt", "local\n", "local work")
	tu.Git(t, filepath.Join(base, "detached"), "switch", "-q", "--detach")
	tu.WriteFile(t, filepath.Join(base, "corrupt", ".git", "index"), "not an index")

	cfg := config.Default()
	for _, name := range []string{"corrupt", "detached", "diverged"} {
		cfg.Repositories = append(cfg.Repositories, config.Repository{Path: filepath.Join(base, name), Enabled: true})
	}
	a := app.New("", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)
	keys(m, "U")
	if m.mode != modeUpdatePreview || len(m.preview.skip) != 3 {
		t.Fatalf("mode = %v, preview = %+v", m.mode, m.preview)
	}
	v := ansi.Strip(m.View())
	for _, want := range [][]string{{"│ corrupt ", "state unknown"}, {"│ detached ", "detached HEAD"},
		{"│ diverged ", "diverged"}} {
		// A repository can also have a row of its pinned branch; the row of
		// the repository ends with its label.
		if !slices.ContainsFunc(strings.Split(v, "\n"), func(row string) bool {
			return strings.Contains(row, want[0]) && strings.HasSuffix(strings.TrimRight(row, " │"), " "+want[1])
		}) {
			t.Fatalf("row %q must end with %q:\n%s", want[0], want[1], v)
		}
	}
	m.overlayIdx = slices.IndexFunc(m.preview.items(), func(it previewItem) bool { return it.name() == "corrupt" })
	if v := ansi.Strip(m.View()); !strings.Contains(v, "reason    state is unknown: inspection failed: fatal: .git/index: index file") {
		t.Fatalf("the selected row must show the error of the inspection:\n%s", v)
	}
}

// TestCleanupPreviewListsAReportedUnmergedBranch checks that a branch that
// the detail panel reports, but that is not merged, is listed in the
// cleanup preview with its reason instead of an empty list (#111).
func TestCleanupPreviewListsAReportedUnmergedBranch(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	up := filepath.Join(base, "up.git")
	tu.Git(t, "", "init", "-q", "--bare", up)
	clone := filepath.Join(base, "clone")
	tu.Git(t, "", "clone", "-q", up, clone)
	tu.Commit(t, clone, "a", "a\n", "init")
	tu.Git(t, clone, "push", "-q", "origin", "main")
	tu.Git(t, clone, "remote", "set-head", "origin", "--auto")
	tu.Git(t, clone, "switch", "-q", "-c", "feature/wip")
	tu.Commit(t, clone, "b", "b\n", "work in progress")
	tu.Git(t, clone, "switch", "-q", "main")

	cfg := config.Default()
	cfg.Repositories = []config.Repository{{Path: clone, Enabled: true}}
	client, _, err := git.Open(context.Background(), "git")
	if err != nil {
		t.Fatal(err)
	}
	a := app.New("", cfg, client)
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "feature/wip") {
		t.Fatalf("the detail panel must report the branch:\n%s", v)
	}

	keys(m, "d")
	pump(t, m)
	l := cleanupLine(t, m, "feature/wip")
	if !regexp.MustCompile(`│ clone\s+feature/wip\s+none\s+not merged\s+.*not merged`).MatchString(l) {
		t.Fatalf("row = %q", l)
	}
}

// TestCommitBoxWithRealRepository focuses a recent commit and reads its
// message, statistic, and files.
func TestCommitBoxWithRealRepository(t *testing.T) {
	tu.IsolateGit(t)
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.WriteFile(t, filepath.Join(repo, "README"), "init\nmore\n")
	tu.WriteFile(t, filepath.Join(repo, "docs", "guide.md"), "one\ntwo\nthree\n")
	tu.Git(t, repo, "add", "-A")
	tu.Git(t, repo, "commit", "-q", "-m", "Write the guide", "-m", "The body explains why the guide exists and is long enough to be wrapped in the box.")
	cfg := config.Default()
	cfg.Repositories = []config.Repository{{Path: repo, Enabled: true}}
	a := app.New("", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)
	drainIncoming(t, m)

	keys(m, "c")
	deadline := time.Now().Add(30 * time.Second)
	for m.commitRead.pending != nil {
		m.Update(eventsMsg{events: tu.Next(t, deadline, "the commit details", m.app.Scheduler.Events.Next)})
	}
	v := ansi.Strip(m.View())
	for _, want := range []string{"Write the guide", "The body explains why", "long enough to be", "box.", "Test",
		"+4 −0 · 2 files", "docs/guide.md", "HEAD -> main"} {
		if !strings.Contains(v, want) {
			t.Errorf("the commit box lacks %q:\n%s", want, v)
		}
	}
}

// TestRefreshShowsARepositoryThatFellBehindOutsideTheFilter checks the
// workflow of a scheduled fetch outside headquarters: with is:behind, a
// repository that a fetch by another tool put behind appears after r,
// although the filter hid it before.
func TestRefreshShowsARepositoryThatFellBehindOutsideTheFilter(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	upstream := tu.InitRepo(t, filepath.Join(base, "upstream"))
	var clones []string
	for _, name := range []string{"api", "web"} {
		clone := filepath.Join(base, name)
		tu.Git(t, "", "clone", "-q", upstream, clone)
		clones = append(clones, clone)
	}
	cfg := config.Default()
	for _, c := range clones {
		cfg.Repositories = append(cfg.Repositories, config.Repository{Path: c, Enabled: true})
	}
	a := app.New("", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)
	m.filter.Text = "is:behind"
	m.recompute()
	if got := names(m); got != "" {
		t.Fatalf("no repository is behind yet: %q", got)
	}

	tu.Commit(t, upstream, "new.txt", "new\n", "new work")
	tu.Git(t, clones[1], "fetch", "-q")
	keys(m, "r")
	pump(t, m)
	if got := names(m); got != "web" {
		t.Errorf("after r, is:behind shows %q, want web", got)
	}
	if h := ansi.Strip(m.headerLine()); !strings.Contains(h, "2 behind 1") {
		t.Errorf("the counter must count web: %q", h)
	}
}

// TestCommitBoxShowsRefsMovedBeforeARefresh checks that the box of a
// focused commit shows a tag created on it once the repository is
// refreshed: the refs at a commit move without the commit changing.
func TestCommitBoxShowsRefsMovedBeforeARefresh(t *testing.T) {
	tu.IsolateGit(t)
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	cfg := config.Default()
	cfg.Repositories = []config.Repository{{Path: repo, Enabled: true}}
	a := app.New("", cfg, git.New("git"))
	t.Cleanup(a.Close)
	m := New(a, testVersion)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m.Update(inventoryMsg{result: a.LoadInventory(context.Background())})
	pump(t, m)
	drainIncoming(t, m)
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for m.commitRead.pending != nil || m.pendingInspect() > 0 {
			m.Update(eventsMsg{events: tu.Next(t, deadline, "the commit details", m.app.Scheduler.Events.Next)})
		}
	}

	keys(m, "c")
	wait()
	if v := ansi.Strip(m.View()); !strings.Contains(v, "HEAD -> main") {
		t.Fatalf("the commit box must show the refs of the commit:\n%s", v)
	}
	tu.Git(t, repo, "tag", "v9.9.9")
	keys(m, "r")
	wait()
	if v := ansi.Strip(m.View()); !strings.Contains(v, "tag: v9.9.9") {
		t.Errorf("after a refresh the commit box must show the tag created on the commit:\n%s", v)
	}
}
