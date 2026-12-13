package tui

// Binding documents one key binding in the help view. docs/keybindings.md
// describes every binding in long form; a test checks that it lists each key
// of this list in the section of its group.
type Binding struct {
	Keys   string
	Action string
}

// BindingGroup is a titled list of bindings.
type BindingGroup struct {
	Title string
	// Right places the group in the right column of the wide help view.
	Right bool
	// Legend marks a group that explains symbols instead of keys.
	Legend   bool
	Bindings []Binding
}

// Bindings lists every key binding of the application.
var Bindings = []BindingGroup{
	{Title: "Navigation", Bindings: []Binding{
		{"j / ↓", "next row"},
		{"k / ↑", "previous row"},
		{"g / G", "first / last row (also Home / End)"},
		{"PgUp / PgDn", "page up / down"},
		{"h / ←", "tree: collapse family"},
		{"l / →", "tree: expand family"},
		{"[ / ]", "tree: previous / next family"},
	}},
	{Title: "View", Bindings: []Binding{
		{"/", "text filter; Tab completes a token"},
		{"1 … 8", "quick filter (see header)"},
		{"Esc", "clear filter / close dialog"},
		{"t", "search and choose a family"},
		{"v", "switch between list and family tree"},
		{"z", "tree: expand/collapse all"},
		{"i", "hide / show the detail panel"},
		{"s", "sort menu; n f c w u h sort at once"},
		{"r", "refresh visible repositories"},
		{"R", "reload config and inventory"},
		{"e", "errors and warnings"},
		{"b", "operations view"},
		{"?", "help"},
		{"q / Ctrl+C", "quit (asks while a batch runs)"},
	}},
	{Title: "Repository", Bindings: []Binding{
		{"Enter", "open in Git client; tree: toggle family"},
		{"o", "launcher menu; a key starts at once"},
		{"y", "copy menu; p b u w copy at once"},
		{"c / Tab", "inspect the commits of the detail panel"},
		{"S-Tab", "inspect the last commit section"},
	}},
	{Title: "Items of the detail panel", Bindings: []Binding{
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
		{"Esc / c", "back to the table"},
	}},
	{Title: "Batch", Right: true, Bindings: []Binding{
		{"Space", "toggle mark (row or family)"},
		{"a / A", "mark all visible / clear marks"},
		{"f", "fetch marked, else row/family"},
		{"F", "fetch visible repositories"},
		{"u", "update marked, else row/family"},
		{"U", "update visible repositories"},
		{"d", "delete merged: marked, else row/family"},
		{"D", "delete merged of visible repositories"},
	}},
	{Title: "Update confirmation", Right: true, Bindings: []Binding{
		{"Enter / y", "fetch, then update"},
	}},
	{Title: "Branch cleanup confirmation", Right: true, Bindings: []Binding{
		{"Enter / y", "delete the listed merged branches"},
	}},
	{Title: "Operations view", Right: true, Bindings: []Binding{
		{"Enter", "open row in Git client"},
		{"c", "cancel batch / pending update"},
		{"x", "retry failed operations"},
		{"u", "continue the update"},
		{"t", "retry failed fetch in terminal"},
		{"Esc / b", "close (batch continues)"},
	}},
	{Title: "Error view", Right: true, Bindings: []Binding{
		{"j / k", "scroll; also PgUp / PgDn, g / G"},
		{"t", "fetch again in terminal after a failure"},
	}},
	{Title: "Help view", Right: true, Bindings: []Binding{
		{"j / k", "scroll; also PgUp / PgDn, g / G"},
		// Both keys as the key would widen the column, and the help would
		// no longer fit a terminal of 120 columns without wrapping.
		{"Tab", "next page; S-Tab the previous"},
		{"q / Esc", "close; ? too"},
	}},
}
