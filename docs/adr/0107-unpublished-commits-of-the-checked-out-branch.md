# ADR 0107: Unpublished commits of the checked-out branch

Status: Accepted

This record amends [ADR 0102](0102-commit-lists-of-the-selection.md),
[ADR 0098](0098-the-detail-panel.md), and
[ADR 0008](0008-compatibility-performance-and-testing.md) at the passages
that name it.

## Context

A repository with a remote whose checked-out branch has no upstream, or a
gone one, is unpublished
([ADR 0089](0089-reported-branches-and-unpublished-work.md)). The detail
panel could not say which commits that is about: the outgoing commits need
an existing upstream, so all commits stood among the recent ones, those
that a remote already has and those that exist only here alike
([#334](https://github.com/mmo-con/headquarters/issues/334)). The question
that the state raises needed the Git client, in exactly the state that
headquarters flags. Other tools label the commits of a log with the refs
that point at them; a label such as `origin/main` would mark the boundary,
but only within the lines shown, and the labels were not wanted in the
commit lines.

## Decision

The panel lists the unpublished commits for a checked-out branch without
an existing upstream in a repository with a remote: the state in which the
branch makes the repository unpublished for lack of an upstream, except a
gone upstream in a repository that has no remote left. They are the commits
reachable from HEAD but from no remote-tracking ref, `git log <head> --not
--remotes`, read by commit ID for HEAD from local refs, never with a fetch.
A detached HEAD, which ADR 0089 does not rate as unpublished, and a
repository known to have no remote get no list.

- **Place and title**: the list stands in the place of the outgoing
  commits, which a branch without an existing upstream does not have, in
  the order of the risk of losing work, and gives way like them. Its title
  is `Unpublished`, the word of the filter `is:unpublished` that flags the
  state: `Outgoing` means ahead of an upstream, which `↑` counts. Recent
  commits do not repeat its commits, and a list known to be empty is left
  out.
- **Limit**: `[ui].outgoing_commits` limits it and turns it off with `0`,
  since it stands in the same place for the same risk; an option of its
  own would only repeat it.
- **Total**: the inspection has no ahead count for this state. The read
  takes one commit more than the limit, and only if there are more does a
  second process count them with `git rev-list --count`, so that the line
  that summarizes them states their number, as in the other lists. If only
  the count fails, such as by the timeout in a long history, the commits
  read are kept and the line says that more were not counted, with the
  reason. Without an upstream, no incoming commits are read, so a
  selection still starts at most three processes.
- **Cache**: entries are kept by repository, HEAD, and limit. The
  remote-tracking refs move with a fetch or a push while HEAD stays, so a
  refresh of a store marks the entries of its repositories stale and
  cancels a pending read, as for the refs of a commit
  ([#160](https://github.com/mmo-con/headquarters/issues/160)). A stale
  list stays visible until it is read again, per store, since linked
  worktrees share the remote-tracking refs.
- **Unknown is not zero**: with unknown remotes, the list is a title line
  with `?`; a failed read says so in place of the commits, and a failed
  count in place of the number.

A branch whose commits reached the remote under other IDs, by a rebase or
a squash merge, still lists them: by commit ID that is true, and the status
already reports the repository as unpublished. Whether the work is
contained is decided by the cleanup preview
([ADR 0092](0092-containment-check.md)); the list states no guess. The box
of another branch without upstream lists no such commits: the checked-out
branch is the one the warning is about.

## Consequences

- The work that exists only here can be reviewed for a branch without
  upstream as for one ahead of its upstream, by the same kind of list.
- A remote that was never fetched has no remote-tracking refs, so the
  whole history is listed, bounded by the limit and counted.
- A list read before a fetch by another tool stays until the next refresh,
  as the other states of the repository do.
- Selecting such a repository starts up to two processes for this list,
  the second only beyond the limit.
