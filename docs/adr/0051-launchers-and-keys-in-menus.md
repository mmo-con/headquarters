# ADR 0051: Launchers and keys in menus

Status: Accepted, amended by [ADR 0063](0063-launchers-for-the-hosts-of-repositories.md),
[ADR 0067](0067-git-client-at-the-focused-item.md), and
[ADR 0068](0068-launchers-for-focused-files-and-branches.md)

## Context

headquarters started external programs from menus in three ways.
Configured launchers took over the terminal
([ADR 0005](0005-terminal-handover-and-job-coordination.md)) and knew the
placeholders `{path}` and `{workspace}`. The launcher menu added a built-in
entry, *Open remote in browser*, which opened the web address of the
primary remote with `xdg-open` or `open`, detached from the terminal. On a
focused commit, `o` opened the commit page in the same way, without a menu
([ADR 0043](0043-inspecting-the-listed-commits.md)).

The two built-in actions existed only because launchers lacked the web
address and a start without the terminal. The browser entry could not be
renamed, given another browser, or left out; `o` meant a menu in the main
view and a direct action on a commit; and launchers of graphical programs,
such as `code` or `gh pr view --web`, took over the terminal for a moment
and inspected the repository again afterward for nothing.

Choosing an entry was slow: the menu opens on the first entry and wraps at
both ends, so with nine launchers an entry took up to six keys, about four
on average, and every choice needed a look at the cursor before `Enter`.
[#42](https://github.com/mmo-con/headquarters/issues/42) proposed launcher
keys in the main view and was closed: such keys collide with the built-in
keys of the main view, which use almost every letter, and with future
ones, and the help view would have to explain keys from the configuration.
The sort menu already selected an entry with a letter; the launcher and
copy menus ([ADR 0010](0010-copying-to-the-clipboard.md)) did not.

This record amends the passages of ADR 0001 and ADR 0005 on launchers and
the built-in browser entry, of ADR 0043 on `o`, of ADR 0049 on the reasons
of the launcher menu, and of ADR 0010 on the web URL. It adds to the
keycaps of [ADR 0045](0045-surfaces-and-badges.md).

## Decision

### Launchers are the only actions of the launcher menu

The launcher menu lists only configured launchers; *Open remote in
browser* and the commit page on `o` are removed. A launcher has a name, a
command, and optionally a key and `detach`.

Placeholders are replaced only when they form a complete argument:

| Placeholder | Value |
|---|---|
| `{path}` | the worktree root |
| `{workspace}` | the workspace directory of the repository |
| `{web_url}` | the HTTPS address of the primary remote ([ADR 0002](0002-inventory-and-repository-identity.md)) |
| `{commit}` | the full ID of the focused commit |
| `{commit_url}` | `{web_url}/commit/{commit}`, the path of GitHub, GitLab, and Gitea |

Since [ADR 0068](0068-launchers-for-focused-files-and-branches.md), `{file}`
is the focused changed file, and `{branch}`, `{remote}`, and `{upstream}`
are listed there.

The web address keeps an HTTPS remote without credentials and without a
`.git` suffix; for an SSH remote it uses the host and the repository path,
without the SSH user and port, assuming that the web interface uses the
same host and path. SSH host aliases are not resolved. No placeholder
holds the raw remote URL: it comes from the repository configuration,
which is untrusted ([ADR 0021](0021-untrusted-repository-configuration.md)),
and could start with `-` and be read as an option, while `{web_url}` and
`{commit_url}` always start with `https://`.

### Contexts

A launcher that uses `{commit}` or `{commit_url}` is a commit launcher;
every other launcher is a repository launcher. Since
[ADR 0068](0068-launchers-for-focused-files-and-branches.md), a launcher with
`{file}` is a file launcher, offered on a focused file. `o` opens the launcher menu
in the main view, with the repository launchers, and on a focused commit,
with the repository launchers and then the commit launchers, each in the
order of the configuration. Closing the menu on a commit returns to the
commit, as the copy menu does.

An entry whose placeholder has no value cannot run and names the reason,
dimmed, with the reasons of the copy menu: `remotes unknown`,
`no remote configured`, or `no web URL for this remote`. A launcher whose
program was not found names that reason, as before. Choosing an entry that
cannot run keeps the menu open and reports the reason.

Without a launcher for the context, `o` opens no menu, the footer does not
offer it, and pressing it reports
`no launchers for repositories; add [[launchers]] to the configuration`,
or `for commits` on a commit. An empty menu would be a dialog that only
`Esc` leaves.

### Detached launchers

A launcher with `detach = true` is not a handover. Its program is resolved
when the configuration is loaded and started without a shell, in the
worktree root, in its own session, with the environment of launchers
(ADR 0005) and without a terminal, standard input, or output; headquarters
does not wait for it. It takes no store lock and triggers no inspection
([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)), so it
also starts while an operation holds the store. The message reports the
start; a failed start is reported as an error, a failure of the program
afterward is not seen. A program that needs the terminal must not be
detached.

### Keys in menus

A key of a menu acts only inside the open menu, which shows it, so it
cannot collide with the keys of the main view, and the help view names the
keys of the menus in general, not each configured key. In a menu, an
entry's key moves the cursor to the entry and acts like `Enter`; for an
entry that cannot run or copy, the menu stays open and reports the reason.
A key without an entry does nothing. `j`, `k`, `Enter`, `Esc`, and `q`
keep working in all menus, `o` closes the launcher menu, and `y` the copy
menu.

- **Launchers**: `key` is optional, one letter `a` to `z` or digit `0` to
  `9`. A launcher without a key is chosen with the cursor.
- **Copy menus**: fixed keys. On a repository, `p` path, `b` branch, `u`
  remote URL, and `w` web URL; on a commit, `c` commit ID, `s` short ID,
  `t` subject, `r` reference, `a` author, `n` author name, and `e` author
  email. Entries that appear only once the details of a commit are read
  keep their key.
- **Sort menu**: the first letter of each order, as before.

The sort, launcher, and copy menus show an entry's key as a keycap in a
column before its title, as the footer and the help view show keys; an
entry without a key leaves the column empty, and a launcher menu in which
no launcher has a key has no such column.

### Validation

A launcher's key is a configuration error if it is not a single letter `a`
to `z` or digit `0` to `9`; if it is `j`, `k`, `o`, or `q`, which the menu
itself uses; or if another launcher has it. Keys are unique across all
launchers, because the menu on a commit lists both kinds; since
[ADR 0063](0063-launchers-for-the-hosts-of-repositories.md), launchers
for different hosts may share one. `{web_url}`,
`{commit}`, and `{commit_url}` within a longer argument are errors, as
`{path}` and `{workspace}` are. Each message names the launcher; like
other configuration errors, they prevent startup and a reload with `R`,
which keeps the previous configuration, and `headquarters --check` reports
them.

The reserved keys are fixed. Reserving another one later would reject
configurations that use it.

### Alternatives

- **Launcher keys in the main view** (#42): rejected for the reasons of
  that issue.
- **Digits by position** for entries without a key: they shift when a
  launcher is added, removed, or reordered and then start another program
  without warning, while some launchers have side effects, such as creating
  a pull request.
- **A required key**: every entry stays reachable with the cursor; a
  required key would only add a configuration error.
- **The first or the last launcher winning a duplicate key**: a silent rule
  would let a key start another program than expected.
- **Opening the menu on the launcher chosen last**: `o` and a key are as
  short as `o` and `Enter`.
- **Launchers in `headquarters init`**: it generates only the inventory
  ([ADR 0009](0009-starting-configuration-generation.md)); the example
  configuration and the documentation show the browser launchers for Linux
  and macOS.

## Consequences

- A configuration without launchers has no browser action; the example
  configuration shows one with `xdg-open` and `open`, and the browser is
  whatever the command names.
- `o` means the launcher menu everywhere; `[git_client]` and
  `[commit_viewer]` remain the single action of `Enter`, with their
  defaults. Since [ADR 0067](0067-git-client-at-the-focused-item.md),
  `v` starts the commit viewer on a focused commit, and `Enter` the Git
  client.
- Launchers of graphical programs no longer take over the terminal or
  inspect the repository when they are detached.
- `o` followed by a key starts a launcher in two keys, and `y` followed by
  a key copies a value.
- A configuration error names a launcher's key that is invalid, reserved,
  or used twice; the main view never changes its keys because of the
  configuration.
