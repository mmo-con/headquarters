# ADR 0037: Commit lists of the selection

Status: Accepted, amended by [ADR 0072](0072-consistency-of-the-configuration.md)

## Context

Besides the bulk inspection of every repository, headquarters reads
details only for the selected item: the recent commits of the repository,
the incoming commits an update would bring
([#17](https://github.com/mmo-con/headquarters/issues/17)), the outgoing
commits its upstream lacks
([#58](https://github.com/mmo-con/headquarters/issues/58)), and the
branches of the branch cleanup preview. Without these lists, users had to
open the Git client to review what an update applies, which work is not
pushed yet, or both sides of a diverged branch. While these reads ran in
the inspection pool, the detail panel showed `loading…`, and the cleanup
preview could not be confirmed, until every queued inspection had
finished.

This record replaces ADR 0015, 0025, and 0035 and the recent commits
passage of [ADR 0003](0003-git-cli-and-process-isolation.md); their text
is in the tree of tag `v1.3.0`.

## Decision

### Lists

All lists are read from local objects with commit IDs, never with
`@{upstream}`, so they match the shown or planned state. Listing them never
fetches.

**Recent commits** are read when `[ui].recent_commits` exceeds 1; with 1,
the detail panel shows the latest commit from the inspection, and with 0,
none ([ADR 0072](0072-consistency-of-the-configuration.md)):

```text
git log --max-count=<n> --no-color --no-show-signature --format=%H%x00%h%x00%an%x00%ct%x00%P%x00%s HEAD --
```

**Incoming commits** are the commits reachable from the upstream commit but
not from HEAD, as of the last inspection or of the update plan:

```text
git log --max-count=<n> --no-color --no-show-signature --format=%H%x00%h%x00%an%x00%ct%x00%P%x00%s <upstream commit> ^<HEAD commit> --
```

They are listed for a branch behind its upstream, also when diverged; not
when up to date, without upstream, or with the upstream gone.

**Outgoing commits** are the commits reachable from HEAD but not from the
upstream commit, as of the last inspection:

```text
git log --max-count=<n> --no-color --no-show-signature --format=%H%x00%h%x00%an%x00%ct%x00%P%x00%s <HEAD commit> ^<upstream commit> --
```

No process runs for a branch that is not ahead, has no upstream or a gone
upstream, or for a detached or unborn HEAD.

`%P` gives the parents of each commit, so that a line marks a merge, `⋔`
before its subject in the `unicode` icon set, without another process; the
latest commit of the inspection and of another branch carry them from
`for-each-ref` (`%(parent)`). A merge then reads as the sum of the commits
it brought in, which a list without `--first-parent` shows as well
([#245](https://github.com/mmo-con/headquarters/issues/245)). Which
commits belong to a merge is not shown: a graph as `git log --graph` draws
it implies topological order, which walks the whole history of a
repository without a commit-graph file, and the panel has little room for
its lanes. Expanding a merge in a first-parent list is recorded for later
in [#285](https://github.com/mmo-con/headquarters/issues/285).

The totals of incoming and outgoing commits are the behind and ahead counts
of the inspection; no process counts them. `[ui].incoming_commits` and
`[ui].outgoing_commits` (0–50, default 10) limit the lists; further commits
are summarized as `… and n more`. With `0`, only the counts are shown and
no process runs. Two options keep each name accurate and let either list
be turned off on its own.

### Where they are shown

- **Detail panel**: in the sections and drop order of
  [ADR 0036](0036-user-interface.md). Recent commits whose ID is listed as
  outgoing are not repeated; if none remains, the recent commits section is
  omitted. Nothing is claimed about commits outside the read outgoing list,
  so with more outgoing commits than the limit, older unpushed commits can
  appear among the recent commits.
- **Update confirmation**: every row states its incoming count, `↓?` if the
  upstream state is unknown, never zero; below the list, the incoming
  commits of the selected repository. They are the commits as of the last
  fetch; the update still fetches before it plans and may bring more
  ([ADR 0038](0038-batch-fetch-and-safe-update.md)).
- **Operations view**, for the selected row: an update row keeps the range
  it was planned with after the fetch, so it lists the commits its
  fast-forward applies also after HEAD has moved; a fetch row lists the
  incoming commits of its repository after the reinspection.

The update confirmation and the operations view list no outgoing commits:
an update only fast-forwards, so they play no role there. The update does
not pause between its fetch and the fast-forward; reviewing the fetched
commits before applying them would need a second confirmation.

### Reads

The lists and the branches of the cleanup preview
([ADR 0039](0039-branch-cleanup.md)) are read by read-only jobs that take
no lock. They run in a pool of their own, not in the inspection pool, so
that bulk inspections at the start, on `r` and `R`, and after a fetch do not
delay them. The pool has the limit of the inspection pool,
`[git].inspection_parallelism`, so that the cleanup preview of many stores
reads as many stores at once as an inspection.

The commit lists use the inspection timeout. Each kind is read only for the
selected item: at most one request of each kind is pending, and it is
cancelled when the selection moves on. Results are cached, recent commits
by repository and HEAD commit, incoming and outgoing commits by repository,
HEAD commit, upstream commit, and limit. A failed request is read again
after a refresh.

## Consequences

- Users can review incoming changes, unpushed work, and both sides of a
  diverged branch without leaving the dashboard, and see what an update
  applied.
- Before the update's fetch, the incoming list can be incomplete; the
  operations view shows the commits that were actually applied.
- Selecting a diverged repository can start up to three read-only Git
  processes, each cancelled when the selection moves on and cached. These
  reads are part of the inspections listed in
  [ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md).
- The details of the selected repository and the cleanup preview appear
  while inspections are still running.
- While both pools are busy, up to twice `inspection_parallelism` Git
  processes read repositories at once. This happens only while a cleanup
  preview reads many stores during inspections, because the reads for the
  selection keep at most one request of each kind pending.
