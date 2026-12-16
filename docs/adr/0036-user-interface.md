# ADR 0036: User interface

Status: Accepted, amended by [ADR 0043](0043-inspecting-the-listed-commits.md),
[ADR 0045](0045-surfaces-and-badges.md),
[ADR 0046](0046-bounded-table-columns.md),
[ADR 0047](0047-symbol-state-and-count-titles.md),
[ADR 0048](0048-spreading-the-table-on-wide-terminals.md),
[ADR 0049](0049-consistency-of-the-user-interface.md),
[ADR 0050](0050-structure-of-the-detail-panel.md),
[ADR 0052](0052-narrow-author-column-of-commit-lines.md),
[ADR 0057](0057-configured-detail-panel.md),
[ADR 0061](0061-changed-files-in-the-detail-panel.md),
[ADR 0064](0064-fixed-structure-of-the-detail-panel.md),
[ADR 0069](0069-layout-of-the-focused-detail-panel.md), and
[ADR 0074](0074-pages-of-the-help-view.md)

## Context

A dense overview of many repositories must remain readable, comparable,
and usable without color or a particular font. Concrete keys, symbols,
columns, and filters are specified in
[the key binding reference](../keybindings.md).

The first layout proved restless in use. Path and family stood untitled at
the top of the detail panel, while the source of the repository sat far
away in its bottom border. The fetch age stood below the recent commits and
looked like another commit. Family names were bold like the names of all
repositories needing attention, and their health summaries started at a
different position in every row. Header counters with matches were colored
boxes that formed a bright bar. The Commit column repeated a full date and
time in every row, the State column repeated `diverged` next to red ahead
and behind counts, and a stale fetch was visible only in the detail panel.
Later, the incoming commits stood below the repository's own history,
recent commits lacked the author that incoming commits showed, and the
absolute commit time took up to 17 cells of a narrow panel.

This record replaces ADR 0007, 0013, and 0017 and the detail panel
passages of ADR 0025; their text is in the tree of tag `v1.3.0`.

## Decision

### Principles

Color is never the only carrier of information. Every state has a symbol
in each icon set; the help view has a legend. The table may show a state
symbol alone if the detail panel shows it with its text
([ADR 0047](0047-symbol-state-and-count-titles.md)).
`NO_COLOR` is honored. Known zero is `–`, unknown is `?`, and an
inapplicable count is empty
([ADR 0006](0006-domain-state-and-errors.md)).

Use lazygit-style panels with titles; panels stand on surfaces instead of
borders ([ADR 0045](0045-surfaces-and-badges.md)). Dialogs have rounded
borders and are centered over a dimmed main view. The footer shows only actions applicable
to the current mode, row, and selection; `?` shows the keys of the focused
part of the view first and all keys and the legend on further pages
([ADR 0074](0074-pages-of-the-help-view.md)). The version
appears only in the bottom border of the help view: headquarters does not
check for updates
([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)), so a
permanent version would only add noise; `--version` prints it too.

Fixed-color themes that come in a dark and a light variant can be chosen as
a family. The variant follows the terminal background as Lip Gloss
determines it once at startup, before Bubble Tea owns the input; the result
is kept for the whole run, including reloads. The background is not queried
again while the interface runs, because the answer would interleave with
key input. An unknown background counts as dark.

Emphasis is reserved for errors, critical states, and the active filter.
Badges, panel titles, and section titles are bold as well
([ADR 0045](0045-surfaces-and-badges.md)).

### Table

A health symbol stands in a separate left column, ordered by priority:
errors, critical states, dirty, behind, ahead, and other attention. Only
the names of repositories with errors or critical states are bold.

Each count has its own column: staged, modified, untracked, stashed, other
branches ([ADR 0046](0046-bounded-table-columns.md)), ahead, and behind.
Local work comes first, relation to upstream last. Findings without counts
share the State column, as symbols in fixed slots
([ADR 0047](0047-symbol-state-and-count-titles.md)). Colors apply per cell; success
has its own color, distinct from ahead. The State column does not name
divergence; the ahead and behind counts in the error color and the critical
health symbol show it.

The Commit column shows the age of the latest commit: `now`, minutes, hours
up to two days, days up to two months, then months and years, such as
`15 h` or `21 d`. It compares the latest activity across repositories and
backs sorting by commit time. Fetch and branch ages are relative as well.

The Family column is hidden under a family filter and in the tree, where
it would repeat the same family in every row.

Column widths use all visible rows, avoiding shifts while scrolling, and
since [ADR 0049](0049-consistency-of-the-user-interface.md) all
repositories, so that a filter does not move them either; the spread of
the columns on a wide terminal uses all repositories
([ADR 0048](0048-spreading-the-table-on-wide-terminals.md)). The
State column is as wide as its slots, and count columns are titled with
their symbols ([ADR 0047](0047-symbol-state-and-count-titles.md)).

A repository with remotes that was never fetched, or not fetched for more
than seven days, has a stale fetch. It shows `◷` in the State column and
the fetch line of the detail panel
([ADR 0047](0047-symbol-state-and-count-titles.md)), counts as other
attention highlighted as
a warning, and has a header counter and the quick filter `is:stale`, so the
table does not show outdated ahead and behind counts without a hint. An
unknown fetch time is not reported.

### Header

The application name in the header has its own colors. Header counters
with matches are badges in their state color; counters without matches are
dim. The active quick filter is a solid badge; the title line of the
repository panel names the active text filter in a solid badge, so it is
recognizable without color ([ADR 0045](0045-surfaces-and-badges.md)).

### Family rows

