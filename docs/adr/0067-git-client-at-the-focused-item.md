# ADR 0067: Git client at the focused item

Status: Accepted

## Context

`Enter` started the Git client the same way for every item of the focused
detail panel ([ADR 0065](0065-focusing-files-and-branches.md)), and on a
commit it started the commit viewer instead
([ADR 0043](0043-inspecting-the-listed-commits.md)). After a look at a
file, a commit, or a branch in headquarters, the user then moved in the
Git client to the panel of that item. lazygit and tig can start at such a
panel ([#200](https://github.com/mmo-con/headquarters/issues/200)):

| Item | lazygit | tig |
|---|---|---|
| changed file | `lazygit status`, the files panel | `tig status` |
| commit | `lazygit log` | `tig show <commit>` |
| branch | `lazygit branch` | `tig refs` |

lazygit selects only the panel, not the file or the commit; tig shows the
commit itself.

## Decision

This record amends ADR 0024, ADR 0043, ADR 0051, and ADR 0065.

**Arguments per context.** `[git_client]` gets `files_args`,
`commit_args`, and `branch_args`, which precede `args` when `Enter` starts
the client on a focused file, commit, or branch: tig reads a subcommand
such as `status` only as its first argument, and `tig --all status` fails,
while lazygit takes its panel anywhere. An argument that is
exactly `{commit}` is replaced by the full commit ID, as in
`[commit_viewer]`; in `files_args` and `branch_args`, `{commit}` is a
configuration error, since there is no commit to put in its place. The ID
consists of hexadecimal digits, so it cannot be read as an option.

**Presets.** Without a configured key, lazygit and tig, recognized by the
base name of `command` without `.exe`, start at the panel of the table
above. Other clients, and wrapper scripts with another name, get no
arguments per context: what an argument means differs between clients,
and a wrong one would make the client fail to start. A configured key
replaces the preset of its context; an empty array turns it off.

**Keys.** `Enter` on any focused item starts the Git client with the
arguments of its context; `Enter` in the table starts it with `args`
alone, as before. On a focused commit, `v` starts the commit viewer;
on another item, the status line says that `v` shows a focused commit.
The launcher menu `o` keeps having no built-in entries
([ADR 0051](0051-launchers-and-keys-in-menus.md)).

The footer of the focused panel names the Git client for `Enter` and, on
a commit, the commit viewer for `v`. When it is too narrow, the hints of
`[/]`, `J/K`, and `y` give way first, so that the keys that start a
program stay visible.

## Consequences

- From a commit, `Enter` now leads to the Git client. Users who want the
  commit viewer press `v`; this is a change of a key binding.
- The Git client and the commit viewer share no configuration: tig in both
  roles is configured twice.
- With lazygit, the item itself is not selected; only the panel is. The
  gain is one key less per item, not a selection.
- A client that is neither lazygit nor tig starts as before until the keys
  are configured.
