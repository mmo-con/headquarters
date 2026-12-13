# ADR 0066: Diff of a changed file

Status: Accepted, amended by [ADR 0069](0069-layout-of-the-focused-detail-panel.md),
[ADR 0070](0070-diff-of-a-commit.md), and [ADR 0071](0071-diff-renderer.md)

## Context

The box of a focused changed file
([ADR 0065](0065-focusing-files-and-branches.md)) showed which file changed
and how, but not what changed in it. Deciding whether a change matters or
is debris needs the diff, and a handover to a pager per file would leave
the dashboard for every file of every repository in a triage
([#199](https://github.com/mmo-con/headquarters/issues/199)).
[ADR 0001](0001-product-boundaries-and-technology.md) and
[ADR 0043](0043-inspecting-the-listed-commits.md) stated that file
contents and diffs are always shown by an external program.

## Decision

This record amends ADR 0001, ADR 0021, and ADR 0043.

**Reading.** When the focus rests on a changed file, its diff against HEAD
is read with one Git process, in the detail pool and without a lock; a
request for another file cancels the running one, and the result is kept
until the next inspection of the store. Commands, after
`git -c diff.suppressBlankEmpty=false --literal-pathspecs`, so that a
blank context line keeps its space, which the line numbers count, and a
file name such as `:(top)x` is not read as pathspec magic. The cache is kept per repository, not per store,
since linked worktrees have changes of their own:

| Entry | Command |
|---|---|
| tracked, including conflicts | `diff --no-color --no-ext-diff --no-textconv --submodule=short HEAD -- <path>` |
| rename or copy | the same with `-M` and both paths |
| untracked, or a file of an unborn HEAD | the same with `--no-index -- /dev/null <path>`; exit status 1 with output means "differs", without output an error; a file named `-` is passed as `./-`, which `--no-index` would read as standard input |
| untracked symbolic link to a directory | no diff, which `--no-index` cannot read; the box names the target |
| a file of an unborn HEAD gone from the worktree | the same with `--cached -- <path>`, the staged content |
| untracked directory | no diff; the box says so |

The diff is cut at 2000 lines or 1 MiB, whichever comes first; the runner
keeps only the first MiB of the output, and the box says that the diff was
cut. A binary file is named, not shown, and an empty diff says that the
worktree does not differ from HEAD. A failed read is an error, never an
empty diff. In a partial clone no object is
fetched: with `GIT_NO_LAZY_FETCH` (Git 2.44) a missing object fails the
read, and older Git does not read the diff of a partial clone, as for the
commit box.

**Programs of the repository.** No external diff, textconv driver, or
pager of the repository configuration runs. `--submodule=short` overrides
`diff.submodule`, whose value `diff` runs `git diff` in a submodule
without these options. Clean filters, such as Git
LFS, do run: entering the panel of a repository with `c` or `Tab` is an
explicit choice of that repository, the same trust model as the safe
update, and disabling the filters would show files tracked by a filter as
changed throughout. The inspection itself still runs no filter
([ADR 0031](0031-clean-filters-of-the-repository-configuration.md)).

**Rendering.** The diff is read without color and colored by the first
character of each line. The header lines of the file, such as
`diff --git`, `index`, and `---` / `+++`, are left out, since the box
names the file, its state, and a rename, also those of a second file
diff, which Git writes for a heavily changed rename or a change of the
type; a change of the file mode stays
as `mode 100644 → 100755`, and a diff without anything else, such as a
rename alone, says that the content did not change. A hunk header is a
rule with its context, such as `── func foo ──`. Beside each line stands
its number in the new file, the number to go to in an editor; a removed
line, which the new file lacks, has none, since a second column of old
numbers would cost the narrow panel about five more cells. Added and
removed lines are green and red, on a tint of their color over the
surface across the width of the box, as delta draws them, if the theme
gives both as `#rrggbb` colors and the terminal tells the tints apart from
each other and from the surface, which in 256 colors some themes do not;
the tint then tells the lines apart, and the markers `+` and `-` are left
out.
Otherwise, as in the ANSI presets and without colors, the text alone is
colored and the markers stay, since they are the only sign. Every line passes through `domain.Printable`, so no escape
sequence of a file reaches the terminal, which the colored output of Git
or of a pager such as delta would allow. Tabs are expanded to stops of
four columns, and long lines are cut at the edge. The carriage return of
a line with Windows line ends is not shown, unless a removed and an added
line differ in it alone, which `␍` then marks. The rendered lines are kept
until the diff, the width, or the theme changes, since a long diff would
cost every frame tens of milliseconds.

The changed words of a line stand out, since a line that differs in one
word otherwise has to be compared by eye. Within a hunk, the removed lines
of a run are paired, one by one, with the added lines that follow them.
The lines of a pair are split into words, runs of blanks, and single other
characters, and the tokens outside their longest common subsequence are
marked, so that several changes in a line are marked each. A combining
mark stays with its letter. A pair that shares less than half of its
words is not marked, since the lines are unrelated and nearly all of them
would be; brackets and other punctuation do not count as words, since
unrelated lines of code share them. Neither is a line of more than 400
tokens marked, nor a pair whose differing parts, between the common start
and end, need a table of more than 20,000 cells, the product of their
tokens: related lines differ in a small part, and a diff of a thousand
rewritten rows of generated data would otherwise fill such tables before
its first frame. A line whose line end alone changed is not marked
either, and the note of a missing newline at the end of a file does not
part a pair. A marked word stands on a
stronger tint of the line color, as delta draws it, where lines are tinted
and the terminal tells the two tints apart, else in reverse video, as
diff-highlight of Git draws it; without colors nothing marks it, and `+`
and `-` carry the change alone. The marks are kept until the diff changes,
not per width.

This is where the renderer of headquarters ends. Side-by-side views and
syntax highlighting stay with the Git client and the commit viewer: the
first does not fit the panel, and the second would need a parser of every
language. A user who wants more than a plain diff is served by a program
made for it, not by a second one inside headquarters; since
[ADR 0071](0071-diff-renderer.md), such a program can draw the diffs of the
box as a filter.

**Zoom.** `i` hides the detail panel in the focus as it does in the
table: the box of the focused item, a file or a commit, takes the whole
main area. One key for one effect, the panel closes and the rest takes its
room, rather than a key of its own that would leave `i` without effect in
the focus. Since the items that `j` / `k` move between are hidden then,
`j` / `k`, `PgDn` / `PgUp`, and `g` / `G` scroll the box, and `i`, `Esc`,
or `q` returns to the panel. The other keys of the panel act as there, so
that the zoom is no dead end: after reading, `Enter` opens the Git client,
`o` a launcher, and `J` / `K` the next repository, still zoomed. The title
of the box of a file names its path, which stays visible while the box
scrolls. The panel is hidden for the zoom only, not
for the table after it: a hidden panel at the start of the focus would
hide the items to move between. The box itself does not scroll beside the
panel, since `j` / `k` move the focus there; a box too long for its place
ends with the number of the lines it leaves out and `i shows all`, a
commit box that shortens its list of files says `… and 45 more · i shows
all`, and the footer then offers `i`, so that the cut is never silent. Since
[ADR 0069](0069-layout-of-the-focused-detail-panel.md), the box scrolls
beside the panel with `PgDn` / `PgUp`, and its last line and the footer
name these keys.

## Consequences

- A triage reads the changes of a file without leaving the dashboard.
- Resting on a file starts one Git process; moving quickly through files
  starts at most one at a time.
- A diff in headquarters is plainer than in a pager such as delta, which
  stays one key away in the Git client.
- Since [ADR 0070](0070-diff-of-a-commit.md), the same renderer shows the
  diff of a focused commit, with a title per file.
