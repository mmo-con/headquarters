# ADR 0091: The branch cleanup preview

Status: Accepted

This record replaces, together with
[ADR 0090](0090-branch-cleanup.md) and the records it names, ADR 0039,
ADR 0042, and ADR 0055, whose text is in the tree of the tag `v4.2.0`. It
states what the preview of the branch cleanup lists and how.

## Context

The detail panel and the table report other local branches that need
attention ([ADR 0089](0089-reported-branches-and-unpublished-work.md)).
The preview once listed only branches that are merged or whose upstream is
gone, so a reported branch that was neither was left out without a word: a
repository whose row showed `⎇1` got the answer "No merged branches to
delete", and the user could not tell whether the branch was overlooked or
kept on purpose ([#111](https://github.com/mmo-con/headquarters/issues/111)).

## Decision

### What is listed

The preview lists every branch that it deletes, every branch that is merged
or whose upstream is gone but is kept, and every other branch that the
detail panel reports, each kept branch with a reason, so that each reported
branch is either deleted or explained. Which branches are deleted does not
depend on this. A reported branch that is not merged and whose upstream is
not gone is kept as `not merged` without upstream, as `unpushed` when it is
ahead of its upstream, and otherwise as `on server`, since the cleanup never
deletes a branch whose upstream exists; being behind is a state, not a
reason. The full wording of each reason is in
[the usage reference](../usage.md).

The preview reads its branches itself, and applies the branch policy of the
repository (`[branches]`: `enabled`, `ignore`, `max_age`, and the pinned
branches) to that read rather than relying on the last inspection, so that
it lists the branches the detail panel reports; old or ignored work in
progress is not listed. Checked-out and pinned branches keep these reasons
first. Across many repositories, kept rows follow the deletable ones
without a summary per repository; their number is bounded by the counts of
the Branches column.

The preview is all or nothing, like the update confirmation
([ADR 0086](0086-batch-fetch-and-safe-update.md)): it deletes every branch
listed under `Delete`, and none can be excluded. A branch that is to stay
can be pinned. Excluding rows would add keys and a selection state, and in
daily use the limit was noticed but never got in the way. Reconsider it if
a branch has to be kept repeatedly while the others of its repository are
deleted, and pinning does not fit. The question above the list counts the
branches to delete, and those after a switch of their worktree
([ADR 0094](0094-finishing-a-merged-checked-out-branch.md)); with a single
repository, it names it, so that `d` in the focused panel is not taken for
deleting the focused item.

### Layout

Every branch row shows three short columns: the server state of its
upstream (`none`, `exists`, `gone`), how the default branch contains it
(`merged`, `by content`, `not merged`, or `unchecked`), and the age of its
last commit. The containment check runs only for gone branches, so an
unmerged branch with an upstream shows `not merged`, never `unchecked`. A
kept branch is followed by the label of its reason
([ADR 0088](0088-reasons-and-the-operations-view.md)), such as `on server`
or `unpushed`, which the operations view shows for the same branch. The
full reasons name branches and upstreams, so no width shows them reliably,
and they mostly repeat the columns. A dialog too narrow for the columns shows the
full reason instead, truncated.

Below the list, a detail block of fixed height describes the selected row:
for a branch its upstream with the server state and the age of the last
fetch, how the default branch contains it, for a branch merged by content
the commit at which the default branch had all its changes, its last
commit, and the decision, naming the deletion method or the full reason to
keep it; for a repository that cannot be planned, its primary remote, the
age of the last fetch, and the reason with its remedy. The fixed height
keeps the dialog from changing its size while the selection moves; the
block is left out while the branches are read, without rows, or when the
list would keep fewer than three rows. Its data come from the read of the
preview, so moving the selection starts no process.

## Consequences

- The Branches count of a row and the preview agree.
- The preview can list kept branches while nothing can be deleted; it then
  says so and offers no deletion.
- A branch pushed without `-u` and merged with a squash has no upstream and
  is not merged by ancestry; it is kept as `not merged` and stays with the
  Git client, since without a gone upstream nothing shows that the work is
  finished.
- Long branch names are truncated in the rows; the detail block names the
  branch in full.
