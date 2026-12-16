# ADR 0065: Focusing files and branches

Status: Accepted, amended by [ADR 0067](0067-git-client-at-the-focused-item.md)
and [ADR 0068](0068-launchers-for-focused-files-and-branches.md)

## Context

[ADR 0043](0043-inspecting-the-listed-commits.md) made the commits of the
detail panel selectable: their box takes the place of the table, and
`Enter` shows a commit in the commit viewer. The changed files of
[ADR 0061](0061-changed-files-in-the-detail-panel.md) and the other
branches were lines that could not be selected: a long path cut off at
the edge of the panel could not be read in full, a file could not be
copied, and why a branch is listed was a short reason only
([#197](https://github.com/mmo-con/headquarters/issues/197)).

## Decision

This record amends ADR 0043.

The focus of the detail panel extends from commits to all its items:
changed files, commits, and other branches, in the order of the panel
([ADR 0064](0064-fixed-structure-of-the-detail-panel.md)). The keys stay
those of ADR 0043. The focus is tied to the key of an item, the path of a
file, the ID of a commit, or the name of a branch, so it stays on the item
when the lists are read again. When the repository leaves the table, such
as a dirty one after `is:dirty` once its changes are committed, the focus
moves on to the repository then selected, in the same list, rather than
back to the table: a triage goes from one repository to the next, and
dropping out of the panel after each one would break it. `J` and `K` keep
the list too; while the commit lists of the next repository are read, the
focus rests on its first item and moves to the list once they are read.
`r` inspects the repository of the panel again, as after a change in an
editor that was started detached. `e` opens the error view of the
repository, as in the table, because the panel names `e` for an error and a
key that is shown has to work; closing it returns to the item.

`f`, `u`, and `d` act on the repository of the panel, and `b` opens the
operations view; closing a confirmation or the view returns to the item. A
triage that steps through the repositories with `J` and `K` should not have
to leave the panel to fetch the repository being read. All three keys
behave alike, since `u` and `d` confirm what they do before anything
changes. In the panel, every key concerns what is displayed: marks are
ignored and kept, because a batch on marked repositories out of view would
be a surprise. `d` deletes merged branches of the repository, not the
focused item, which other tools mean by `d`; its question names the
repository. `F`, `U`, `D`, the keys of marks, and `/` stay keys of the
table, because they act on its rows.

The box of a focused file shows its full path, wrapped, the original path
of a rename, the state of the index and of the worktree in words, a
conflict as `git status` names it, whether the entry is a submodule, and
that a file changed in both the index and the worktree is partially
staged. The box of a branch shows its upstream, why it is listed in words,
and its latest commit. Neither box starts a Git process; their content
comes from the inspection.

`Enter` on a file or a branch opens the Git client, as `Enter` in the
table does; on a commit it still opens the commit viewer.
[#200](https://github.com/mmo-con/headquarters/issues/200) is to open the
Git client at the panel that belongs to the item; since
[ADR 0067](0067-git-client-at-the-focused-item.md), `Enter` on a file or
a branch opens the Git client at that panel. `y` copies the path of a
file, relative to the worktree or absolute, or the name of a branch. `o`
offers the launchers of the repository; commit launchers only on a commit.
Since [ADR 0068](0068-launchers-for-focused-files-and-branches.md), file
launchers on a file, and `{branch}` and `{upstream}` are those of a
focused branch.

The hint in the footer of the table reads `c inspect`, and the help names
the keys "Items of the detail panel".

## Consequences

- A long path or the reason of a branch can be read in full without a
  handover.
- What changed in a file is not shown yet; the Git client shows it.
- The focus starts at the first changed file of a dirty repository, not at
  a commit.
