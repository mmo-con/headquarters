# ADR 0092: Containment check

Status: Accepted

This record replaces, together with
[ADR 0090](0090-branch-cleanup.md) and the records it names, ADR 0039,
ADR 0042, and ADR 0055, whose text is in the tree of the tag `v4.2.0`. It
states how the branch cleanup decides that a squash- or rebase-merged
branch is in the default branch.

## Context

A branch merged on the server with a squash or rebase has new commits on
the default branch, so it is no ancestor of it. Its changes may also have
been edited further on the default branch, such as the next entry of a
changelog next to its lines.

## Decision

A gone branch that is not an ancestor of the default branch is deleted if
merging it into a commit `C` of the default branch since it branched off
would change nothing. The check walks the first-parent history of the
default branch from the merge base of the branch towards the tip, oldest
first, and takes the first `C` for which

```text
git merge-tree --write-tree --no-messages <C> <branch commit>
```

succeeds without conflicts and yields the tree of `C`, byte for byte. Then
all changes of the branch were in the default branch at `C`. Merging into
the tip instead would use the branch's old fork point as base, so any later
change next to its lines would fail the check for every older branch.
Comparing patches, for example with `git cherry` or `git patch-id
--verbatim`, was rejected: patch IDs ignore whitespace or line numbers and
fail for a rebase merge whose conflicts were resolved.

- **No merge base:** a branch of unrelated histories is kept.
- **Limit:** the search checks at most the oldest 200 commits of that
  history. A branch without a hit within them is kept with a reason of its
  own, so that a long search is never mistaken for missing changes.
- **Batching:** with Git 2.40 or newer, the checks of a branch run in one
  `git merge-tree --stdin` process, which conflicts do not end; if Git ends
  it for another reason before a hit, the read fails instead of keeping the
  branch, because all merges share the merge base and none can be refused.
  Git 2.38 and 2.39 run one process per commit, up to the same limit.
  Older Git keeps such branches with a reason that names Git 2.38.
- **Objects:** `merge-tree --write-tree` writes the objects of every
  result, also of a conflict, several hundred unreferenced objects for a
  branch searched to the limit, which could start Git's automatic garbage
  collection in the user's next command. The merges therefore write to a
  temporary object directory that reads the objects of the store through
  `GIT_ALTERNATE_OBJECT_DIRECTORIES` and is deleted after the read, so the
  preview leaves the store unchanged.
- **Partial clones:** every merge runs without transports
  ([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)), so a
  missing blob is an error instead of a fetch from the promisor remote,
  which would start the transport and credential helpers of the repository
  and could stall the preview until its timeout. With Git 2.44 or newer, a
  check that fails in a partial clone keeps the branch; whether the store
  is one is read only after a check failed, and elsewhere the failure is an
  error. Older Git ignores `GIT_NO_LAZY_FETCH`, so the preview reads first
  whether the store is a partial clone, and if it is, no check runs and
  such branches are kept.
- **Reuse:** a result depends only on the objects of the default commit and
  the branch commit, which never change, and on the limit. A preview reuses
  the result of an earlier one in the same session for the same store and
  commits, so pressing `d` again merges only for branches whose commits
  changed. The results live in memory only, and a failed check is not
  kept. The recheck before a deletion never uses them and always merges,
  so a result that is out of date, for example after a change to the
  configuration or the attributes that `merge-tree` reads, can change the
  preview but never delete a branch.

The preview remembers `C` for the deletion
([ADR 0093](0093-deleting-branches.md)).

## Consequences

- Branches of squash and rebase merges are found also when the default
  branch changed their lines later.
- The guarantee is not Git's merge check but this check, which compares
  exact content. A branch whose changes were merged and later reverted is
  deleted, since its content was in the default branch at `C`; its commits
  stay in the history of the default branch.
- A branch merged more than 200 commits after its fork point is kept and
  stays with the Git client. In a partial clone, such branches are deleted
  only if the merges find every blob they need locally; the preview never
  contacts the server.
- The preview starts up to four Git processes per store, plus, per gone
  branch not merged by ancestry, up to three with Git 2.40 and up to 202
  with Git 2.38 and 2.39, and with Git older than 2.44 one more per store
  to read whether it is a partial clone. A preview in the same session
  starts none of the containment processes for an unchanged branch.
- The merges run merge drivers named in the configuration and in
  `.gitattributes`, only after `d` or `D`
  ([ADR 0082](0082-untrusted-repository-configuration.md)).
