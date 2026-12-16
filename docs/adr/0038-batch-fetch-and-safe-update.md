# ADR 0038: Batch fetch and safe update

Status: Accepted, amended by [ADR 0040](0040-unpublished-checked-out-branch-and-local-only-repositories.md),
[ADR 0045](0045-surfaces-and-badges.md), and
[ADR 0055](0055-finishing-a-merged-checked-out-branch.md)

## Context

Batch operations must be useful across many repositories without silently
changing local work or applying stale state. Linked worktrees can share
remote-tracking refs. Developers often work on a feature branch while
`main` or `master` falls behind its upstream
([#24](https://github.com/mmo-con/headquarters/issues/24)).

Blocked and skipped targets need a reason that can be read in full. After
the fixed action and name columns, a repository row had 60 characters left
for its reason in the widest dialog and 36 in an 80-column terminal, a
branch row 35 and 11, and the reasons left out what is needed to act on
them. The update needs no detail block of facts like the branch cleanup
([ADR 0039](0039-branch-cleanup.md)): it is blocked by a single condition
of the checked-out branch, whose state the table and the detail panel
already show, and the space below the list shows the incoming commits.

This record replaces ADR 0004, 0026, and 0029; their text is in the tree
of tag `v1.3.0`.

## Decision

### Targets

Lowercase `f` and `u` target marked repositories, or the cursor row if none
are marked. Uppercase `F` and `U` target all visible rows regardless of
marks. Marks survive filter changes; the fetch message and update
confirmation state how many marked targets are hidden.
[ADR 0077](0077-families-in-the-tree.md) defines the targets of a family
row and which rows count as visible in the tree.

### Fetch

Fetch once per store with `git -C <root> fetch --all [--prune]`, then
inspect all its entries again. Fetches are bounded by `fetch_parallelism`
and a per-fetch timeout; a failure does not stop the batch. Failed and
cancelled fetches can be retried, including an interactive terminal retry
for prompts ([ADR 0005](0005-terminal-handover-and-job-coordination.md)).
Fetch needs no confirmation: it changes remote-tracking refs, not local
branches or the worktree.

### Confirmation and plan

Operations that change local branches require a preview and a
confirmation. `u` and `U` list the target repositories with their state
before the fetch and describe the action in plain language; the incoming
commits as of the last fetch are shown as defined by
[ADR 0037](0037-commit-lists-of-the-selection.md). The confirmation also
lists the pinned branches to fast-forward, with `↓n` or the reason they
are kept; the rows are grouped by what the update does with them, with the
repositories before the branches in each group
([ADR 0045](0045-surfaces-and-badges.md)). The preview starts no process. The confirmation
is for the intent to fetch, then fast-forward what is safe.

The confirmation is all or nothing: no row can be deselected. The targets
are chosen before it, with marks, a filter, or the cursor. Deselecting rows
would add keys and a selection state to the dialog, and in daily use the
limit was noticed but never got in the way: a repository whose update is
not wanted is not marked. Reconsider it if a pinned branch has to be held
back repeatedly while the rest of its repository is updated.

After confirmation, every target store is fetched and inspected again, and
the update is planned from the fetched state. A failed fetch is the skip
reason for every repository and branch of that store; a cancelled fetch
cancels the update. Nothing is updated from stale state.

### Checked-out branch

A target is eligible only when all of these conditions hold:

- no staged, modified, deleted, renamed, or conflicting entries;
- no merge, rebase, cherry-pick, revert, or bisect in progress;
- HEAD is a local branch with commits and an existing upstream whose commit
  is known;
- the branch is behind and not ahead of upstream;
- no other mutating job or interactive session is active for its store.

Untracked and ignored files do not themselves block eligibility, but must
not be overwritten. Exactly the inspected upstream commit is applied:

```text
git -C <root> merge --ff-only --no-autostash --no-overwrite-ignore <upstream commit>
```

Every condition is checked again under the store lock immediately before
the merge. The branch, HEAD commit, upstream, and upstream commit must still
match the plan; otherwise the target is skipped with a reason that asks the
user to retry. The lock coordinates headquarters jobs, not external Git
processes. An external process can still race after the recheck, but
cannot change the commit passed to the merge.

### Pinned branches

`u` and `U` also fast-forward the pinned branches of their target stores
that are not checked out. Bringing every repository up to date is one
intent; a separate key would mean a second fetch, a second confirmation,
and a second result list. Moving a branch that no worktree has checked out
touches no worktree, index, or HEAD, so it is less invasive than the
fast-forward of the checked-out branch. A batch switch to the default
branch was rejected: it changes HEAD and the worktree under a running
editor. The branch cleanup switches a worktree only to finish a branch
that it deletes, which the preview lists
([ADR 0055](0055-finishing-a-merged-checked-out-branch.md)).

**Candidates.** `[branches].pinned`, by default `["main", "master"]`, names
the candidates; no other option and no key are added. The pinned branches
of a store are the union of the pinned branches of all its entries, as in
the branch cleanup ([ADR 0039](0039-branch-cleanup.md)); several entries of
a store are handled once. A branch checked out in any worktree is not
listed; it is the safe update of the row of that worktree. A branch is
listed only if it is behind its upstream: a branch without upstream, with a
gone upstream, or with commits of its own but nothing to receive misses
nothing, and listing it would bring it back with every update and keep the
worklist from ever being finished. With `[branches].enabled = false`,
branch state is not read and no branch is offered.

**Plan.** A listed branch is planned only if all of these hold:

| Reason if not | Condition |
|---|---|
| alias | the branch is no symbolic ref to another branch, which the fast-forward would move although `%(worktreepath)` is empty for the alias ([ADR 0039](0039-branch-cleanup.md#candidates)) |
| not a remote-tracking upstream | the upstream is below `refs/remotes/` |
| diverged | the branch is not ahead of its upstream |
| rebase or bisect in progress | no worktree of the store has one ([ADR 0039](0039-branch-cleanup.md)) |
| store busy | no other mutating job or interactive session uses the store |

The plan records the branch commit and the full upstream ref, both read by
the inspection in the process that already lists the branches. The
inspection does not read the commits of other upstreams, which would mean
reading every remote-tracking ref with its author and subject; the upstream
commit is therefore read under the lock.

**Update.** One mutating job per branch runs under the store lock. It reads
the branch, its worktree, its upstream, and both commits in one process,
with the planned upstream ref as the only remote-tracking ref, so the
output does not grow with the number of remote refs:

```text
git for-each-ref --format=… refs/heads/<branch> <planned upstream ref>
```

It checks the rebase and bisect markers of every worktree of the store
through the file system, as the branch cleanup does: while a branch is
rebased, its worktree's HEAD is detached, so `%(worktreepath)` does not
name it. It skips the branch if it no longer exists, is checked out, is an alias, its
commit or upstream ref differs from the plan, or a condition above no
longer holds. Then:

```text
git merge-base --is-ancestor <branch commit> <upstream commit>
git update-ref -m "headquarters: fast-forward" refs/heads/<branch> <upstream commit> <branch commit>
```

A branch that is not an ancestor of its upstream is skipped. Git moves the
ref only if it still points to the checked commit.

`git fetch . <upstream>:<branch>` was rejected: it starts the fetch
machinery and its hooks for a local ref, and it does not move the branch
from exactly the checked commit. `git branch -f` was rejected because it
forces any update, also one that is not a fast-forward, and has no
compare-and-swap.

### Never

headquarters never automatically creates a stash, merge commit, rebase,
reset, force-push, clone, remote rewrite, or Git configuration change.

### Timeouts

`fetch_timeout` bounds every job that a key starts against a store: a
fetch, the fast-forward of a target or pinned branch, and, in the branch
cleanup, the preview of a store and the deletion of a branch.
`inspection_timeout` bounds the reads that headquarters starts by itself or
for the selection. A separate timeout for local changes was considered and
rejected: they take milliseconds to seconds, and a local change that has
started runs to completion regardless of timeouts
([ADR 0032](0032-finishing-started-local-changes.md)), so a second setting
would not change an outcome.

### Reasons

A reason why a target is blocked, skipped, or kept has two forms:

- The **label** comes from a fixed vocabulary, such as `diverged`,
  `local changes`, or `store busy`, and has at most 16 characters. It
  contains no refs, counts, or messages.
- The **text** is a full sentence with the refs, the counts, the message of
  a failed Git process, and the remedy, for example
  `diverged from origin/main: 2 local and 5 incoming commits; merge or
  rebase manually`.

Rows show only the label. The ahead and behind counts have their own column
(`↑2 ↓5`), so no reason repeats them. If the label would not fit, the name
and branch columns narrow from 24 to 16 characters; a label is complete
down to 72 columns of content, the dialog in an 80-column terminal.

Below the list, the update confirmation shows the text of the selected row
after the label `reason` ([ADR 0045](0045-surfaces-and-badges.md)),
wrapped to at most two lines; a longer text
ends with `…`. While the list contains a blocked or kept row, these lines
are reserved, also for a selected row that is updated, so the dialog keeps
its height while the selection moves; without such rows nothing is
reserved. The incoming commits follow below, in a room of fixed height
([ADR 0045](0045-surfaces-and-badges.md)).

### Operations view

The operations view is the result list of every batch and the worklist of
the update. An update batch has one row per repository and one row per
pinned branch, including the skipped ones; the worklist holds updated,
failed, cancelled, and skipped targets, except those already up to date.
Branch rows do not change the health of their repository, which describes
the checked-out branch. The stores are inspected again after every batch.

The update and the branch cleanup open the view after their confirmation,
whose result it lists. A fetch starts without a confirmation and does not
open it, also when it fails: the footer shows its progress, a message its
result, a failed row also the table and the detail panel, and `b` opens the
view ([#156](https://github.com/mmo-con/headquarters/issues/156)). Opening
the view when a fetch fails would change the mode while the user types, so
that the next key, such as `Enter`, `u`, or `x`, would act in the view;
for the same reason, the update opens no dialog when it starts after its
fetch.

A skipped or failed row shows its label, or the first line of an error
without a label, such as a failed fetch or a skipped branch deletion,
shortened to 32 characters. The selected row shows the full reason after
`Skipped:` or `Failed:` below the list, before the stderr of a failed row,
which the reason refers to instead of repeating it (`git exited with status
128; see stderr below`); the lines are reserved while any row has a reason.

Rows can be opened in the Git client; after inspection they show
`→ now eligible`, `→ now up to date`, or `→ still blocked: <label>`. `u`
in the operations view opens a new confirmation for everything not yet
updated, including repositories with a branch row that did not succeed.

### Other branches

Rows, state filters, and sorting describe the checked-out branch. Other
local branches are reported only when they need attention: no upstream,
upstream gone, ahead, or behind; in a repository without any remote, no
upstream is not reported ([ADR 0040](0040-unpublished-checked-out-branch-and-local-only-repositories.md)). `[branches].max_age` and `ignore` apply;
pinned branches bypass these filters. A missing pinned branch is reported
only for per-repository lists. Branches checked out in another worktree of
the store are excluded. Only `refs/heads` are considered; remote-only
branches are out of scope.

The report does not compare branches with a base branch. A merged branch
without upstream therefore remains reported until it exceeds `max_age` or
the branch cleanup deletes it. Whether a branch is merged into the default
branch is decided on demand by the cleanup preview, because it needs the
default branch of each store and further processes, or Git 2.41, on every
refresh, beyond the process budget of
[ADR 0008](0008-compatibility-performance-and-testing.md).

## Consequences

- `merge --ff-only` rather than `pull --ff-only` keeps network access in the
  separate fetch, ignores `pull.*` settings, and applies the planned commit
  rather than a later `@{upstream}`. `--no-autostash` overrides
  `merge.autoStash`; `--no-overwrite-ignore` makes ignored-file collisions
  fail instead of replacing files. Git itself refuses to overwrite
  untracked files.
- The fast-forward does not update submodules, like `git merge` itself. A
  submodule whose recorded commit moved stays at its old commit, so the
  worktree is modified and the next update is blocked. If these submodules
  are the only change, the reason names `git submodule update`; running it
  stays with the user or the Git client.
- One `u` brings both the checked-out branch and the pinned branches up to
  date, also in a repository whose worktree has local changes or whose
  checked-out branch cannot be updated.
- The upstream commit of a pinned branch is read under the lock instead of
  after the fetch. Another tool can fetch in between; the ancestry check
  and the compare-and-swap still make the result a fast-forward of the
  branch that was planned, to a commit that its upstream had at that
  moment.
- The preview and the plan start no process. Each planned pinned branch
  costs three processes under the lock.
- `update-ref` starts the `reference-transaction` hook; the fast-forward of
  the checked-out branch starts `reference-transaction` and `post-merge`.
  [ADR 0021](0021-untrusted-repository-configuration.md) lists them among
  the programs that run only after an explicit key.
- The rule for rebases and bisects is as coarse as in the branch cleanup:
  while one worktree rebases, no pinned branch of the store is moved.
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
  the same as for the compare-and-delete of the branch cleanup; closing it
  would need a lock that Git does not offer.
- Reporting only branches needing attention avoids noise without missing
  unpublished work, unlike a fixed base branch per repository.
- The labels are constants of one vocabulary in the application layer; a
  test checks each of them and the name of every operation in progress
  against the limit, so a new reason needs a label that fits. A skipped
  update row carries its reason in an error type of the application layer
  that unwraps to the skip error of the scheduler, so the scheduler knows
  nothing of labels. The application layer keeps texts from Git in full;
  only the view wraps and shortens them.
- A busy store names its activity, such as a fetch or an interactive
  session, from the coordination of
  [ADR 0005](0005-terminal-handover-and-job-coordination.md). Asynchronous
  completion and store locking are specified there as well.
