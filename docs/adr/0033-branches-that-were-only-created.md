# ADR 0033: Branches that were only created

Status: Superseded by [ADR 0039](0039-branch-cleanup.md)

## Context

[ADR 0018](0018-deleting-merged-branches.md) keeps a branch without
upstream that is at the commit of the default branch with the reason
`no commits of its own`, for example a branch that was just created. A
review found that the reason misses the same branch once the default
branch has moved on: the user creates `feature` on `main`, switches back,
and pulls. `feature` is then an ancestor of the default branch, merged
into HEAD, and no longer at its commit, so the cleanup deletes it with
`git branch -d`. No commits are lost, but the branch the user was about to
work on disappears.

Ancestry cannot tell such a branch from one whose commits were merged
with a fast-forward. Its reflog can: every command that creates a branch,
`git branch`, `git switch -c`, `git checkout -b`, and `git worktree add
-b`, records `branch: Created from <start>`, and every later commit, reset,
or rename adds an entry.

## Decision

A branch without upstream that is merged into the default branch is kept
with the reason `no commits of its own` also if its reflog has exactly one
entry and that entry records its creation. The reflog is read only for
these branches and only if they are not at the commit of the default
branch: from the file below `logs/refs/heads` of the common Git directory,
without a process, or with `git reflog show -n 2` for a repository with
the reftable backend. A reading error fails the preview of the store
instead of deleting the branch.

## Consequences

- A branch created for work that has not started survives a pull of the
  default branch.
- A branch without reflog, for example with `core.logAllRefUpdates=false`,
  or whose reflog expired, is decided by ancestry as before.
- A branch that was only renamed, reset, or moved back after its creation
  counts as having moved and is deleted if it is merged.
- The preview starts no process for the files backend; the reftable
  backend needs one process per such branch.

This amends [ADR 0018](0018-deleting-merged-branches.md), whose reason
covered only branches at the commit of the default branch.
