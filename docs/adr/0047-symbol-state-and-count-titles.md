# ADR 0047: Symbol state and count titles

Status: Accepted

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

This record amends the passage of ADR 0036 on count titles and the
passages of ADR 0046 that assume word titles.

## Decision

Count columns are always titled with their symbols, in every icon set and
at every width. The help view explains them in its legend, and the detail
panel names the counts in words.

## Consequences

- The width of the count columns no longer depends on the space or on the
  rows shown; the counts stand at even distances.
- The table needs up to 35 cells less than with word titles, which go to
  the detail panel or keep names and branches whole.
- Titles no longer explain themselves; a new user reads the legend once.
