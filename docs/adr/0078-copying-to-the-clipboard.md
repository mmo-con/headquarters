# ADR 0078: Copying to the clipboard

Status: Accepted

This record replaces ADR 0010 (copying values to the clipboard) and ADR 0075
(copying text of several lines), whose text is in the tree of the tag
`v4.2.0`. It states both decisions as they hold today.

## Context

Users paste the worktree path, branch name, or remote URL of a repository,
and the message or the diff of a commit, into other terminals, tickets,
chats, and pull requests. The detail panel shows these values truncated,
styled, and with redacted URLs; selecting them in the terminal is no
substitute, since the box wraps a message and cuts a diff. Clipboard access
differs by platform and session. Terminals can also set the clipboard
through the OSC 52 escape sequence, but
[ADR 0005](0005-terminal-handover-and-job-coordination.md) states that
headquarters emits no escape sequences of its own.

## Decision

### What can be copied

`y` opens a copy menu of the selected repository, or of the focused item of
the detail panel; each entry has a fixed key
([ADR 0051](0051-launchers-and-keys-in-menus.md)).

- A repository offers its worktree path, the checked-out branch, the URL of
  the primary remote
  ([ADR 0002](0002-inventory-and-repository-identity.md)), and its web URL.
- A changed file offers its path, relative and absolute, and its diff.
- A branch offers its name, its upstream, and the ID of its latest commit.
- A commit offers its IDs, its subject, its web page, and, once its details
  are read, a reference as `git log --format=reference` writes it, its
  message, its body, its author, and its diff; with a file selected
  ([ADR 0073](0073-file-of-a-commit.md)), that file's paths and diff.

The copy menus offer what the launcher placeholders offer for the same
item, so that copying a value never needs a launcher. Both take the value,
and the reason why there is none, from the same functions, so they always
agree. The web URL is the value of `{web_url}`, so that an SSH remote yields
an address a browser can open; no SSH URL is derived from an HTTPS remote,
because the SSH user and port are unknown. A value that only a launcher has
to refuse, because it would become an option of the program, can be copied.

A value that is unknown or does not exist stays in the menu, unavailable,
with its reason; no placeholder is ever copied. An unborn HEAD has a branch
name, a detached HEAD has none.

### Values and text of several lines

User information is removed from HTTP(S) remote URLs before copying, not
replaced by a redaction marker as in
[ADR 0006](0006-domain-state-and-errors.md), so that the URL stays usable.
A value with control characters, including line breaks, or invalid UTF-8 is
refused, because pasting it into a shell could run commands.

A message, a body, and a diff have line breaks by their nature. For these
entries alone, LF, CRLF, and tabs pass; every other control character, a
lone carriage return, and invalid UTF-8 are refused, since an escape
sequence could end the bracketed paste that keeps a shell from running
pasted lines. The menu and the message name the number of lines, such as
`12 lines`, instead of the text.

The body is what follows the first paragraph, which Git takes as the
subject, and the blank lines after it; a commit without one names that as
the reason. The diff is the one the box shows, as Git wrote it, not the
output of a diff renderer ([ADR 0071](0071-diff-renderer.md)), ending with
the line end that `git apply` needs. A diff cut at the limits of
[ADR 0066](0066-diff-of-a-changed-file.md) is unavailable, since nothing in
the pasted text would say that the rest is missing; reading it again
without the limits was left out, because a diff of that size is rarely
pasted. A binary file alone is unavailable; among other files it stays the
line that Git writes for it. No entry adds a Git process.

### Clipboard tools

Copying uses native tools only: `pbcopy` on macOS; on Linux `wl-copy` when
`WAYLAND_DISPLAY` is set, then `xclip` and `xsel` when `DISPLAY` is set.
They are resolved in `PATH` when copying, and a missing, failing, or
timed-out tool falls back to the next one; without a usable tool, copying
reports an error.

The tools are not interactive and get no terminal handover. They run from a
Bubble Tea command, without a shell, in their own session, with the value
on stdin and a timeout after which the process group is killed. `wl-copy`,
`xclip`, and `xsel` leave a process behind that serves the selection and
inherits stdout and stderr, so neither may be a pipe the caller waits for:
stdout is discarded and stderr goes to a temporary file.

OSC 52 was rejected for now: it would change ADR 0005, success cannot be
verified, and multiplexers need extra configuration. It is a known
limitation, implemented only on demand
([#30](https://github.com/mmo-con/headquarters/issues/30)).

## Consequences

- Copying does not work in SSH sessions or containers without a display.
- Success means that the tool accepted the value; the message names the
  tool.
- Text of several lines pasted into a shell without bracketed paste runs
  its lines. The entry names what it copies and the user chooses it; this
  is accepted.
- A message or diff with an escape sequence cannot be copied, and a copied
  diff with a binary file can be read but not applied as a whole.
- Family rows, the operations view, and the error view have no copy menu.
