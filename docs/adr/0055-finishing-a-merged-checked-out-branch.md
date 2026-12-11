# ADR 0055: Finishing a merged checked-out branch

Status: Accepted

## Context

The branch cleanup ([ADR 0039](0039-branch-cleanup.md)) keeps every
branch that a worktree has checked out, with the reason `checked out`.
After a pull request is merged, this is usually the branch the user worked
on last: it is still checked out, its upstream is gone, and the default
branch has moved on. It is the branch most likely to be left over, in
every repository where work was finished
([#96](https://github.com/mmo-con/headquarters/issues/96)). Removing it
meant opening each repository in the Git client, switching to the default
branch, updating it, and deleting the branch there, although the cleanup
preview already knows that the branch can be deleted: it checks the
containment of every gone branch, also of a checked-out one.

[ADR 0038](0038-batch-fetch-and-safe-update.md) rejected a batch switch to
the default branch as part of the safe update, because it changes HEAD and
the worktree under a running editor without being asked for. Finishing a
branch is a different intent: the branch is done, its work is in the
default branch, and switching away from it is the step the user would take
next.

This record amends [ADR 0001](0001-product-boundaries-and-technology.md),
[ADR 0021](0021-untrusted-repository-configuration.md),
[ADR 0031](0031-clean-filters-of-the-repository-configuration.md),
[ADR 0032](0032-finishing-started-local-changes.md),
[ADR 0038](0038-batch-fetch-and-safe-update.md), and
[ADR 0039](0039-branch-cleanup.md).

## Decision

### Candidates

A branch checked out in the worktree that reads the store for the preview
is **finished** if the cleanup would delete it were it not checked out, by
the rules of ADR 0039, and all of these hold:

- the state of the worktree is known, and it has no staged, modified,
  deleted, renamed, or conflicting entries; untracked files do not block
  it, as in the safe update;
- no merge, rebase, cherry-pick, revert, or bisect is in progress in the
  worktree, and no rebase or bisect in any worktree of the store;
- the local branch named like the default branch, such as `main` for
  `origin/main`, exists, is merged into the default branch, that is, has
  no commits of its own, and is not checked out in any worktree;
- in a partial clone, the switch needs no object that the clone lacks
  (see [Partial clones](#partial-clones)).

Finishing is part of `d` and `D`; it has no key or option of its own. The
preview is the confirmation and names every worktree that will be
switched, so a separate opt-in would add a mode without adding
information.

A checked-out branch that cannot be finished is kept with the reason
`checked out` and a text that names the condition and its remedy, such as
`checked out with changes to tracked files; commit or stash them first`.
A branch that the cleanup would keep anyway keeps `checked out` as
before. A branch checked out in another worktree of the store is kept
with `checked out in <path>`: switching it would need the state of that
worktree, and linked worktrees are left to the Git client
([#144](https://github.com/mmo-con/headquarters/issues/144)).

### Finishing

One mutating job per branch runs under the store lock, like a deletion. It
inspects the worktree again, reads the branches again with the recheck of
ADR 0039, and plans the branch again from this state. It skips the branch
if it moved since the preview or can no longer be finished. A branch that
is no longer checked out in this worktree is deleted as an ordinary
branch if the cleanup still deletes it, without a switch. A branch that
the preview deletes without a switch but that is checked out in this
worktree by now is skipped, because the job did not inspect the worktree
again. Otherwise:

1. If the local default branch is behind the default branch, it is
   fast-forwarded to the commit of the default branch, with the
   ancestry check and the compare-and-swap of the pinned branches
   ([ADR 0038](0038-batch-fetch-and-safe-update.md#pinned-branches)),
   while no worktree has it checked out.
2. The worktree switches to it:

   ```text
   git switch --no-guess --no-recurse-submodules --no-overwrite-ignore <default branch>
   ```

3. The branch is deleted by the rules of ADR 0039: `git branch -d` if the
   default branch contains it by ancestry, otherwise the
   compare-and-delete at the checked commit.

Fast-forwarding before the switch leaves the worktree at the commit of the
default branch, which contains the work of the branch. Switching to an
older local default branch first would remove the files of the branch
from the worktree and bring them back with the next update.

The commit of the default branch is read again when the job runs; a
fetch between the preview and the job can move it, and the result is
still a fast-forward that contains the branch. Each step is a local change of
[ADR 0032](0032-finishing-started-local-changes.md): cancellation stops the
job between steps, never during one. Every stop between steps leaves a
consistent state: a fast-forwarded default branch that is not checked out,
or a worktree on the default branch with the finished branch still
present, which the next `d` deletes as an ordinary merged branch.

`--no-guess` keeps Git from creating a branch from a remote-tracking
branch, `--no-recurse-submodules` keeps submodules where they are, as the
fast-forward of the safe update does, whatever `submodule.recurse` says,
and `--no-overwrite-ignore` makes a collision with an ignored file fail
instead of replacing it; Git itself refuses to overwrite untracked files.
A failed switch fails the row with Git's message and leaves the branch
checked out.

### Partial clones

In a partial clone, `git switch` fetches the blobs it lacks from the
promisor remote, which would let `d` and `D` start the transport and
credential helpers of the repository, although only `f`, `F`, `u`, and
`U` contact a server ([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)).
With `GIT_NO_LAZY_FETCH=1` the switch fails instead, but only after it has
removed files that the default branch does not have, while HEAD stays on
the branch. The objects are therefore checked before the switch, as the
containment check of [ADR 0039](0039-branch-cleanup.md) does:

- If the branch checked out in the worktree that reads the store could be
  finished, the read reads whether the store is a partial clone, unless
  the containment check has read it.
- In a partial clone, Git 2.44 or newer lists the files that the switch
  writes, with `git diff-tree -r -z --no-renames <branch> <default>`,
  and looks for their blobs with `git cat-file --batch-check`, both with
  `GIT_NO_LAZY_FETCH=1`. If a blob or a tree is missing, the branch is
  kept with `checked out; switching needs objects missing from this
  partial clone; switch in the Git client`.
- Older Git ignores the variable and would fetch the objects it looks
  for; in a partial clone the branch is kept with `checked out; switching
  in a partial clone needs Git 2.44`.

The check is conservative in a sparse checkout: it also looks for the
blobs of files outside the sparse patterns, which the switch does not
write. In a blobless sparse clone, as `git clone --filter=blob:none
--sparse` or `scalar clone` creates, the branch is therefore kept when the
default branch changed such a file, although the switch would need no
missing object. Leaving these files out of the check needs the sparse
patterns, also for files that the default branch adds, and is left to a
later change.

The recheck of the job reads the same, so the switch runs only if the
clone has every object it needs. It still runs with `GIT_NO_LAZY_FETCH=1`,
so that a missing object fails it instead of contacting the server.

### Preview

A finished branch is listed under `Delete` like any deleted branch. Its
row shows `after switch` where a kept branch shows its short reason; the
decision in the detail block names the switch, the fast-forward if any,
and the deletion method, for example `switch to main, fast-forwarded to
1a2b3c4, then delete: git branch -d`. The question above the list counts
these branches separately, for example
`Delete 5 merged branches in 2 repositories? 1 of them after switching its
worktree to the default branch.`

## Consequences

- After a pull request is merged, `f` and `d` leave the worktree on the
  updated default branch and the branch deleted, without opening the Git
  client.
- `d` and `D` can change HEAD and the files of a worktree. They do so only
  for a branch that the preview lists under `Delete` with `after switch`,
  in a worktree without changes to tracked files; an editor sees the files
  of the default branch, as after a safe update.
- Submodules stay at their commit; if the default branch records another
  one, the worktree shows the submodule as modified, as after a safe
  update.
- The switch starts the `post-checkout` hook and the smudge filters of the
  files it changes, the fast-forward the `reference-transaction` hook;
  like the other hooks and filters of the cleanup, they run only after `d`
  or `D` ([ADR 0021](0021-untrusted-repository-configuration.md)).
- Opening the preview starts one additional process per store if the
  branch checked out in the reading worktree could be finished, to read
  whether the store is a partial clone, unless the containment check read
  it; in a partial clone with Git 2.44 or newer, two more look for the
  objects of the switch. Finishing a branch costs the processes of an
  inspection and of the recheck of a deletion, including these, two for
  the fast-forward if the default branch is behind, one for the switch,
  and one or two for the deletion.
- In a partial clone, a branch is finished only if the clone has every
  object that the switch needs; `d` and `D` never contact the server.
- A linked worktree whose branch is finished stays a worktree; removing
  it stays with the Git client.
