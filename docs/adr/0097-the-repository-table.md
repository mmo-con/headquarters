# ADR 0097: The repository table

Status: Accepted

This record replaces, together with
[ADR 0095](0095-principles-of-the-user-interface.md) and the records it
names, ADR 0036, ADR 0045, ADR 0046, ADR 0047, ADR 0048, ADR 0049,
ADR 0050, ADR 0052, ADR 0057, ADR 0061, ADR 0064, ADR 0065, ADR 0069, and
ADR 0074, whose text is in the tree of the tag `v4.2.0`. It states the
table of repositories, its header, and the layout of the main view.

## Context

The table compares many repositories. Early versions sized columns to
their widest cell, so one long branch name widened the Branch column and
starved the detail panel; titled count columns with words that switched to
symbols depending on the content, so that expanding a family rearranged
the table; listed the findings of the State column as text at a different
offset in every row; and let typing a filter narrow the columns with every
character ([#113](https://github.com/mmo-con/headquarters/issues/113)).

## Decision

### Columns

A health symbol stands in its own left column, by priority: errors,
critical states, dirty, behind, ahead, other attention, healthy. Only the
names of repositories with errors or critical states are bold. The names of
healthy repositories are dim, so that in a collection of mostly healthy
repositories the rows that need attention stand out; a repository whose
state is unknown is not healthy and keeps its name plain
([ADR 0006](0006-domain-state-and-errors.md)).

Each count has its own column, local work first and the relation to the
upstream last: staged, modified, untracked, stashed, other branches,
ahead, and behind. Count columns are always titled with their symbols, in
every icon set and at every width, and reserve two cells, so that counts
stand at even distances and a count that reaches 10 does not shift the
table; the help explains the symbols, and the detail panel names the counts
in words. The other branches have a count column of their own, in the
warning color if one holds unpublished work.

Findings without counts share the State column as symbols in four fixed
slots, from critical to routine, like the mode string of `ls -l`, so that a
finding stands in the same place in every row and can be scanned: an
operation or conflicts; no commits, a detached HEAD, no upstream, or a gone
upstream; a remote mismatch; and a running, queued, or failed operation or
a stale fetch. Its width is fixed by the icon set. The table shows a
symbol alone, and the detail panel the same symbol with its text, so that
the panel explains the table. Divergence has no symbol; the ahead and
behind counts in the error color and the critical health symbol show it.
An unavailable entry shows its reason across the count columns.

A repository with remotes never fetched, not within seven days, or
incompletely has a stale fetch, in the State column, as a header counter, and as
`is:stale`, so that the table never shows outdated counts without a hint;
an unknown fetch time is not reported.

The Age column shows the age of the latest commit. The Family column is
hidden in the tree and under a family filter, where it would repeat one
family.

### Widths

Text columns have hard maxima; a longer cell is abbreviated with `…` at its
end, so that the prefix of a branch stays visible, and the detail panel
shows the full value. A column sized to its longest cell is decided by an
outlier; a percentile of the cell widths was rejected, since the width
would depend on the rows shown and be hard to predict. The widths come from
the widest cells of all repositories, including those a filter hides, so
that filtering, the tree, and expanding families do not move the columns
or the detail panel; they are measured again only when a new inventory or
an inspection changes a repository, which keeps a frame with 500
repositories at about 5 ms.

### Layout

Table and detail panel stand side by side from 130 columns, stacked below.
Beside the table, the panel takes a share of the width up to a maximum and
moves left when the table needs less. On a wide terminal, the table first
spreads its gaps and count columns by up to two cells, the largest spread
that still fits beside a panel of its target width, computed from all
repositories, so that it depends only on the terminal and the inventory.
Words instead of symbols on wide terminals were tried and rejected: they
moved the empty space from the panel into the table. Stacked, the panel
takes the lines the table does not need, and at least 9.

`i` hides the detail panel and shows it again, for a user who scans many
repositories and needs the details now and then; hidden, the table takes
the whole main area and keeps its width, so nothing is rearranged.
`[ui].detail_panel` decides whether a start shows it
([ADR 0098](0098-the-detail-panel.md)).

### Header and family rows

Header counters double as quick filters `1` to `8`. When the header is too
narrow, the application name gives way first and then the labels shorten,
so that every counter stays visible: a cut-off counter hides a quick
filter, while the name is not needed.

A family row is a band with its toggle in the mark column, its name in the
family color, and its count. A collapsed family summarizes the health of
its matching repositories, starting in the State column, with only symbols
and counts colored and nothing bold, so that it stays calm next to the
states of the repositories; a healthy family shows only the healthy symbol,
and an expanded one none ([ADR 0077](0077-families-in-the-tree.md)).

## Consequences

- A long branch, name, or state never widens the table; the detail panel
  gains the rest.
- Titles no longer explain themselves; a new user reads the legend once.
- The narrowest table needs about 73 columns, so narrower terminals cut the
  end of the Age column.
- A repository that no view shows can still keep the table from spreading
  or abbreviate cells, since all repositories are measured.
- A freshly cloned repository has a stale fetch until its first fetch,
  because Git writes `FETCH_HEAD` only then.
