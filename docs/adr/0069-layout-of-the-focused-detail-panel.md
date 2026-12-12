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

## Decision

This record amends ADR 0043 and ADR 0066.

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
would move between are hidden.

## Consequences

- A diff is read where it appears, without the zoom and without leaving
  the list of files.
- In a small box, the files of a commit start below the visible part if
  the message is long; the last line says that there is more.
- `PgDn` / `PgUp` in the focused panel changed their meaning, which is a
  change of the keys of the public interface.
