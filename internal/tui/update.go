package tui

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/config"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/jobs"
	"github.com/mmo-con/headquarters/internal/launcher"
)

// Toast durations for informational and error messages.
const (
	toastInfo  = 4 * time.Second
	toastError = 10 * time.Second
	spinEvery  = 100 * time.Millisecond
)

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := m.update(msg)
	m.reportStartup()
	m.requestHistory()
	m.requestIncoming()
	m.requestOutgoing()
	m.requestUnpublished()
	m.syncFocus()
	m.closeMovedMenu()
	m.followMenuInspection()
	m.requestCommit()
	m.requestDiff()
	m.requestRenderer()
	return m, tea.Batch(cmd, m.housekeeping())
}

// housekeeping starts the spinner while work is pending and schedules the
// expiry of the current message.
func (m *Model) housekeeping() tea.Cmd {
	var cmds []tea.Cmd
	if m.busy() && !m.spinning {
		m.spinning = true
		cmds = append(cmds, tea.Tick(spinEvery, func(time.Time) tea.Msg { return spinMsg{} }))
	}
	if m.message != "" && m.msgTimer != m.msgSeq {
		m.msgTimer = m.msgSeq
		seq, d := m.msgSeq, toastInfo
		if m.messageErr {
			d = toastError
		}
		cmds = append(cmds, tea.Tick(d, func(time.Time) tea.Msg { return toastExpiredMsg{seq: seq} }))
	}
	return tea.Batch(cmds...)
}

// reportStartup shows once how long loading and inspecting the first
// inventory took, unless a message such as a configuration warning is shown.
func (m *Model) reportStartup() {
	if m.startupReported || m.loadingInventory || m.pendingInspect() > 0 {
		return
	}
	m.startupReported = true
	if m.message == "" {
		noun := "repositories"
		if len(m.repos) == 1 {
			noun = "repository"
		}
		m.setMessage(fmt.Sprintf("loaded %d %s in %s", len(m.repos), noun, shortDuration(m.now().Sub(m.started))))
	}
}

// shortDuration formats d as milliseconds below one second, else as seconds
// with one decimal.
func shortDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1f s", d.Seconds())
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case spinMsg:
		m.frame++
		if m.busy() {
			return m, tea.Tick(spinEvery, func(time.Time) tea.Msg { return spinMsg{} })
		}
		m.spinning = false
		return m, nil
	case toastExpiredMsg:
		if msg.seq == m.msgSeq {
			m.message = ""
		}
		return m, nil
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.adjustRepoViewport()
		return m, nil
	case tickMsg:
		return m, tick()
	case inventoryMsg:
		m.applyInventory(msg)
		return m, nil
	case reloadFailedMsg:
		m.loadingInventory = false
		m.setError("configuration not reloaded: " + firstLine(msg.err.Error()))
		m.reloadErr = msg.err.Error()
		return m, nil
	case eventsMsg:
		m.applyEvents(msg.events)
		return m, m.waitEvents()
	case handoverDoneMsg:
		return m, m.finishHandover(msg)
	case copyDoneMsg:
		m.finishCopy(msg)
		return m, nil
	case tea.KeyMsg:
		return m, m.handleKey(msg)
	}
	return m, nil
}

func (m *Model) applyInventory(msg inventoryMsg) {
	m.loadingInventory = false
	if msg.loaded != nil {
		// A changed default view takes effect; otherwise the view the user
		// switched to with v is kept.
		if view := msg.loaded.Config.UI.View; view != m.app.Config.UI.View {
			m.tree = view == config.ViewTree
		}
		// Likewise for the sort order chosen with s.
		if sort := msg.loaded.Config.UI.Sort; sort != m.app.Config.UI.Sort {
			m.sortKey = configuredSort(msg.loaded.Config.UI)
		}
		// And for the detail panel hidden or shown with i.
		if shown := msg.loaded.Config.UI.DetailPanel; shown != m.app.Config.UI.DetailPanel {
			m.detailsHidden = !shown
		}
		// And for the families expanded at runtime.
		if !sameFamilies(msg.loaded.Config.UI.ExpandedFamilies, m.app.Config.UI.ExpandedFamilies) {
			m.expanded = map[domain.FamilyID]bool{}
		}
		m.app.Activate(msg.loaded)
	}
	m.restyle()
	m.repos = msg.result.Repositories
	m.warnings = append(slices.Clone(msg.result.Warnings), m.app.ExpandedFamilyWarnings(msg.result.Repositories)...)
	m.reloadErr = ""
	m.index = make(map[domain.RepositoryID]int, len(m.repos))
	for i, r := range m.repos {
		m.index[r.ID] = i
	}
	for id := range m.marks {
		if _, ok := m.index[id]; !ok {
			delete(m.marks, id)
		}
	}
	m.rebuildFamilies()
	m.recompute()
	for _, id := range m.inspections.Forget() {
		m.forget(id)
	}
	m.ops.DropUpdate()
	m.historyRead.end(m)
	m.history = map[domain.RepositoryID]historyEntry{}
	m.dropIncoming()
	m.dropOutgoing()
	m.dropUnpublished()
	m.dropCommits()
	m.dropCleanup()
	m.refresh(m.allIDs())
	if len(m.warnings) > 0 {
		m.setError(fmt.Sprintf("%d configuration warning(s); press e for details", len(m.warnings)))
	}
}

