# ADR 0089: Reported branches and unpublished work

Status: Accepted

This record replaces, together with
[ADR 0086](0086-batch-fetch-and-safe-update.md) and the records it names,
ADR 0038 and ADR 0040, whose text is in the tree of the tag `v4.2.0`. It
states which branches need attention and when work counts as unpublished.

## Context

Rows, state filters, and sorting describe the checked-out branch, but work
also lies on other local branches. A checked-out branch without upstream
was rated healthy, although another branch without upstream made its
repository need attention, and no record gave a reason for the difference
([#100](https://github.com/mmo-con/headquarters/issues/100)); the
checked-out branch is the one most likely to hold new work. Repositories
without any remote are a different case: they are often local on purpose,
such as experiments or notes, and have nowhere to publish to.

## Decision

### Other branches

Other local branches are reported only when they need attention: no
upstream, a gone upstream, ahead, or behind. `[branches].max_age` and
`ignore` apply; pinned branches bypass them, and a missing pinned branch is
reported only for the lists of one repository. Branches checked out in
another worktree of the store are left to its row, and only `refs/heads`
are considered. Reporting only what needs attention avoids noise without
missing unpublished work, unlike a fixed base branch per repository.

Branches are not compared with a base branch, so a merged branch without
upstream stays reported until it exceeds `max_age` or the branch cleanup
deletes it. Whether a branch is merged is decided on demand by the cleanup
preview ([ADR 0090](0090-branch-cleanup.md)): it needs the default branch of
each store and further processes, or Git 2.41, on every refresh, beyond the
budget of [ADR 0008](0008-compatibility-performance-and-testing.md).

### The checked-out branch

A repository with at least one remote whose checked-out branch has no
upstream needs attention, like one whose upstream is gone; the State column
keeps its symbol for no upstream. This applies regardless of commits, so a
branch just created is flagged too, as other branches are: deciding whether
it has commits of its own would need a comparison with the default branch
on every refresh, beyond the budget. A detached HEAD needs attention for
its own reason, and an unborn HEAD has nothing to publish.

### Local-only repositories

A repository known to have no remote keeps its health, and its branches
are not reported for having no upstream, so a local-only repository is
healthy also with several branches. It is still reported for a missing
pinned branch, or for a local upstream, another branch of it, that a branch
is ahead of or behind. Unknown remotes flag nothing for the checked-out
branch, as for a stale fetch and a remote mismatch, and other branches are
then reported as if there were a remote. `is:noremote`, and the
`--fail-on` state `noremote`, select the repositories known to have no
remote, so that they can be found and checked deliberately.

### States

`is:unpublished`, and the `--fail-on` state, match a repository in which any
local branch holds work that exists only locally, by one rule for all
branches: no upstream, a gone upstream, or commits ahead, or in which a
pinned branch is missing
([#265](https://github.com/mmo-con/headquarters/issues/265)). The name
suggested this while it meant only the other branches, so a check for work
left behind had to combine `unpublished`, `ahead`, and `noupstream`, which
also reported local-only repositories. The exceptions above apply: no
remote, an unborn HEAD, and a detached HEAD, whose commits might be on a
branch, which would need a Git process per repository to tell, and which
`detached` selects. Unknown state matches `unknown`, never `unpublished`.
`is:noupstream` needs a branch, checked out or unborn, and no longer
matches a detached HEAD. Both changed the meaning of a state of the status
report, so its `schema` became 3 ([ADR 0080](0080-status-report.md)). The
branch column, the quick filter of other branches, and `branches` of the
report still describe only the other branches.

## Consequences

- Sorting by health, the health of family rows, and `summary.health` place
  unpublished work on the checked-out branch with the other repositories
  that need attention.
- A local-only repository needs no upstream to look healthy; adding a
  remote makes its branches without upstream visible.
- A branch just created is reported until it has an upstream.
