# ADR 0067: Git client at the focused item

Status: Accepted, amended by [ADR 0072](0072-consistency-of-the-configuration.md)

## Context

`Enter` on a focused file or branch started the Git client the same way as
`Enter` in the table ([ADR 0065](0065-focusing-files-and-branches.md)).
After a look at a file or a branch in headquarters, the user then moved in
the Git client to the panel of that item. lazygit and tig can start at
such a panel ([#200](https://github.com/mmo-con/headquarters/issues/200)):

| Item | lazygit | tig |
|---|---|---|
| changed file | `lazygit status`, the files panel | `tig status` |
| branch | `lazygit branch` | `tig refs` |
| commit | `lazygit log` | `tig show <commit>` |

lazygit selects only the panel, not the file, the branch, or the commit.

## Decision

This record amends ADR 0024 and ADR 0065.

**`Enter` leads to where the item is worked on.** On a file, that is the
Git client, which stages, discards, and commits; on a branch, the Git
client too, which checks out, merges, and deletes. On a commit it stays
the commit viewer ([ADR 0043](0043-inspecting-the-listed-commits.md)): a
listed commit is mostly read, not changed. lazygit, the default client,
cannot select a commit, so `lazygit log` would show a list in place of the
commit; an incoming commit is not even in that list, since it lies on the
upstream. Rewriting an outgoing commit before a push remains a task for
the Git client, reached with `Esc` and `Enter`. A second key for the
commit viewer and a choice per section were considered and rejected: two
keys for one item add a key to learn, and a key that acts differently per
section is harder to predict.

**Arguments per context.** `[git_client]` gets `file_args` and
`branch_args`, which directly follow the executable of `command` when
`Enter` starts the client on a
focused file or branch: tig reads a subcommand such as `status` only as
its first argument, and `tig --all status` fails, while lazygit takes its
panel anywhere. Like the other arguments of `command`, they have no
placeholders.

**Presets.** Without a configured key, lazygit and tig, recognized by the
base name of the executable without `.exe`, start at the panel of the table
above. Other clients, and wrapper scripts with another name, get no
arguments per context: what an argument means differs between clients,
and a wrong one would make the client fail to start. A configured key
replaces the preset of its context; an empty array turns it off.

`Enter` in the table starts the client with `command` alone, as before. The
launcher menu `o` keeps having no built-in entries
([ADR 0051](0051-launchers-and-keys-in-menus.md)). When the footer of the
focused panel is too narrow, the hints of `[/]`, `J/K`, and `y` give way
first, so that the keys that start a program stay visible.

## Consequences

- From a file or a branch, the Git client opens at its panel; with
  lazygit, the item itself is not selected. The gain is one key less per
  item, not a selection.
- Users of tig who want `tig show` for a commit configure it as the commit
  viewer; the Git client and the commit viewer share no configuration.
- A client that is neither lazygit nor tig starts as before until the keys
  are configured.
