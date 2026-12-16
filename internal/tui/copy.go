package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mattn/go-runewidth"

	"github.com/mmo-con/headquarters/internal/clipboard"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/launcher"
)

// copyItem is an entry of the copy menu. An entry with a reason is
// unavailable and cannot be copied.
type copyItem struct {
	key    string // chooses the entry in the menu (ADR 0051)
	title  string // shown in the menu
	label  string // used in messages
	value  string
	lines  bool // value is text of several lines (ADR 0078)
	reason string
}

// lineCount returns "12 lines" for a value of more than one line, which the
// menu and the status line show instead of it, or "".
func (it copyItem) lineCount() string {
	n := strings.Count(strings.TrimSuffix(it.value, "\n"), "\n") + 1
	if !it.lines || n == 1 {
		return ""
	}
	return fmt.Sprintf("%d lines", n)
}

type copyDoneMsg struct {
	item copyItem
	tool string
	err  error
}

// copyItems returns the values of r that can be copied. Unknown or missing
// values are unavailable instead of being copied as placeholders.
func copyItems(r *domain.Repository) []copyItem {
	path := r.Location.WorktreeRoot
	if path == "" {
		path = r.Path
	}
	items := []copyItem{{key: "p", title: "Path", label: "path", value: path}}

	branch := copyItem{key: "b", title: "Branch", label: "branch"}
	switch {
	case !r.Head.Valid:
		branch.reason = "branch unknown"
	case r.Head.Value.Detached:
		branch.reason = "detached HEAD"
	case r.Head.Value.Branch == "":
		branch.reason = "branch unknown"
	default:
		branch.value = r.Head.Value.Branch
	}
	items = append(items, branch)

	remote := copyItem{key: "u", title: "Remote URL", label: "remote URL"}
	switch {
	case !r.Remotes.Valid:
		remote.reason = "remotes unknown"
	case r.PrimaryRemote == nil:
		remote.reason = "no remote configured"
	default:
		remote.value = domain.StripURLUserInfo(r.PrimaryRemote.URL)
	}
	web := copyItem{key: "w", title: "Web URL", label: "web URL"}
	web.value, web.reason = webURL(r)
	items = append(items, remote, web)
	return checkCopyItems(items)
}

// webURL returns the web address of the primary remote of r, the value of
// {web_url}, so that an SSH remote can be pasted into a browser, or why it
// has none. The copy menu and the launchers name the same reasons.
func webURL(r *domain.Repository) (url, reason string) {
	switch {
	case !r.Remotes.Valid:
		return "", "remotes unknown"
	case r.PrimaryRemote == nil:
		return "", "no remote configured"
	}
	if u, ok := launcher.BrowserURL(r.PrimaryRemote.URL); ok {
		return u, ""
	}
	return "", "no web URL for this remote"
}

// checkCopyItems marks the items whose values the clipboard refuses as
// unavailable.
func checkCopyItems(items []copyItem) []copyItem {
	for i := range items {
		if items[i].reason != "" {
			continue
		}
		check := clipboard.Check
		if items[i].lines {
			check = clipboard.CheckLines
		}
		if err := check(items[i].value); err != nil {
			items[i].reason = err.Error()
		}
	}
	return items
}

// menuCopyItems returns the items of the copy menu: of the focused item,
// or else of the selected repository.
func (m *Model) menuCopyItems(r *domain.Repository) []copyItem {
	switch {
	case m.focus == nil:
		return copyItems(r)
	case m.focus.item.change != nil:
		p := m.focus.item.change.Path
		return checkCopyItems(append([]copyItem{
			{key: "p", title: "Path", label: "path", value: p},
			{key: "a", title: "Absolute path", label: "absolute path", value: filepath.Join(r.Location.WorktreeRoot, p)},
		}, m.diffCopyItems()...))
	case m.focus.item.branch != nil:
		b := m.focus.item.branch
		upstream := copyItem{key: "u", title: "Upstream", label: "upstream"}
		upstream.value, upstream.reason = listedUpstream(b)
		commit := copyItem{key: "c", title: "Commit ID", label: "commit ID", value: b.CommitID}
		switch {
		case b.Missing:
			commit.reason = "the branch is missing"
		case b.CommitID == "":
			commit.reason = "commit unknown"
		}
		return checkCopyItems([]copyItem{{key: "b", title: "Branch", label: "branch name", value: b.Name}, upstream, commit})
	}
	return m.commitCopyItems()
}

