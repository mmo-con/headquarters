# ADR 0027: Remote situation in the branch cleanup

Status: Superseded by [ADR 0039](0039-branch-cleanup.md)

## Context

The preview of [ADR 0018](0018-deleting-merged-branches.md) lists a
deleted branch by its repository and name only, and a kept branch with a
reason. Why a branch is deleted stays hidden: whether its upstream is gone
or it never had one, and whether the default branch contains it by
ancestry or only by content after a squash or rebase merge
([ADR 0019](0019-deleting-squash-and-rebase-merged-branches.md)). The age
of a branch, which helps to judge an old leftover against recent work, is
not shown at all. A gone upstream is known only as of the last fetch
([ADR 0023](0023-fetch-hint-in-the-branch-cleanup.md)), but the preview
shows the fetch time only as a count of repositories not fetched since the
start.

## Decision

Every branch row of the preview shows three short columns under a header
line: the server state of its upstream (`none`, `exists`, `gone`), how the
default branch contains it (`merged`, `by content`, `not merged`, or
`unchecked` without the squash check of Git 2.38), and the age of its last
commit. A kept branch is followed by a short form of its reason, such as
`on server` or `unpushed`, which fits the 100 columns of the dialog: the
full reasons name branches and upstreams, so no width shows them reliably,
and they mostly repeat what the columns already say. The short form is
derived from the kind of the reason, not from its text. If the dialog is
too narrow, the columns and the header are left out and the row shows the
full reason, truncated to the width.

Below the list, a detail block describes the selected row: for a branch,
its upstream with the server state and the age of the last fetch of the
store, how the default branch contains it, its last commit, and the
decision, which names the deletion method (`git branch -d` or the
compare-and-delete of ADR 0019) or the full reason to keep it. For a
repository that cannot be planned, it names the primary remote, the age of
the last fetch, and the reason with its remedy. The block has a fixed
height, so the dialog does not change its size while the selection moves.
It is not shown while the branches are read, without rows, or when the
list would keep fewer than three rows.

The commit time and subject are read by the existing `git for-each-ref`
of the preview; the preview still starts up to four Git processes per
store, and moving the selection starts none.

## Consequences

- The preview explains each deletion and gives enough context to keep a
  branch by cancelling, without opening the Git client.
- The server state stays a statement about the last fetch; the detail
  block says so and shows its age, but the preview still does not fetch.
- Each reason has a full and a short wording; the reference lists both.
- The branch column is narrower than before, so long branch names are
  truncated earlier in the rows; the title of the detail block names the
  branch in full.
