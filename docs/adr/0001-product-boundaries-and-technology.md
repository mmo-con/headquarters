# ADR 0001: Product boundaries and technology

Status: Accepted, amended by [ADR 0024](0024-configurable-git-client.md),
[ADR 0038](0038-batch-fetch-and-safe-update.md),
[ADR 0039](0039-branch-cleanup.md),
[ADR 0043](0043-inspecting-the-listed-commits.md),
[ADR 0051](0051-launchers-and-keys-in-menus.md),
[ADR 0055](0055-finishing-a-merged-checked-out-branch.md),
[ADR 0066](0066-diff-of-a-changed-file.md), and
[ADR 0070](0070-diff-of-a-commit.md)

## Context

headquarters gives users an overview of a curated collection of local Git
repositories and safe batch operations. Detailed work within a repository
already has dedicated tools, terminal Git clients such as lazygit.

## Decision

headquarters manages the repository collection; the Git client manages the
individual repository. headquarters does not implement a Git user interface,
create commits, resolve conflicts, implement Git protocols or credentials,
embed or fork a Git client, or run arbitrary commands across repositories.
Cloning and detailed single-repository work remain with other tools.
[ADR 0043](0043-inspecting-the-listed-commits.md) allows inspecting,
read-only, the commits that the detail panel lists; diffs are always shown
by an external program, except the diff of a changed file of the detail
panel ([ADR 0066](0066-diff-of-a-changed-file.md)) and, since
[ADR 0070](0070-diff-of-a-commit.md), the diff of a listed commit.
[ADR 0039](0039-branch-cleanup.md) allows deleting local branches whose
work is in the default branch, after a preview;
[ADR 0055](0055-finishing-a-merged-checked-out-branch.md) switches the
worktree of such a branch to the default branch first.
[ADR 0038](0038-batch-fetch-and-safe-update.md) fast-forwards pinned
branches that are not checked out as part of the safe update.
lazygit is the default; headquarters starts it only as an external process
in the worktree root, so another terminal Git client such as gitui or tig
can be configured in its place.
[ADR 0024](0024-configurable-git-client.md) calls this role the Git client
and configures it in `[git_client]`.

Use Go, Bubble Tea, and Lip Gloss. Use TOML for configuration, with unknown
fields rejected. Configuration syntax and precedence are specified in
[the configuration reference](../configuration.md).

## Consequences

The Go TUI ecosystem, bounded concurrency with `context`, process control,
and a single static binary fit the application. Rust was technically
excellent but more costly for this scope; Python and Node.js complicate
distribution. TOML supplies explicit types, comments, and repeated tables
without YAML's additional features.

headquarters runs no user-defined commands across repositories, such as
tests, builds, or `git pull` with a chosen strategy:

- Its operations are safe because their effect is known in advance: the
  confirmation lists what will change, eligibility is checked again under
  the store lock, and every skipped repository has a reason. headquarters
  cannot tell whether an arbitrary command only reads or also writes, so it
  could offer neither a preview nor these guarantees.
- Build and test commands execute code from the repositories, which
  contradicts the cautious treatment of repository configuration in
  [ADR 0021](0021-untrusted-repository-configuration.md).
- Interleaved output, logs, cancellation, and resource limits of many
  parallel commands would make headquarters a general task runner, a role
  that dedicated multi-repository tools already fill.

Launchers start one user-defined command in one repository after an
explicit choice, in the terminal like the Git client, or detached from
it ([ADR 0051](0051-launchers-and-keys-in-menus.md)). To run a command
across repositories, `headquarters status` selects them with a filter and
another tool runs the command on the reported paths
([ADR 0016](0016-non-interactive-status-command.md)).

Which actions within a repository were considered and left to the Git
client, why forge state is not shown, and the boundary that a future write
action must satisfy are recorded in
[ADR 0060](0060-reading-in-headquarters-acting-in-the-git-client.md).

The supported platforms and minimum Git version are defined by
[ADR 0008](0008-compatibility-performance-and-testing.md). Git integration
and process ownership are defined by
[ADR 0003](0003-git-cli-and-process-isolation.md) and
[ADR 0005](0005-terminal-handover-and-job-coordination.md).