func (m *Model) applyEvents(events []jobs.Event) {
	reinspect := map[domain.RepositoryID]bool{}
	final := false
	for _, ev := range events {
		if r := m.routes[ev.BatchID]; r != nil {
			r(ev, reinspect)
			final = final || ev.Result.Status.Final()
		}
	}
	if len(reinspect) > 0 {
		ids := make([]domain.RepositoryID, 0, len(reinspect))
		for id := range reinspect {
			ids = append(ids, id)
		}
		m.ops.AwaitInspection(m.refresh(ids))
	}
	// Filter and sorting depend on inspections and on the results of
	// finished operations only; a queued or running operation shows in the
	// State column, which reads it when the table is rendered.
	if final {
		app.RefreshStoreFetchTimes(m.repos)
		m.recompute()
	}
	m.advanceUpdate()
}

// applyBatchEvent passes an event of a fetch, update, or cleanup batch to the
// operations. The route ends with the batch.
func (m *Model) applyBatchEvent(ev jobs.Event, reinspect map[domain.RepositoryID]bool) {
	ids, summary := m.ops.Handle(ev)
	for _, id := range ids {
		reinspect[id] = true
	}
	m.notify(summary)
	if b := m.ops.Batch(); b == nil || b.ID != ev.BatchID || b.Done() {
		delete(m.routes, ev.BatchID)
	}
}

// advanceUpdate starts a confirmed update once its fetch and the following
// inspections are finished. No dialog opens here, because a key pressed for
// the current view would then confirm it; an open operations view shows the
// new batch.
func (m *Model) advanceUpdate() {
	n, started := m.ops.Advance(m.repos, m.inspections.Running)
	m.notify(n)
	if started {
		m.showBatch(false)
	}
}

// showBatch selects the first row of a new batch in the operations view; open
// opens the view, otherwise only an open view is updated.
func (m *Model) showBatch(open bool) {
	if open || m.mode == modeOperations {
		m.mode, m.opSelected = modeOperations, m.firstOpRow()
	}
}

// openUpdatePreview shows the confirmation of an update of targets with their
// current state; Esc returns to ret.
func (m *Model) openUpdatePreview(targets []domain.Repository, hidden int, ret mode) {
	p := &updatePreview{hidden: hidden, ret: ret, targets: make([]domain.RepositoryID, 0, len(targets))}
	for _, r := range targets {
		p.targets = append(p.targets, r.ID)
	}
	p.ok, p.skip = m.ops.Plan(targets)
	p.branches = m.ops.PlanBranches(m.repos, targets)
	m.preview = p
	m.mode, m.overlayIdx = modeUpdatePreview, 0
}

// closePreview closes the update confirmation.
func (m *Model) closePreview() {
	m.mode = m.preview.ret
	if m.mode == modeDetail {
		// The focus can have left the panel meanwhile.
		m.mode = m.focusReturn()
	}
	m.preview = nil
}

func (m *Model) handleKey(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	if key == "ctrl+c" {
		return m.quit()
	}
	if m.confirmQuit {
		return m.keyConfirmQuit(key)
	}
	switch m.mode {
	case modeFilter:
		return m.keyFilter(msg)
	case modeFamily:
		m.keyFamily(msg)
		return nil
	case modeHelp:
		switch {
		case key == "tab":
			m.turnHelpPage(1)
		case key == "shift+tab":
			m.turnHelpPage(-1)
		case m.scrollDialog(key):
		case key == "?" || key == "q" || key == "esc":
			m.mode = m.focusReturn()
		}
		return nil
	case modeError:
		return m.keyError(key)
	case modeSort:
		return m.keySort(key)
	case modeOperations:
		return m.keyOperations(key)
	case modeUpdatePreview:
		return m.keyUpdatePreview(key)
	case modeCleanupPreview:
		return m.keyCleanupPreview(key)
	case modeLaunchers:
		return m.keyLaunchers(key)
	case modeCopy:
		return m.keyCopy(key)
	case modeDetail:
		return m.keyDetail(key)
	}
	return m.keyNormal(key)
}

