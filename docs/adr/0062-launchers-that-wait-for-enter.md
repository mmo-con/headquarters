# ADR 0062: Launchers that wait for Enter

Status: Accepted

## Context

[ADR 0005](0005-terminal-handover-and-job-coordination.md) runs launchers
in the terminal through Bubble Tea's `tea.ExecProcess`, and the dashboard
returns as soon as the program exits. Output of a program that only
prints, such as `gh pr checks`, disappeared before it could be read. The
recipes wrapped such commands in a shell that ended with
`printf 'Press Enter to return'; read -r _`, which hid the command, needed
a shell where launchers otherwise need none, and lost the exit status.

## Decision

This record amends ADR 0005.

A launcher with `wait = true` runs through a command of its own that
Bubble Tea starts with `tea.Exec`. It gives the program the terminal as
`tea.ExecProcess` does, then writes the result, `finished`,
`exited with status N`, or `ended:` and the signal, with
`Press Enter to return`, and reads one line before the dashboard returns.
It reads byte by byte, so that no input after the line is taken from the
dashboard, and returns at the end of input.

A program killed in raw mode leaves the terminal without line editing:
Enter sends a carriage return, and Ctrl+C and Ctrl+D are plain bytes,
while Bubble Tea ignores signals during the handover. The state of the
terminal is therefore saved before the program and restored before the
prompt, and a carriage return also ends the line.

`wait` needs the terminal and cannot be combined with `detach`
([ADR 0051](0051-launchers-and-keys-in-menus.md)). The Git client, the
commit viewer, and the interactive fetch do not wait.

## Consequences

- A launcher shows its output and its exit status without a shell.
- `wait` also waits after a program was cancelled, such as with `Esc` in
  `fzf`; the configuration reference says so.
- The error of the program is still reported in the status line after the
  return.
