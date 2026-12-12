# ADR 0061: Changed files in the detail panel

Status: Accepted, amended by [ADR 0064](0064-fixed-structure-of-the-detail-panel.md)

## Context

For uncommitted work, the table and the detail panel showed only counts,
such as one modified and one untracked entry. Which files they were was
visible only in the Git client. In a collection of 200 repositories, the
question after filtering with `is:dirty` is the same for every row: does
this matter, or is it debris? Each answer needed a handover, although the
paths were already read: every inspection runs `git status --porcelain=v2`
([ADR 0003](0003-git-cli-and-process-isolation.md)), whose records the
parser counted and discarded. Listing them is a gap that only a view of
the collection can close
([ADR 0060](0060-reading-in-headquarters-acting-in-the-git-client.md)).

## Decision

This record amends [ADR 0036](0036-user-interface.md) and
[ADR 0050](0050-structure-of-the-detail-panel.md).

**Source.** The inspection keeps every changed entry of its `git status`
run: the two status letters, the path, the original path of a rename or
copy, and whether the entry is a submodule or a conflict. No Git process
and no trigger is added. The list is valid exactly when the worktree state
is; an unknown worktree has no list
([ADR 0006](0006-domain-state-and-errors.md)). The corrections of the
counts for submodules
([ADR 0031](0031-clean-filters-of-the-repository-configuration.md))
apply to the list as well: a submodule whose changes are ignored is not
listed, and one whose worktree changed is listed once as modified, also
when `git status` did not report it. Paths are kept as Git reports them;
only their display passes through `domain.Printable`.

**Limit.** At most 50 entries are listed, conflicts first, so that the
limit never hides one; the others keep the order of `git status`. The
counts stay exact, and a last line `+N more` names the entries not listed.

**Section.** A **Changes** section stands after the repository section and
before the incoming commits; since
[ADR 0064](0064-fixed-structure-of-the-detail-panel.md), it is the first
of the lists, and a clean worktree shows `Changes –`. Each line shows the two status letters of
`git status --short`, with a blank for an unchanged side, then the path
with its directory dimmed; a rename shows `old → new`, and a submodule is
marked as such. A path too long for the line loses leading directories,
replaced by `…/`, before the end of its name is cut off.

**Small panel.** The changes are shortened after the commit lists: after
the incoming commits, down to the first entry and `+N more`, before blank
lines are dropped. As a section, Changes gives way after the commit lists.
[ADR 0064](0064-fixed-structure-of-the-detail-panel.md) replaces this
paragraph: the changes are shortened last, and no list gives way.

`headquarters status` does not report the files; its `path` lets a script
run `git status` itself.

## Consequences

- After `is:dirty`, the panel tells which files changed without a
  handover; what changed in them still needs the Git client.
- While an inspection runs, it holds all entries of its status run; the
  list it keeps until the next inspection has at most 50.
- With `[git].untracked = "no"`, untracked files are neither counted nor
  listed; the worktree line of the status section says so.
- The order of the sections is to be reconsidered as a whole in
  [#196](https://github.com/mmo-con/headquarters/issues/196).
