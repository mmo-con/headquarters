# ADR 0093: Deleting branches

Status: Accepted

This record replaces, together with
[ADR 0090](0090-branch-cleanup.md) and the records it names, ADR 0039,
ADR 0042, and ADR 0055, whose text is in the tree of the tag `v4.2.0`. It
states how the branch cleanup deletes a branch after the confirmation.

## Context

`git branch -d` refuses a branch that a worktree uses: checked out, being
rebased, or being bisected, and one not merged into HEAD or its upstream.
A branch merged only by content ([ADR 0092](0092-containment-check.md)) or
not into HEAD needs another way, which Git does not guard the same way:
deleting a squash-merged branch in the middle of an interactive rebase made
`git rebase --continue` fail and left the rebased commits on a detached
HEAD. While a rebase or bisect runs, the worktree's HEAD is detached, so
`%(worktreepath)` does not name the branch.

## Decision

### Rebases and bisects

While a rebase or bisect is in progress in any worktree of the store, every
branch that would be deleted with a compare-and-delete is kept. The state
is read without a Git process, from the `rebase-merge`, `rebase-apply`, and
`BISECT_LOG` markers of every worktree, in the layout of
gitrepository-layout(5), also of worktrees that are no entries of the
inventory; a marker that cannot be checked fails the read instead of
counting as no operation. Branches deleted with `git branch -d` are not
affected, since Git checks them itself. The rule is coarser than Git's,
which checks the branch each operation uses, but that branch is recorded
only in the contents of the state directories, whose format Git does not
document and [ADR 0081](0081-git-processes.md) rules out parsing.

### Deletion

One mutating job per branch runs under the store lock. It reads the state
again, applies the same rules, the markers included, and skips the branch
if it no longer exists, its commit changed since the preview, or a rule no
longer holds.

- A branch merged into the default branch by ancestry and into HEAD is
  deleted with `git branch -d -- <branch>`, never `-D`: if anything changed
  after the recheck, Git refuses, and the row fails with its message.
- A gone branch merged only by content, or not into HEAD, is deleted with a
  compare-and-delete of the checked commit:

  ```text
  git update-ref --no-deref -d refs/heads/<branch> <checked commit>
  ```

  Git deletes the ref only if it still points to that commit, and
  `--no-deref` keeps a branch that became an alias after the recheck from
  deleting its target. For a branch merged by content, the recheck merges
  it into the remembered commit `C` only; `C` must still be in the
  first-parent history of the default branch since the merge base, and the
  merge must still change nothing. Afterward,
  `git config --remove-section branch.<branch>` removes the upstream and
  push configuration that `update-ref -d` leaves, as `git branch -d`
  removes it. A section that is already absent counts as removed; any other
  failure, such as a locked configuration file, fails the row after the ref
  was deleted, and the message names the command. A retry finds the branch
  gone and skips the row.

### The message of a missing section

Git reports a missing section with status 128, as every fatal error, and
tells it apart only in its message. The client therefore runs
`git config --remove-section` with `LC_ALL=C` and looks for
`no such section` in stderr. This is the only place where stderr is
evaluated, an exception to [ADR 0081](0081-git-processes.md), and the only
background process whose locale is set. Reading the configuration after a
failure, to see whether the section exists, was rejected: it adds a process
and code for what the message settles. If Git words the message differently
one day, the row of a branch without a section fails with the message that
names the command, after the ref was deleted, and a test notices it.

The deletions are rows of the operations view
([ADR 0088](0088-reasons-and-the-operations-view.md)), and a failure does
not stop the batch. They do not change the health of the repository, which
describes its state, not the latest deletion. The stores are inspected
again afterward.

## Consequences

- The ref and its reflog are removed. A branch merged by ancestry stays
  reachable from the default branch, and one without upstream from HEAD. A
  branch merged by content only had its content in the default branch at
  `C`; its own commits can become unreachable and are eventually removed by
  Git's garbage collection.
- While one worktree rebases or bisects, every branch of the store that
  needs a compare-and-delete is kept; finishing or aborting the operation
  and pressing `d` again deletes them.
- Deleting a branch by content costs one merge in the recheck.
- `update-ref` starts the hook `reference-transaction`, only after `d` or
  `D` ([ADR 0082](0082-untrusted-repository-configuration.md)).
