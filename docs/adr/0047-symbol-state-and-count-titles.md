# ADR 0047: Symbol state and count titles

Status: Accepted, amended by [ADR 0049](0049-consistency-of-the-user-interface.md)

## Context

[ADR 0036](0036-user-interface.md) titled the count columns with words,
such as Staged, and switched to their symbols, such as `✚`, when the words
would abbreviate a cell of another column
([#113](https://github.com/mmo-con/headquarters/issues/113)). Whether the
words fit depended on the content: with a personal configuration at 200
columns, the table showed words with its families collapsed and symbols
once they were expanded, so expanding a family rearranged the table. Word
titles made the count columns five to nine cells wide, so the counts stood
at uneven distances, which the two-cell count columns of
[ADR 0046](0046-bounded-table-columns.md) avoid only under symbol titles.

The State column listed its findings as text, separated by two spaces,
such as `⁎ upstream gone  stale fetch`. Its width followed the longest
combination in the rows shown, up to the maximum of 32 cells of ADR 0046,
plus room reserved for transient states such as `⠋ fetching`; a finding
stood at a different offset in every row, so finding all repositories with
a stale fetch meant reading every row. A prototype with the test
repositories showed the State column at 28 cells in the list, and names
and families abbreviated at 120 columns.

This record amends the principle of ADR 0036 that every symbol carries a
count or text, its passages on the State column, the stale fetch, and the
status section of the detail panel, the passage of ADR 0036 on count
titles, and the passages of ADR 0046 on the maximum of the State column
and on word titles.

## Decision

Count columns are always titled with their symbols, in every icon set and
at every width. The help view explains them in its legend, and the detail
panel names the counts in words.

The State column shows its findings as symbols in four fixed slots, like
the mode string of `ls -l`, so that a finding stands in the same place in
every row. From critical to routine:

| Slot | Symbols | Detail line |
|---|---|---|
| operation | `✘` conflicts, otherwise `↻` an operation in progress | worktree, operation |
| HEAD and upstream | `○` no commits, `⌀` detached HEAD (`@` since [ADR 0049](0049-consistency-of-the-user-interface.md)), `∅` no upstream, `⊘` upstream gone | relation |
| remote | `≠` remote mismatch | remote |
| fetch | a spinner for a running operation, `◌` queued, `✗` failed fetch, otherwise `◷` stale fetch or never fetched | fetched |

Each operation in progress, such as a rebase or a bisect, has the same
symbol; the detail panel names it. An empty slot stays empty. As the
count columns do, the operation slot shows `?` if the worktree is unknown
and no operation is known, and the HEAD and upstream slot if HEAD or the
upstream is unknown; an unknown fetch time or remote is not reported, as
ADR 0036 decided for the fetch time. A slot is as
wide as the widest symbol it can show in the icon set, so the column is 7
cells wide with the `unicode` and `nerd` icon sets and 10 with `ascii`,
whatever the rows hold; it reserves no room for transient states and does
not shrink. An unavailable entry shows its reason instead, such as
`✗ not a repository`; it runs from the State column over the count
columns, which such a row leaves empty, as the summary of a family row
does.

The table shows a state symbol alone; the detail panel shows the same
symbol with its text, so that the panel explains the table, and the help
view has a legend. While the user hides the detail panel
([ADR 0036](0036-user-interface.md), Layout), only the legend explains the
symbols; every start shows the panel, so a user who hides it has seen them
explained. The fetch line of the detail panel therefore shows a
running, queued, or failed operation, which the relation line showed
before, and the age of a stale fetch with `◷`; the relation line shows only
the relation to the upstream. `⊘` gives a gone upstream its own symbol,
which it shared with a missing upstream.

## Consequences

- The width of the count columns no longer depends on the space or on the
  rows shown; the counts stand at even distances.
- The table needs up to 35 cells less than with word titles, which go to
  the detail panel or keep names and branches whole.
- Titles no longer explain themselves; a new user reads the legend once.
- The State column needs 7 cells instead of up to 32 and no longer
  depends on the rows shown; findings of one kind form a column that can
  be scanned like the counts.
- An operation in progress is no longer named in the row; the health
  symbol and the bold name mark the row, and the detail panel names it.
- The narrowest table needs 73 cells with the `unicode` and `nerd` icon
  sets, one more than with a State column that shrank to 6 cells.
- With the `unicode` icon set, a queued operation is `◌` instead of `…`,
  also in the operations view: alone in a slot, `…` looked like an
  abbreviated cell.
