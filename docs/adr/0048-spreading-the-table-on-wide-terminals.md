# ADR 0048: Spreading the table on wide terminals

Status: Accepted

## Context

[ADR 0036](0036-user-interface.md) gives the detail panel every column that
the table does not need. With symbol titles and a State column of fixed
slots ([ADR 0047](0047-symbol-state-and-count-titles.md)), the table needs
about 110 columns, so on a full-screen terminal of 280 columns the detail
panel took about 170 columns, most of them empty: its lines are short. The
table looked cramped beside an empty panel.

Three prototypes compared ways to use the space. Words instead of symbols
on wide terminals, in the same slots, made the State column 41 cells wide
and mostly empty, and needed about 260 columns before names stopped being
abbreviated: the empty space moved from the panel into the table. Spreading
the columns by a few cells made the table easier to read at every width
that had the room, and left the detail panel a sensible width.

A spread computed from the rows shown changed with the filter, the tree,
and the expanded families, as the word titles of count columns once did:
at 200 columns, the list did not spread while the tree spread by three
cells.

## Decision

On a terminal that shows the table beside the detail panel, the table
spreads its columns: each gap before a text column (Family, Branch, State,
Commit) and each count column grows by the same number of cells, at most
two; a count column grows from its widest count, so that the counts of a
row keep even distances. The State column keeps its slots, and the gaps
before the name and before count columns stay as they are, so that a
row's counts stay together.

The spread is the largest one at which the table fits without
abbreviating a cell beside a detail panel of its target width: 35 % of the
terminal, at least the width that the panel has beside an unspread table,
and at most 80 columns. The fit is computed from the widest cells of all
repositories, including those that a filter hides, as the list shows them,
with the Family column, so the spread depends only on the terminal width
and the inventory. The widths are measured again only when a new inventory
or an inspection changes a repository. The detail panel
takes the rest, as before.

## Consequences

- The table spreads once its content leaves room beside the detail panel,
  with the test repositories from about 240 columns; at the largest
  spread the counts stand six cells apart instead of four.
- Filtering, switching between list and tree, and expanding families do
  not change the spread; resizing the terminal and a changed inventory,
  such as a longer branch name, can.
- In the tree, whose table has no Family column, the detail panel gets
  the cells that the list would use for it.
- A repository that no view shows, such as one with a long name in a
  family that is filtered out, can still keep the table from spreading.
- Measuring all repositories on every frame doubled the time of a frame
  with 500 repositories, to 13 ms at 280 columns; with the widths kept
  until a repository changes, a frame takes 5 ms.
