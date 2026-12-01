# ADR 0029: Short reasons in rows, full text for the selection

Status: Superseded by [ADR 0038](0038-batch-fetch-and-safe-update.md)

## Context

The update confirmation of [ADR 0004](0004-batch-fetch-and-safe-update.md)
and [ADR 0026](0026-updating-pinned-branches.md) listed every blocked
repository and kept branch with its full reason in the row. After the fixed
action and name columns, a repository row had 60 characters left in the
widest dialog and 36 in an 80-column terminal; a branch row, with its branch
column, had 35 and 11. Longer reasons, such as
`another operation or Git client session is active`, were shortened with
`…` at the dialog border and could not be read in full anywhere in the
dialog.

The reasons also left out what is needed to act on them: the local and
incoming commits of a diverged branch, the kinds of local changes, the
upstream, the error of a failed inspection, and what keeps a store busy.
Adding these to the row would make it longer still.

The branch cleanup solves a similar problem with a detail block of facts
([ADR 0027](0027-remote-situation-in-the-branch-cleanup.md)). The update
does not need one: it is blocked by a single condition of the checked-out
branch, whose state the table and the detail panel already show, and the
space below the list shows the incoming commits of
[ADR 0015](0015-showing-incoming-commits.md).

## Decision

A reason of the safe update has two forms:

- The **label** comes from a fixed vocabulary, such as `diverged`,
  `local changes`, or `store busy`, and has at most 16 characters. It
  contains no refs, counts, or messages.
- The **text** is a full sentence with the refs, the counts, the message of
  a failed Git process, and the remedy, for example
  `diverged from origin/main: 2 local and 5 incoming commits; merge or
  rebase manually`.

Rows show only the label. The ahead and behind counts have their own column
(`↑2 ↓5`), so no reason repeats them. If the label would not fit, the name
and branch columns narrow from 24 to 16 characters; a label is complete
down to 72 columns of content, the dialog in an 80-column terminal.

Below the list, the update confirmation shows the text of the selected row
after `Blocked:` or `Kept:`, wrapped to at most two lines; a longer text
ends with `…`. While the list contains a blocked or kept row, these lines
are reserved, also for a selected row that is updated, so the dialog keeps
its height while the selection moves; without such rows nothing is
reserved. The incoming commits follow below.

The operations view applies the same rule. A skipped or failed row shows
the label, or the first line of an error without a label, such as a failed
fetch or a skipped branch cleanup, shortened to 32 characters. The
selected row shows the full reason after `Skipped:` or `Failed:` below the
list, before the stderr of a failed row, which the reason refers to
instead of repeating it (`git exited with status 128; see stderr below`);
the lines are reserved while any row has a reason. The follow-up of a row after a Git client session names
the label: `→ still blocked: local changes`.

## Consequences

- The labels are constants of one vocabulary in the application layer; a
  test checks each of them and the name of every operation in progress
  against the limit, so a new reason needs a label that fits.
- A skipped update row carries its reason in an error type of the
  application layer that unwraps to the skip error of the scheduler, so
  the scheduler knows nothing of labels.
- The application layer keeps texts from Git, such as the error of a failed
  inspection, in full; only the view wraps and shortens them.
- A busy store names its activity, such as a fetch or an interactive
  session, from the coordination of
  [ADR 0005](0005-terminal-handover-and-job-coordination.md).