func (m *Model) keyNormal(key string) tea.Cmd {
	switch key {
	case "q":
		return m.quit()
	case "j", "down":
		m.moveRepoCursor(m.cursor + 1)
	case "k", "up":
		m.moveRepoCursor(m.cursor - 1)
	case "g", "home":
		m.moveRepoCursor(0)
	case "G", "end":
		m.moveRepoCursor(len(m.rows) - 1)
	case "pgdown":
		m.moveRepoCursor(m.cursor + m.pageSize())
	case "pgup":
		m.moveRepoCursor(m.cursor - m.pageSize())
	case "/":
		m.mode, m.filterStart = modeFilter, m.currentRow()
	case "esc":
		if m.filter.Text != "" {
			m.filter.Text = ""
			m.recompute()
		}
	case "tab":
		m.focusItems()
	case "shift+tab":
		m.focusLastSection()
	case "t":
		m.mode, m.overlayIdx, m.familyQuery = modeFamily, m.familyIdx, ""
	case "i":
		m.detailsHidden = !m.detailsHidden
		m.adjustRepoViewport()
	case "v":
		m.tree = !m.tree
		m.recompute()
	case "s":
		m.mode, m.overlayIdx = modeSort, int(m.sortKey)
	case "r":
		// r updates the view, not a selection: repositories hidden by the
		// filter or in collapsed families count in the header and the
		// family rows, and a fetch by another tool may have changed them.
		if len(m.repos) == 0 {
			m.setMessage("no repositories to refresh")
			return nil
		}
		m.refresh(m.allIDs())
		m.setMessage(fmt.Sprintf("refreshing %d %s", len(m.repos), plural(len(m.repos), "repository", "repositories")))
	case "R":
		if m.loadingInventory {
			m.setMessage("the inventory is still loading")
			return nil
		}
		if m.ops.UpdatePending() {
			m.setMessage("an update is waiting for its fetch; reload afterward")
			return nil
		}
		m.loadingInventory = true
		m.setMessage("reloading configuration and rebuilding inventory")
		return m.reload()
	case "e":
		m.openMenu(modeError)
	case "b":
		m.openOperations()
	case "?":
		m.openHelp()
	case "1", "2", "3", "4", "5", "6", "7", "8":
		q := m.quickFilters()[key[0]-'1']
		if strings.TrimSpace(m.filter.Text) == q.token {
			m.filter.Text = ""
		} else {
			m.filter.Text = q.token
		}
		m.recompute()
	case "enter":
		if row := m.currentRow(); row.count > 0 {
			m.setExpanded(row.family, !m.isExpanded(row.family))
			m.recompute()
			return nil
		}
		return m.openGitClient(m.current())
	case "l", "right":
		if row := m.currentRow(); m.tree && row.count > 0 {
			m.setExpanded(row.family, true)
			m.recompute()
		}
	case "h", "left":
		// On a repository, the family row keeps the cursor after recompute.
		if row := m.currentRow(); m.tree && (row.count > 0 || row.id != "") {
			m.setExpanded(row.family, false)
			m.recompute()
		}
	case "z":
		if m.tree {
			anyExpanded := false
			for _, row := range m.rows {
				anyExpanded = anyExpanded || (row.count > 0 && m.isExpanded(row.family))
			}
			for _, f := range m.families {
				m.setExpanded(f, !anyExpanded)
			}
			m.recompute()
		}
	case "[":
		if m.tree {
			m.moveToFamilyRow(-1)
		}
	case "]":
		if m.tree {
			m.moveToFamilyRow(1)
		}
	case "o":
		m.openLaunchers()
	case "y":
		m.openCopy()
	case "c":
		m.focusItems()
	case " ":
		if row := m.currentRow(); row.count > 0 {
			m.toggleFamilyMarks(row.family)
			m.moveRepoCursor(m.cursor + 1)
		} else if r := m.current(); r != nil {
			if m.marks[r.ID] {
				delete(m.marks, r.ID)
			} else {
				m.marks[r.ID] = true
			}
			m.moveRepoCursor(m.cursor + 1)
		}
	case "a":
		if len(m.visible) == 0 {
			m.setMessage(m.noTargetText())
		}
		for _, id := range m.visible {
			m.marks[id] = true
		}
	case "A":
		m.marks = map[domain.RepositoryID]bool{}
		m.recompute()
	case "f", "F":
		if targets, hidden := m.batchTargets(key == "F"); len(targets) > 0 {
			m.startFetch(targets, hidden)
		}
	case "u", "U":
		if targets, hidden := m.batchTargets(key == "U"); len(targets) > 0 {
			m.openUpdatePreview(targets, hidden, modeNormal)
		}
	case "d", "D":
		if m.loadingInventory {
			m.setMessage("the inventory is still loading")
			return nil
		}
		if targets, hidden := m.batchTargets(key == "D"); len(targets) > 0 {
			m.openCleanupPreview(targets, hidden, key == "D")
		}
	}
	return nil
}

// quit ends the program. While a batch runs, it asks first,
// because quitting cancels the batch.
func (m *Model) quit() tea.Cmd {
	if m.confirmQuit || !m.ops.Running() {
		return tea.Quit
	}
	m.confirmQuit = true
	return nil
}

func (m *Model) keyConfirmQuit(key string) tea.Cmd {
	switch key {
	case "enter", "y", "q":
		return tea.Quit
	case "esc", "n":
		m.confirmQuit = false
	}
	return nil
}

