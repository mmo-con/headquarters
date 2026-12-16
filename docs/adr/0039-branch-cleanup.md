# ADR 0039: Branch cleanup

Status: Accepted, amended by [ADR 0042](0042-reported-branches-in-the-cleanup-preview.md)
and [ADR 0055](0055-finishing-a-merged-checked-out-branch.md)

## Context

Local branches accumulate after their work was merged. headquarters reports
other local branches that need attention, including those whose upstream is
gone, but removing them meant opening every repository in the Git client
([#45](https://github.com/mmo-con/headquarters/issues/45)). Many hosting
services merge pull requests with a squash or rebase merge, which puts new
commits on the default branch, so ancestry alone finds few merged
branches ([#89](https://github.com/mmo-con/headquarters/issues/89)).
Reviews found that early versions deleted a branch in the middle of a
rebase, deleted long-lived branches such as `develop`, deleted a branch
that was only created, and contacted the server in partial clones; the
rules below exclude each case.

This record replaces ADR 0018, 0019, 0020, 0022, 0023, 0027, 0030, 0033,
and 0034; their text is in the tree of tag `v1.3.0`.

## Decision

headquarters deletes local branches whose work is in the default branch, as
a batch with a preview and one confirmation. This amends the product
boundaries of [ADR 0001](0001-product-boundaries-and-technology.md); the
Git client remains responsible for every other change to branches. Remote
branches are never changed.

### Targets and preview

`d` targets marked repositories, or the repository or family under the
cursor if none are marked; `D` targets all visible repositories, following
the target rules of [ADR 0038](0038-batch-fetch-and-safe-update.md) and
[ADR 0077](0077-families-in-the-tree.md). The preview opens at once and
reads, per store and without network access:

```text
git symbolic-ref -q refs/remotes/<remote>/HEAD
git for-each-ref --format=… refs/heads
git for-each-ref --merged=<default ref> --format=%(refname) refs/heads
git for-each-ref --merged=HEAD --format=%(refname) refs/heads
```

`<remote>` is the primary remote of
[ADR 0002](0002-inventory-and-repository-identity.md). The default branch
is the target of `refs/remotes/<remote>/HEAD`; there is no fallback to a
local `main` or `master`. A repository without a remote or without this ref
is listed with the reason and the hint `git remote set-head <remote>
--auto`. Several entries of a store are read once, from the first target
entry. The reads run in the pool for the selection of
[ADR 0037](0037-commit-lists-of-the-selection.md) with `fetch_timeout`
([ADR 0038](0038-batch-fetch-and-safe-update.md)), because the containment
check of a large store can take longer than an inspection. The
confirmation is accepted only after every read is finished, so no dialog
becomes confirmable asynchronously. The inspection itself does not change
and keeps its cost.

Like the update confirmation
([ADR 0038](0038-batch-fetch-and-safe-update.md)), the preview is all or
nothing: it deletes every branch it lists under `Delete`, and none can be
excluded. A branch that is to stay can be pinned, which keeps it with the
reason `pinned`. Excluding rows in the preview would add keys and a
selection state to the dialog, and in daily use the limit was noticed but
never got in the way. Reconsider it if a branch has to be kept repeatedly
while the others of its repository are deleted, and pinning it does not
fit.

### Fetch hint

Whether an upstream is gone is known only as of the last fetch with
`--prune`, and branches with an upstream are deleted only once it is gone.
The preview does not fetch: fetching when it opens would make it a network
operation without an explicit key
([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)).
Instead it states how many target repositories with remotes were not
fetched since headquarters started, and asks to press the key that fetches
the same repositories first, `f` after `d` and `F` after `D`. The time
of the last fetch is the newest `FETCH_HEAD` of the store, which the
inspection already reads; no state is kept besides the start time of the
session. Repositories without remotes and repositories whose fetch time is
unknown are not counted.

The hint uses the start of the session, not the seven days of a stale fetch
([ADR 0036](0036-user-interface.md)), because the two answer different
questions. A stale fetch says that the counts of the table may be outdated.
The hint says that branches deleted on the server since the user last
looked may be missing from this preview: a branch is often deleted on the
server minutes before the user cleans up, so any fixed age would hide the
reason for an empty preview. A fetch by another tool after the start
counts, because it updates `FETCH_HEAD`.

### Candidates

A branch is deleted only in one of these cases:

- **Upstream gone**: its upstream is gone, the sign that the branch was
  removed on the server, and all its changes are in the default branch,
  by ancestry or by content (see below). A gone branch at the commit of
  the default branch is deleted as well: after a fast-forward merge on the
  server, the default branch points to the branch's commit.
- **No upstream**: it has no upstream, it is merged into the default
  branch and into HEAD of the worktree that runs the deletion, and it was
  not only created (see below).

A branch whose upstream still exists is never deleted, even if it is
merged: long-lived branches such as `develop` and release branches, and a
branch just pushed without commits of its own, are still in use on the
server. It is deleted once it is removed on the server and a fetch with
`--prune` marks it as gone. Hosting services that keep merged branches
leave them to the Git client.

The preview lists, with a reason, branches that are merged or whose
upstream is gone but are not deleted, and every other branch that the
detail panel reports (amended by [ADR 0042](0042-reported-branches-in-the-cleanup-preview.md)):

| Reason | Condition |
|---|---|
| checked out | in another worktree of the store, or in this worktree and it cannot be finished ([ADR 0055](0055-finishing-a-merged-checked-out-branch.md)) |
| alias | a symbolic ref to another branch |
| pinned | named in the pinned branches of any entry of the store |
| upstream still exists | merged, upstream exists |
| unpushed commits | ahead of its existing upstream |
| changes not in the default branch | upstream gone, and no commit checked by the containment check contains its changes |
| search limit | upstream gone, and no hit within the first 200 commits of the containment check |
| squash check needs Git 2.38 | upstream gone, not merged by ancestry, Git older than 2.38 |
| partial clone | upstream gone, not merged by ancestry, and the check needs objects missing from a partial clone or Git 2.44 |
| rebase or bisect in progress | would be deleted with a compare-and-delete while a worktree of the store rebases or bisects |
| update first | without upstream, merged into the default branch but not into HEAD |
| no commits of its own | without upstream and merged, and at the commit of the default branch or only created |

The local branch named like the default branch is not listed, nor are
branches that are not merged, whose upstream is not gone, and that the
detail panel does not report; [ADR 0042](0042-reported-branches-in-the-cleanup-preview.md) gives the reasons of the reported
ones. The full wording of each reason is in
[the key binding reference](../keybindings.md).

**Aliases.** A local branch can be a symbolic ref, for example after
`git symbolic-ref refs/heads/master refs/heads/main`. `git update-ref`
follows it, so deleting `master` would delete `main`, which the preview
does not name, and `%(worktreepath)` is empty for `master` even while a
worktree has `main` checked out. The read therefore includes `%(symref)`,
and an alias is always kept. The compare-and-delete runs with `--no-deref`
as a backstop for a branch that becomes an alias after the recheck.

**Only created.** Ancestry cannot tell a branch whose commits were merged
with a fast-forward from one that was created on `main` before `main` moved
on: both are ancestors of the default branch. The reflog can. A branch
without upstream that is merged into the default branch is kept with
`no commits of its own` if it is at the commit of the default branch, or if
its reflog has exactly one entry and that entry records its creation
(`branch: Created from <start>`, written by `git branch`, `git switch -c`,
`git checkout -b`, and `git worktree add -b`). The reflog is read only for
these branches and only if they are not at the commit of the default
branch: from the file below `logs/refs/heads` of the common Git directory,
whose location and line format Git documents
([ADR 0003](0003-git-cli-and-process-isolation.md)), without a process, or
with `git reflog show -n 2` for a repository with the reftable backend. A
reading error fails the preview of the store instead of deleting the
branch.

### Containment check

A gone branch that is not an ancestor of the default branch is deleted if
merging it into a commit of the default branch since it branched off would
change nothing. Comparing patches, for example with `git cherry` or
`git patch-id --verbatim`, was rejected: patch IDs ignore whitespace or line
numbers and fail for a rebase merge whose conflicts were resolved.

The check walks the first-parent history of the default branch from the
merge base of the branch towards the tip, oldest first:

```text
git merge-base <default commit> <branch commit>
git rev-list --first-parent --reverse <merge base>..<default commit>
```

and takes the first commit `C` for which

```text
git merge-tree --write-tree --no-messages <C> <branch commit>
```

succeeds without conflicts and yields the tree of `C`, byte for byte. Then
all changes of the branch were in the default branch at `C`. Merging into
the tip instead of `C` would use the branch's old fork point as base, so
any later change next to the branch's lines, such as the next changelog
entry, would make the check fail for every older branch.

- **No merge base.** A branch of unrelated histories is kept.
- **Limit.** The search checks at most the oldest 200 commits of that
  history. A branch without a hit within them is kept with its own reason,
  so that a long search is never mistaken for missing changes.
- **Batching.** With Git 2.40 or newer, the checks of a branch run in one
  `git merge-tree --stdin` process. Conflicts do not end it; if Git ends it
  for another reason before a hit, the read fails instead of keeping the
  branch, because all merges share the merge base and none can be refused.
  Git 2.38 and 2.39 run one process per commit, up to the same limit. Older
  Git keeps such branches with a reason that names Git 2.38.
- **Objects.** `merge-tree --write-tree` writes the objects of every merge
  result, also of a conflict. Most results differ from `C` and would be new,
  unreferenced objects, several hundred for a branch searched to the limit,
  which could start Git's automatic garbage collection in the user's next
  command. The merges therefore write to a temporary object directory,
  `GIT_OBJECT_DIRECTORY`, that reads the objects of the store through
  `GIT_ALTERNATE_OBJECT_DIRECTORIES`; it is deleted after the read, so the
  preview leaves the store unchanged.
- **Partial clones.** Every merge, like every read-only command, runs without
  transports ([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)), so that a
  missing blob is an error instead of a fetch from the promisor remote,
  which would start the transport and credential helpers of the repository
  and could stall the preview until its timeout. With
  Git 2.44 or newer, a check that fails in a partial clone keeps the branch;
  whether the store is a partial clone, that is, has
  `extensions.partialClone` or a promisor remote, is read only after a
  check failed, and elsewhere the failure is an error. Older Git ignores
  `GIT_NO_LAZY_FETCH`, so the preview reads whether the store is a partial clone
  before the first check; if it is, no check runs and gone branches that are
  not merged by ancestry are kept.
- **Reuse.** The result of a check depends only on the objects of the
  default commit and the branch commit, which never change, and on the
  search limit. A preview therefore reuses the result of an earlier preview
  in the same session for the same store and commits, so that pressing `d`
  or `D` again, for example after a deletion or `Esc`, merges only for
  branches whose commit or default commit changed. The results live in
  memory only ([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md));
  a check that failed, also for missing objects, is not kept. The recheck
  before a deletion never uses them and always merges, so a result that is
  out of date, for example after a change to the configuration or the
  attributes that `merge-tree` reads, can change the preview but never
  delete a branch.

### Rebases and bisects

`git branch -d` refuses a branch that a worktree uses: checked out, being
rebased, or being bisected. The compare-and-delete does not, and while a
rebase or bisect runs, the worktree's HEAD is detached, so
`%(worktreepath)` does not name the branch. Deleting a squash-merged branch
in the middle of an interactive rebase made `git rebase --continue` fail
and left the rebased commits on a detached HEAD.

While a rebase or bisect is in progress in any worktree of the store, every
branch that would be deleted with a compare-and-delete is therefore kept.
The state is read without a Git process, from the existence of the
`rebase-merge`, `rebase-apply`, and `BISECT_LOG` markers of the main
worktree in the common Git directory and of every linked worktree in
`<common dir>/worktrees/<id>`, the layout documented in
gitrepository-layout(5). Worktrees that are not entries of the inventory
count as well. A marker that cannot be checked fails the read instead of
counting as no operation. Branches deleted with `git branch -d` are not
affected, because Git checks them itself.

The rule is coarser than Git's, which checks the branch each operation
uses. Which branch a rebase or bisect uses is recorded only in the contents
of these state directories, whose format Git does not document; ADR 0003
rules out parsing them.

### Deletion

One mutating job per branch runs under the store lock. It reads the state
again, applies the same rules, including the rebase and bisect markers,
and skips the branch if it no longer exists, if its commit changed since
the preview, or if a rule no longer holds.

- A branch that is merged into the default branch by ancestry and into
  HEAD is deleted with `git branch -d -- <branch>`, never `-D`: if anything
  changed after the recheck, Git refuses the deletion, and the row fails
  with Git's message.
- A gone branch that is merged only by content, or not into HEAD, is
  deleted with a compare-and-delete of the checked commit, because
  `git branch -d` checks HEAD or the ancestry only and would refuse it:

  ```text
  git update-ref --no-deref -d refs/heads/<branch> <checked commit>
  ```

  Git deletes the ref only if it still points to the checked commit. For a
  branch merged by content, the preview remembers `C`; the recheck merges
  the branch into `C` only, and `C` must still be in the first-parent
  history of the default branch since the merge base, and the merge must
  still change nothing.
  After the ref is gone, `git config --remove-section branch.<branch>`
  removes the upstream and push configuration that `git update-ref -d`
  does not remove, as `git branch -d` does. If the section is already
  absent (status 128, "no such section"), that cleanup succeeds; any other
  failure, such as a locked configuration file, fails the deletion row
  after the ref was deleted, and its message names the command that
  removes the section. Retrying the row does not repeat it: the recheck
  finds the branch gone and skips the row.

Branch deletion uses the operations view of ADR 0038 with one row per
branch; a failure does not stop the batch. Its results do not change the
health of the repository, which describes its state, not the latest
deletion. The stores are inspected again afterward.

### Preview layout

Every branch row of the preview shows three short columns under a header
line: the server state of its upstream (`none`, `exists`, `gone`), how the
default branch contains it (`merged`, `by content`, `not merged`, or
`unchecked`), and the age of its last commit. A kept branch is followed by
a short form of its reason, derived from the kind of the reason, not from
its text, such as `on server` or `unpushed`, which fits the 100 columns of
the dialog. The full reasons name branches
and upstreams, so no width shows them reliably, and they mostly repeat what
the columns already say. If the dialog is too narrow, the columns and the
header are left out and the row shows the full reason, truncated to the
width.

Below the list, a detail block describes the selected row: for a branch,
its upstream with the server state and the age of the last fetch of the
store, how the default branch contains it, for a branch merged by content
with `C` as the commit at which the default branch had all its changes, its
last commit, and the decision, which names the deletion method or the full
reason to keep it. For a repository that cannot be planned, it names the
primary remote, the age of the last fetch, and the reason with its remedy.
The block has a fixed height, so the dialog does not change its size while
the selection moves. It is not shown while the branches are read, without
rows, or when the list would keep fewer than three rows. The commit time
and subject come from the `git for-each-ref` of the preview; moving the
selection starts no process.

## Consequences

- Merged branches, including those of squash and rebase merges, can be
  removed across a collection without opening each repository, also when
  the default branch changed their lines later. Gone branches need no safe
  update first.
- The guarantee for gone branches is not Git's own merge check but the
  containment check, which compares exact content. A branch whose changes
  were merged and later reverted on the default branch is deleted, because
  its content was in the default branch at `C`; its commits stay in the
  history of the default branch.
- The ref and its reflog are removed. A branch merged by ancestry stays
  reachable from the default branch, and for a branch without upstream
  from HEAD. A branch merged by content only had its content in the default
  branch at `C`; its own commits can become unreachable and are eventually
  removed by Git's garbage collection.
- A branch without upstream that is merged into the default branch but not
  yet into HEAD needs a safe update first, because `git branch -d` checks
  HEAD.
- A branch created for work that has not started survives a pull of the
  default branch. A branch without reflog, for example with
  `core.logAllRefUpdates=false`, or whose reflog expired, is decided by
  ancestry. A branch that was only renamed, reset, or moved back after its
  creation counts as having moved. The reflog message is Git's own and
  untranslated, but not a documented interface; if it changed, such
  branches would be decided by ancestry again, and no commits would be lost.
- While one worktree rebases or bisects, every branch of the store that
  would be deleted with a compare-and-delete is kept; finishing or aborting
  the operation and pressing `d` again deletes them.
- A branch merged more than 200 commits of the default branch after its
  fork point is kept and stays with the Git client. In a partial clone,
  squash- and rebase-merged branches are deleted only if the merges find
  every blob they need locally; the preview never contacts the server.
- Opening the preview starts up to four Git processes per store, plus per
  gone branch that is not merged by ancestry up to three with Git 2.40 and
  up to 202 with Git 2.38 and 2.39. With Git older than 2.44, a store with
  such branches starts one more to read whether it is a partial clone. The
  reftable backend needs one per only-created candidate. A preview in the
  same session starts none of the containment processes for a branch whose
  commit and default commit are unchanged. A checked-out branch that could
  be finished adds one
  ([ADR 0055](0055-finishing-a-merged-checked-out-branch.md#partial-clones)).
  Deleting a branch by content costs one merge.
- The containment check runs merge drivers named in the configuration and
  in `.gitattributes`, and the deletion starts the
  `reference-transaction` hook; both happen only after `d` or `D`
  ([ADR 0021](0021-untrusted-repository-configuration.md)).
- The server state stays a statement about the last fetch; the detail block
  says so and shows its age, and the hint shows the reason for an empty or
  short preview. It is shown even if a fetch would find nothing new.
- Long branch names are truncated in the rows; the title of the detail
  block names the branch in full.
