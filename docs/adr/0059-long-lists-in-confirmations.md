# ADR 0059: Long lists in confirmations

Status: Accepted

## Context

The update confirmation groups its rows by what the update does with them
and shows the incoming commits of the selected row below the list
([ADR 0096](0096-surfaces-badges-and-progress.md)). The commits took a room as high
as the row with the most incoming commits needs, up to 12 lines, and the
list got the rest, at least six lines.

In a terminal with 33 lines, five repositories to update and four blocked
ones showed no blocked row, while most of the room for the commits was
empty. With 30 and 20 repositories, not even 50 lines were enough to show
the `Blocked` group. Nothing said that rows were hidden: the question names
only the number of all repositories. Scrolling down also moved the title of
the group out of view, although the group replaces the action column of a
row.

## Decision

This record amends ADR 0096.

**Counts.** If the list has more than one group, a line below the question
states the number of rows of each, in the color of the group, such as
`30 to update · 20 blocked · 1 up to date`. It counts rows like the group
titles, that is, repositories and pinned branches. With a single group, the
title at the top of the list says the same.

**List before commits.** The room for the incoming commits shrinks to three
lines of commits before the list is shortened. Its height depends on the
rows and the terminal, not on the selection, so the dialog still keeps its
height while the selection moves.

**Group titles.** When the title of the first shown group is scrolled off,
it takes the first line of the list, as in the operations view. This applies
to the update and the branch cleanup confirmation.

The branch cleanup confirmation gets no line of counts: its question states
how many branches are deleted.

## Consequences

- The confirmation tells how much of a batch is blocked at any terminal
  height, also with hundreds of repositories.
- With a long list, fewer incoming commits are shown, and the line `… more`
  names the rest; the operations view and the detail panel list them too.
- The line of counts takes one line from the list.