The behavior of family rows in the tree is defined by
[ADR 0077](0077-families-in-the-tree.md). A family row is a band
([ADR 0045](0045-surfaces-and-badges.md)) and puts its toggle in
the mark column, directly after the cursor, so the family name starts left
of the tree guides. The name uses the title color. Only collapsed families
show a health summary; it starts in the State column, or after the name if
the name reaches into that column. A healthy family shows only the healthy
symbol.

### Detail panel

The detail panel consists of labeled lines in titled sections. Section
titles are bands, or titled rules without colors, and states are badges
([ADR 0045](0045-surfaces-and-badges.md)).
A section is shown only when it has content. Since
[ADR 0050](0050-structure-of-the-detail-panel.md), the sections of a fixed height come first and the
lists after them:

1. **Status**: the branch with its upstream, the relation to the
   upstream, an operation in progress, the worktree, stash entries, and the
   fetch age ([ADR 0045](0045-surfaces-and-badges.md)); the fetch line
   also shows a running, queued, or failed operation
   ([ADR 0047](0047-symbol-state-and-count-titles.md)). A remote
   mismatch is a line of the status in the warning color. The result of a
   successful fetch or update is not repeated; the fetch age shows it, and
   failures appear in the error section.
2. **Error**.
3. **Repository**: the path and workspace with the home directory
   shortened to `~`, the remotes with their names in the label column, and
   the linked worktrees, labeled `linked` and shortened to `~`.
4. **Incoming commits**; since
   [ADR 0061](0061-changed-files-in-the-detail-panel.md), the **changes**
   of the worktree come before them.
5. **Outgoing commits**.
6. **Recent commits**, or the last commit.
7. **Other branches**.

Since [ADR 0064](0064-fixed-structure-of-the-detail-panel.md), the
lists follow the risk of losing work, every list is shown, an empty one
as a dim line, and the small panel gives way as that record states; the
order and the dropping rules below are replaced by it.

Which commits the three commit sections list is defined by
[ADR 0037](0037-commit-lists-of-the-selection.md).

When the panel is small, lines are dropped in this order: older recent
commits, then outgoing commits down to the newest, then incoming commits
down to the newest, then changes down to the first
([ADR 0061](0061-changed-files-in-the-detail-panel.md)), then blank
lines, then other branches, whose list is
shortened before section titles are dropped. Section titles are no longer
dropped; whole sections give way instead
([ADR 0049](0049-consistency-of-the-user-interface.md)), the other
branches and the repository section first
([ADR 0050](0050-structure-of-the-detail-panel.md)). While the panel
has the focus, it scrolls instead
([ADR 0043](0043-inspecting-the-listed-commits.md)).

Commit lines are the same in the detail panel, the update confirmation, and
the operations view. Since
[ADR 0050](0050-structure-of-the-detail-panel.md), they show the short
ID, the subject, the author truncated to a fixed width, narrower on a
narrow line ([ADR 0052](0052-narrow-author-column-of-commit-lines.md)), and the age as in
the Commit column; the author and the age are columns at the right edge,
and a subject that does not fit is cut off before them. The absolute
commit time is not shown; an interactive commit list
([#55](https://github.com/mmo-con/headquarters/issues/55)) may show it.

### Layout

Table and detail panel sit side by side from 130 columns, otherwise
stacked. Beside the table, the detail panel takes 40% of the width and at
most 70 columns; when the table needs less, the detail panel moves left and
takes the remaining width. On a wide terminal, the table first spreads its
columns ([ADR 0048](0048-spreading-the-table-on-wide-terminals.md)). Row highlighting ends at the table edge.
While the detail panel has the focus, the main area from 150 columns shows
a rail of the repositories, the panel, and the box of the focused item
([ADR 0069](0069-layout-of-the-focused-detail-panel.md)).

`i` hides the detail panel and shows it again, for a user who scans many
repositories and needs the details only now and then. Hidden, the
repository panel takes the whole main area: the full height in the stacked
layout and the full width beside it. The table keeps its width and spread,
as in the stacked layout, so hiding the panel does not rearrange it and
only cells that the panel abbreviated grow. Inspecting the commits of the
panel ([ADR 0043](0043-inspecting-the-listed-commits.md)) shows it until the
focus returns to the table. Since
[ADR 0057](0057-configured-detail-panel.md), `[ui].detail_panel` decides
whether a start shows the panel; the choice made with `i` is not kept
([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)).
The commit lists of the selection are read as when the panel is shown
([ADR 0037](0037-commit-lists-of-the-selection.md)), so showing it starts
no process and the process budget of
[ADR 0008](0008-compatibility-performance-and-testing.md) is unchanged.

The operations view groups by status and keeps the first visible group's
title visible while scrolling. Unavailable entries keep their sort position
and display their state. Rows of dialogs and the operations view show short
reasons and the selected row its full reason
([ADR 0088](0088-reasons-and-the-operations-view.md)).

## Consequences

- The detail panel reads as label–value pairs; status changes are at the
  top, followed by the static values, and the lists, which a small panel
  shortens first, come last ([ADR 0050](0050-structure-of-the-detail-panel.md)).
- With the detail panel hidden, the stacked table shows up to 9 more rows
  and the table beside it abbreviates fewer cells, but only the legend of
  the help view explains its symbols.
- Family rows differ from repository rows by position, color, and toggle,
  and their summaries line up with the repositories' State column. An
  expanded family has no summary; its rows show the health.
- Bold names, colored header text, and short ages leave emphasis to errors,
  critical states, and the active filter.
- All commit lists line up and leave room for subjects.
- Relative ages change over time; the periodic redraw of
  [ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md) keeps
  them current without starting a process.
- A freshly cloned repository has a stale fetch until its first fetch,
  because Git writes `FETCH_HEAD` only when fetching.
