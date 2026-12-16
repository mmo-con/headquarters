# ADR 0090: Branch cleanup

Status: Accepted

This record replaces, together with
[ADR 0091](0091-the-branch-cleanup-preview.md),
[ADR 0092](0092-containment-check.md),
[ADR 0093](0093-deleting-branches.md), and
[ADR 0094](0094-finishing-a-merged-checked-out-branch.md), ADR 0039 (branch
cleanup), ADR 0042 (reported branches in the cleanup preview), and ADR 0055
(finishing a merged checked-out branch), whose text is in the tree of the
tag `v4.2.0`. This record states what the cleanup deletes and when.

## Context

Local branches accumulate after their work was merged. headquarters reports
other local branches that need attention, but removing them meant opening
every repository in the Git client
([#45](https://github.com/mmo-con/headquarters/issues/45)). Many hosting
services merge with a squash or rebase, which puts new commits on the
default branch, so ancestry alone finds few merged branches
([#89](https://github.com/mmo-con/headquarters/issues/89)). Reviews found
that early versions deleted a branch in the middle of a rebase, deleted
long-lived branches such as `develop`, deleted a branch that was only
created, and contacted the server in partial clones; the rules of these
records exclude each case.

## Decision

headquarters deletes local branches whose work is in the default branch, as
a batch with a preview and one confirmation. This amends the product
boundaries of [ADR 0001](0001-product-boundaries-and-technology.md): the
Git client remains responsible for every other change to branches, and
remote branches are never changed.

### Targets and the default branch

`d` and `D` follow the targets of
[ADR 0086](0086-batch-fetch-and-safe-update.md). The preview opens at once
and reads each store without network access. The default branch is the
target of `refs/remotes/<remote>/HEAD` of the primary remote
([ADR 0002](0002-inventory-and-repository-identity.md)), without a fallback
to a local `main` or `master`; a repository without a remote or this ref is
listed with the reason and the hint `git remote set-head <remote> --auto`.
The entries of a store are read once. The reads run in the pool for the
selection ([ADR 0102](0102-commit-lists-of-the-selection.md)) with
`fetch_timeout`, since the containment check of a large store can take
longer than an inspection, and the confirmation is accepted only after
every read, so no dialog becomes confirmable asynchronously. The
inspection keeps its cost.

### Fetch hint

Whether an upstream is gone is known only as of the last fetch with
`--prune`. The preview does not fetch, which would make it a network
operation without an explicit key
([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)).
Instead it says how many target repositories with remotes were not fetched
since headquarters started, and asks to press `f` after `d`, or `F` after
`D`. The time of the last fetch is the newest `FETCH_HEAD` of the store, so
a fetch by another tool counts; repositories without remotes or with an
unknown fetch time are not counted. The hint uses the start of the session,
not the seven days of a stale fetch: a branch is often deleted on the
server minutes before the user cleans up, so any fixed age would hide the
reason for an empty preview.

### Candidates

A branch is deleted only in one of two cases:

- **Upstream gone:** its upstream is gone, the sign that it was removed on
  the server, and all its changes are in the default branch, by ancestry or
  by content ([ADR 0092](0092-containment-check.md)), also when the default
  branch points to its commit after a fast-forward merge on the server.
- **No upstream:** it is merged into the default branch and into HEAD of the
  worktree that runs the deletion, and it was not only created.

A branch whose upstream still exists is never deleted, even if merged:
long-lived branches such as `develop`, release branches, and a branch just
pushed without commits of its own are still in use on the server. It is
deleted once a fetch with `--prune` marks it gone; hosting services that
keep merged branches leave them to the Git client. The local branch named
like the default branch is never deleted, and neither are pinned branches,
branches with unpushed commits, or branches checked out in a worktree,
unless the cleanup finishes them
([ADR 0094](0094-finishing-a-merged-checked-out-branch.md)).

**Aliases.** A local branch can be a symbolic ref to another, for example
after `git symbolic-ref refs/heads/master refs/heads/main`. `git update-ref`
follows it, so deleting `master` would delete `main`, which the preview does
not name, and `%(worktreepath)` is empty for the alias. The read includes
`%(symref)`, and an alias is always kept.

**Only created.** Ancestry cannot tell a branch whose commits were merged
with a fast-forward from one created on `main` before `main` moved on. The
reflog can: a branch without upstream that is merged is kept as having no
commits of its own if it is at the commit of the default branch, or if its
reflog has exactly one entry that records its creation, as written by
`git branch`, `git switch -c`, `git checkout -b`, and `git worktree add
-b`. The reflog is read only for these branches, from `logs/refs/heads` of
the common Git directory, whose location and format Git documents
([ADR 0081](0081-git-processes.md)), or with one process for the reftable
backend. A reading error fails the preview of the store instead of
deleting the branch.

## Consequences

- Merged branches, also of squash and rebase merges, can be removed across
  a collection without opening each repository. Gone branches need no safe
  update first; a branch without upstream that is merged into the default
  branch but not into HEAD does, since `git branch -d` checks HEAD.
- A branch created for work that has not started survives a pull of the
  default branch. A branch without reflog, or whose reflog expired, is
  decided by ancestry, and a branch only renamed, reset, or moved back
  counts as moved. The reflog message is Git's own and untranslated but not
  documented; if it changed, such branches would be decided by ancestry,
  and no commits would be lost.
- The server state is a statement about the last fetch, which the preview
  says, with its age.
