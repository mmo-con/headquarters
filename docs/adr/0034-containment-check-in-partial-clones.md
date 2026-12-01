# ADR 0034: Containment check in partial clones

Status: Superseded by [ADR 0039](0039-branch-cleanup.md)

## Context

[ADR 0018](0018-deleting-merged-branches.md) reads the branch cleanup
preview without network access. The containment check of
[ADR 0019](0019-deleting-squash-and-rebase-merged-branches.md) and
[ADR 0030](0030-containment-at-the-merge-point.md) runs
`git merge-tree --write-tree`, which needs the blobs of files that both
sides changed. A partial clone, such as one made with
`--filter=blob:none`, lacks most of them, and Git fetches a missing object
from the promisor remote on demand. A review found that the preview could
thus contact the server, start the transport and credential helpers of the
repository, and stall until `inspection_timeout`. The fetched objects went
to the temporary object directory and were removed afterwards.

Git 2.44 honors `GIT_NO_LAZY_FETCH=1`: a missing object is an error
instead of a fetch.

## Decision

Every merge of the containment check runs with `GIT_NO_LAZY_FETCH=1`.

- With Git 2.44 or newer, a check that fails in a partial clone keeps the
  branch with the reason `upstream gone; squash check needs objects missing
  from this partial clone`. Whether the store is a partial clone, that is,
  has `extensions.partialClone` or a promisor remote, is read only after a
  check failed; elsewhere the failure is an error as before.
- With older Git, which would fetch, the preview reads whether the store is
  a partial clone before the first check. If it is, no check runs, and gone
  branches that are not merged by ancestry are kept with the reason
  `upstream gone; squash check in a partial clone needs Git 2.44`.

Both reasons show `partial clone` in the row.

## Consequences

- The preview never contacts the server, also in a partial clone.
- In a partial clone, squash- and rebase-merged branches are deleted only
  if the merges find every blob they need locally, usually because the
  files were checked out once. Otherwise they are kept and the user can
  delete them in the Git client.
- With Git 2.44, a store that is not a partial clone starts no additional
  process; with older Git, a store with gone branches starts one more.

This amends [ADR 0019](0019-deleting-squash-and-rebase-merged-branches.md),
whose containment check ran in every store with Git 2.38.