func (m *Model) keyFilter(msg tea.KeyMsg) tea.Cmd {
	switch msg.Type {
	case tea.KeyEnter:
		m.mode = modeNormal
		if err := app.ValidateFilter(m.filter.Text, true); err != nil {
			msg, _, _ := strings.Cut(err.Error(), ";")
			m.setError("filter: " + msg)
		}
		// The cursor keeps the row it shows, also if an inspection has
		// changed the order of the matches since the last character.
		m.recompute()
		return nil
	case tea.KeyEsc:
		m.filter.Text = ""
		m.mode = modeNormal
	case tea.KeyTab:
		m.completeFilter()
	default:
		if !editQuery(&m.filter.Text, msg) {
			return nil
		}
	}
	m.recomputeTyped()
	return nil
}

func editQuery(query *string, msg tea.KeyMsg) bool {
	switch msg.Type {
	case tea.KeyBackspace:
		if r := []rune(*query); len(r) > 0 {
			*query = string(r[:len(r)-1])
		}
	case tea.KeyCtrlU:
		*query = ""
	case tea.KeySpace:
		*query += " "
	case tea.KeyRunes:
		*query += string(msg.Runes)
	default:
		return false
	}
	return true
}

func (m *Model) keyFamily(msg tea.KeyMsg) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
	case tea.KeyEnter:
		choices := m.familyChoices()
		if len(choices) > 0 {
			m.familyIdx = choices[m.overlayIdx]
			m.recompute()
			m.mode = modeNormal
		}
	case tea.KeyUp, tea.KeyDown:
		m.moveOverlay(msg.String(), len(m.familyChoices()))
	default:
		if editQuery(&m.familyQuery, msg) {
			m.overlayIdx = 0
		}
	}
}

// moveOpRow moves the selection of the operations view in display order.
// The selection is the index of a batch row, so it stays on the same
// repository when the row moves to another status group.
func (m *Model) moveOpRow(key string) bool {
	order := m.opOrder()
	pos := max(slices.Index(order, m.opSelected), 0)
	switch key {
	case "j", "down":
		pos = min(pos+1, len(order)-1)
	case "k", "up":
		pos = max(pos-1, 0)
	default:
		return false
	}
	if len(order) > 0 {
		m.opSelected = order[pos]
	}
	return true
}

func (m *Model) moveOverlay(key string, n int) bool {
	switch key {
	case "j", "down":
		if m.overlayIdx++; m.overlayIdx >= n {
			m.overlayIdx = 0
		}
	case "k", "up":
		if m.overlayIdx--; m.overlayIdx < 0 {
			m.overlayIdx = max(n-1, 0)
		}
	default:
		return false
	}
	return true
}

func (m *Model) keySort(key string) tea.Cmd {
	if m.moveOverlay(key, len(app.SortKeys)) {
		return nil
	}
	if i := slices.IndexFunc(config.SortOrders, func(name string) bool { return name[:1] == key }); i >= 0 {
		m.overlayIdx, key = i, "enter"
	}
	switch key {
	case "enter":
		m.sortKey = app.SortKeys[m.overlayIdx]
		m.recompute()
		m.mode = modeNormal
	case "esc", "q", "s":
		m.mode = modeNormal
	}
	return nil
}

func (m *Model) keyError(key string) tea.Cmd {
	if m.scrollDialog(key) {
		return nil
	}
	switch key {
	case "esc", "q", "e":
		m.mode = m.focusReturn()
	case "t":
		if r := m.current(); r != nil && m.fetchFailed(r) {
			m.mode = m.focusReturn()
			return m.interactiveFetch(*r)
		}
	}
	return nil
}

// fetchFailed reports whether the last operation of r is a failed fetch,
// which a fetch in the terminal can retry, for example with a passphrase.
func (m *Model) fetchFailed(r *domain.Repository) bool {
	last := m.lastOp(r.ID)
	return last != nil && last.Operation == domain.OperationFetch && last.Status == domain.StatusFailed
}

// openOperations opens the operations view, or says that there is no batch
// to show.
func (m *Model) openOperations() {
	if m.ops.Batch() == nil {
		m.setMessage("no operations yet")
		return
	}
	m.mode, m.opSelected = modeOperations, m.firstOpRow()
}

