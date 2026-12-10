# ADR 0032: Finishing started local changes

Status: Accepted, amended by [ADR 0055](0055-finishing-a-merged-checked-out-branch.md)

## Context

[ADR 0005](0005-terminal-handover-and-job-coordination.md) terminates the
running process groups when a batch is cancelled: by `c` in the operations
view, by quitting while a batch runs, or by the timeout of a job, which for
the safe update and the branch cleanup is `fetch_timeout`. A review found
two problems with local changes:

- `git merge --ff-only` that receives SIGTERM while it writes files leaves
  them written, while HEAD and the index stay at the old commit. Git removes
  its lock, but the repository then shows modified files that the user never
  touched. No work is lost, because the update requires a clean worktree,
  but the user has to clean it up.
- A process that exited successfully right before the cancellation was
  reported as cancelled or timed out, although the ref had moved.

## Decision

Cancellation stops queued jobs and running network and read-only
processes. A local change that has started runs to completion: the
fast-forward of the checked-out branch (`git merge --ff-only`), the
fast-forward of another branch (`git update-ref`), the deletion of a
branch (`git update-ref -d`, `git branch -d`), and the switch of a
finished branch (`git switch`,
[ADR 0055](0055-finishing-a-merged-checked-out-branch.md)). Cancellation
is checked before the process starts. A started local change is stopped only after
30 minutes, an emergency brake far beyond the time any of them takes; its
error says that the repository may be partly changed.

A process that exited successfully is reported as successful, whatever
happened to its batch meanwhile. A job error counts as a timeout only if
the timeout caused it.

Quitting waits for the started local changes. Its confirmation says so,
and if closing takes longer than a second, headquarters prints that it
waits for running Git processes.

## Consequences

- Cancelling or quitting never interrupts a fast-forward while it writes
  the worktree.
- Quitting can take as long as the local changes that have started; they
  usually take milliseconds, a fast-forward of a large repository seconds.
- A fetch, an inspection, and the containment check of the branch cleanup
  preview stop as before.

This amends [ADR 0005](0005-terminal-handover-and-job-coordination.md),
whose cancellation terminated every running process group.
