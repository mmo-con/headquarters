# ADR 0050: Structure of the detail panel

Status: Accepted, amended by [ADR 0052](0052-narrow-author-column-of-commit-lines.md),
[ADR 0061](0061-changed-files-in-the-detail-panel.md),
[ADR 0064](0064-fixed-structure-of-the-detail-panel.md), and
[ADR 0075](0075-copying-text-of-several-lines.md)

## Context

The detail panel ran from what needs action to what is static
([ADR 0036](0036-user-interface.md)): the status, an error, the incoming,
outgoing, and recent commits, the other branches, and the repository
section last, so that a small panel cut off the static values first. A
review of the panel with real repositories at 160 and 100 columns, in a
comparison with another multi-repository dashboard, found that this order
mixed metadata and lists: with 20 recent commits, the repository section
stood below them, far from the status, and in the stacked layout it was
cut off. The section listed the family, which the table or the tree
already names, and the source of the entry, which matters only to debug
the configuration, and `--check` prints it.

## Decision

### Sections

Since [ADR 0064](0064-fixed-structure-of-the-detail-panel.md), the order
of the lists, empty lists, and the sections that give way are stated
there; this passage is replaced by it.

The sections of a fixed height come first, the lists whose length varies
after them:

1. **Status**, as before.
2. **Error**.
3. **Repository**: the path and workspace with the home directory
   shortened to `~`, the remotes with their names in the label column, and
   the linked worktrees. The family and the source are no longer listed.
4. **Incoming commits**, **outgoing commits**, and **recent commits**;
   since [ADR 0061](0061-changed-files-in-the-detail-panel.md), the
   **changes** of the worktree come before them.
5. **Other branches**.

The lists are shortened as before. When that is not enough, whole sections
give way ([ADR 0049](0049-consistency-of-the-user-interface.md)) in this
order: the other branches, then the repository section, then the others
from the bottom up to the second. A section that gave way comes back if a
later one left enough room for it without shortening the others, so that
the other branches fill the room of a large repository section. A small panel thus keeps the status
and the newest commits as before, and a large one shows the repository
beside the status.

### Commit lines

A commit line shows the short ID, the subject, the author, and the age, in
the detail panel, the update confirmation, and the operations view alike.
The author, truncated to a fixed width that a narrow line reduces
([ADR 0052](0052-narrow-author-column-of-commit-lines.md)), and the age are columns at the right
edge; the subject takes the room between the ID and them and is cut off
with `…` before them. Before, the age and the author came before the
subject, which the panel edge cut off: at 160 columns, a subject kept about
29 cells beside the table. The subject is what a reader scans for; the
author and the age stay in place, so that they still line up. Leaving out
the author, which repeats in a repository with one author, was considered
and deferred until the new order has been used.

### Commit box

The box of a focused commit
([ADR 0043](0043-inspecting-the-listed-commits.md)) gives details rather
than an overview, and it is the only place where the full commit ID could
stand: [ADR 0045](0045-surfaces-and-badges.md) had moved it into the copy
menu, so it was nowhere to be read. The box also showed the author's name
beside the commit time, which belong to different people after a rebase,
a cherry-pick, or a squash merge on a forge, where the committer is the
forge.

The box starts with these lines:

```text
commit    <full ID>
author    <name> <email>
authored  <age>   <absolute author time>
committer <name> <email>      only if the name or the email differs
committed <age>   <absolute commit time>   only if the time differs
```

The fields are read by the same `git diff-tree` process with `%ae`, `%at`,
`%cn`, and `%ce` in its format; no process is added. `y` offers a
reference in the form of `git log --format=reference`, such as
`e6b0da3 (docs: add a recipe, 2026-12-08)`, and the author as
`Name <email>`, the name, and the email once the details are read; while
they are loading, it offers the IDs and the subject as before. The
reference needs the author date, which only the details hold. Git writes
that date in the author's time zone, which `%at` does not keep; the
reference uses the local date, as the commit box shows it, so near
midnight it can differ from Git's by a day.
The message is offered since
[ADR 0075](0075-copying-text-of-several-lines.md).

### Deferred

Merging the three commit lists into one section, with the symbols of the
ahead and behind columns before the incoming and outgoing commits, was
considered and deferred: it would save up to four lines of titles, but in a
diverged branch the incoming and outgoing commits are parallel lines, not a
sequence, which separate titles state and one list would hide.

## Consequences

- On a large panel, the static repository section stands between the
  status and the commits that explain it.
- In a small panel, the other branches give way as a whole before the
  repository section; before, their list was shortened and the repository
  section gave way.
- The family of a repository is shown by the table, the tree, and the
  family filter; the source by `--check`.
- The box needs up to three more lines before the message; in a small box,
  the committer and the commit time give way before the subject.
- The ages of the commit lines are commit times, as in the Commit column,
  while the box leads with the author time; after a rebase, the two
  differ, and the box then shows both.
- A subject shorter than its room leaves a gap before the author; on a
  narrow panel, the subject keeps 10 cells and the edge cuts off the age
  and then the author.
