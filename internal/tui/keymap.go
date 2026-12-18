package tui

// Binding documents one key binding in the help view. docs/keybindings.md
// describes every binding in long form; a test checks that it lists each key
// of this list in the section of its group.
type Binding struct {
	Keys   string
	Action string
}

// helpContext names the part of the main view in which the keys of a group
// act. The help view opens with the groups of the part it was opened from.
type helpContext int

const (
	// contextDialog is the context of a dialog, which names its keys in
	// the footer; only the page of all keys lists such a group.
	contextDialog helpContext = iota
	contextTable
	contextDetail
)

// BindingGroup is a titled list of bindings.
type BindingGroup struct {
	Title   string
	Context helpContext
	// Legend marks a group that explains symbols instead of keys.
	Legend   bool
	Bindings []Binding
}

// bindings lists the key bindings of the help view. The keys of the text
// filter, the menus, the pickers, and the quit confirmation are not in it;
// their footers show them.
var bindings = []BindingGroup{
	{Title: "Navigation", Context: contextTable, Bindings: []Binding{
		{"j / ↓", "next row"},
		{"k / ↑", "previous row"},
		{"g / G", "first / last row (also Home / End)"},
		{"PgUp / PgDn", "page up / down"},
		{"h / ←", "tree: collapse family"},
		{"l / →", "tree: expand family"},
		{"[ / ]", "tree: previous / next family"},
	}},
	{Title: "View", Context: contextTable, Bindings: []Binding{
		{"/", "text filter; Tab completes a token"},
		{"1 … 8", "quick filter (see header)"},
		{"Esc", "clear filter / close dialog"},
		{"t", "search and choose a family"},
		{"v", "switch between list and family tree"},
		{"z", "tree: expand/collapse all"},
		{"i", "hide / show the detail panel"},
		{"s", "sort menu; n f c w u h sort at once"},
		{"r", "refresh all repositories"},
		{"R", "reload config and inventory"},
		{"e", "errors and warnings"},
		{"b", "operations view"},
		{"?", "help; Tab turns its pages"},
		{"q / Ctrl+C", "quit (asks while a batch runs)"},
	}},
	{Title: "Repository", Context: contextTable, Bindings: []Binding{
		{"Enter", "open in Git client; tree: toggle family"},
		{"o", "launcher menu; a key starts at once"},
		{"y", "copy menu; p b u w copy at once"},
		{"c / Tab", "inspect files, commits, and branches"},
		{"S-Tab", "inspect the last list of the panel"},
	}},
	{Title: "Items of the detail panel", Context: contextDetail, Bindings: []Binding{
		{"j / k", "next / previous file, commit, or branch"},
		{"[ / ]", "previous / next section"},
		{"Tab / S-Tab", "next / previous section, then the table"},
		{"J / K", "next / previous repository"},
		{"l / h", "commit: next / previous file alone"},
		{"PgDn / PgUp", "scroll the box; Ctrl+D / U half a page"},
		{"i", "hide the panel; j/k scroll the box too"},
		{"Enter", "commit: viewer; else Git client"},
		{"y", "copy menu; a key copies at once"},
		{"o", "launcher menu; a key starts at once"},
		{"r", "inspect the repository again"},
		{"e", "errors and warnings of the repository"},
		{"f / u", "fetch / update the repository"},
		{"d", "delete its merged branches"},
		{"b", "operations view"},
		{"Esc / c", "back to the table"},
	}},
	{Title: "Batch", Context: contextTable, Bindings: []Binding{
		{"Space", "toggle mark (row or family)"},
		{"a / A", "mark all visible / clear marks"},
		{"f", "fetch marked, else row/family"},
		{"F", "fetch visible repositories"},
		{"u", "update marked, else row/family"},
		{"U", "update visible repositories"},
		{"d", "delete merged: marked, else row/family"},
		{"D", "delete merged of visible repositories"},
	}},
	{Title: "Update confirmation", Bindings: []Binding{
		{"Enter / y", "fetch, then update"},
	}},
	{Title: "Branch cleanup confirmation", Bindings: []Binding{
		{"Enter / y", "delete the listed merged branches"},
	}},
	{Title: "Operations view", Bindings: []Binding{
		{"Enter", "open row in Git client"},
		{"c", "cancel batch / pending update"},
		{"x", "retry failed operations"},
		{"u", "continue the update"},
		{"t", "retry failed fetch in terminal"},
		{"Esc / b", "close (batch continues)"},
	}},
	{Title: "Error view", Bindings: []Binding{
		{"j / k", "scroll; also PgUp / PgDn, g / G"},
		{"t", "fetch again in terminal after a failure"},
	}},
	{Title: "Help view", Bindings: []Binding{
		{"j / k", "scroll; also PgUp / PgDn, g / G"},
		// Both keys as the key would widen the column, and the help would
		// no longer fit a terminal of 120 columns without wrapping.
		{"Tab", "next page; S-Tab the previous"},
		{"q / Esc", "close; ? too"},
	}},
}
