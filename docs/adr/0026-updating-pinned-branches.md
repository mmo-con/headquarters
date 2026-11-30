# ADR 0026: Updating pinned branches

Status: Accepted, amended by [ADR 0029](0029-short-reasons-in-rows.md)

## Context

Developers often work on a feature branch while `main` or `master` falls
behind its upstream. headquarters reports such a branch as another branch
needing attention, but the safe update of
[ADR 0004](0004-batch-fetch-and-safe-update.md) fast-forwards only the
checked-out branch. Updating `main` meant switching branches or opening
every repository in the Git client
([#24](https://github.com/mmo-con/headquarters/issues/24)). A batch switch
to the default branch was rejected: it changes HEAD and the worktree under
a running editor.

ADR 0004 planned this as a separate operation with its own key. Bringing
every repository up to date is one intent, however, and a second key would
mean a second fetch, a second confirmation, and a second result list.
Moving a branch that no worktree has checked out is also less invasive than
the fast-forward of the checked-out branch that `u` already performs: it
touches no worktree, index, or HEAD.

## Decision

`u` and `U` also fast-forward the pinned branches of their target stores
that are not checked out. This amends ADR 0004, which kept such branches
out of `u`, and [ADR 0001](0001-product-boundaries-and-technology.md),
which allowed only the branch cleanup to change other branches. No
configuration option and no key are added; `[branches].pinned`, by default
`["main", "master"]`, names the candidates.

**Candidates.** The pinned branches of a store are the union of the pinned
branches of all its entries, as in the branch cleanup
([ADR 0018](0018-deleting-merged-branches.md)). Several entries of a store
are handled once. A branch checked out in any worktree is not listed; it is
the safe update of the row of that worktree. A branch is listed only if it
is behind its upstream: a branch without upstream, with a gone upstream, or
with commits of its own but nothing to receive misses nothing, and listing
it would bring it back with every update and keep the worklist of ADR 0004
from ever being finished. With `[branches].enabled = false`, branch state
is not read and no branch is offered.

**Preview and plan.** The update confirmation lists the pinned branches
from the inspected state as of the last fetch, after the repositories, with
`↓n` or the reason they are kept; [ADR 0029](0029-short-reasons-in-rows.md)
shows a short label in the row and the full reason for the selected row.
It starts no process. As before, the
confirmation is for the intent; after it, the stores are fetched and
inspected again, and the plan uses that state. A failed fetch is the skip
reason for every repository and branch of the store; a cancelled fetch
cancels the update. A listed branch is planned only if all of these hold:

| Reason if not | Condition |
|---|---|
| not a remote-tracking upstream | the upstream is below `refs/remotes/` |
| diverged | the branch is not ahead of its upstream |
| rebase or bisect in progress | no entry of the store reports one |
| store busy | no other mutating job or interactive session uses the store |

The plan records the branch commit and the full upstream ref, both read by
the inspection in the process that already lists the branches. The
inspection does not read the commits of other upstreams, which would mean
reading every remote-tracking ref with its author and subject; the
upstream commit is therefore read under the lock.

**Update.** One mutating job per branch runs under the store lock. It reads
the branch, its worktree, its upstream, and both commits in one process,
with the planned upstream ref as the only remote-tracking ref, so the
output does not grow with the number of remote refs:

```text
git for-each-ref --format=… refs/heads/<branch> <planned upstream ref>
```

It checks the rebase and bisect markers of every worktree of the store
through the file system, as in
[ADR 0020](0020-branches-of-rebases-and-bisects.md): while a branch is
rebased, its worktree's HEAD is detached, so `%(worktreepath)` does not
name it. It skips the branch if it no longer exists, is checked out, its
commit or upstream ref differs from the plan, or a condition above no
longer holds. Then:

```text
git merge-base --is-ancestor <branch commit> <upstream commit>
git update-ref -m "headquarters: fast-forward" refs/heads/<branch> <upstream commit> <branch commit>
```

A branch that is not an ancestor of its upstream is skipped. Git moves the
ref only if it still points to the checked commit. No worktree, index, or
HEAD is touched, so the state of the worktrees does not matter.

`git fetch . <upstream>:<branch>` was rejected: it starts the fetch
machinery and its hooks for a local ref, and it does not move the branch
from exactly the checked commit. `git branch -f` was rejected because it
forces any update, also one that is not a fast-forward, and has no
compare-and-swap.

**Results.** The update batch has one row per repository and one row per
branch, including the skipped ones. Branch rows do not change the health of
their repository, which describes the checked-out branch. Continuing the
update (`u` in the operations view) also targets repositories with a branch
row that did not succeed. The stores are inspected again afterward.

## Consequences

- One `u` brings both the checked-out branch and the pinned branches up to
  date, also in a repository whose worktree has local changes or whose
  checked-out branch cannot be updated.
- The upstream commit is read under the lock instead of after the fetch.
  Another tool can fetch in between; the ancestry check and the
  compare-and-swap still make the result a fast-forward of the branch that
  was planned, to a commit that its upstream had at that moment.
- `update-ref` starts the `reference-transaction` hook; the fast-forward of
  the checked-out branch starts `reference-transaction` and `post-merge`.
  [ADR 0021](0021-untrusted-repository-configuration.md) lists them among
  the programs that run only after an explicit key.
- The preview and the plan start no process. Each planned branch costs
  three processes under the lock.
- The rule for rebases and bisects is as coarse as in ADR 0020: while one
  worktree rebases, no pinned branch of the store is moved.
- `pinned` decides both which branches are always reported and which ones
  the update moves, and the pins of all entries of a store apply together.
  A branch cannot be reported without being fast-forwarded; keeping it
  where it is means removing it from `pinned` and losing its report. This
  is deliberate: a branch that is strictly behind loses nothing by the
  fast-forward, and a separate option would split one setting into two
  that must be kept consistent. An option can be added if a real need
  appears.
- `update-ref` does not check whether a worktree has the branch checked
  out. If another tool checks out the branch between the recheck and the
  compare-and-swap, the checked-out branch is moved and its worktree then
  differs from HEAD, as after any ref update by another tool. The window is
  the same as for the compare-and-delete of
  [ADR 0019](0019-deleting-squash-and-rebase-merged-branches.md); closing
  it would need a lock that Git does not offer.
