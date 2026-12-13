# ADR 0073: File of a commit

Status: Accepted

## Context

The box of a commit shows the list of its files and, below it, the diff of
the commit, a section per file
([ADR 0070](0070-diff-of-a-commit.md)). The box scrolls by pages
([ADR 0069](0069-layout-of-the-focused-detail-panel.md)), which is the only
way through the diff. Of the last 300 commits of headquarters, 64 % change
four files or more, and half of them change more than 87 lines: what
changed in one of the files was found by
paging until its title came by, with the list of files, which says where
one is, scrolled away. The commit viewer answers the question, but it is a
handover of the whole terminal.

A tree of the files below the commit in the panel, as lazygit and gitpane
have it, was considered. It makes the files a third level of the focus,
with rules of its own for every key of the panel, and an expanded tree
takes 1.45 times the lines of the list. A key that scrolls to the next
section was considered too: with a
[diff renderer](0071-diff-renderer.md), headquarters does not know where a
file starts in the output, and the list of files stays scrolled away.

Limiting a long list of files to a window of eight was tried and dropped:
it would have hidden files from everyone, also from those who never select
one, and ADR 0069 removed such shortening for this reason.

## Decision

**A file of the focused commit can be selected.** `l` or `→` selects the
next file of the list of files and `h` or `←` the previous one. The box
then shows the diff of that file alone, below the unchanged list, in which
the file is marked. `h` before the first file returns to the diff of the
whole commit; `l` stops at the last file. Without these keys, the box is as
ADR 0070 describes it.

**The selection belongs to the commit.** Another item or repository ends
it. It is kept through the zoom, where the keys act as well, and through a
new inspection.

**The box moves to the list of files** when a file is selected or the
selection ends, if the commit does not fit the box: the marked file and
the start of its diff are then read together, also below a long message.
The box stays there for every file, with empty lines below a diff that is
shorter than the box. A box that moved up for a short diff, as a scrolled
box does at its end, moved the list of files at every step, by the length
of the message. The box of a commit that fits is not scrolled. Whether a
commit fits is judged by the lines of its diff as Git wrote them, which
depend neither on the selected file nor on a renderer.

**The diff is a part of the diff that was read.** No Git process runs: the
lines of the diff of the commit are divided where a file starts, and the
parts whose path is that of the selected file are shown. A change of the
type is two file diffs for one entry of the list and shows both. The list
has the bytes of a path and the diff the form that Git quotes, so the path
of the diff is unquoted for the comparison. A file whose diff lies behind
the cut of 2000 lines or 1 MiB says that `Enter` shows it; of the files
before the cut, only the one that was cut says so.

**The renderer draws the part.** With a diff renderer, the lines of the
selected file are its input, as the diff of a commit and without
`file_args`: the header that the renderer draws names both paths of a
rename, which the list does not. What headquarters keeps per diff, the
drawn lines, the changed words, and the output of the renderer, is kept per
selected file.

**The file is the limit.** There is no key for the next hunk, no search,
and no second view of the diff in the box; these are the commit viewer's
([ADR 0070](0070-diff-of-a-commit.md)).

## Consequences

- One file of a commit is read where the commit is selected, with the list
  of files as the overview above it.
- Selecting a file is optional; the box of a commit is unchanged for those
  who do not.
- `h`, `l`, `←`, and `→` are taken in the focused panel.
- With a diff renderer, every step to another file runs the renderer once,
  and the box shows `loading diff…` until its output is there, since one
  output is kept.
- A long list of files still takes its lines above the diff; in a small
  box, the diff of the selected file starts below the visible part.
