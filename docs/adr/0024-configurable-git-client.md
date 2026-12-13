# ADR 0024: Configurable Git client

Status: Accepted, amended by [ADR 0067](0067-git-client-at-the-focused-item.md)
and [ADR 0072](0072-consistency-of-the-configuration.md)

## Context

[ADR 0001](0001-product-boundaries-and-technology.md) leaves detailed work
within a repository to lazygit and already allows another terminal Git
client in its place. gitui and tig work without changes, because
headquarters only starts the client as a foreground child in the worktree
root ([ADR 0005](0005-terminal-handover-and-job-coordination.md)). The
configuration block `[lazygit]`, the help, and the footer still named
lazygit, which suggested that the other clients were a workaround.
Existing configuration files contained `[lazygit]`, and unknown fields are
rejected, so a plain rename would have made them invalid.

## Decision

The role is called the Git client. `[git_client]` configures it with
`command`, an argument array since
[ADR 0072](0072-consistency-of-the-configuration.md), and `enabled`; since
[ADR 0067](0067-git-client-at-the-focused-item.md), also arguments for the
item that `Enter` opens it for. lazygit remains the default command. The help and the footer name the configured program by the
base name of its command.

From 1.1.0 to 1.x, `[lazygit]` remained a deprecated name of the block:
it was read with a warning if `[git_client]` was absent and ignored with a
warning otherwise. The configuration file is part of the public interface,
so the name was removed in 2.0.0. A configuration that still contains
`[lazygit]`, alone or next to `[git_client]`, fails to load with an error
that asks to rename it to `[git_client]`, rather than with the generic error
for unknown fields, which would not name the replacement.

The configuration version stays 1. A new version would have made every
existing file invalid, although only files that still contain `[lazygit]`
are affected and the format is otherwise unchanged.

## Consequences

- Users who ignored the warning of 1.x have to rename the block before
  2.0.0 starts; the error says how. The loader keeps the name `[lazygit]`
  only to report this error.
- The documentation describes the role of the Git client and names lazygit,
  gitui, and tig as examples. The earlier records say the Git client for
  this role; lazygit is named only where the text is about lazygit itself,
  such as the default, the manual handover test of
  [ADR 0008](0008-compatibility-performance-and-testing.md), and the panel
  style of [ADR 0036](0036-user-interface.md).
