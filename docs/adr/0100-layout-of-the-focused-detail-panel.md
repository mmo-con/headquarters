# ADR 0100: Layout of the focused detail panel

Status: Accepted

This record replaces, together with
[ADR 0095](0095-principles-of-the-user-interface.md) and the records it
names, ADR 0036, ADR 0045, ADR 0046, ADR 0047, ADR 0048, ADR 0049,
ADR 0050, ADR 0052, ADR 0057, ADR 0061, ADR 0064, ADR 0065, ADR 0069, and
ADR 0074, whose text is in the tree of the tag `v4.2.0`. It states where
the panel and the box of a focused item stand and how the box scrolls.

## Context

The box of a focused item was first a small card of metadata in the place
of the table. Files with their diffs made it long, but it did not scroll
beside the panel, because `j` and `k` move the focus there, so reading a
diff took the zoom, in which `j` and `k` changed their meaning. With `J`
and `K`, a triage stepped through the repositories from within the panel,
and without the table it did so blind, with no row, no position, and no
neighbors. The zoomed box did not even name its repository.

## Decision

### Rail of the repositories

From 150 columns, the main area shows the repositories, the panel, and the
box from left to right, the order of the way into the depth. The table
shrinks to a rail with the cursor, the mark, the health symbol, and the
name of each row, which is what tells the rows apart; the other columns
describe the state that the panel shows for the selected repository. The
rail keeps the rows, the family rows, and the viewport of the table, so
`J` and `K` move its cursor visibly and leaving the focus finds the table
as it was. Its title names the position among the repository rows. The box
gets the most width, since a diff needs it most.

Below 150 columns, three panels do not fit, and the box takes the place of
the table. A rail in place of the panel was rejected, since it would hide
the items that `j` and `k` move between, and a box below the panel would
get half the height and at most the width of the panel.

### Line of the repository

Where the repositories are not shown while the panel has the focus, below
150 columns and in the zoom, a line above the panels names the repository,
its position, and the repositories that `K` and `J` lead to, leaving out a
key at the first or the last repository. It is the rail in one line.

### Scrolling the box

The box shows all its lines and scrolls, beside the panel as in the zoom:
`PgDn` and `PgUp` by a page, `Ctrl+D` and `Ctrl+U` by half a page, as
lazygit scrolls its main view from a list, while `j`, `k`, `g`, `G`, `[`,
and `]` keep moving the focus. The lists of the panel are short and `[` and
`]` jump between them, so `PgDn` and `PgUp` no longer move the focus. A box
starts at its top when the focus moves. A box with more lines below its
place ends with their number and the key, and the footer offers it, so
that the cut is never silent. One rule for every box replaced an order of
what gives way in the commit box, which no longer shortens its files or
its message.

`i` zooms the box to the whole main area: it hides the panel in the focus as
it does in the table, one key for one effect, rather than a key of its own
that would leave `i` without effect there. In the zoom, `j`, `k`, `g`, and
`G` scroll as well, since the items they would move between are hidden;
the other keys act as in the panel, so that the zoom is no dead end, and
zooming and leaving it keep the place being read. The thresholds and widths
are fixed, as the threshold of the side-by-side layout is.

## Consequences

- A diff is read where it appears, without the zoom and without leaving the
  list of files.
- A triage with `J` and `K` sees where it is in the collection and what
  comes next, at every width and in the zoom.
- Entering the focus moves the panel from the right edge to the middle.
- In a small box, the files of a commit start below the visible part if
  the message is long; the last line says that there is more.
