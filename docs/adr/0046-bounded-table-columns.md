# ADR 0046: Bounded table columns

Status: Accepted, amended by [ADR 0047](0047-symbol-state-and-count-titles.md) and
[ADR 0048](0048-spreading-the-table-on-wide-terminals.md)

## Context

[ADR 0036](0036-user-interface.md) sizes the columns of the repository
table to their widest cell across all visible rows. Every text column had
a maximum, but it applied only if space was short: with space left over, a
column grew to its widest cell. On a wide terminal, a single branch such as
`release/2026.11-hotfix-for-the-payment-provider-timeout` widened the
Branch column to 54 cells, although most rows showed `main`. The column
was mostly empty, and the detail panel, which gets only the space that the
table leaves, was held at 70 columns and abbreviated paths and remotes.

Branch names have no typical length; a column sized to the longest one is
decided by an outlier. A maximum of 32 cells still let a single
`feature/table-column-widths` widen the column to 27 cells beside
branches named `main`; 20 cells show the prefix and the start of the name,
enough to recognize a branch.

The State column held a count as well: the number of other local branches
that need attention, such as `⎇2`, after the textual findings. ADR 0036
gives every count its own column and leaves the State column to findings
without counts; the marker made the longest states, such as
`⁎ upstream gone  stale fetch  ⎇1`, longer still.

This record adds to the column sizing of ADR 0036 and amends its list of
count columns.

## Decision

The maximum of a text column is hard: Repository 38, Family 20, Branch 20,
and State 32 cells; the State column has since become a column of symbols
with a fixed width ([ADR 0047](0047-symbol-state-and-count-titles.md)).
A longer cell is abbreviated with `…` at its end, so the prefix of a
branch, such as `release/` or a ticket number, stays visible. The detail
panel shows the full value. Space left over goes to the detail panel
beside the table, which takes the remaining width as ADR 0036 describes,
once the table has spread its columns on a wide terminal
([ADR 0048](0048-spreading-the-table-on-wide-terminals.md)); in the
stacked layout it stays empty at the end of a row.

An outlier-robust width, such as a percentile of the cell widths, was
rejected: the width would depend on the distribution of the visible rows
and be hard to predict.

The number of other branches moves from the State column to a count column
of its own, Branches, between Stashed and Ahead, since other branches are
local work. It is titled with the symbol `⎇`
([ADR 0047](0047-symbol-state-and-count-titles.md)). Like the marker
before, it is in the warning color if a branch holds unpublished work,
otherwise in the color of behind; a known zero is `–`. With
`[branches] enabled = false`, other branches are not read and the cell
stays empty, since `?` would mark every row; if reading them fails, the
count is unknown and the cell shows `?`.

Count columns reserve two cells; on a wide terminal, a spread widens them
further ([ADR 0048](0048-spreading-the-table-on-wide-terminals.md)). With symbol titles, which
[ADR 0047](0047-symbol-state-and-count-titles.md) makes permanent, a
column was as wide as its widest count, so single-digit and double-digit
columns alternated and the spacing of the counts was uneven; a count
reaching 10 after a fetch shifted the table. Two digits cover almost every
count; a longer one widens its column.

## Consequences

- A long branch, name, or state no longer widens the table; on a wide
  terminal, the table spreads and the detail panel gains the rest
  ([ADR 0048](0048-spreading-the-table-on-wide-terminals.md)).
- A cell longer than its column's maximum is abbreviated even if the
  terminal could show it; the detail panel names it in full.
- The State column holds only findings without counts. The table gains a
  count column of 3 cells, or 4 with ASCII symbols.
- With two cells per count column, the narrowest table needed 72 cells
  instead of 63; with the State column of fixed slots
  ([ADR 0047](0047-symbol-state-and-count-titles.md)) it needs 73, or 76
  with ASCII symbols, so in a terminal narrower than 75 columns the end of
  the Commit column is cut.