func (m *Model) keyOperations(key string) tea.Cmd {
	if m.moveOpRow(key) {
		return nil
	}
	switch key {
	case "esc", "q", "b":
		m.mode = m.focusReturn()
	case "c":
		update, batch := m.ops.Cancel()
		if update {
			m.setMessage("update cancelled")
		}
		if batch && !update {
			m.setMessage("cancelling batch")
		}
	case "x":
		n, started := m.ops.Retry()
		m.notify(n)
		if started {
			m.showBatch(true)
		}
	case "enter":
		b := m.ops.Batch()
		if b == nil || m.opSelected >= len(b.Rows) {
			return nil
		}
		cmd := m.openGitClient(m.repo(b.Rows[m.opSelected].Job.RepositoryID))
		if cmd != nil {
			m.visit = &visit{batch: b, row: m.opSelected}
		}
		return cmd
	case "u":
		targets, n := m.ops.NotUpdated(m.repos)
		m.notify(n)
		if len(targets) > 0 {
			m.openUpdatePreview(targets, 0, modeOperations)
		}
	case "t":
		b := m.ops.Batch()
		if b == nil || m.opSelected >= len(b.Rows) {
			return nil
		}
		row := b.Rows[m.opSelected]
		if row.Job.Operation != domain.OperationFetch || row.Result.Status != domain.StatusFailed {
			m.setError("select a failed fetch to retry it in the terminal")
			return nil
		}
		if r := m.repo(row.Job.RepositoryID); r != nil {
			return m.interactiveFetch(*r)
		}
	}
	return nil
}

func (m *Model) keyUpdatePreview(key string) tea.Cmd {
	if m.moveOverlay(key, len(m.preview.ok)+len(m.preview.skip)+len(m.preview.branches)) {
		return nil
	}
	switch key {
	case "enter", "y":
		m.startUpdate()
	case "esc", "n", "q":
		m.closePreview()
	}
	return nil
}

// startUpdate fetches the targets of the confirmed update; the operations
// start the update itself once the fetch and the following inspections are
// finished.
func (m *Model) startUpdate() {
	if !m.ops.Running() && m.loadingInventory {
		m.setError("the inventory is still loading")
		return
	}
	n, started := m.ops.ConfirmUpdate(m.repos, m.preview.targets)
	m.notify(n)
	if n.Error {
		return
	}
	m.closePreview()
	if started {
		m.showBatch(true)
	}
}

// menuLaunchers returns the entries of the launcher menu: the repository
// launchers, and on a focused commit the commit launchers after them,
// followed by the file launchers once a file of the commit is selected, or
// on a focused file the file launchers, each in the order of the
// configuration, without the launchers for other hosts.
func (m *Model) menuLaunchers() []launcher.Custom { return m.launchersFor(m.launcherHost(), false) }

// launcherHost is the host of the primary remote of the selection, or "".
func (m *Model) launcherHost() string {
	if r := m.current(); r != nil && r.PrimaryRemote != nil {
		return launcher.Host(r.PrimaryRemote.URL)
	}
	return ""
}

// launchersFor returns the entries of the menu for a repository on host,
// or for any host.
func (m *Model) launchersFor(host string, anyHost bool) []launcher.Custom {
	var repo, commit, file []launcher.Custom
	for _, l := range m.app.Launchers {
		switch {
		case !anyHost && !l.ForHost(host):
		case l.ForCommits():
			commit = append(commit, l)
		case l.ForFiles():
			file = append(file, l)
		default:
			repo = append(repo, l)
		}
	}
	switch {
	case m.focus.commitID() != "":
		repo = append(repo, commit...)
		if _, ok := m.selectedFile(m.current()); ok {
			repo = append(repo, file...)
		}
		return repo
	case m.focus.change() != nil:
		return append(repo, file...)
	}
	return repo
}

// launcherValues returns the value of every placeholder of
// config.LauncherPlaceholders for r and the focused item, and why a
// placeholder has none. A test checks that it leaves out none, which would
// reach the program as an empty argument.
func (m *Model) launcherValues(r *domain.Repository) (launcher.Values, map[string]string) {
	// Path is also the working directory of every launcher, so it keeps its
	// value; only the placeholders refuse a control character of a directory
	// name. Both are absolute, so they never start with a dash.
	v := launcher.Values{config.PlaceholderPath: r.Location.WorktreeRoot, config.PlaceholderWorkspace: r.WorkspaceDir()}
	missing := map[string]string{}
	_, missing[config.PlaceholderPath] = argumentValue("path", v[config.PlaceholderPath])
	_, missing[config.PlaceholderWorkspace] = argumentValue("workspace", v[config.PlaceholderWorkspace])
	v[config.PlaceholderWebURL], missing[config.PlaceholderWebURL] = webURL(r)
	// A launcher with {commit} is offered only on a focused commit, so the
	// placeholder never lacks its value.
	v[config.PlaceholderCommit] = ""
	if m.focus != nil {
		v[config.PlaceholderCommit] = m.focus.commitID()
	}
	v[config.PlaceholderCommitURL], missing[config.PlaceholderCommitURL] = commitURL(r, v[config.PlaceholderCommit])
	v[config.PlaceholderBranch], missing[config.PlaceholderBranch] = branchValue(r)
	v[config.PlaceholderRemote], missing[config.PlaceholderRemote] = remoteValue(r)
	v[config.PlaceholderUpstream], missing[config.PlaceholderUpstream] = upstreamValue(r)
	if b := m.focusedBranch(); b != nil {
		v[config.PlaceholderBranch], missing[config.PlaceholderBranch] = argumentValue("branch", b.Name)
		v[config.PlaceholderUpstream], missing[config.PlaceholderUpstream] = branchUpstreamValue(b)
	}
	v[config.PlaceholderFile], missing[config.PlaceholderFile] = fileValue(r, m.focus.change())
	if path, ok := m.selectedFile(r); ok && m.focus.commitID() != "" {
		v[config.PlaceholderFile], missing[config.PlaceholderFile] = commitFileValue(r, path)
	}
	return v, missing
}

