# ADR 0087: Pinned branches in the safe update

Status: Accepted

This record replaces, together with
[ADR 0086](0086-batch-fetch-and-safe-update.md) and the records it names,
ADR 0038 and ADR 0040, whose text is in the tree of the tag `v4.2.0`. It
states how the safe update moves branches that are not checked out.

## Context

Developers often work on a feature branch while `main` or `master` falls
behind its upstream ([#24](https://github.com/mmo-con/headquarters/issues/24)).
The safe update of [ADR 0086](0086-batch-fetch-and-safe-update.md) moved
only the checked-out branch.

## Decision

`u` and `U` also fast-forward the pinned branches of their target stores
that are not checked out. Bringing every repository up to date is one
intent; a separate key would mean a second fetch, a second confirmation,
and a second result list. Moving a branch that no worktree has checked out
touches no worktree, index, or HEAD, so it is less invasive than the
fast-forward of the checked-out branch. A batch switch to the default
branch was rejected: it changes HEAD and the worktree under a running
editor. The branch cleanup switches a worktree only to finish a branch
that it deletes, which its preview lists
([ADR 0094](0094-finishing-a-merged-checked-out-branch.md)).

**Candidates.** `[branches].pinned`, by default `["main", "master"]`, names
them; no other option and no key are added. The pinned branches of a store
are those of all its entries together, as in the branch cleanup, and a
store is handled once. A branch checked out in any worktree is left to the
update of that worktree. A branch is listed only if it is behind its
upstream: one without upstream, with a gone upstream, or with commits of
its own but nothing to receive misses nothing, and listing it would bring
it back with every update, so the worklist would never be finished. With
`[branches].enabled = false`, branch state is not read and no branch is
offered.

**Plan.** A listed branch is planned only if it is no symbolic ref to
another branch, which the fast-forward would move although
`%(worktreepath)` is empty for the alias; its upstream is below
`refs/remotes/`; it is not ahead of its upstream; no worktree of the store
has a rebase or bisect in progress; and no other mutating job or
interactive session uses the store. Each failed condition has a label
([ADR 0088](0088-reasons-and-the-operations-view.md)). The plan records the
branch commit and the full upstream ref, which the inspection reads in the
process that lists the branches. It does not read the commits of other
upstreams, which would mean reading every remote-tracking ref with its
author and subject, so the upstream commit is read under the lock.

**Update.** One mutating job per branch runs under the store lock. It reads
the branch, its worktree, its upstream, and both commits in one
`for-each-ref` with the planned upstream ref as the only remote-tracking
ref, so the output does not grow with the number of remote refs. It
checks the rebase and bisect markers of every worktree of the store through
the file system, since a rebased branch's worktree has a detached HEAD and
`%(worktreepath)` does not name it. It skips the branch if it no longer
exists, is checked out, is an alias, its commit or upstream ref differs
from the plan, or a condition above no longer holds. Then:

```text
git merge-base --is-ancestor <branch commit> <upstream commit>
git update-ref -m "headquarters: fast-forward" refs/heads/<branch> <upstream commit> <branch commit>
```

A branch that is not an ancestor of its upstream is skipped, and Git moves
the ref only if it still points to the checked commit. `git fetch .
<upstream>:<branch>` was rejected: it starts the fetch machinery and its
hooks for a local ref and does not move the branch from exactly the checked
commit. `git branch -f` was rejected: it forces any update, also one that is
not a fast-forward, and has no compare-and-swap.

## Consequences

- One `u` brings the checked-out branch and the pinned branches up to date,
  also where the worktree has local changes or the checked-out branch
  cannot be updated.
- The preview and the plan start no process; each planned branch costs
  three processes under the lock. `update-ref` starts the hook
  `reference-transaction`.
- The upstream commit is read under the lock, not after the fetch. Another
  tool can fetch in between; the ancestry check and the compare-and-swap
  still make the result a fast-forward of the planned branch to a commit
  that its upstream had at that moment.
- While one worktree rebases or bisects, no pinned branch of its store is
  moved, as coarse as in the branch cleanup.
- `pinned` decides both which branches are always reported and which ones
  the update moves. Keeping a branch where it is means removing it from
  `pinned` and losing its report. This is deliberate: a branch strictly
  behind loses nothing by a fast-forward, and a second option would split
  one setting into two that must agree. One can be added if a real need
  appears.
- `update-ref` does not check whether a worktree has the branch checked
  out. If another tool checks it out between the recheck and the
  compare-and-swap, its worktree then differs from HEAD, as after any ref
  update by another tool; closing that window, the same as for the
  deletions of the branch cleanup, would need a lock that Git does not
  offer.
