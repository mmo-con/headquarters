# ADR 0088: Reasons and the operations view

Status: Accepted

This record replaces, together with
[ADR 0086](0086-batch-fetch-and-safe-update.md) and the records it names,
ADR 0038 and ADR 0040, whose text is in the tree of the tag `v4.2.0`. It
states how batches report blocked and skipped targets, and the operations
view that lists their results.

## Context

Blocked and skipped targets need a reason that can be read in full. After
the fixed action and name columns, a repository row of a confirmation had
60 characters left in the widest dialog and 36 in an 80-column terminal,
and the reasons left out what is needed to act on them. The update needs no
detail block of facts like the branch cleanup
([ADR 0091](0091-the-branch-cleanup-preview.md)): a single condition of the checked-out
branch blocks it, whose state the table and the detail panel already show.

## Decision

### Label and text

A reason why a target is blocked, skipped, or kept has two forms:

- The **label** comes from a fixed vocabulary, such as `diverged`,
  `local changes`, or `store busy`, has at most 16 characters, and contains
  no refs, counts, or messages.
- The **text** is a full sentence with the refs, the counts, the message of
  a failed Git process, and the remedy, such as `diverged from origin/main:
  2 local and 5 incoming commits; merge or rebase manually`.

Rows show only the label; the ahead and behind counts have their own
column, so no reason repeats them. A label is complete down to an
80-column terminal, where the name and branch columns narrow. Below the
list, the update confirmation shows the text of the selected row, wrapped
to at most two lines; while the list has a blocked or kept row, these
lines are reserved, also for a row that is updated, so that the dialog
keeps its height while the selection moves.

The labels are constants of one vocabulary in the application layer, and a
test checks each of them and the name of every operation in progress
against the limit, so a new reason needs a label that fits. A skipped row
carries its reason in an error type of the application layer that unwraps
to the skip error of the scheduler, so the scheduler knows nothing of
labels. The application keeps texts from Git in full; only the view wraps
and shortens them.

### Operations view

The operations view is the result list of every batch and the worklist of
the update. An update has one row per repository and one per pinned branch
([ADR 0087](0087-pinned-branches-in-the-safe-update.md)), including the
skipped ones; the worklist holds updated, failed, cancelled, and skipped
targets, except those already up to date. A branch row does not change the
health of its repository, which describes the checked-out branch. The
stores are inspected again after every batch.

The update and the branch cleanup open the view after their confirmation,
whose result it lists. A fetch starts without a confirmation and does not
open it, also when it fails: the footer shows its progress, a message its
result, a failed row also the table and the detail panel, and `b` opens the
view ([#156](https://github.com/mmo-con/headquarters/issues/156)). Opening
the view when a fetch fails would change the mode while the user types, so
the next key, such as `Enter`, `u`, or `x`, would act in the view; for the
same reason, the update opens no dialog when it starts after its fetch.

A skipped or failed row shows its label, or the first line of an error
without one, shortened: the message of Git or SSH at its start, since the
cause stands at its end, behind the URL of the remote. Nearly every failure
of Git has the status 128, so an error names the status only without a
message ([#292](https://github.com/mmo-con/headquarters/issues/292)). The selected row shows the full reason after
`Skipped:` or `Failed:` below the list, before the stderr of a failed row,
which the reason refers to instead of repeating it; these lines are
reserved while any row has a reason.

Rows can be opened in the Git client, and after the inspection that
follows they show whether the target is now eligible, up to date, or still
blocked. `u` in the view opens a new confirmation for everything not yet
updated, including repositories with a branch row that did not succeed.
`c` cancels, `x` retries the failed and cancelled rows, and `t` retries a
failed fetch in the terminal. A row keeps what it was planned with and
builds its job again for a retry, so that a retry after a reload uses the
reloaded configuration, such as a raised `fetch_timeout`
([#314](https://github.com/mmo-con/headquarters/issues/314)).

## Consequences

- A blocked target can be understood and acted on from the confirmation or
  the view, without the detail panel.
- The keys of the main view never act in the operations view by surprise,
  since only a confirmation or `b` opens it.
- The view stays the place to work through a large update: open a blocked
  repository in the Git client, return, see that it is now eligible, and
  continue with `u`.
