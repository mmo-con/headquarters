# ADR 0024: Configurable Git client

Status: Accepted

## Context

[ADR 0001](0001-product-boundaries-and-technology.md) leaves detailed work
within a repository to lazygit and already allows another terminal Git
client in its place. gitui and tig work without changes, because
headquarters only starts the client as a foreground child in the worktree
root ([ADR 0005](0005-terminal-handover-and-job-coordination.md)). The
configuration block `[lazygit]`, the help, and the footer still named
lazygit, which suggested that the other clients were a workaround.
Existing configuration files contain `[lazygit]`, and unknown fields are
rejected, so a plain rename would make them invalid.

## Decision

The role is called the Git client. `[git_client]` configures it with the
same fields as before: `command`, `args`, and `enabled`. lazygit remains the
default command. The help and the footer name the configured program by the
base name of its command.

`[lazygit]` stays a deprecated name of the block until a later
configuration version removes it:

- If only `[lazygit]` is present, it is used, and a warning asks to rename
  it.
- If both are present, `[git_client]` applies in full and a warning says
  that `[lazygit]` is ignored. The fields of the two blocks are not merged,
  so that the effective configuration can be read from one block.
- Errors in the block name the block as written.

The configuration version stays 1, because the change only adds a name.

## Consequences

- Existing configuration files keep working; their users see the warning at
  startup and in `headquarters status` until they rename the block.
- Both blocks have to be kept in the loader and the configuration reference
  until the version changes.
- The documentation describes the role of the Git client and names lazygit,
  gitui, and tig as examples. Where earlier records say lazygit for the
  program that `Enter` starts, they mean the configured Git client; the
  manual handover test of
  [ADR 0008](0008-compatibility-performance-and-testing.md) still uses
  lazygit as the default. "lazygit-style panels" in
  [ADR 0007](0007-user-interface-principles.md) describes the appearance and
  is not affected.
