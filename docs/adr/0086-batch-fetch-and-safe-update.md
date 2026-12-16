# ADR 0086: Batch fetch and safe update

Status: Accepted

This record replaces, together with
[ADR 0087](0087-pinned-branches-in-the-safe-update.md),
[ADR 0088](0088-reasons-and-the-operations-view.md), and
[ADR 0089](0089-reported-branches-and-unpublished-work.md), ADR 0038 (batch
fetch and safe update) and ADR 0040 (unpublished checked-out branch and
local-only repositories), whose text is in the tree of the tag `v4.2.0`.
This record states the targets, the fetch, and the update of the
checked-out branch.

## Context

Batch operations must be useful across many repositories without silently
changing local work or applying stale state, and linked worktrees can share
remote-tracking refs.

## Decision

### Targets

`f`, `u`, and `d` act on the marked repositories, or on the repository or
family under the cursor if none are marked
([ADR 0077](0077-families-in-the-tree.md)); `F`, `U`, and `D` on all
visible repositories, regardless of marks. Marks survive filters, and the
fetch message and the confirmations state how many marked targets are
hidden. In the focused detail panel, `f`, `u`, and `d` act on the
repository shown and ignore the marks
([ADR 0065](0065-focusing-files-and-branches.md)).

### Fetch

A store is fetched once with `git -C <root> fetch --all [--prune]`, and all
its entries are inspected again. Fetches are bounded by `fetch_parallelism`
and a timeout per fetch, and a failure does not stop the batch. Failed and
cancelled fetches can be retried, also interactively in the terminal for a
prompt ([ADR 0005](0005-terminal-handover-and-job-coordination.md)). A
fetch needs no confirmation: it changes remote-tracking refs, not local
branches or the worktree.

### Confirmation and plan

An operation that changes local branches needs a preview and a
confirmation. `u` and `U` list the targets with their state before the
fetch, the incoming commits as of the last fetch
([ADR 0037](0037-commit-lists-of-the-selection.md)), and the pinned
branches to fast-forward (ADR 0087), grouped by what the update does with
them; the preview starts no process. The confirmation is for the intent to
fetch, then fast-forward what is safe.

The confirmation is all or nothing: no row can be deselected, and the
targets are chosen before it, with marks, a filter, or the cursor.
Deselecting rows would add keys and a selection state to the dialog, and in
daily use the limit was noticed but never got in the way: a repository
whose update is not wanted is not marked. Reconsider it if a pinned branch
has to be held back repeatedly while the rest of its repository is
updated.

After the confirmation, every target store is fetched and inspected again,
and the update is planned from the fetched state. A failed fetch is the
skip reason for every repository and branch of its store, and a cancelled
fetch cancels the update. Nothing is updated from stale state.

### The checked-out branch

A target is eligible only if its worktree has no staged, modified,
deleted, renamed, or conflicting entries; no merge, rebase, cherry-pick,
revert, or bisect is in progress; HEAD is a local branch with commits and
an existing upstream whose commit is known; the branch is behind and not
ahead; and no other mutating job or interactive session uses its store.
Untracked and ignored files do not block it, but must not be overwritten.
Exactly the inspected upstream commit is applied:

```text
git -C <root> merge --ff-only --no-autostash --no-overwrite-ignore <upstream commit>
```

`merge --ff-only` rather than `pull --ff-only` keeps network access in the
separate fetch, ignores `pull.*` settings, and applies the planned commit
rather than a later `@{upstream}`. `--no-autostash` overrides
`merge.autoStash`, and `--no-overwrite-ignore` makes a collision with an
ignored file fail instead of replacing it; Git itself refuses to overwrite
untracked files.

Every condition is checked again under the store lock right before the
merge, and the branch, HEAD, upstream, and upstream commit must still match
the plan; otherwise the target is skipped with a reason that asks to retry.
The lock coordinates the jobs of headquarters, not external Git processes,
which can still race after the recheck but cannot change the commit passed
to the merge.

### Never and timeouts

headquarters never automatically creates a stash, merge commit, rebase,
reset, force-push, clone, remote rewrite, or Git configuration change.

`fetch_timeout` bounds every job that a key starts against a store: a fetch,
a fast-forward, and the preview and the deletions of the branch cleanup.
`inspection_timeout` bounds the reads that headquarters starts by itself or
for the selection. A separate timeout for local changes was rejected: they
take milliseconds to seconds, and a started local change runs to completion
regardless ([ADR 0081](0081-git-processes.md)), so it would change no
outcome.

## Consequences

- The fast-forward does not update submodules, like `git merge` itself: a
  submodule whose recorded commit moved stays at its old commit, so the
  worktree is modified and the next update is blocked. If these submodules
  are the only change, the reason names `git submodule update`, which stays
  with the user or the Git client.
- The fast-forward starts the hooks `reference-transaction` and
  `post-merge`, which
  [ADR 0082](0082-untrusted-repository-configuration.md) lists among the
  programs that run only after an explicit key.
- A busy store names its activity, such as a fetch or an interactive
  session, from the coordination of ADR 0005, which also specifies the
  store locks.
