# ADR 0069: Layout of the focused detail panel

Status: Accepted

## Context

The focused detail panel grew in three steps. The commit box of
[ADR 0043](0043-inspecting-the-listed-commits.md) was a small card of
metadata that fitted its place. [ADR 0065](0065-focusing-files-and-branches.md)
added files and branches, and [ADR 0066](0066-diff-of-a-changed-file.md)
the diff of a file, which is long and is read by scrolling. The box did not
scroll beside the panel, because `j` / `k` move the focus there: a diff
almost always ended with `… 36 more lines · i shows all`, so reading it
took the zoom, a second step, in which `j` / `k` changed their meaning. The
commit box shortened its files and its message to fit instead.

The box took the place of the table, which ADR 0043 called "not needed
while the focus is in the panel". With `J` / `K`
([ADR 0065](0065-focusing-files-and-branches.md)) that no longer held: a
triage steps through the repositories from within the panel, and without
the table it did so blind, with no row, no position, and no neighbors.
The places also changed their roles: the way into the panel led to the
right, and the content appeared at the left, where the table had been.
The zoomed box did not even name its repository: its title names the
file, and files of the same name exist in many repositories.

## Decision

This record amends ADR 0036, ADR 0043, and ADR 0066.

### Rail of the repositories

From 150 columns, the focused panel keeps the repositories: the main area
shows them, the panel, and the box of the item from left to right, the
order of the way into the depth. The table shrinks to a rail of 28
columns with the cursor, the mark, the health symbol, and the name of
each row, which is what tells the rows apart; the other columns describe
the state that the panel shows for the selected repository. The rail
keeps the rows, the family rows of the tree, and the viewport of the
table, so that `J` / `K` move its cursor visibly and leaving the focus
finds the table as it was. Its title names the position among the
repository rows, such as `3 of 17`, which are the rows that `J` / `K`
step through; the sort order, the marks, and the text filter have no room
there and return with the table.

The panel between the rail and the box takes 30 % of the width and at most
60 columns, and the box the rest, since a diff needs the width most: 76
columns of 150 and 111 of 200. The threshold and the widths are fixed, as
the threshold of the wide layout is.

Below 150 columns, three panels do not fit, and the box takes the place of
the table as before. A rail in place of the panel was not chosen: the
items that `j` / `k` move between would be hidden. A box below the panel
would get at most 70 columns and half the height.

### Line of the repository

Where the repositories are not shown while the panel has the focus, below
150 columns and in the zoom at every width, a line above the panels names
the repository, its position among the repository rows, and the
repositories that `K` and `J` lead to, such as
`auth-service  3 of 17   K audit-log   J billing`; at the first and the
last repository with items, it leaves that key out. It is the rail in one
line and costs one line of the height. It is not shown beside the rail or
above the table, which name all of it.

### Scrolling the box

The box of the focused item shows all its lines and scrolls, beside the
panel as in the zoom. `PgDn` / `PgUp` scroll it by a page and `Ctrl+D` /
`Ctrl+U` by half a page, as lazygit scrolls its main view from a list;
`j` / `k`, `g` / `G`, and `[` / `]` keep moving the focus. `PgDn` / `PgUp`
no longer move the focus by a page of items: the lists of the panel are
short, and `[` / `]` jump between them. The box starts at its top whenever
the focus moves to another item or repository.

A box with lines below its place ends with their number and the key, such
as `… 36 more lines · PgDn scrolls`, and the footer then offers
`PgDn/PgUp`, so that the cut is never silent; at its end the box has no
such line. The commit box no longer shortens its files or its message:
one rule for every box instead of an order of what gives way, and the room
that a diff of the commit would need.

The zoom of ADR 0066 stays, for the width and height of the whole main
area; there `j` / `k` and `g` / `G` scroll as well, since the items they
would move between are hidden. Zooming and leaving the zoom keep the
place being read.

## Consequences

- A diff is read where it appears, without the zoom and without leaving
  the list of files.
- A triage with `J` / `K` sees where it is in the collection and what
  comes next, at every width and in the zoom.
- Entering the focus moves the panel from the right edge to the middle,
  and the box is a few columns narrower than in place of the table.
- In a small box, the files of a commit start below the visible part if
  the message is long; the last line says that there is more.
- `PgDn` / `PgUp` in the focused panel changed their meaning, which is a
  change of the keys of the public interface.