// focusedBranch returns the focused branch of the panel, or nil.
func (m *Model) focusedBranch() *domain.BranchState {
	if m.focus == nil {
		return nil
	}
	return m.focus.item.branch
}

// commitURL returns the web page of commit on the host of the primary
// remote of r, the value of {commit_url}, or why there is none. The copy
// menu and the launchers name the same reasons.
func commitURL(r *domain.Repository, commit string) (string, string) {
	if _, reason := webURL(r); reason != "" {
		return "", reason
	}
	if commit == "" {
		return "", ""
	}
	u, _ := launcher.CommitURL(r.PrimaryRemote.URL, commit)
	return u, ""
}

// listedUpstream returns the short name of the upstream of a listed branch,
// or why there is none; the copy menu shows the same value or reason as
// {upstream}.
func listedUpstream(b *domain.BranchState) (string, string) {
	switch {
	case b.Upstream == "":
		return "", "no upstream"
	case b.Gone:
		return "", "upstream gone"
	}
	return b.Upstream, ""
}

// branchUpstreamValue returns the short name of the upstream of a listed
// branch for {upstream}, or why there is none.
func branchUpstreamValue(b *domain.BranchState) (string, string) {
	u, reason := listedUpstream(b)
	if reason != "" {
		return "", reason
	}
	return argumentValue("upstream", u)
}

// fileValue returns the absolute path of the changed file c of r for
// {file}, or why there is none. A deleted file is told by the status
// letters, without a look at the worktree: a deletion in the worktree, or a
// conflict that both sides deleted; in other conflicts, Git leaves the
// remaining version in the worktree. A deletion staged alone says nothing
// about the worktree, since the index lacks the path: after git rm
// --cached, the file stays, maybe ignored or beyond the listed entries.
func fileValue(r *domain.Repository, c *domain.Change) (string, string) {
	if c == nil {
		return "", "no file focused"
	}
	deleted := c.Worktree == 'D'
	if c.Conflict {
		deleted = c.Index == 'D' && c.Worktree == 'D'
	}
	if deleted {
		return "", "the file is deleted"
	}
	return argumentValue("file path", filepath.Join(r.Location.WorktreeRoot, c.Path))
}

// commitFileValue returns, for {file}, the absolute path of the file path of
// a commit of r in the worktree, or why there is none: {file} is always a
// file in the worktree, which may since have been renamed or deleted. Only a
// file known to be missing counts; with another error, the launcher runs
// and its program reports the problem, as for a changed file whose state is
// unknown.
func commitFileValue(r *domain.Repository, path string) (string, string) {
	abs, reason := argumentValue("file path", filepath.Join(r.Location.WorktreeRoot, path))
	if reason != "" {
		return "", reason
	}
	if _, err := os.Lstat(abs); errors.Is(err, fs.ErrNotExist) {
		return "", "the file is not in the worktree"
	}
	return abs, ""
}

// launcherReason is why l cannot run, given why placeholders have no value,
// or "": the reason of the first of config.LauncherPlaceholders that l uses
// and that has none.
func launcherReason(l launcher.Custom, missing map[string]string) string {
	if l.Err != nil {
		return l.Err.Error()
	}
	for _, ph := range config.LauncherPlaceholders {
		if missing[ph] != "" && l.Uses(ph) {
			return missing[ph]
		}
	}
	return ""
}

// branchValue returns the checked-out branch of r for {branch}, also the
// branch an unborn HEAD will create, or why there is none.
func branchValue(r *domain.Repository) (string, string) {
	switch {
	case !r.Head.Valid || r.Head.Value.Branch == "" && !r.Head.Value.Detached:
		return "", "branch unknown"
	case r.Head.Value.Detached:
		return "", "detached HEAD"
	}
	return argumentValue("branch", r.Head.Value.Branch)
}

// remoteValue returns the name of the primary remote of r for {remote}, or
// why there is none.
func remoteValue(r *domain.Repository) (string, string) {
	switch {
	case !r.Remotes.Valid:
		return "", "remotes unknown"
	case r.PrimaryRemote == nil:
		return "", "no remote configured"
	}
	return argumentValue("remote name", r.PrimaryRemote.Name)
}

// upstreamValue returns the short name of the upstream of r for
// {upstream}, or why there is none.
func upstreamValue(r *domain.Repository) (string, string) {
	switch {
	case !r.Upstream.Valid:
		return "", "upstream unknown"
	case !r.Upstream.Value.Configured:
		return "", "no upstream"
	case r.Upstream.Value.Gone:
		return "", "upstream gone"
	}
	return argumentValue("upstream", r.Upstream.Value.Ref)
}

