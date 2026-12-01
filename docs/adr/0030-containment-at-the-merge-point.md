# ADR 0030: Containment at the merge point

Status: Superseded by [ADR 0039](0039-branch-cleanup.md)

## Context

[ADR 0019](0019-deleting-squash-and-rebase-merged-branches.md) deletes a
branch with a gone upstream that is not an ancestor of the default branch
if merging it into the tip of the default branch would change nothing. The
merge uses the branch's old fork point as base, so any later change of the
default branch next to or inside the branch's lines makes the merge conflict
or yield another tree. ADR 0019 accepted this for "a squash merge whose
lines were changed again", but it is the common case: when every pull
request adds an entry to the same section of a changelog, the next merge
breaks the check for all older branches, and usually only the most recently
merged branch is deletable
([#89](https://github.com/mmo-con/headquarters/issues/89)).

Comparing patches stays rejected for the reason of ADR 0019. A
`git patch-id --verbatim` keeps whitespace, but it ignores line numbers and
fails for a rebase merge whose conflicts were resolved.

One `merge-tree` process costs a few milliseconds, nearly all of it process
start; the merge itself is a fraction of that.

## Decision

The containment check of ADR 0019 runs against the merge point instead of
the tip. It walks the first-parent history of the default branch from the
merge base of the branch towards the tip, oldest first:

```text
git merge-base <default commit> <branch commit>
git rev-list --first-parent --reverse <merge base>..<default commit>
```

and takes the first commit `C` for which

```text
git merge-tree --write-tree --no-messages <C> <branch commit>
```

succeeds without conflicts and yields the tree of `C`, byte for byte. If
there is such a commit, all changes of the branch were in the default
branch at `C`, and the branch is deleted as in ADR 0019. A branch without
a merge base, such as one of unrelated histories, is kept.

- **Limit.** The search checks at most the oldest 200 commits of that
  history. A branch without a hit within them is kept with the reason
  `upstream gone, changes not in the first 200 commits of <default> since
  the branch`, so that a long search is never mistaken for missing changes.
- **Batching.** With Git 2.40 or newer, the checks of a branch run in one
  `git merge-tree --stdin` process. Conflicts do not end it; if Git ends it
  for another reason before a hit, the read fails instead of keeping the
  branch, because all merges share the merge base and none can be refused.
  Git 2.38 and 2.39 run one process per commit, up to the same limit. Older
  Git keeps the reason of ADR 0019.
- **Objects.** `merge-tree --write-tree` writes the objects of every merge
  result, also of a conflict, to the object database. Most results of a
  search differ from `C` and would be new, unreferenced objects, several
  hundred for a branch searched to the limit; across many branches and
  repositories they can start Git's automatic garbage collection in the
  next command of the user. The merges
  therefore write to a temporary object directory, `GIT_OBJECT_DIRECTORY`,
  that reads the objects of the store through
  `GIT_ALTERNATE_OBJECT_DIRECTORIES`; it is deleted after the read, so the
  preview leaves the store unchanged.
- **Recheck.** The preview remembers the commit of the branch and `C`. The
  recheck under the store lock of
  [ADR 0018](0018-deleting-merged-branches.md) checks only the branch it
  deletes, and only if it still points to the remembered commit; a branch
  that moved is skipped without a merge. `C` must still be in the
  first-parent history of the default branch since the merge base, and
  merging the branch into `C` must still change nothing. Otherwise the
  branch is skipped. It is deleted with the compare-and-delete of ADR 0019.
- **Display.** The detail block of a branch merged by content names `C` as
  the commit at which the default branch had all its changes; later
  commits may have changed or reverted them.

## Consequences

- Branches of squash and rebase merges stay deletable when the default
  branch changes their lines later, which the cleanup of ADR 0019 left to
  the Git client.
- A branch whose changes were merged and later reverted on the default
  branch is deleted, because its content was in the default branch at `C`.
  The tip check of ADR 0019 kept it. Its commits stay in the history of the
  default branch.
- The preview runs up to three processes per gone branch with Git 2.40, and
  up to 202 with Git 2.38 and 2.39 for a branch that was deleted on the
  server without a merge. Deleting a branch still costs one merge.
- A branch merged more than 200 commits of the default branch after its
  fork point is kept and stays with the Git client.
