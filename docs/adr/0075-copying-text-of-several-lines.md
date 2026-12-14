# ADR 0075: Copying text of several lines

Status: Accepted

## Context

The copy menu of a commit did not offer its message or its diff, because
[ADR 0010](0010-copying-to-the-clipboard.md) refuses line breaks: pasted
into a shell, they could run commands. That rule fits a path, a branch, or
a URL, where nobody expects a line break. A commit message and a diff have
them by their nature, and they are pasted into tickets, chats, and pull
requests. Selecting them in the terminal is no substitute: the box wraps
the lines of a message and cuts those of a diff. The clipboard tools take
such text on stdin like any other.

## Decision

This record amends ADR 0010,
[ADR 0043](0043-inspecting-the-listed-commits.md), and
[ADR 0050](0050-structure-of-the-detail-panel.md).

**Message and body.** Once the details of a commit are read, `y` offers the
whole message (`m`) and its body (`b`): what follows the first paragraph,
which Git takes as the subject, and the blank lines after it. A commit
without a body names that as the reason. No Git process is added.

**Diff.** On a commit and on a changed file, `y` offers the diff that the
box shows (`d`), once it is read: that of the whole commit, or that of its
selected file ([ADR 0073](0073-file-of-a-commit.md)). It is the text as Git
wrote it, not the output of a diff renderer
([ADR 0071](0071-diff-renderer.md)), and ends with a line end, which
`git apply` needs. A diff that was cut at the limits of
[ADR 0066](0066-diff-of-a-changed-file.md) is unavailable: nothing in the
pasted text would say that the rest is missing. Reading it again without
the limits was left out, since a diff of that size is rarely pasted. A
binary file alone is unavailable too; among other files it stays the line
that Git writes for it.

**Line ends and tabs are allowed for these entries alone.** Every other
value is checked as before. LF, CRLF, and tabs pass; all other control
characters, a lone carriage return, and invalid UTF-8 are refused. An
escape sequence in the text could end the bracketed paste of a shell, which
otherwise keeps pasted lines from running.

**The text is not shown.** The menu and the status line name the number of
lines, such as `12 lines`; a text of one line is shown like any other
value.

## Consequences

- Text pasted into a shell without bracketed paste runs its lines.
  The entry names what it copies, and the user chooses it; this is
  accepted.
- A message or diff with an escape sequence cannot be copied; the menu
  names the reason.
- A copied diff with a binary file can be read, but not applied as a whole.
