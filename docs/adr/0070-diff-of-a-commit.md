# ADR 0070: Diff of a commit

Status: Accepted, amended by [ADR 0071](0071-diff-renderer.md)

## Context

The box of a changed file shows its diff
([ADR 0066](0066-diff-of-a-changed-file.md)); the box of a commit showed
its message and the list of its files with their line counts
([ADR 0043](0043-inspecting-the-listed-commits.md)), and what changed in
them only in the commit viewer, a handover of the whole terminal. Reading
was thus split by the kind of item: a file inside headquarters, a commit
outside it, although both answer the same question, what changed. The
commit viewer looked like a second way to show diffs, where it is the
handover to a full tool, as the Git client is for acting
([ADR 0060](0060-reading-in-headquarters-acting-in-the-git-client.md)).

Embedding the commit viewer in a panel was considered and rejected. It is
an interactive program for the whole terminal, such as `git show` with
`less` or `tig`; showing it in a panel needs a pseudo-terminal, a terminal
emulator, and a rule for which keys go to it, and it would write the
escape sequences of file contents that ADR 0066 keeps from the terminal.
lazygit does not embed a viewer either: it runs `git diff` itself, pipes
it through a filter such as delta, and draws the colored text in its own
view. Such a filter stays possible later; it would come on top of the
renderer of headquarters, which remains the default, since no filter is
installed everywhere.

Since [ADR 0069](0069-layout-of-the-focused-detail-panel.md), the box
scrolls beside the panel, so a long diff has its place there.

## Decision

This record amends ADR 0001, ADR 0043, and ADR 0066.

**One rule for every item.** The box shows what is needed to read an item,
drawn by headquarters; `Enter` hands over to the full tool, the commit
viewer on a commit and the Git client on a file or a branch.

**Reading.** When the focus rests on a commit, its diff is read with one
Git process, beside the process that reads its details, in the detail
pool and without a lock:

```text
git -c diff.suppressBlankEmpty=false -c core.quotePath=false diff-tree -p -r --root -M --no-commit-id --diff-merges=first-parent --no-color --no-ext-diff --no-textconv <commit> --
```

A merge is read against its first parent and a root commit against the
empty tree, as the details count them; ADR 0043 gives the reasons for
merges. Only a full object ID is passed.
The details and the diff are separate jobs, so that the message and the
list of files stand at once and a large diff follows; a request for
another item cancels the running one. No pager, external diff, or textconv
driver of the repository configuration runs, and no clean filter, since
no file of the worktree is read. `core.quotePath` is off, so that a file
name reaches `domain.Printable` with its bytes instead of octal escapes.
The diff is cut at 2000 lines or 1 MiB like the diff of a file, and the
box then says that `Enter` shows all of it. In a partial clone no object
is fetched, as for the diff of a file; the box names the reason, once, if
the details could not read the changes either.

No diff is read for a commit whose details failed or could not read the
changes, since the box shows none below them.

The diff is kept like the diff of a file, until the next inspection of the
repository, and only for the commits of one repository at a time, not for
the session like the details: a commit never changes, but the diffs of the
commits of every repository stepped through, of up to 1 MiB each, would
fill the memory. The lists of one repository bound what is kept.

**Rendering.** The diff follows the list of files in the box, drawn by the
renderer of ADR 0066 with its line numbers, tints, and limits. Every file
is a section titled with its path, a rename or copy with both, as
`old → new`. The path comes from the header lines of the diff that name
one path alone, not from the list of files of the details: a change of the
type is two file diffs for one entry of that list, so the positions do not
match. The mode change of a file stands below its title, a binary file is
named, not shown, and a file without changed lines, such as a rename
alone, says so. The first hunk follows the title without a rule of its
own, unless it has a context. A commit without changes says so, a merge
that it has none against its first parent.

## Consequences

- A commit is read where it is selected, without leaving the dashboard;
  the commit viewer is for side-by-side views, syntax colors, or `tig`.
  Since [ADR 0071](0071-diff-renderer.md), the renderer of the box draws
  the commit there too, so that it is for searching, for a diff that the
  box cuts, or for `tig`.
- Resting on a commit starts two Git processes instead of one, and one
  more with Git older than 2.44 for the check of a partial clone; moving
  quickly through commits runs at most one of each kind at a time.
- After an inspection, or after the commits of another repository were
  read, the diff of a commit is read again when the focus returns to it.
- The diff of a commit is as plain as the diff of a file. A filter such as
  delta was not supported; since [ADR 0071](0071-diff-renderer.md), one can
  draw the diffs of the box.
