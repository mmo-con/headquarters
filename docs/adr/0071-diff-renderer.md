# ADR 0071: Diff renderer

Status: Accepted

## Context

headquarters draws the diffs of files and commits itself
([ADR 0066](0066-diff-of-a-changed-file.md),
[ADR 0070](0070-diff-of-a-commit.md)): numbered lines, tints, and the
changed words of a line. ADR 0066 says where that renderer ends: syntax
highlighting and side-by-side views would rebuild a program such as
[delta](https://github.com/dandavison/delta) inside headquarters. A user
who has such a program configured for Git sees its diffs everywhere but
in the box.

ADR 0070 rejected embedding an interactive viewer and left open a filter,
a program that reads a diff and writes it colored. A spike showed that
its output fits the box: delta, run on the diff
that headquarters has read, with nothing but its color sequences let
through, looked and felt like a part of the panel at every width, without
a noticeable delay.

## Decision

This record amends ADR 0043, ADR 0066, and ADR 0070.

**A diff renderer may draw the diffs.** `[diff_renderer].command` names a program
that reads a diff on its standard input and writes it as colored text to
its standard output, such as `delta --paging=never` or `bat -l diff`.
headquarters still reads the diff, cuts it, and shows the result in the
box, which scrolls and zooms as before; the renderer replaces the drawing
alone. Without the option, headquarters draws, and that stays the default:
no renderer is installed everywhere.

**One renderer for the box and for Enter.** The default commit viewer of
[ADR 0043](0043-inspecting-the-listed-commits.md) passes the commit
through the same renderer. A renderer only writes text and a pager only
scrolls it, so in the whole terminal, where headquarters does not scroll,
the two run one after the other:

```text
git show --no-color … → renderer → $PAGER or less
```

Before, the look of a commit had to be configured a second time as a
`[commit_viewer]` of its own, which had to repeat the options that keep
programs of the repository configuration from running, and the arguments
that keep the pager open. An example of the documentation got this wrong:
delta, started in the repository, ran the `delta.pager` of its
configuration. `[commit_viewer]` stays for what it alone can do, starting
another program, such as `tig`, and then the renderer draws only the box.
Since the renderer is configured for headquarters, it takes precedence
over `GIT_PAGER`, which would otherwise replace it without a word;
without a renderer, `GIT_PAGER` applies as before.

**Interface.** The command is an argument array, and no shell interprets
its arguments. Git runs its pager with a shell, so for Enter headquarters
quotes every argument.
The renderer gets the diff as Git writes it without color. `{width}` is
replaced by the content width of the box in cells, or the width of the
terminal for Enter, and `{background}` by
`dark` or `light`, the background of the terminal as headquarters
determined it at startup ([ADR 0036](0036-user-interface.md)). Both may
be part of an argument, such as `--width={width}`: the rule that a
placeholder is a complete argument keeps a value from a repository from
being read as an option, and these two values are set by headquarters.
Other braces are passed on as they are: renderers have formats of their
own, such as `{nm}` of delta, so a check for misspelled placeholders
would reject valid arguments. `file_args` follow the arguments for
the diff of one file: the box of a file names the file, so the header
that a renderer draws for it is a repetition there, such as
`--file-style=omit` for delta, while the diff of a commit needs these
headers between its files. `fullscreen_args` follow them for Enter, for
what needs the width of the terminal, such as `--side-by-side`. `[git_client]` has arguments per context for
the same reason ([ADR 0067](0067-git-client-at-the-focused-item.md)).
Renderers that expect the colored diff of Git as their input, such as
diff-so-fancy, are not served; interactive pagers and programs that
compare two files, such as difftastic, are another kind of program.

**Only colors pass.** Of the output for the box, headquarters keeps the text and the
color sequences (SGR). Every other escape sequence is dropped with its
content, and the text passes through `domain.Printable`, so the guarantee
of ADR 0066 holds whatever the renderer writes: no escape sequence of a
file reaches the terminal. A reset stands alone and the default colors
become those of the panel, so that the surface shows behind the text;
"erase to the end of the line" becomes blanks; tabs are expanded; a line
is cut at the width. For Enter, the output goes to the pager, as that of
`git show` does without a renderer.

**Trust.** The command comes from the configuration of the user, like a
launcher. The renderer starts in the root directory, not in the
repository, with the environment of the other child processes: delta
reads the Git configuration of the repository it starts in, and that
configuration is not trusted
([ADR 0082](0082-untrusted-repository-configuration.md)). The temporary
directory would not do either: other users can write to it and could put
a repository there. For Enter, the variables that name the repository,
such as `GIT_DIR`, which Git sets for its pager in a linked worktree, are
unset as well. It reads
content that is not trusted, as it does as the pager of Git.

**Running.** The renderer runs as a job in the detail pool, with the
timeout of an inspection, once the diff of the focused item is read, and
again for another width or diff; a request for another item or width
cancels the running one. It is no Git process. Its output is kept up to
8 MiB, for the diff shown last. Until the first output is there, the box
shows `loading diff…`; while the renderer runs for another width, as after
the zoom or a resize, the output of the old width stays.

**Falling back.** If the program cannot be started, exits with an error,
does not finish in time, or writes nothing, headquarters draws the diff
itself, below a line with the reason; `--check` names a program that
cannot be started. Without colors the renderer is not run, since nothing
of its output but text would pass. The states without lines to draw, such
as a binary file or unread changes, are named by the box as before, and
so is a diff that was cut. For Enter, a renderer that cannot be started, or
a terminal without colors, leaves `git show` with its pager as without a
renderer. The message of a renderer that fails goes to the pager, with its
exit status, since the pager would stay empty otherwise; the box names the
failure too.

**What the renderer replaces.** The sections per file, the line numbers,
the tints, and the marks of changed words are those of the renderer of
headquarters; with a renderer, the renderer draws their equivalents. The
header of the box of a file, and the header, message, and list of files
of a commit, stay.

## Consequences

- A user of delta reads the same diffs in the box, after Enter, and in the
  terminal, configured in one place.
- After Enter, the renderer draws for the width that the terminal had at
  the start; a resize does not draw the commit again.
- A renderer adds one process per diff and width; headquarters starts none
  without the option.
- The look of its diffs follows the configuration of the renderer,
  not the theme of headquarters; `{background}` lets it follow at least
  the variant.
- Two ways to draw a diff exist. The renderer of headquarters stays plain
  on purpose (ADR 0066); what a user wants beyond it belongs to the
  renderer.
