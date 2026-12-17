# ADR 0072: Consistency of the configuration

Status: Accepted

## Context

The configuration grew block by block, and each block followed the idea of
its time. `[git_client]` had a `command` string and `args`, while every
later `command` was an argument array. The same context was `files_args` in
one block and `file_args` in the next. `remote` was a URL in
`[[repositories]]` but a name in the placeholder `{remote}`, and
`remote_name`, documented as the choice of the primary remote, had no effect
without `remote`. `detail_commits` stood beside `incoming_commits` and
`outgoing_commits` for the list that the panel calls *Recent*. The theme
keys `title` and `inactive_border` named what they had colored before
[ADR 0096](0096-surfaces-badges-and-progress.md) and
[ADR 0054](0054-theme-colors-and-presets.md). An empty `include` meant
everything, and a misspelled placeholder reached the program as text.

## Decision

This record amends ADR 0002, ADR 0083, ADR 0102, ADR 0096, ADR 0054,
ADR 0080 and ADR 0098.

### Rules

A new option follows these rules, and the existing ones were changed to
follow them:

- **`command` is an argument array** whose first element is the executable.
  An option that names only a program has another name, such as
  `[git].executable`. Arguments for a context are `<context>_args`, with the
  context in the singular, such as `file_args`.
- **One concept, one name.** The configuration uses the word that the
  interface, the placeholders, and the status report use.
- **A missing key means the default, an empty array means none.** Where none
  makes no sense, as for `command`, `include`, and `hosts`, the empty array
  is an error. An empty string does not stand for the default either: for
  an option with fixed values or a format, such as `icons`, `untracked`, a
  color, a duration, or a launcher `key`, it cannot work and is an error,
  since taking it for the default would hide a value that went missing,
  such as an unset variable of a template.
- **What cannot work is an error**, not a silent no-op: an unknown key, an
  unknown placeholder, a commit viewer without `{commit}`. Only what depends
  on the machine, such as a program that is not installed, is a warning,
  and `--check` prints all of them.
- **No option that only repeats another state.** A block for an optional
  program is left out to turn it off.

### Changes

- `[git_client].command` is an array; `args` is gone. The arguments of the
  context stay directly after the executable, because tig reads a subcommand
  only there, while those of `[diff_renderer]` come last, where they can
  override an option.
- `[git_client].enabled` is removed. With `false`, `Enter` reported an error
  instead of starting the client, as it does where no client is installed,
  while the footer still offered it and `--check` warned. The Git client is
  where work on a repository is done
  ([ADR 0060](0060-reading-in-headquarters-acting-in-the-git-client.md)), so
  an installed one needs no switch.
- `primary_remote` names the primary remote of a repository, and
  `expected_url` the URL that it must have, or that `origin` must have
  without `primary_remote`. Either works without the other. A
  `primary_remote` that does not exist is a mismatch like a wrong URL,
  because the primary remote then falls back to `origin`, on which the
  branch cleanup and `{web_url}` work. In the status report, the `url` of
  `expected_remote` is `null` if no URL is expected. This changes the
  meaning of a field, so `schema` is 2, as
  [ADR 0079](0079-status-command.md) requires.
- `recent_commits` replaces `detail_commits` and has the range of the other
  two lists, 0 to 50; `0` leaves the list out.
- The theme keys `family`, `rule`, and `focus` replace `title`,
  `inactive_border`, and `active_border`. `title` colored family names and
  the merge badge but no title, `inactive_border` the rules, and
  `active_border` also the title of the focused panel.
- The preset `headquarters` has no second name `default`, which as a color
  means the color of the terminal.

### No format version

The field `version` is removed. It was 1 in every release although 2.0.0 and
3.0.0 changed the format, because a new number would have made every file
invalid, also those that the change did not touch. Unknown keys are rejected
by name, which tells more precisely what to change. So that this holds, a
key whose meaning changes gets a new name; a key is never reused for
something else.

Removed names are not kept, neither as aliases nor as errors of their own;
the changelog of a major release lists the replacements. The special error
for `[lazygit]` is removed for the same reason.

### Considered and kept

- `[branches].ignore` beside `[[discovery]].exclude`: an ignored branch is
  only not reported, and the branch cleanup still considers it, while an
  excluded directory is not read at all.
- `wait` and `detach` as two booleans: the only invalid combination is
  rejected.
- Ages such as `"30d"` only for `max_age`: no timeout is counted in days.
- An empty string in free text, such as `name`, `family`, or
  `primary_remote`, means not set, as it does in the inventory.
- Placeholders within an argument only in `[diff_renderer]`, and no check for
  unknown ones there ([ADR 0106](0106-diff-renderer.md)).

## Consequences

- Existing configurations have to be adapted once, at the next major
  release; the error at startup names a value of the wrong type, and then
  every unknown key.
- Reviews of new options have rules to check against.
- `headquarters init` writes only `[[discovery]]` and `[[repositories]]`
  entries.
