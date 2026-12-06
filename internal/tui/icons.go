package tui

// icons is one symbol set. Every symbol is accompanied by a number or text, so
// the meaning never depends on the symbol alone; the help view shows a legend.
type icons struct {
	clean, staged, modified, deleted, conflict, untracked string
	ahead, behind, upToDate, detached, noUpstream         string
	unavailable, failed, mark, mismatch, branch, queued   string
	branches, attention, stash                            string
	operation, noCommits, gone, stale                     string
	cursor, collapsed, expanded, treeItem, treeLast       string
	spinner                                               []string
	barFull, barEmpty                                     string
	// capLeft and capRight round the ends of badges, pills, and keycaps;
	// only Nerd Fonts have them.
	capLeft, capRight string
}

var iconSets = map[string]icons{
	"unicode": {
		clean: "✓", staged: "✚", modified: "●", deleted: "−", conflict: "✘", untracked: "?",
		ahead: "↑", behind: "↓", upToDate: "✓", detached: "⌀", noUpstream: "∅",
		unavailable: "✗", failed: "✗", mark: "■", mismatch: "≠", branch: "", queued: "◌", branches: "⎇", attention: "!", stash: "≡",
		operation: "↻", noCommits: "○", gone: "⊘", stale: "◷",
		cursor: "▌", collapsed: "▸", expanded: "▾", treeItem: "├─ ", treeLast: "└─ ",
		spinner: []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"},
		barFull: "▉", barEmpty: "░",
	},
	"nerd": {
		clean: "\uf00c", staged: "\uf067", modified: "\uf111", deleted: "\uf068", conflict: "\uf071", untracked: "\uf128",
		ahead: "\uf062", behind: "\uf063", upToDate: "\uf00c", detached: "\uf417", noUpstream: "\uf127",
		unavailable: "\uf00d", failed: "\uf00d", mark: "\uf14a", mismatch: "\uf0ec", branch: "\ue725 ", queued: "\uf252", branches: "\uf126", attention: "\uf12a", stash: "\uf187",
		operation: "\uf021", noCommits: "\uf10c", gone: "\uf05e", stale: "\uf017",
		cursor: "▌", collapsed: "\uf105", expanded: "\uf107", treeItem: "├─ ", treeLast: "└─ ",
		spinner: []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"},
		barFull: "▉", barEmpty: "░",
		capLeft: "\ue0b6", capRight: "\ue0b4",
	},
	"ascii": {
		clean: "ok", staged: "+", modified: "*", deleted: "-", conflict: "!", untracked: "?",
		ahead: "^", behind: "v", upToDate: "ok", detached: "@", noUpstream: "-",
		unavailable: "x", failed: "x", mark: "#", mismatch: "!=", branch: "", queued: "...", branches: "br", attention: "~", stash: "$",
		operation: "%", noCommits: "0", gone: "/", stale: "t",
		cursor: ">", collapsed: "[+]", expanded: "[-]", treeItem: "|- ", treeLast: "`- ",
		spinner: []string{"|", "/", "-", "\\"},
		barFull: "#", barEmpty: ".",
	},
}

func iconSet(name string) icons {
	if s, ok := iconSets[name]; ok {
		return s
	}
	return iconSets["unicode"]
}

// healthLegend explains the health column in the help view, by priority.
func (ic icons) healthLegend() []Binding {
	return []Binding{
		{ic.failed, "error or unavailable"},
		{ic.conflict, "conflict, operation, diverged"},
		{ic.modified, "local changes"},
		{ic.behind, "behind upstream"},
		{ic.ahead, "ahead of upstream"},
		{ic.attention, "other attention, see State and counts"},
		{ic.clean, "healthy"},
		{"(empty)", "not inspected yet"},
	}
}

// legend explains the other symbols in the help view.
func (ic icons) legend() []Binding {
	return []Binding{
		{ic.clean, "clean worktree / up to date"},
		{ic.staged + "n", "staged entries"},
		{ic.modified + "n", "modified entries"},
		{ic.deleted + "n", "deleted entries"},
		{ic.untracked + "n", "untracked entries"},
		{ic.conflict, "conflicting entries"},
		{ic.operation, "operation in progress, such as a rebase"},
		{ic.ahead + "n / " + ic.behind + "n", "ahead of / behind upstream"},
		{ic.branches, "other local branches need attention"},
		{ic.stash + "n", "stash entries"},
		{ic.noCommits, "no commits"},
		{ic.detached, "detached HEAD"},
		{ic.noUpstream + " / " + ic.gone, "no upstream / upstream gone"},
		{ic.mismatch, "unexpected remote URL"},
		{ic.stale, "not fetched within seven days, or never"},
		{ic.spinner[0], "fetch, update, or cleanup running"},
		{ic.queued, "fetch, update, or cleanup queued"},
		{"?", "unknown state or count"},
		{ic.unavailable, "unavailable or failed"},
		{ic.mark, "marked"},
		{ic.collapsed + " / " + ic.expanded, "collapsed / expanded family"},
	}
}
