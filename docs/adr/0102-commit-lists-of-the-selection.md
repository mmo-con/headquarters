# ADR 0102: Commit lists of the selection

Status: Accepted, amended by
[ADR 0107](0107-unpublished-commits-of-the-checked-out-branch.md)

This record replaces, together with the records 0103 to 0106, ADR 0037
(commit lists of the selection), ADR 0043 (inspecting the listed commits),
ADR 0066 (diff of a changed file), ADR 0070 (diff of a commit), ADR 0071
(diff renderer), and ADR 0073 (file of a commit), whose text is in the tree
of the tag `v4.2.0`. This record states which commits are listed for the
selection; [ADR 0103](0103-inspecting-commits.md) how a listed commit is
read, [ADR 0104](0104-reading-diffs.md) and
[ADR 0105](0105-drawing-diffs.md) the diffs of the box, and
[ADR 0106](0106-diff-renderer.md) a program that draws them.

## Context

Besides the inspection of every repository, headquarters reads details only
for the selected item. Without lists of commits, users opened the Git client
to review what an update applies
([#17](https://github.com/mmo-con/headquarters/issues/17)), which work is
not pushed yet ([#58](https://github.com/mmo-con/headquarters/issues/58)),
or both sides of a diverged branch. While such reads ran in the inspection
pool, the detail panel showed `loading…` and the cleanup preview could not
be confirmed until every queued inspection had finished.

## Decision

### Lists

All lists are read from local objects with commit IDs, never with
`@{upstream}`, so that they match the shown or planned state; listing never
fetches.

- **Recent commits** are read from HEAD when `[ui].recent_commits` exceeds
  1; with 1, the panel shows the latest commit of the inspection, and with
  0 none.
- **Incoming commits** are reachable from the upstream commit but not from
  HEAD, as of the last inspection or of the update plan; they are listed
  for a branch behind its upstream, also when diverged.
- **Outgoing commits** are reachable from HEAD but not from the upstream
  commit. No process runs for a branch that is not ahead, has no or a gone
  upstream, or for a detached or unborn HEAD; a branch without an existing
  upstream lists its unpublished commits in their place
  ([ADR 0107](0107-unpublished-commits-of-the-checked-out-branch.md)).

The totals are the ahead and behind counts of the inspection, so no process
counts them. `[ui].incoming_commits` and `[ui].outgoing_commits` limit the
lists, and further commits are summarized; with `0`, only the counts are
shown and no process runs. Two options keep each name accurate and let
either list be turned off alone; `[ui].outgoing_commits` also limits the
unpublished commits, which stand in the place of the outgoing ones
([ADR 0107](0107-unpublished-commits-of-the-checked-out-branch.md)).

Each line marks a merge, with the parents that the same `git log` prints
and that the inspection reads with `for-each-ref`, without another process,
so that a merge reads as the sum of the commits it brought in, which the
list shows as well ([#245](https://github.com/mmo-con/headquarters/issues/245)).

The lists are linear and leave out commits only at their end, where a line
counts those of a range. Which commits belong to a merge is not shown; the
structure of the history is read in the Git client
([ADR 0060](0060-reading-in-headquarters-acting-in-the-git-client.md)).
Three ways to show it were tried and rejected
([#285](https://github.com/mmo-con/headquarters/issues/285)):

- **Only the first-parent line**, with the commits of a merge in its box:
  commits were missing from the lists, also unpushed ones, and the entries
  no longer added up to the ahead and behind counts.
- **The commits of a merge below it**, a few of each: a large or nested
  merge was cut in the middle of the list.
- **A graph** as `git log --graph` draws it: its topological order is
  affordable for one repository, but the limit of a list would cut its
  lines, so that it misstates the history that it is there to show.

### Where they are shown

- **Detail panel** ([ADR 0098](0098-the-detail-panel.md)): recent commits
  listed as outgoing are not repeated. Nothing is claimed beyond the read
  outgoing list, so with more outgoing commits than the limit, older
  unpushed ones can appear among the recent commits.
- **Update confirmation**: every row states its incoming count, `↓?` if the
  upstream state is unknown, never zero, and the selected row its incoming
  commits as of the last fetch; the update still fetches before it plans
  and may bring more ([ADR 0086](0086-batch-fetch-and-safe-update.md)).
- **Operations view**: an update row keeps the range it was planned with
  after the fetch, so it lists the commits its fast-forward applied also
  after HEAD moved; a fetch row lists the incoming commits after the
  reinspection.

The confirmation and the operations view list no outgoing commits, since
an update only fast-forwards. The update does not pause between its fetch
and the fast-forward: reviewing the fetched commits would need a second
confirmation.

### Reads

The lists and the branches of the cleanup preview
([ADR 0090](0090-branch-cleanup.md)) are read by read-only jobs without a
lock in a pool of their own, so that bulk inspections at the start, on `r`
and `R`, and after a fetch do not delay them. The pool has the limit of the
inspection pool, so that a preview of many stores reads as many at once as
an inspection. The lists use the inspection timeout. Each kind is read only
for the selected item: at most one request of each kind is pending, and it
is cancelled when the selection moves on. Results are cached by repository,
HEAD, and, for incoming and outgoing commits, upstream commit and limit; a
failed request is read again after a refresh, and the unpublished commits
are read again after every refresh of their store
([ADR 0107](0107-unpublished-commits-of-the-checked-out-branch.md)).

## Consequences

- Incoming changes, unpushed work, and both sides of a diverged branch can
  be reviewed without leaving the dashboard, and the operations view shows
  what an update applied; before the update's fetch, the incoming list can
  be incomplete.
- Selecting a diverged repository can start up to three read-only
  processes, each cancelled when the selection moves on, and cached.
- While a cleanup preview reads many stores during inspections, up to twice
  `[git].inspection_parallelism` processes read repositories at once.
