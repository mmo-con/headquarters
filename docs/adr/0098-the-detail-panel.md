# ADR 0098: The detail panel

Status: Accepted, amended by
[ADR 0107](0107-unpublished-commits-of-the-checked-out-branch.md)

This record replaces, together with
[ADR 0095](0095-principles-of-the-user-interface.md) and the records it
names, ADR 0036, ADR 0045, ADR 0046, ADR 0047, ADR 0048, ADR 0049,
ADR 0050, ADR 0052, ADR 0057, ADR 0061, ADR 0064, ADR 0065, ADR 0069, and
ADR 0074, whose text is in the tree of the tag `v4.2.0`. It states the
structure of the detail panel of a repository.

## Context

The panel showed a section only when it had content, and in a small panel
whole sections gave way and came back when another left room. From one
repository to the next, the same information stood in a different place,
and whether a list was empty, unknown, or did not apply could only be
inferred from its absence; in practice the panel was hidden
([#196](https://github.com/mmo-con/headquarters/issues/196)). For
uncommitted work, only counts were shown, although every inspection reads
the paths, so the question after `is:dirty`, whether the changes matter,
needed a handover each time.

## Decision

### Sections

The sections stand in the same order for every repository:

1. **Status**, with fixed lines: branch with upstream, relation, worktree,
   stash, and fetch age; an operation in progress and a remote mismatch
   are added when they apply.
2. **Error**, when there is one, with `e` for the details.
3. **Repository**: path and workspace with `~` for the home directory,
   remotes, and linked worktrees. The family, which the table or the tree
   names, and the source of the entry, which `--check` prints, are not
   listed.
4. The lists, in the order of the risk of losing work: **Changes**,
   **Outgoing** or **Unpublished**
   ([ADR 0107](0107-unpublished-commits-of-the-checked-out-branch.md)),
   **Branches**, **Incoming**, **Recent**. Uncommitted changes are lost
   with the worktree, outgoing commits with the machine, other branches
   hold unpublished work, incoming commits only wait for an update, and
   recent commits are information.

A list that the configuration turns off is left out for every repository,
and Recent when all its commits are listed as outgoing. A list known to be
empty or not to apply is left out, since the status already says so; a
list whose state is unknown is a title line with `?`, and consecutive
unknown lists share one. A line for every empty list was tried: it
repeated the status, was hard to read, and did not keep places either,
since every list with entries moves those below it.

A small panel first lets the repository section give way, then shortens
the lists in the reverse order of the risk, then drops blank lines; titles
and unknown lists are never dropped, and sections do not come back. While
it has the focus, the panel scrolls instead
([ADR 0099](0099-focus-of-the-detail-panel.md)).

### Changes

The inspection keeps every changed entry of its `git status` run: the two
status letters, the path, the original path of a rename, and whether it is
a submodule or a conflict, valid exactly when the worktree state is, without
another process ([ADR 0081](0081-git-processes.md)). At most 50 are listed,
conflicts first, so that the limit never hides one, and a last line counts
the rest; the counts stay exact. A path too long for its line loses leading
directories before the end of its name. `headquarters status` lists no
files ([ADR 0080](0080-status-report.md)).

### Commit lines

A commit line shows the short ID, the subject, and the age, in the panel,
the update confirmation, the operations view, and the box of a branch
alike, with the age as a column at the right edge and the subject cut
before it: the subject is what a reader scans for, and fixed columns line
up. A dim hollow circle stands before the ID of a commit and a diamond
before that of a merge, in the unicode and nerd sets alike: the two shapes
belong together like the nodes of a commit graph, the circle steps back,
and the merge stands out. A dot was hard to make out, the Octicons of the
nerd set made the list restless, and blank cells for commits left the
lines without a common start. The circle also marks a branch without
commits, which appears only in the state column and branch lines, never
in a commit list. The short ID orients: it
matches an ID from CI, a colleague, or `git log`, and the parents that the
box of a commit names, since a list with merges does not put a parent
below its commit. The lines shown together give the ID the width of the
longest one, so that their subjects start in one column although Git
abbreviates an ID further where a shorter one would be ambiguous. The
author is left to the box of the commit, and for the latest commit of
another branch, which has no box of its own, to the box of the branch: in
most repositories it is the same person in every line, and its column took
14 cells from the subject and a rule of its own for narrow panels. Merging the three commit lists
into one was deferred: in a diverged branch, incoming and outgoing commits
are parallel lines that separate titles state.

### Shown or hidden

`[ui].detail_panel` decides whether a start shows the panel; `i` overrides
it at runtime and nothing is written back
([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)). On
`R`, a changed setting takes effect, otherwise the runtime state is kept,
as for `view` and `sort`. A boolean suffices, since where the panel stands
is decided by the width. The commit lists are read whether the panel is
shown or not ([ADR 0102](0102-commit-lists-of-the-selection.md)), so
showing it starts no process, and entering its items shows a hidden panel
until the focus returns to the table.

With a family row selected, the panel shows a summary of the family and
its actions as keycaps.

## Consequences

- A title stands in the same place for every repository with the same kind
  of lists, and a missing list is empty or does not apply, never unknown.
- After `is:dirty`, the panel tells which files changed without a handover.
- The stash line takes a line also for repositories without stash entries,
  and a small panel keeps the status and every title before it shows the
  repository section.
- Who made a commit is visible only in a box, also for incoming commits of
  other people.
