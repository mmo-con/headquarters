# ADR 0046: Compact table and optional detail panel

Status: Accepted

## Context

A review of the main view found two small gaps in
[ADR 0036](0036-user-interface.md) and
[ADR 0045](0045-surfaces-and-badges.md):

- `s` sorts the table, but nothing shows the current sort order. A marker
  at a column header does not work: the worktree order spans the staged,
  modified, and untracked columns, the upstream order the ahead and behind
  columns, and the health column has no title.
- The detail panel always took 40 % of the width, or nine lines below a
  narrow table, also when the user only scans the table.

The title line of ADR 0045 and the reads of
[ADR 0037](0037-commit-lists-of-the-selection.md) gain additions; those
records are not changed.

## Decision

### Sort order

The title line of the repository panel ends its dim information with the
sort order, such as `by health`, after the position and the total, before
the marks badge. It is always shown, also for the configured order, so the
title does not change its meaning with the configuration.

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
- Users who scan many repositories get the full width or height for the
  table and start no Git processes for the selection.
- A user who always works without the panel sets `[ui].details = false`.
