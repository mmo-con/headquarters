# ADR 0106: Diff renderer

Status: Accepted

This record replaces, together with
[ADR 0102](0102-commit-lists-of-the-selection.md) and the records it
names, ADR 0037, ADR 0043, ADR 0066, ADR 0070, ADR 0071, and ADR 0073,
whose text is in the tree of the tag `v4.2.0`. It states how a program
configured by the user draws the diffs.

## Context

headquarters draws diffs itself and plainly
([ADR 0105](0105-drawing-diffs.md)). A user who has a program such as
[delta](https://github.com/dandavison/delta) configured for Git saw its
diffs everywhere but in the box. A spike showed that its output fits:
delta, run on the diff that headquarters has read, with only its color
sequences let through, looked like a part of the panel at every width,
without a noticeable delay.

## Decision

**A renderer may draw the diffs.** `[diff_renderer].command` names a
program that reads a diff on standard input and writes it as colored text,
such as `delta --paging=never` or `bat -l diff`. headquarters still reads
and cuts the diff and shows the result in the box, which scrolls and zooms
as before; the renderer replaces only the drawing of the sections, line
numbers, tints, and word marks, while the header of a file, and the header,
message, and files of a commit stay. Without the option, headquarters
draws, which stays the default, since no renderer is installed everywhere.

**One renderer for the box and for Enter.** The default commit viewer
([ADR 0103](0103-inspecting-commits.md)) passes the commit through the same
renderer, since a renderer only writes text and a pager only scrolls it:
`git show --no-color … → renderer → $PAGER or less`. Before, the look had to
be configured again as a `[commit_viewer]` that repeated the options
keeping programs of the repository from running and the pager open, which
an example of the documentation got wrong: delta, started in the
repository, ran its `delta.pager`. `[commit_viewer]` stays for starting
another program, such as `tig`; the renderer then draws only the box. It
takes precedence over `GIT_PAGER`, which would otherwise replace it without
a word.

**Interface.** The command is an argument array without a shell; Git runs
its pager with a shell, so for Enter every argument is quoted. The renderer
gets the diff as Git writes it without color. `{width}` is the width of the
box, or of the terminal for Enter, and `{background}` is `dark` or `light`
as headquarters determined it at startup
([ADR 0095](0095-principles-of-the-user-interface.md)); both may be part of
an argument, such as `--width={width}`, since headquarters sets their
values, unlike values from a repository. Other braces pass unchanged,
since renderers have formats of their own, such as `{nm}` of delta.
`file_args` follow for the diff of one file, whose box names the file, such
as `--file-style=omit`, and `fullscreen_args` for Enter, such as
`--side-by-side`, as `[git_client]` has arguments per context
([ADR 0083](0083-git-client.md)). Renderers that expect Git's colored diff,
such as diff-so-fancy, interactive pagers, and programs that compare two
files, such as difftastic, are other kinds of programs.

**Only colors pass.** Of the output for the box, headquarters keeps the
text and the color sequences (SGR); every other escape sequence is dropped
with its content, and the text passes through `domain.Printable`, so no
escape sequence of a file reaches the terminal whatever the renderer
writes. Default colors become those of the panel, "erase to the end of the
line" becomes blanks, tabs are expanded, and a line is cut at the width.

**Trust.** The command comes from the user's configuration, like a
launcher. It starts in the root directory, not in the repository, whose
configuration delta would read and which is not trusted
([ADR 0082](0082-untrusted-repository-configuration.md)), nor in the
temporary directory, where other users could put a repository. For Enter,
variables that name the repository, such as the `GIT_DIR` that Git sets for
its pager in a linked worktree, are unset as well.

**Running.** The renderer runs as a job in the detail pool with the timeout
of an inspection, once the diff of the focused item is read, and again for
another width or diff; a request for another one cancels it. It runs in a
session of its own, away from the terminal of the TUI, and a timeout or a
cancellation kills its process group, so that the children of a wrapper
script end with it. Its output is kept up to 8 MiB, for the diff shown
last. Until the first output, the box
shows `loading diff…`; while it runs for another width, the old output
stays.

**Falling back.** If the program cannot be started, fails, does not finish
in time, or writes nothing, headquarters draws the diff itself below a line
with the reason, and `--check` names a program that cannot be started.
Without colors the renderer is not run, since only its text would pass. A
binary file, unread changes, and a cut diff are named by the box as before.
For Enter, a renderer that cannot be started, or a terminal without colors,
leaves `git show` with its pager, and the message of a failing renderer goes
to the pager with its exit status, which would stay empty otherwise.

## Consequences

- A user of delta reads the same diffs in the box, after Enter, and in the
  terminal, configured in one place.
- After Enter, the renderer draws for the width the terminal had at the
  start; a resize does not draw the commit again.
- A renderer adds one process per diff and width, and every step to another
  file of a commit runs it once; headquarters starts none without it.
- Its diffs follow its own configuration, not the theme; `{background}`
  lets it follow at least the variant.
