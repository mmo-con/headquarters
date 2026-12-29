# ADR 0105: Drawing diffs

Status: Accepted

This record replaces, together with
[ADR 0102](0102-commit-lists-of-the-selection.md) and the records it
names, ADR 0037, ADR 0043, ADR 0066, ADR 0070, ADR 0071, and ADR 0073,
whose text is in the tree of the tag `v4.2.0`. It states how headquarters
draws a diff in the box when no renderer is configured.

## Context

The diffs of the box ([ADR 0104](0104-reading-diffs.md)) are drawn by
headquarters by default, since no program to draw them is installed
everywhere. The colored output of Git or of a pager such as delta could
carry escape sequences of a file to the terminal.

## Decision

**Lines.** The diff is read without color and colored by the first
character of each line. The header lines of a file are left out, since the
box names the file, its state, and a rename; a change of the mode stays,
and a diff without anything else, such as a rename alone, says that the
content did not change. In the diff of a commit, every file is a section
titled with its path, or with both paths of a rename, taken from the
headers of the diff, not from the list of files, since a change of the
type is two file diffs for one entry. A hunk header is a rule with its
context. Beside each line stands its number in the new file, the number to
go to in an editor; a removed line has none, since a second column would
cost the narrow panel about five more cells.

**Colors.** Added and removed lines are green and red, on a tint of their
color across the width of the box, as delta draws them, if the theme gives
both as `#rrggbb` colors and the terminal tells the tints apart from each
other and from the surface; the markers `+` and `-` are then left out. Two
of the 256 colors that hardly differ count as one
([ADR 0108](0108-theme-colors-in-256-colors.md)).
Otherwise, as in the presets based on ANSI colors and without colors, the
text alone is colored and the markers stay, since they are the only sign.

**Safety.** Every line passes through `domain.Printable`, so no escape
sequence of a file reaches the terminal. Tabs are expanded, long lines are
cut at the edge, and the carriage return of a Windows line end is not
shown, unless two lines differ in it alone, which `␍` marks.

**Changed words.** A line that differs in one word otherwise has to be
compared by eye. Within a hunk, the removed lines of a run are paired with
the added lines that follow them, split into words, blanks, and single
other characters, and the tokens outside their longest common subsequence
are marked, so that several changes in a line are marked each. A pair that
shares less than half of its words is not marked, since the lines are
unrelated; punctuation does not count as words, since unrelated lines of
code share it. Very long lines and pairs whose differing parts need a large
table are not marked either, so that a diff of rewritten generated data
does not delay its first frame. A marked word stands on a stronger tint,
as delta draws it, else in reverse video, as `diff-highlight` of Git draws
it; without colors, `+` and `-` carry the change alone.

**Keeping the result.** The drawn lines are kept until the diff, the width,
or the theme changes, and the marks until the diff changes, since a long
diff would otherwise cost every frame tens of milliseconds.

**Where it ends.** Side-by-side views and syntax highlighting stay with
the Git client, the commit viewer, and a renderer
([ADR 0106](0106-diff-renderer.md)): the first does not fit the panel, the
second would need a parser of every language, and a user who wants more
than a plain diff is served by a program made for it, not by a second one
inside headquarters.

## Consequences

- A diff in headquarters is plainer than in delta, which a renderer or the
  Git client provides.
- The look of a diff follows the theme, and stays readable without colors.
