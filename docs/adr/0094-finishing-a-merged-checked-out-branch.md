# ADR 0094: Finishing a merged checked-out branch

Status: Accepted

This record replaces, together with
[ADR 0090](0090-branch-cleanup.md) and the records it names, ADR 0039,
ADR 0042, and ADR 0055, whose text is in the tree of the tag `v4.2.0`. It
states how the branch cleanup deletes the merged branch that a worktree has
checked out.

## Context

After a pull request is merged, the branch the user worked on last is
usually still checked out, its upstream is gone, and the default branch
has moved on. It is the branch most likely to be left over
([#96](https://github.com/mmo-con/headquarters/issues/96)), and the cleanup
kept it as `checked out`, although its preview already knows that the
branch can be deleted. [ADR 0087](0087-pinned-branches-in-the-safe-update.md)
rejected a batch switch to the default branch in the safe update, because
it changes HEAD and the worktree under a running editor without being asked
for. Finishing a branch is a different intent: its work is in the default
branch, and switching away from it is the user's next step.

## Decision

### When a branch is finished

A branch checked out in the worktree that reads the store for the preview
is finished if the cleanup would delete it were it not checked out
([ADR 0090](0090-branch-cleanup.md)), and the worktree's state is known,
without staged, modified, deleted, renamed, or conflicting entries;
untracked files do not block it, as in the safe update. No merge, rebase,
cherry-pick, revert, or bisect may run in the worktree, and no rebase or
bisect in any worktree of the store. The local branch named like the
default branch, such as `main` for `origin/main`, must exist, have no
commits of its own, be checked out nowhere, and be no alias, which the
fast-forward would move. The store must not be a partial clone.

Finishing is part of `d` and `D`, without a key or option of its own: the
preview is the confirmation and names every worktree that will be switched,
so an opt-in would add a mode without adding information. A finished
branch is listed under `Delete` with `after switch`, and the detail block
names the switch, a fast-forward, and the deletion method. A checked-out
branch that cannot be finished is kept as `checked out` with the condition
and its remedy, such as committing or stashing first. A branch checked out
in another worktree is kept with its path: switching it would need the
state of that worktree, and linked worktrees are left to the Git client
([#144](https://github.com/mmo-con/headquarters/issues/144)).

### Steps

One mutating job per branch runs under the store lock. It inspects the
worktree again, rechecks the branch as a deletion does
([ADR 0093](0093-deleting-branches.md)), and plans it again; it skips the
branch if it moved or can no longer be finished. A branch no longer checked
out here is deleted as an ordinary branch, and one that the preview deletes
without a switch but that is checked out here by now is skipped, since its
worktree was not inspected again. Otherwise:

1. A local default branch behind the default branch is fast-forwarded to
   its commit, with the ancestry check and the compare-and-swap of ADR 0087.
2. The worktree switches to it:

   ```text
   git switch --no-guess --no-recurse-submodules --no-overwrite-ignore <default branch>
   ```

3. The branch is deleted as ADR 0093 states.

Fast-forwarding first leaves the worktree at a commit that contains the
work of the branch; switching to an older local default branch first would
remove its files and bring them back with the next update. The commit of
the default branch is read again when the job runs, so a fetch since the
preview still gives a fast-forward that contains the branch. Each step is
a local change that runs to completion
([ADR 0081](0081-git-processes.md)), so a cancellation stops the job only
between steps, and every stop leaves a consistent state, which the next
`d` finishes as an ordinary deletion. `--no-guess` keeps Git from creating
a branch from a remote-tracking one, `--no-recurse-submodules` keeps
submodules where they are, as the safe update does, and
`--no-overwrite-ignore` makes a collision with an ignored file fail; Git
itself refuses to overwrite untracked files. A failed switch fails the row
and leaves the branch checked out.

### Partial clones

A branch checked out in a partial clone is not finished. `git switch`
fetches the blobs it lacks from the promisor remote, which would let `d`
start transports and credential helpers, although only the fetch and the
update contact a server
([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)); with
`GIT_NO_LAZY_FETCH=1`, which Git 2.44 honors, the switch fails instead, but
only after it removed files, while HEAD stays on the branch. Checking
beforehand whether the clone has every object the switch needs was
rejected: a blobless clone lacks the blobs of the commits that others added
to the default branch, so the branch would be kept anyway in the usual
case, at the cost of more processes and a version-dependent check. If a
branch could be finished, the read therefore reads whether the store is a
partial clone, unless the containment check
([ADR 0092](0092-containment-check.md)) did, and the job reads it again;
the switch keeps `GIT_NO_LAZY_FETCH=1` as a backstop.

## Consequences

- After a merge, `f` and `d` leave the worktree on the updated default
  branch and the branch deleted, without the Git client.
- `d` and `D` change HEAD and the files of a worktree only for a branch
  listed with `after switch`, in a worktree without changes to tracked
  files; an editor sees the default branch, as after a safe update.
  Submodules stay at their commit.
- The switch starts the `post-checkout` hook and smudge filters, and the
  fast-forward `reference-transaction`, only after `d` or `D`
  ([ADR 0082](0082-untrusted-repository-configuration.md)).
- The preview starts one more process per store if a branch could be
  finished; finishing costs an inspection, the recheck, two processes for
  a fast-forward, one for the switch, and one or two for the deletion.
- In a partial clone, a checked-out branch stays with the Git client. A
  linked worktree whose branch is finished stays a worktree.
