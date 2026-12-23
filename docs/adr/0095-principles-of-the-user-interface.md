# ADR 0095: Principles of the user interface

Status: Accepted

This record replaces, together with the records 0096 to 0101, ADR 0036
(user interface), ADR 0045 (surfaces and badges), ADR 0046 (bounded table
columns), ADR 0047 (symbol state and count titles), ADR 0048 (spreading
the table on wide terminals), ADR 0049 (consistency of the user
interface), ADR 0050 (structure of the detail panel), ADR 0052 (narrow
author column of commit lines), ADR 0057 (configured detail panel),
ADR 0061 (changed files in the detail panel), ADR 0064 (fixed structure of
the detail panel), ADR 0065 (focusing files and branches), ADR 0069
(layout of the focused detail panel), and ADR 0074 (pages of the help
view), whose text is in the tree of the tag `v4.2.0`. This record states
the principles that the others apply:
[ADR 0096](0096-surfaces-badges-and-progress.md) the look,
[ADR 0097](0097-the-repository-table.md) the table,
[ADR 0098](0098-the-detail-panel.md) the detail panel,
[ADR 0099](0099-focus-of-the-detail-panel.md) its focus,
[ADR 0100](0100-layout-of-the-focused-detail-panel.md) the layout of the
focus, and [ADR 0101](0101-footer-and-help.md) the footer and the help.

## Context

A dense overview of many repositories must remain readable, comparable,
and usable without color or a particular font. headquarters shows what is
needed to decide what to do in a repository; acting happens in the Git
client ([ADR 0060](0060-reading-in-headquarters-acting-in-the-git-client.md)).
Layout and colors are not part of the public interface, the keys are
(`CHANGELOG.md`). Concrete keys, symbols, columns, and filters are in
[the usage reference](../usage.md).

## Decision

**Color is never the only carrier of information.** Every state has a
symbol in each icon set, `unicode`, `nerd`, and `ascii`, and the help view
has a legend. `NO_COLOR` is honored; without colors, badges and keycaps
are bracketed, surfaces become rules, and the selected entry of a dialog
or the panel is in reverse video, which `NO_COLOR` does not concern. Symbols that share a column
differ in their shape, not in a detail such as the weight of a stroke, since
many fonts draw `✗` and `✘` or `⌀` and `∅` alike.

**Known zero, unknown, and inapplicable differ.** A known zero is `–`, an
unknown value `?`, and an inapplicable count is empty
([ADR 0006](0006-domain-state-and-errors.md)). A list whose state is unknown
never looks empty.

**Emphasis is scarce.** Bold marks only the names of repositories with
errors or critical states, solid and soft badges, panel titles, and
section titles; metadata such as ages, paths, and labels stays dim, as do
the names of healthy repositories, so that errors, critical states, rows
that need attention, and the active filter stand out.

**Relative ages.** The table, the fetch line, branches, and commit lines
show ages on one scale, such as `45m`, `15h`, `21d`, `3mo`, or `2y`, also
with `ago` and beyond two months, which compare activity across
repositories. Number and unit have no blank between them, as in other
terminal tools: a value reads as one, and the widest takes four cells.
The periodic redraw of
[ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md) keeps them
current without a process. The absolute time stands only in the box of a
focused commit.

**Only what applies is offered.** The footer shows the actions of the
current mode, row, and selection, and a key that is shown works where it
is shown ([ADR 0101](0101-footer-and-help.md)).

**The version is in the help only**, in its bottom border, and in
`--version`: headquarters does not check for updates (ADR 0012), so a
permanent version would only add noise.

**Themes.** A fixed-color theme that comes in a dark and a light variant
can be chosen as a family. The variant follows the terminal background as
Lip Gloss determines it once at startup, before Bubble Tea owns the input,
and is kept for the whole run, reloads included: a query while the
interface runs would interleave with key input. An unknown background
counts as dark. The colors and presets are decided by
[ADR 0054](0054-theme-colors-and-presets.md).

**One style.** The look of
[ADR 0096](0096-surfaces-badges-and-progress.md) replaced the earlier one in
version 2.0 without a legacy style, since layout and colors carry no
function and are no public interface.

**One measure of width.** Text is measured in terminal cells by grapheme
clusters, with x/ansi, as Lip Gloss and Bubble Tea measure the frame
(`cellWidth` in `internal/tui/layout.go`). A second measure, such as
go-runewidth or a sum over code points, counts a character of several code
points differently, such as an emoji with a variation selector, and pads
text to a width at which the frame then cuts it. Text from a repository is
measured as it is shown, after `domain.Printable`, which gives a control
character a cell. The text of a diff is drawn character by character
through one function, so that a tab reaches the same stop in a line that
headquarters draws and in the output of a diff renderer.

## Consequences

- A new state needs a symbol in every icon set, an entry in the legend, and
  its text in the detail panel.
- Without colors, every state, the selection, and the active filter stay
  recognizable.
- A layout change needs no deprecation; a change of a key does.
- Where a terminal draws a character wider or narrower than x/ansi counts
  it, the line shifts in that terminal; the measure does not follow the
  terminal or the locale.
