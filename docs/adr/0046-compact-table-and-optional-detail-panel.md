# ADR 0046: Compact table and optional detail panel

Status: Accepted

## Context

A review of the main view found three small gaps in
[ADR 0036](0036-user-interface.md) and
[ADR 0045](0045-surfaces-and-badges.md):

- `s` sorts the table, but nothing shows the current sort order. A marker
  at a column header does not work: the worktree order spans the staged,
  modified, and untracked columns, the upstream order the ahead and behind
  columns, and the health column has no title.
- The State column reserved 16 cells for `⠋ fetching` and `… queued`, so
  that it did not widen when a batch started. In a collection where most
  rows have no findings, it was mostly empty space. One row with a long
  finding, such as `∅ no upstream`, widened it for every row.
- The detail panel always took 40 % of the width, or nine lines below a
  narrow table, also when the user only scans the table.

This record amends the passages of ADR 0036 on the health column and the
width of the State column, and the passage of
[ADR 0040](0040-unpublished-checked-out-branch-and-local-only-repositories.md)
on where a missing upstream is shown. The title line of ADR 0045 and the reads of
[ADR 0037](0037-commit-lists-of-the-selection.md) gain additions; those
records are not changed.

## Decision

### Sort order

The title line of the repository panel ends its dim information with the
sort order, such as `by health`, after the position and the total, before
the marks badge. It is always shown, also for the configured order, so the
title does not change its meaning with the configuration.

### Operations in the health column

While a fetch, update, or branch deletion of its store runs, a row shows
the spinner in the health column in place of its health symbol; while it
waits, the queued symbol. The State column no longer names them, and it
reserves no room: it is as wide as its widest cell, at least its title. A
failed fetch stays in the State column, since it remains a finding after
the batch. The footer names the operation of the batch, so the verb of the
row is not needed; the health symbol returns when the operation ends.

### Missing upstream

The ahead and behind cells of a branch without upstream show the
no-upstream symbol `∅` in the dim color instead of staying empty, and the
State column no longer names `no upstream`. A gone upstream keeps its text
`upstream gone` in the State column: it is rarer, asks for action, and
would otherwise differ from a missing upstream only by color. The detail
panel still names both.

### Detail panel

`p` shows or hides the detail panel. `[ui].details`, default `true`, sets
whether it is shown at startup; like `[ui].view` and `[ui].sort`, a changed
value takes effect after `R`, otherwise the state the user chose is kept.
The state is not stored between runs
([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)).

While the panel is hidden, the table takes its width beside it or its
height below it, and nothing is read for the selection: neither the commit
lists of ADR 0037 nor the store size of
[ADR 0047](0047-store-size-of-the-selection.md). The update confirmation
and the operations view still read the incoming commits of their selected
row, because they show them themselves.

`c`, `Tab`, and `Shift+Tab` show a hidden panel. Its lists were not read,
so the focus moves into its commits once the reads are done; any key
before that cancels the pending focus, so it cannot move into the commits
of another repository.

## Consequences

- The table shows how it is sorted without a key press.
- The State column takes only the room its findings need. Starting a batch
  does not widen it, because the operations take the health column.
- A missing upstream no longer costs State width; in the ASCII icon set,
  its symbol `-` is close to the known zero `–`.
- While an operation runs, its rows do not show their health; it returns
  with the reinspection after the operation.
- Users who scan many repositories get the full width or height for the
  table and start no Git processes for the selection.
- A user who always works without the panel sets `[ui].details = false`.
