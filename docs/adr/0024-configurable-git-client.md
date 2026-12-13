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
[ADR 0072](0072-consistency-of-the-configuration.md), which also removed
the option `enabled`; since
[ADR 0067](0067-git-client-at-the-focused-item.md), also arguments for the
item that `Enter` opens it for. lazygit remains the default command. The help and the footer name the configured program by the
base name of its command.

From 1.1.0 to 1.x, `[lazygit]` remained a deprecated name of the block:
it was read with a warning if `[git_client]` was absent and ignored with a
warning otherwise. The configuration file is part of the public interface,
so the name was removed in 2.0.0. Until 3.x, an error of its own asked to
rename it; since ADR 0072, `[lazygit]` is an unknown block like any other.

## Consequences

- Users who ignored the warning of 1.x have to rename the block before
  2.0.0 starts.
- The documentation describes the role of the Git client and names lazygit,
  gitui, and tig as examples. The earlier records say the Git client for
  this role; lazygit is named only where the text is about lazygit itself,
  such as the default, the manual handover test of
  [ADR 0008](0008-compatibility-performance-and-testing.md), and the panel
  style of [ADR 0036](0036-user-interface.md).
