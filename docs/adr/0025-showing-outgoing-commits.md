# ADR 0025: Showing outgoing commits

Status: Accepted, amended by [ADR 0035](0035-a-pool-for-the-reads-of-the-selection.md)

## Context

For a branch that is ahead of or diverged from its upstream, the status
showed `↑n` and the detail panel listed the incoming commits of
[ADR 0015](0015-showing-incoming-commits.md), but not which local commits the
upstream lacks. The recent commits contained them, mixed with commits that
were already pushed and without a marker. To see which work was not pushed
yet, or to compare both sides of a diverged branch before choosing between
rebase and merge, users had to open the Git client
([#58](https://github.com/mmo-con/headquarters/issues/58)).

## Decision

Outgoing commits are the commits reachable from HEAD but not from the
upstream commit, as of the last inspection. They mirror the incoming commits
of ADR 0015 with the sides swapped and are listed read-only from local
objects; listing them never fetches:

```text
git log --max-count=<n> --no-color --no-show-signature --format=%H%x00%h%x00%an%x00%ct%x00%s <HEAD commit> ^<upstream commit> --
```

The command uses the commit IDs from the inspection, so the list matches the
shown state. Their total is the ahead count of the inspection; no process
counts them. `[ui].outgoing_commits` (0–50, default 10) limits the list;
further commits are summarized as `… and n more`. With `0`, only the counts
are shown and no process runs. A separate option keeps the name of
`[ui].incoming_commits` accurate and lets either list be turned off on its
own.

Like the incoming commits, a read-only job in the inspection pool (amended
by [ADR 0035](0035-a-pool-for-the-reads-of-the-selection.md): a pool of
its own), with the
inspection timeout and no lock, reads them only for the selected repository:
one request at a time, cancelled when the selection moves on, and cached by
repository, HEAD commit, upstream commit, and limit. A failed request is read
again after a refresh. No process runs for a branch that is not ahead, has
no upstream or a gone upstream, or for a detached or unborn HEAD.

They are shown only in the detail panel. This amends the section order of
[ADR 0017](0017-detail-panel-order-and-commit-lines.md):

1. Status.
2. Error.
3. Incoming commits.
4. **Outgoing commits**, with the commit line of ADR 0017.
5. Recent commits, or the last commit.
6. Other branches.
7. Repository.

Recent commits whose ID is listed as outgoing are not repeated; if none
remains, the recent commits section is omitted. Nothing is claimed about
commits outside the read outgoing list, so with more outgoing commits than
the limit, older unpushed commits can appear among the recent commits.

When the panel is small, lines are dropped in this order: older recent
commits, then outgoing commits down to the newest, then incoming commits
down to the newest, then blank lines, other branches, and section titles as
in ADR 0017.

The update confirmation and the operations view list no outgoing commits:
an update only fast-forwards, so they play no role there.

## Consequences

- A branch that is ahead shows which commits are unpushed, and a diverged
  branch shows both sides next to the status they explain.
- For a branch that is only ahead, the outgoing commits replace recent
  commits that would otherwise be repeated, so the panel grows by about one
  section title. A diverged branch, or one far ahead, lists more lines; the
  drop order keeps the status and the newest commits visible.
- Selecting a diverged repository can start up to three read-only Git
  processes (recent, incoming, and outgoing commits), each cancelled when
  the selection moves on and cached. This amends the list of inspections in
  [ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md).