// argumentValue returns v, or why it is not passed to a launcher: control
// characters, or a leading dash, which would make it an option of the
// program. Git refuses such branch names only in its porcelain commands,
// and not at all for remote names.
func argumentValue(what, v string) (string, string) {
	switch {
	case strings.ContainsFunc(v, unicode.IsControl):
		return "", "the " + what + " contains control characters"
	case strings.HasPrefix(v, "-"):
		return "", "the " + what + " starts with '-'"
	}
	return v, ""
}

// openLaunchers opens the launcher menu, or names where to add launchers
// when none applies, instead of a menu without entries.
func (m *Model) openLaunchers() {
	if m.current() == nil {
		m.setMessage("select a repository to launch from")
		return
	}
	if len(m.menuLaunchers()) == 0 {
		// Launchers that are only for other hosts need no configuration.
		if len(m.launchersFor("", true)) > 0 {
			switch host := m.launcherHost(); {
			case !m.current().Remotes.Valid:
				m.setMessage("no launchers until the remotes of " + m.current().Name + " are known")
			case host == "":
				m.setMessage("no launchers for a repository without a web address")
			default:
				m.setMessage("no launchers for host " + host)
			}
			return
		}
		kind := "repositories"
		switch {
		case m.focus.commitID() != "":
			kind = "commits"
		case m.focus.change() != nil:
			kind = "files"
		}
		m.setMessage("no launchers for " + kind + "; add [[launchers]] to the configuration")
		return
	}
	m.openMenu(modeLaunchers)
}

// openMenu opens the launcher menu, the copy menu, or the error view md and
// remembers the selection it is opened for. The launcher menu keeps why a
// placeholder has no value: the file of a commit needs a look into the
// worktree, which the frames of the menu must not repeat, since a hanging
// network mount would block the interface.
func (m *Model) openMenu(md mode) {
	m.mode, m.overlayIdx = md, 0
	m.menuAt = m.selection()
	m.menuMissing = nil
	if r := m.current(); md == modeLaunchers && r != nil {
		m.readMenuValues(r)
	}
}

// readMenuValues reads why the placeholders of the launcher menu of r have
// no value, and the inspection they were read for.
func (m *Model) readMenuValues(r *domain.Repository) {
	_, m.menuMissing = m.launcherValues(r)
	m.menuGen = r.Inspected.Generation
}

// followMenuInspection reads the values of the open launcher menu again
// once its repository was inspected again, which can give a placeholder the
// value it lacked, such as {branch} after the first inspection; only then,
// so that the frames do not look into the file system.
func (m *Model) followMenuInspection() {
	if m.mode != modeLaunchers {
		return
	}
	if r := m.current(); r != nil && r.Inspected.Generation != m.menuGen {
		m.readMenuValues(r)
	}
}

// selection is the selected row and the focused item.
func (m *Model) selection() menuTarget {
	row := m.currentRow()
	t := menuTarget{id: row.id}
	if r := m.repo(row.id); r != nil {
		t.name = r.Name
	} else {
		t.family, t.name = row.family, string(row.family)
	}
	if m.focus != nil {
		t.item = m.focus.key
	}
	return t
}

// closeMovedMenu closes the launcher menu, the copy menu, or the error view,
// also behind the quit confirmation, once another row or item is selected
// than the one it was opened for, such as after an inspection removed its
// repository from a filtered list: its keys would act on the new selection
// (ADR 0085, ADR 0099).
func (m *Model) closeMovedMenu() {
	md := m.mode
	if md != modeLaunchers && md != modeCopy && md != modeError {
		return
	}
	now, was := m.selection(), m.menuAt
	if now.id == was.id && now.family == was.family && now.item == was.item {
		return
	}
	reason := "the selection changed"
	switch {
	case now.id == was.id && now.family == was.family && was.name != "":
		reason = "the focused item of " + was.name + " changed"
	case was.name != "":
		reason = was.name + " left the list"
		if m.focus != nil && now.name != "" {
			// It replaces the message of moveOn, whose hint it keeps.
			reason += "; on to " + now.name
		}
	}
	m.mode = m.focusReturn()
	name := map[mode]string{modeLaunchers: "launcher menu", modeCopy: "copy menu", modeError: "error view"}[md]
	m.setMessage(name + " closed because " + reason)
}

func (m *Model) keyLaunchers(key string) tea.Cmd {
	ls := m.menuLaunchers()
	if m.moveOverlay(key, len(ls)) {
		return nil
	}
	if i := slices.IndexFunc(ls, func(l launcher.Custom) bool { return l.Key == key }); i >= 0 {
		m.overlayIdx, key = i, "enter"
	}
	switch key {
	case "enter":
		r := m.current()
		if r == nil || m.overlayIdx >= len(ls) {
			m.mode = m.focusReturn()
			return nil
		}
		if !r.IsAvailable() {
			m.mode = m.focusReturn()
			m.setError(r.Name + " is " + r.Availability.String())
			return nil
		}
		return m.runLauncher(r, ls[m.overlayIdx])
	case "esc", "q", "o":
		m.mode = m.focusReturn()
	}
	return nil
}

