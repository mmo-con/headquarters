package tui

import "github.com/mmo-con/headquarters/internal/config"

// icons is one symbol set. The table may show a symbol alone; the detail
// panel names it and the help view has a legend. Symbols that share a
// column differ in shape, not only in detail, since many fonts draw ✗ and
// ✘ or ⌀ and ∅ alike. critical marks the critical states in the health
// column: conflicts, an operation in progress, or divergence.
type icons struct {
	clean, staged, modified, deleted, conflict, untracked string
	ahead, behind, upToDate, detached, noUpstream         string
	unavailable, failed, mark, mismatch, branch, queued   string
	branches, attention, stash, merge, commit             string
	operation, noCommits, gone, stale, critical           string
	cursor, collapsed, expanded, treeItem, treeLast       string
	spinner                                               []string
	// barRunning draws the running rows of a progress bar without
	// colors, between the full symbol of finished rows and the empty one
	// of queued rows.
	barFull, barEmpty, barRunning string
	// capLeft and capRight round the ends of badges, pills, and keycaps;
	// only Nerd Fonts have them.
	capLeft, capRight string
}

// iconSets holds the symbols of every set that config.IconSets names; a
// test checks that they agree.
var iconSets = map[string]icons{
	config.IconsUnicode: {
		clean: "✓", staged: "✚", modified: "●", deleted: "−", conflict: "✘", untracked: "?", critical: "▲",
		ahead: "↑", behind: "↓", upToDate: "✓", detached: "@", noUpstream: "∅",
		unavailable: "✗", failed: "✗", mark: "■", mismatch: "≠", branch: "", queued: "◌", branches: "⎇", attention: "!", stash: "≡", merge: "◆", commit: "○",
		operation: "↻", noCommits: "○", gone: "⊘", stale: "◷",
		cursor: "▌", collapsed: "▸", expanded: "▾", treeItem: "├─ ", treeLast: "└─ ",
		spinner: []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"},
		barFull: "▉", barEmpty: "░", barRunning: "▒",
	},
	config.IconsNerd: {
		clean: "\uf00c", staged: "\uf067", modified: "\uf111", deleted: "\uf068", conflict: "\uf071", untracked: "\uf128", critical: "\uf071",
		ahead: "\uf062", behind: "\uf063", upToDate: "\uf00c", detached: "\uf417", noUpstream: "\uf127",
		unavailable: "\uf00d", failed: "\uf00d", mark: "\uf14a", mismatch: "\uf0ec", branch: "\ue725 ", queued: "\uf252", branches: "\uf126", attention: "\uf12a", stash: "\uf187", merge: "◆", commit: "○",
		operation: "\uf021", noCommits: "\uf10c", gone: "\uf05e", stale: "\uf017",
		cursor: "▌", collapsed: "\uf105", expanded: "\uf107", treeItem: "├─ ", treeLast: "└─ ",
		spinner: []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"},
		barFull: "▉", barEmpty: "░", barRunning: "▒",
		capLeft: "\ue0b6", capRight: "\ue0b4",
	},
	config.IconsASCII: {
		clean: "ok", staged: "+", modified: "*", deleted: "-", conflict: "!", untracked: "?", critical: "!",
		ahead: "^", behind: "v", upToDate: "ok", detached: "@", noUpstream: "-",
		unavailable: "x", failed: "x", mark: "#", mismatch: "!=", branch: "", queued: "...", branches: "br", attention: "~", stash: "$", merge: "M", commit: ".",
		operation: "%", noCommits: "0", gone: "/", stale: "t",
		cursor: ">", collapsed: "[+]", expanded: "[-]", treeItem: "|- ", treeLast: "`- ",
		spinner: []string{"|", "/", "-", "\\"},
		barFull: "#", barEmpty: ".", barRunning: ":",
	},
}

// iconSet returns the symbols of the set name. The loader accepts only the
// names of config.IconSets, each of which has symbols here, so no loaded
// configuration reaches the fallback to the default set.
func iconSet(name string) icons {
	if s, ok := iconSets[name]; ok {
		return s
	}
	return iconSets[config.IconsUnicode]
}

// healthLegend explains the health column in the help view, by priority.
func (ic icons) healthLegend() []Binding {
	return []Binding{
		{ic.failed, "error or unavailable"},
		{ic.critical, "conflict, operation, diverged"},
		{ic.modified, "local changes"},
		{ic.behind, "behind upstream"},
		{ic.ahead, "ahead of upstream"},
		{ic.attention, "other attention, see State and counts"},
		{ic.clean, "healthy"},
		{"(empty)", "state unknown, see is:unknown"},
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
		{ic.commit, "commit"},
		{ic.merge, "merge commit"},
		{ic.noCommits, "no commits"},
		{ic.detached, "detached HEAD"},
		{ic.noUpstream + " / " + ic.gone, "no upstream / upstream gone"},
		{ic.mismatch, "missing or unexpected remote"},
		{ic.stale, "no complete fetch within seven days"},
		{ic.spinner[0], "fetch, update, or cleanup running"},
		{ic.queued, "fetch, update, or cleanup queued"},
		{"?", "unknown state or count"},
		{ic.unavailable, "unavailable or failed"},
		{ic.mark, "marked"},
		{ic.collapsed + " / " + ic.expanded, "collapsed / expanded family"},
	}
}
