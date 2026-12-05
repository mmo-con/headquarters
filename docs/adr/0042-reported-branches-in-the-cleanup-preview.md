# ADR 0042: Reported branches in the cleanup preview

Status: Accepted

## Context

This record amends which branches the preview of the branch cleanup lists
([ADR 0039](0039-branch-cleanup.md#candidates)).

The detail panel and the table report other local branches that need
attention ([ADR 0038](0038-batch-fetch-and-safe-update.md#other-branches)).
The cleanup preview listed only branches that are merged into the default
branch or whose upstream is gone, so a reported branch that was neither
was left out without a word. A repository whose row showed `⎇1` and whose
detail panel named a branch without upstream got the answer "No merged
branches to delete", and the user could not tell whether the branch was
overlooked or kept on purpose
([#111](https://github.com/mmo-con/headquarters/issues/111)).

## Decision

Every branch that the detail panel reports appears in the preview, deleted
or kept with a reason. Which branches are deleted does not change. A
reported branch that is not merged and whose upstream is not gone is kept:

| Branch | Row | Reason |
|---|---|---|
| no upstream | `not merged` | has no upstream and is not merged into the default branch |
| upstream exists, ahead or diverged | `unpushed` | has commits not pushed to its upstream |
| upstream exists, otherwise, such as only behind | `on server` | its upstream still exists |

`not merged` is the only new reason. `unpushed` and `on server` already
named why a merged branch is kept; they apply to unmerged branches for the
same reason: the cleanup never deletes a branch whose upstream still
exists. Being behind is a state, not a reason to keep a branch, so it gets
no reason of its own. Checked-out and pinned branches keep these reasons
first, as before.

The preview reads its branches itself. To list the same branches as the
detail panel, it applies the branch policy of the repository
(`[branches]`: `enabled`, `ignore`, `max_age`, and pinned branches) to that
read, rather than relying on the last inspection. Branches that the policy
does not report, such as old or ignored work in progress, are not listed.
The squash check runs only for gone branches, so an unmerged branch whose
upstream exists is shown as `not merged` in the Merge column, never as
unchecked.

`D` across many repositories lists these rows like other kept branches,
after the deletable ones, without a summary per repository. Their number
is bounded by the counts of the Branches column
([ADR 0046](0046-bounded-table-columns.md)).

## Consequences

- The Branches count of a row and the cleanup preview agree: each
  reported branch is either deleted or explained.
- The preview can list kept branches while nothing can be deleted; its
  summary still says that no merged branch can be deleted, and its footer
  then offers no deletion.
- A branch pushed without `-u` and merged with a squash has no upstream and
  is not merged by ancestry; it is listed as `not merged` and stays with the
  Git client, because without a gone upstream there is no evidence that the
  work is finished.
