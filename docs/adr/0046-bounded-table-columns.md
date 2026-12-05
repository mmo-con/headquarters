# ADR 0046: Bounded table columns

Status: Accepted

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
decided by an outlier.

## Decision

The maximum of a text column is hard: Repository 38, Family 20, Branch 32,
and State 32 cells. A longer cell is abbreviated with `…` at its end, so
the prefix of a branch, such as `release/` or a ticket number, stays
visible. The detail panel shows the full value. Space left over goes to
the detail panel beside the table, which takes the remaining width as
ADR 0036 describes; in the stacked layout it stays empty at the end of a
row.

An outlier-robust width, such as a percentile of the cell widths, was
rejected: the width would depend on the distribution of the visible rows
and be hard to predict.

## Consequences

- A long branch, name, or state no longer widens the table; on a wide
  terminal, the detail panel gains the space.
- A cell longer than its column's maximum is abbreviated even if the
  terminal could show it; the detail panel names it in full.