// diffCopyItems returns the entry for the diff that the box of the focused
// item shows, as Git wrote it, or none before it is read. A cut diff is
// unavailable, since nothing in the text would say that it is incomplete
// (ADR 0078).
func (m *Model) diffCopyItems() []copyItem {
	_, e, _, _ := m.focusedDiff()
	if e.seq == 0 {
		return nil
	}
	it := copyItem{key: "d", title: "Diff", label: "diff", lines: true}
	if _, selected := m.selectedFile(m.current()); selected {
		it.title, it.label = "File diff", "file diff"
	}
	hunk := func(l string) bool { return strings.HasPrefix(l, "@@ ") }
	switch {
	case e.err != nil:
		it.reason = firstLine(e.err.Error())
	case e.diff.Unread != "":
		it.reason = e.diff.Unread
	case e.diff.Truncated:
		it.reason = "the diff was cut"
	case len(e.diff.Lines) == 0:
		it.reason = "no changes"
	case e.diff.Binary && !slices.ContainsFunc(e.diff.Lines, hunk):
		it.reason = "binary file"
	default:
		// git apply refuses a patch without the last line end.
		it.value = strings.Join(e.diff.Lines, "\n") + "\n"
	}
	return []copyItem{it}
}

// openCopy opens the copy menu on a repository row.
func (m *Model) openCopy() {
	if m.current() == nil {
		m.setMessage("select a repository to copy from")
		return
	}
	m.mode, m.overlayIdx = modeCopy, 0
}

func (m *Model) keyCopy(key string) tea.Cmd {
	r := m.current()
	if r == nil {
		m.mode = modeNormal
		return nil
	}
	items := m.menuCopyItems(r)
	if m.moveOverlay(key, len(items)) {
		return nil
	}
	if i := slices.IndexFunc(items, func(it copyItem) bool { return it.key == key }); i >= 0 {
		m.overlayIdx, key = i, "enter"
	}
	switch key {
	case "enter":
		if m.overlayIdx >= len(items) {
			// The selected entry is gone, such as a diff that an
			// inspection has dropped and that is read again.
			return nil
		}
		it := items[m.overlayIdx]
		if it.reason != "" {
			m.setError(fmt.Sprintf("cannot copy %s: %s", it.label, it.reason))
			return nil
		}
		m.mode = m.focusReturn()
		copyText := m.clipboard
		if it.lines {
			copyText = m.clipboardLines
		}
		return func() tea.Msg {
			tool, err := copyText(context.Background(), it.value)
			return copyDoneMsg{item: it, tool: tool, err: err}
		}
	case "esc", "q", "y":
		m.mode = m.focusReturn()
	}
	return nil
}

func (m *Model) finishCopy(msg copyDoneMsg) {
	if msg.err != nil {
		m.setError(fmt.Sprintf("cannot copy %s: %v", msg.item.label, msg.err))
		return
	}
	value := " " + msg.item.value
	if n := msg.item.lineCount(); n != "" {
		value = ", " + n
	}
	m.setMessage(fmt.Sprintf("copied %s%s (%s)", msg.item.label, value, msg.tool))
}

func (m *Model) viewCopy(iw, rows int) (string, []string) {
	title := "Copy"
	r := m.current()
	if r == nil {
		return title, nil
	}
	if m.focus != nil {
		title += " ─ " + m.focus.title()
	} else {
		title += " ─ " + r.Name
	}
	var body []string
	items := m.menuCopyItems(r)
	// The values start in one column, at least two cells after the longest
	// title.
	tw := 12
	for _, it := range items {
		tw = max(tw, runewidth.StringWidth(it.title)+2)
	}
	for i, it := range items {
		value, style := it.value, m.theme.plain
		if n := it.lineCount(); n != "" {
			value = n
		}
		if it.reason != "" {
			value, style = it.reason, m.theme.dim
		}
		text := runewidth.FillRight(it.title, tw) + value
		body = append(body, m.menuLine("  ", it.key, true, text, i == m.overlayIdx, iw, style))
	}
	return title, body
}
