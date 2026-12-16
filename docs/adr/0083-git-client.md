# ADR 0083: Git client

Status: Accepted

This record replaces ADR 0024 (configurable Git client) and ADR 0067 (Git
client at the focused item), whose text is in the tree of the tag
`v4.2.0`.

## Context

[ADR 0001](0001-product-boundaries-and-technology.md) leaves the work
within a repository to a terminal Git client, one `Enter` away
([ADR 0060](0060-reading-in-headquarters-acting-in-the-git-client.md)).
lazygit, gitui, and tig work without changes, because headquarters starts
the client as a foreground child in the worktree root
([ADR 0005](0005-terminal-handover-and-job-coordination.md)). After a look
at a changed file or a branch in the detail panel, the user moved in the
client to the panel of that item, which lazygit and tig can open directly
([#200](https://github.com/mmo-con/headquarters/issues/200)); lazygit
selects only the panel, not the item.

## Decision

**A role, not a program.** The role is called the Git client, and
`[git_client]` configures it with `command`, an argument array
([ADR 0072](0072-consistency-of-the-configuration.md)); lazygit is the
default. The help and the footer name the configured program by the base
name of its command, so that another client is no workaround. The former
name of the block, `[lazygit]`, is an unknown block like any other.

**`Enter` leads to where the item is worked on.** In the table and on a
focused file or branch, that is the Git client, which stages, discards,
commits, checks out, merges, and deletes. On a focused commit it is the
commit viewer ([ADR 0103](0103-inspecting-commits.md)): a listed
commit is mostly read, not changed. lazygit cannot select a commit, so
`lazygit log` would show a list in place of the commit, and an incoming
commit is not even in that list, since it lies on the upstream. Rewriting
an outgoing commit remains a task for the client, reached with `Esc` and
`Enter`. A second key for the commit viewer and a choice per section were
rejected: two keys for one item add a key to learn, and a key that acts
differently per section is harder to predict.

**Arguments per context.** `file_args` and `branch_args` directly follow
the executable of `command` when `Enter` starts the client on a focused
file or branch: tig reads a subcommand such as `status` only as its first
argument, while lazygit takes its panel anywhere. Like the other arguments
of `command`, they have no placeholders; an argument that looks like one is
an error, as for launchers, since the client would get it as text. Without
a configured key, lazygit and tig, recognized by the base name of the
executable without `.exe`,
start at their panel of the item, and other clients, also wrapper scripts
with another name, get no arguments: what an argument means differs
between clients, and a wrong one would keep the client from starting. A
configured key replaces the preset of its context; an empty array turns it
off. `Enter` in the table starts the client with `command` alone.

## Consequences

- From a file or a branch, the Git client opens at its panel; the gain is
  one key per item, not a selection, since lazygit does not select the
  item.
- Users of tig who want `tig show` for a commit configure it as the commit
  viewer; the Git client and the commit viewer share no configuration.
- A client that is neither lazygit nor tig starts as in the table until
  the keys are configured.
- The documentation describes the role and names lazygit, gitui, and tig as
  examples; lazygit is named only where the text is about lazygit itself,
  such as the default and the manual handover test of
  [ADR 0008](0008-compatibility-performance-and-testing.md).
