# ADR 0084: Launchers

Status: Accepted

This record replaces, together with
[ADR 0085](0085-keys-in-menus.md), ADR 0051, ADR 0062, ADR 0063, and
ADR 0068 on launchers, whose text is in the tree of the tag `v4.2.0`.
ADR 0085 states the keys of the menus.

## Context

Launchers start programs that the user configures for a repository or an
item of the detail panel, such as an editor, a browser, or a forge CLI for
pull requests and CI, which headquarters deliberately leaves to them
([ADR 0060](0060-reading-in-headquarters-acting-in-the-git-client.md)).
Built-in entries, *Open remote in browser* and the commit page on `o`,
existed only because launchers lacked the web address and a start without
the terminal, and could not be renamed or left out. Graphical programs took over the terminal for a moment and
inspected the repository again for nothing, output of a program that only
prints disappeared at once, and a launcher for `gh` was offered also where
the repository is on GitLab.

## Decision

### Configured entries only

The launcher menu lists only configured launchers; there are no built-in
entries. A launcher has a name, a command, and optionally a key
(ADR 0085), `detach`, `wait`, and `hosts`.

### Placeholders

Placeholders are replaced only when they form a complete argument; an
argument that looks like an unknown placeholder is a configuration error.
They are listed in [the configuration reference](../configuration.md).

- `{web_url}` and `{commit_url}` give the web address of the primary
  remote and of a commit on it. An HTTP(S) remote keeps scheme and port,
  as its forge serves them; an SSH remote becomes HTTPS from its host and
  path, assuming that the web interface uses them; SSH host aliases are not
  resolved. No placeholder holds the raw remote URL: it comes from the
  repository configuration, which is untrusted
  ([ADR 0082](0082-untrusted-repository-configuration.md)), and could start
  with `-`, while these always start with `http://` or `https://`.
- `{file}` is the absolute path of a focused changed file, or of the file of
  a focused commit selected with `l` and `h`
  ([ADR 0104](0104-reading-diffs.md)), so that a file name that starts
  with `-` never becomes an option. It is always the file in the worktree,
  not the version of the commit, which would need a temporary file and
  which the commit viewer shows.
- `{branch}` and `{upstream}` are those of a focused branch, and those of
  the checked-out branch everywhere else; both follow the focus together,
  so that `git log {upstream}..{branch}` never mixes two branches.
- A value with control characters or a leading `-` is never passed.

### Contexts

A launcher with `{commit}` or `{commit_url}` is a commit launcher, one with
`{file}` a file launcher, and every other one a repository launcher. `o`
offers the repository launchers, then on a focused commit the commit
launchers, and on a focused file, or a commit with a selected file, the
file launchers, each in the order of the configuration. `{file}` together
with `{commit}` would never be offered and is an error. Closing the menu
returns to the item.

An entry whose placeholder has no value names the reason, dimmed, with
the reasons of the copy menu ([ADR 0078](0078-copying-to-the-clipboard.md)),
as does a launcher whose program was not found; choosing it keeps the menu
open. A file deleted in the worktree, told by the status letters, gives a
reason; a deletion staged alone says nothing about the worktree, so the
launcher runs, since unknown is not deleted. The file of a commit gives a
reason only if the worktree is known to lack it: one look at the file
system, not in every frame, and no Git process. Without a launcher for
the context, `o` opens no menu and says where to add one: an empty menu
would be a dialog that only `Esc` leaves.

### Hosts

A launcher with `hosts` is offered only for a repository whose primary
remote has its web address on one of them, compared without regard to
case; a repository without such an address gets none. One key can thus
start the pull request launcher of GitHub or the merge request launcher
of GitLab, whichever fits. The host comes from the primary remote, so a
mirror on an unlisted host and a fork on another forge are matched by
their own remote. An empty host or list is a configuration error.

### Starting

A launcher runs in the terminal as a handover
([ADR 0005](0005-terminal-handover-and-job-coordination.md)). With
`detach = true` it is no handover: its program, resolved when the
configuration is loaded, starts without a shell, in the worktree root, in
its own session, and without a terminal, standard input, or output;
headquarters does not wait for it, takes no store lock, and inspects
nothing afterward ([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)).
A failed start is reported; a failure afterward is not seen.

With `wait = true`, the dashboard returns only after the program's result,
`finished`, its exit status, or its signal, and a press of `Enter`, so that
output such as that of `gh pr checks` can be read without a shell. The
line is read byte by byte, so no input after it is taken from the
dashboard, and the state of the terminal is restored before the prompt,
since a program killed in raw mode leaves it without line editing. `wait`
needs the terminal and cannot be combined with `detach`; the Git client,
the commit viewer, and the interactive fetch do not wait.

## Consequences

- A configuration without launchers has no browser action; the example
  configuration shows browser launchers for Linux and macOS.
- Graphical programs, detached, neither take over the terminal nor cause
  an inspection; a program that needs the terminal must not be detached.
- A launcher with `{branch}` acts on another branch in the panel than in
  the table, so its name should not say "current branch".
- `wait` also waits after a program was cancelled, such as `fzf` with
  `Esc`.
- The status letters of a changed file can be outdated until the next
  inspection; a program started on a file deleted since reports it.
