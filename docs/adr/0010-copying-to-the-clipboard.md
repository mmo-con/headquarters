# ADR 0010: Copying values to the clipboard

Status: Accepted, amended by [ADR 0051](0051-launchers-and-keys-in-menus.md) and
[ADR 0075](0075-copying-text-of-several-lines.md)

## Context

Users paste the worktree path, branch name, or remote URL of a repository
into other terminals, tickets, and scripts. The detail panel shows these
values truncated, styled, and with redacted URLs. Clipboard access differs
by platform and session; terminals can also set the clipboard through the
OSC 52 escape sequence, but [ADR 0005](0005-terminal-handover-and-job-coordination.md)
states that headquarters emits no escape sequences of its own.

## Decision

`y` on a repository row opens a copy menu with the worktree path, the
checked-out branch, the URL of the primary remote as defined in
[ADR 0002](0002-inventory-and-repository-identity.md), and its web URL,
each with a key ([ADR 0051](0051-launchers-and-keys-in-menus.md)).
The web URL is the value of the launcher placeholder `{web_url}`
(ADR 0051), so an SSH remote yields an address that a browser can open;
no SSH URL is derived from an HTTPS remote, because the SSH user and port are unknown. A value that is unknown or does not exist is unavailable with its
reason; no placeholder is ever copied. An unborn HEAD has a branch name, a
detached HEAD has none.

The copy menus of the focused items of the detail panel offer what the
launcher placeholders offer for them, so that copying a value never needs a
launcher: the web page of a commit (`{commit_url}`), and the upstream
(`{upstream}`) and the latest commit of a branch. Both menus take the value
and the reason why there is none from the same functions, so they always
agree. A value that only a launcher must refuse, because it would become
an option of the program, can be copied.

Copy only through native tools: `pbcopy` on macOS; on Linux `wl-copy` when
`WAYLAND_DISPLAY` is set, then `xclip` and `xsel` when `DISPLAY` is set.
Tools are resolved in `PATH` when copying, and a missing, failing, or
timed-out tool falls back to the next one. Without a usable tool, copying
reports an error.

Clipboard tools are not interactive and get no terminal handover. They run
from a Bubble Tea command, without a shell, in their own session, with the
value on stdin and a timeout after which the process group is killed.
`wl-copy`, `xclip`, and `xsel` leave a process behind that serves the
selection and inherits stdout and stderr, so neither may be a pipe the
caller waits for: stdout is discarded and stderr goes to a temporary file.

Following [ADR 0006](0006-domain-state-and-errors.md), user information is
removed from HTTP(S) remote URLs before copying, not replaced by a redaction
marker, so the URL stays usable. Values with control characters, including
line breaks, or invalid UTF-8 are refused, because pasting them into a shell
could run commands. Text that has several lines by its nature, such as a
commit message, may contain line ends and tabs
([ADR 0075](0075-copying-text-of-several-lines.md)).

OSC 52 was rejected for now: it would change ADR 0005, success cannot be
verified, and multiplexers need extra configuration. It is tracked as a
known limitation and implemented only on demand
([#30](https://github.com/mmo-con/headquarters/issues/30)).

## Consequences

- Copying does not work in SSH sessions or containers without a display.
- Success means the tool accepted the value; the message names the tool.
- Family rows, the operations view, and the error view have no copy action.
