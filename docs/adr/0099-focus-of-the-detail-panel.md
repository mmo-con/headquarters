# ADR 0099: Focus of the detail panel

Status: Accepted

This record replaces, together with
[ADR 0095](0095-principles-of-the-user-interface.md) and the records it
names, ADR 0036, ADR 0045, ADR 0046, ADR 0047, ADR 0048, ADR 0049,
ADR 0050, ADR 0052, ADR 0057, ADR 0061, ADR 0064, ADR 0065, ADR 0069, and
ADR 0074, whose text is in the tree of the tag `v4.2.0`. It states how the
items of the detail panel are focused and what the keys do there.

## Context

The commits of the detail panel became selectable first
([ADR 0103](0103-inspecting-commits.md)). Changed files and
other branches were lines that could not be selected: a long path cut off
at the edge could not be read in full, a file could not be copied, and why
a branch is listed was a short reason only
([#197](https://github.com/mmo-con/headquarters/issues/197)). The workflow
this serves is a triage: filter `is:dirty`, step through the repositories,
read what changed, and press `Enter` where something has to be done.

## Decision

### The focus

`c` and `Tab` move the focus into the panel, onto its first item, and
`Shift+Tab` onto the first item of its last list; the items are the changed
files, the commits, and the other branches, in the order of the panel
([ADR 0098](0098-the-detail-panel.md)). The focus is tied to the key of an
item, its path, commit ID, or branch name, so it stays on the item when the
lists are read again.

`J` and `K` step to the next or previous repository and keep the list;
while the commit lists of the next repository are read, the focus rests on
its first item. When the repository leaves the table, such as a dirty one
after `is:dirty` once its changes are committed, the focus moves on to the
repository then selected, in the same list, rather than back to the table:
dropping out of the panel after each repository would break a triage.

### Keys in the panel

Every key concerns what is displayed:

- `r` inspects the repository again, as after a change in an editor that
  was started detached; `e` opens its error view, since the panel names
  `e` for an error and a key that is shown has to work.
- `f`, `u`, and `d` act on the repository shown, and `b` opens the
  operations view, so that a triage need not leave the panel to fetch the
  repository being read. All three behave alike, since `u` and `d` confirm
  before anything changes. Marks are ignored and kept, because a batch on
  marked repositories out of view would be a surprise. `d` deletes merged
  branches of the repository, not the focused item, which other tools mean
  by `d`; its question names the repository
  ([ADR 0091](0091-the-branch-cleanup-preview.md)).
- `F`, `U`, `D`, the keys of marks, and `/` stay keys of the table, because
  they act on its rows.
- `Enter` opens the Git client at the panel of a file or a branch, and the
  commit viewer on a commit ([ADR 0083](0083-git-client.md)). `y` copies
  and `o` launches for the focused item
  ([ADR 0078](0078-copying-to-the-clipboard.md),
  [ADR 0084](0084-launchers.md)).

Closing a dialog opened in the panel, such as the help, the copy menu, a
confirmation, or the operations view, returns to the item; if the focus
left meanwhile, it returns to the table. The copy menu, the launcher menu,
and the error view opened in the panel close with a message when the focus
moves to another item or repository while they are open, such as when an
inspection removes the focused file, since their keys act on the focused
item ([ADR 0085](0085-keys-in-menus.md)). `Esc` and `c` return to the
table.

### The box of the item

The box of a focused item stands beside the panel
([ADR 0100](0100-layout-of-the-focused-detail-panel.md)). The box of a
branch starts no process, and that of a file only the Git process that
reads its diff ([ADR 0104](0104-reading-diffs.md)) and a configured diff
renderer ([ADR 0106](0106-diff-renderer.md)); the rest of their content
comes from the inspection.

- A file: its full path, wrapped, the original path of a rename, the state
  of the index and the worktree in words, a conflict as `git status` names
  it, a submodule, a partially staged file, and its diff
  ([ADR 0104](0104-reading-diffs.md)).
- A branch: its upstream, why it is listed in words, and its latest commit.
- A commit: its full ID, which is nowhere else to be read; the author with
  email and the authored time; the committer and the commit time only if
  they differ, as after a rebase, a cherry-pick, or a squash merge on a
  forge, where the committer is the forge; its refs, a merge as the sum of
  what it brought in, its message, its changed files with their status
  letters and bars of added and deleted lines, and its diff
  ([ADR 0104](0104-reading-diffs.md)). These fields come from the
  process that reads the details, so none adds a process. Times lead with
  their age, followed by the absolute time.

## Consequences

- A long path, the reason of a branch, and the details of a commit can be
  read without a handover, and a triage steps through the repositories
  without leaving the panel.
- The focus starts at the first changed file of a dirty repository.
- The ages of commit lines are commit times, while the box leads with the
  author time; after a rebase the two differ, and the box shows both.