// runLauncher starts l for r. A launcher that cannot run keeps the menu
// open, as in the copy menu; a detached one starts without the terminal,
// the store lock, or an inspection afterward (ADR 0084).
func (m *Model) runLauncher(r *domain.Repository, l launcher.Custom) tea.Cmd {
	v, missing := m.launcherValues(r)
	if reason := launcherReason(l, missing); reason != "" {
		m.setError(l.Name + ": " + reason)
		return nil
	}
	m.mode = m.focusReturn()
	if l.Detach {
		if err := l.Start(v); err != nil {
			m.setError(l.Name + ": " + err.Error())
			return nil
		}
		m.setMessage("started " + l.Name)
		return nil
	}
	return m.handover(*r, l.Name, l.Command(v), false, l.Wait)
}

// startFetch fetches targets without opening the operations view: a fetch
// starts without a confirmation, so the table stays active, the footer shows
// the progress, and b opens the view (ADR 0088).
func (m *Model) startFetch(targets []domain.Repository, hidden int) {
	n, started := m.ops.Fetch(m.repos, targets)
	m.notify(n)
	if !started {
		return
	}
	if hidden > 0 {
		m.setMessage(fmt.Sprintf("%s, including %d hidden marked", m.message, hidden))
	}
}

func (m *Model) openGitClient(r *domain.Repository) tea.Cmd {
	if r == nil {
		return nil
	}
	if !r.IsAvailable() {
		m.setError(r.Name + " is " + r.Availability.String())
		return nil
	}
	if !m.app.GitClient.Available() {
		m.setError(m.app.GitClient.Err.Error())
		return nil
	}
	return m.handover(*r, m.app.GitClient.Name(), m.gitClientCommand(r), false, false)
}

// gitClientCommand starts the Git client at the context of the focused item
// of the panel, if there is one.
func (m *Model) gitClientCommand(r *domain.Repository) *exec.Cmd {
	context := ""
	if f := m.focus; f != nil && m.mode == modeDetail {
		switch {
		case f.item.change != nil:
			context = config.ContextFile
		case f.item.branch != nil:
			context = config.ContextBranch
		}
	}
	return m.app.GitClient.Command(r.Location.WorktreeRoot, context)
}

func (m *Model) interactiveFetch(r domain.Repository) tea.Cmd {
	if !r.IsAvailable() {
		m.setError(r.Name + " is " + r.Availability.String())
		return nil
	}
	return m.handover(r, "git fetch", m.app.InteractiveFetchCommand(r), true, false)
}

// handover gives the terminal to cmd. The store is locked so that no job runs
// for it while the child process owns the terminal. fetch marks a fetch,
// whose end replaces the remembered results of the store; wait shows the
// result of cmd and waits for Enter before the dashboard returns.
func (m *Model) handover(r domain.Repository, label string, cmd *exec.Cmd, fetch, wait bool) tea.Cmd {
	if busy, ok := m.ops.BeginHandover(r.StoreID); !ok {
		m.setError(fmt.Sprintf("%s is in progress for %s", busy, r.Name))
		return nil
	}
	repo, store := r.ID, r.StoreID
	done := func(err error) tea.Msg {
		var exitErr *exec.ExitError
		fatal := err != nil && cmd.ProcessState != nil && !errors.As(err, &exitErr)
		return handoverDoneMsg{label: label, repo: repo, store: store, fetch: fetch, err: err, fatal: fatal}
	}
	if wait {
		return tea.Exec(launcher.NewWaitCommand(cmd), done)
	}
	return tea.ExecProcess(cmd, done)
}

func (m *Model) finishHandover(msg handoverDoneMsg) tea.Cmd {
	m.ops.EndHandover(msg.store)
	if v := m.visit; v != nil {
		m.visit = nil
		if b := m.ops.Batch(); v.batch == b && v.row < len(b.Rows) {
			b.Rows[v.row].RevisitedAt = m.now()
		}
	}
	if msg.fatal {
		m.fatal = fmt.Errorf("restoring the terminal after %s failed: %w", msg.label, msg.err)
		return tea.Quit
	}
	if msg.err != nil {
		m.setError(fmt.Sprintf("%s: %v", msg.label, msg.err))
	} else {
		m.setMessage(msg.label + " finished")
		if msg.fetch {
			m.ops.ForgetResults(app.StoreMembers(m.repos, map[domain.StoreID]bool{msg.store: true}))
		}
	}
	m.refresh(app.StoreMembers(m.repos, map[domain.StoreID]bool{msg.store: true}))
	return nil
}

// sameFamilies reports whether a and b list the same families, in any order.
func sameFamilies(a, b []string) bool {
	return slices.Equal(slices.Compact(slices.Sorted(slices.Values(a))), slices.Compact(slices.Sorted(slices.Values(b))))
}
