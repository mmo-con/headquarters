# ADR 0052: Narrow author column of commit lines

Status: Accepted

## Context

A commit line gives the author a column of 12 cells and the age one of 6
at the right edge ([ADR 0050](0050-structure-of-the-detail-panel.md));
with a seven-digit short ID and the gaps, 31 cells are taken before the
subject. The detail panel is narrowest not in a narrow terminal, where it
stands below the table at full width, but just above the threshold of the
side-by-side layout, where it takes 40 % of the width
([ADR 0036](0036-user-interface.md)): at 130 columns the subject kept
about 18 cells, at 150 about 26, while in the stacked layout at 80 columns
it kept about 47. The subject is what a reader scans for; the author
column mostly repeats the same name in a personal collection.

ADR 0050 deferred leaving out the author. Initials were considered: names
of one word, such as `jvm`, and bots, such as `dependabot[bot]`, need
special rules, and a bot is no longer recognizable. Shortening only when a
subject is cut off would make the format depend on the commits listed, so
that the column changed while browsing repositories or differed between
lines. Showing a short author at every width loses the name outside the
focus, since only the commit box of a focused commit
([ADR 0043](0043-inspecting-the-listed-commits.md)) shows it in full. This
record amends the passage of ADR 0050 and ADR 0036 on the fixed width of
the author column.

## Decision

When the subject beside a seven-digit short ID and a full author column
would keep fewer than 30 cells, the author column of all commit lines
takes 4 cells and shows the start of the name cut off with `…`, such as
`Mar…`; a name that fits stays whole. The choice depends only on the width
of the line, not on the commits or their short IDs, and applies wherever
commit lines are drawn: the detail panel, the update confirmation, and the
operations view. Author and age keep their color.

## Consequences

- Beside the table, from 130 to about 160 columns, the subject gains 8
  cells: 26 instead of 18 at 130 columns.
- On a narrow panel, the author identifies a name only by its start;
  names with the same start look alike, and the commit box gives the full
  name.
- Coloring the author and the age apart was deferred; their fixed columns
  already separate them.
