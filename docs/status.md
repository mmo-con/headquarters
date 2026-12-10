# Status command

`headquarters status` inspects the repositories and prints their status
without starting the user interface. It never changes a repository and
accesses the network only with `--fetch`
([ADR 0016](adr/0016-non-interactive-status-command.md)).

The command is the machine interface of headquarters. Scripts, status bars,
and AI agents read its versioned JSON report, so headquarters needs no
plugins, hooks, or MCP server; the [recipes](#recipes) show complete
examples.

```sh
headquarters status [--config FILE] [--format json|ndjson]
                    [--filter EXPR] [--fetch] [--fail-on STATES] [PATH]
```

```sh
headquarters status                                           # one JSON document
headquarters status --filter "is:dirty family:work"           # dashboard filter syntax
headquarters status --format ndjson                           # one repository per line
headquarters status --fail-on dirty,ahead,unpublished,unknown # exit 3 if any repository matches
headquarters status --fetch --fail-on behind                  # fetch the matching repositories first
```

## Options

- `--filter` accepts the text filter of the dashboard
  ([filter syntax](keybindings.md#filter-syntax)) except `is:marked`.
- `--fetch` works like `F` in the dashboard: it fetches the repositories that
  match the filter, with the configured fetch parallelism and timeout, then
  inspects them again and applies the filter to the new state; `is:error`
  then also matches a failed fetch.
- `--fail-on` takes the states of the filter language without `is:`, such as
  `dirty`, `behind`, `ahead`, `diverged`, `unpublished`, `stashed`, `stale`,
  `noremote`, or `error`, plus `unknown`, which matches every repository with
  `known: false`, such as an unavailable entry or a failed inspection;
  `error` also matches a failed fetch. Add `unknown` to checks such as
  `--fail-on dirty`, so that a repository whose state cannot be read does not
  pass unnoticed. `headquarters status -h` lists all states.
- A path argument replaces the configured repositories as in the dashboard.

The report follows the configured sort order.

## Exit status

| Exit status | Meaning |
|---|---|
| 0 | report written, no `--fail-on` state found |
| 1 | runtime error, such as an unusable Git executable or an interrupt |
| 2 | usage error, invalid filter, or invalid configuration |
| 3 | report written, and a repository matches a `--fail-on` state |

## Report

Only the report is written to standard output; warnings go to standard
error. The document has a `schema` version, which increases only when a
field is renamed, removed, or changes its meaning:

```json
{
  "schema": 1,
  "generated_at": "2026-11-23T17:00:00Z",
  "summary": { "total": 42,
               "states": { "dirty": 5, "behind": 3, "unknown": 1, "…": 0 },
               "health": { "error": 0, "critical": 1, "dirty": 5, "…": 0 } },
  "repositories": [
    {
      "name": "headquarters",
      "path": "/home/me/src/headquarters",
      "store": "/home/me/src/headquarters/.git",
      "linked": false,
      "family": "mmo-con",
      "availability": "available",
      "known": true,
      "health": "dirty",
      "states": ["dirty", "behind", "branches", "stashed"],
      "head": {
        "state": "attached",
        "branch": "main",
        "commit": { "hash": "3077302d4c1e…", "short_hash": "3077302",
                    "author": "Jane Doe",
                    "subject": "docs: streamline README",
                    "time": "2026-11-22T20:41:00Z" },
        "upstream": { "name": "origin/main", "gone": false, "ahead": 0, "behind": 3 }
      },
      "worktree": { "operation": "none", "staged": 0, "modified": 2,
                    "submodule_commits": 0, "deleted": 0, "renamed": 0,
                    "conflicts": 0, "untracked": 1, "untracked_mode": "normal" },
      "stashes": 1,
      "branches": [
        { "name": "release", "state": "behind", "pinned": true,
          "upstream": { "name": "origin/release", "gone": false, "ahead": 0, "behind": 2 },
          "commit": { "hash": "5c1a0e2b7d3f…", "short_hash": "5c1a0e2",
                      "author": "Jane Doe", "subject": "Prepare 2.1",
                      "time": "2026-11-20T09:30:00Z" } }
      ],
      "remote": { "name": "origin", "url": "git@github.com:mmo-con/headquarters.git" },
      "remotes": [ { "name": "origin", "url": "git@github.com:mmo-con/headquarters.git" } ],
      "expected_remote": null,
      "last_fetch": "2026-11-23T08:12:00Z",
      "fetch_result": null,
      "error": null
    }
  ]
}
```

The complete report of a dirty repository with other branches, a detached
one whose fetch failed, and a missing one is
[`internal/app/testdata/status.golden.json`](../internal/app/testdata/status.golden.json);
a test keeps it identical to the output.

With `--format ndjson`, each line is one entry of `repositories` with its
own `schema` field; there is no `generated_at` and no `summary`.

- `summary` counts the reported repositories in `total`, per `--fail-on`
  state in `states`, and per `health` level in `health`. `states` and
  `health` list every state and level, including those with a count of 0.
- `states` lists the `--fail-on` states that the repository is in, in the
  order of `headquarters status -h`, for example to see why its `health` is
  `attention`. It contains `unknown` exactly when `known` is `false`.
  `states`, `health`, `--filter`, and `--fail-on` evaluate the age of the
  last fetch at the same moment, so they agree on `stale`.
- `health` is the level of the dashboard's health column: `error`,
  `critical`, `dirty`, `behind`, `ahead`, `attention`, `ok`, or `unknown`.
- `store` is the common Git directory, which the worktrees of a repository
  share, and `linked` is `true` for a linked worktree; both are `null` for
  an unavailable entry. Stash entries and refs belong to the store, so
  group by `store` to count `stashes` once per repository, and leave out
  `linked` entries when cloning.
- `family` is `null` for repositories without a family, which the dashboard
  shows as Ungrouped and `--filter family:ungrouped` selects.
- `availability` is `available`, `missing`, `not_a_repository`,
  `not_worktree_root`, `bare`, `untrusted_owner`, or `validation_failed`.
- `head` describes the checked-out branch: `state` is `attached`,
  `detached`, or `unborn`; `branch` is `null` when HEAD is detached, and
  `commit` is `null` when it is unborn. `commit.short_hash` is the
  abbreviation that Git prints for the commit, a unique prefix whose length
  depends on the size of the repository and `core.abbrev`; it is not the
  first seven characters of `hash`.
- `upstream`, in `head` and in each entry of `branches`, has the same
  fields: `name` is `null` when no upstream is configured, `gone` reports an
  upstream that no longer exists, and `ahead` and `behind` are `null` unless
  the upstream exists.
- `worktree` counts the changed entries of the worktree; its `operation` is
  `none` or the operation in progress: `merging`, `rebasing`,
  `cherry_picking`, `reverting`, or `bisecting`. `untracked_mode` is
  `normal` when untracked files are counted in `untracked`, and `no` when
  `untracked = "no"` in the configuration leaves them unchecked.
  `submodule_commits` counts
  the `modified` entries that are submodules whose only change is that they
  are at another commit than HEAD records, which `git submodule update`
  resolves. `stashes` is the number of stash entries,
  which all worktrees of a repository share.
- Times are RFC 3339 timestamps in UTC with whole seconds.
- Values are stable identifiers, not display text. Values taken from the
  filter language, such as the `--fail-on` states, are spelled as there;
  all others use snake_case.
- Every field is always present; none is left out. `0`, `false`, `""`,
  and `[]` are known values, and `null` means that there is no value. Each
  `null` is explained ([ADR 0056](adr/0056-fields-and-null-values-of-the-status-report.md)):
  either `known` is `false`, because a part of the state could not be
  determined, or another field of the entry says why the value does not
  apply. An unknown repository is never reported as clean or up to date.

  | `null` | explained by |
  |---|---|
  | `family` | the repository has no family; the dashboard shows it as Ungrouped |
  | `head.branch`, `head.commit` | `head.state` `detached` or `unborn` |
  | `name` of an upstream | no upstream is configured; for a branch, its `state` `noupstream` |
  | `ahead`, `behind` of an upstream | its `name` `null` (no upstream) or `gone` |
  | `upstream`, `commit` of an entry of `branches` | its `state` `missing` |
  | `store`, `linked`, and the inspected state | `availability` other than `available` |
  | `worktree.untracked` | `worktree.untracked_mode` `no` |
  | `branches` | `known` `false`, or `[branches].enabled = false` in the configuration |
  | `remote` | `remotes` `[]` |
  | `expected_remote` | no `remote` configured for the entry |
  | `fetch_result` | no `--fetch`, or the repository was not fetched |
  | `fetch_result.error` | `fetch_result.status` other than `failed` |
  | `error` | no error |

  Any other `null`, such as `worktree`, `stashes`, `head`, or
  `head.upstream`, comes with `known: false`. With `known: true`,
  `last_fetch` `null` means that the repository was never fetched; a fetch
  time that cannot be read fails the inspection.
- `branches` lists the other local branches that need attention, as in the
  detail panel: pinned branches first, then the others by latest commit.
  `state` is `missing`, `noupstream`, `gone`, `diverged`, `ahead`, or
  `behind`; `commit` is its latest commit, with the fields of `head.commit`.
  `upstream` and `commit` are `null` for a missing pinned branch. `branches` is `null` when the branch state is unknown or
  `[branches].enabled = false`, and `[]` when no branch needs attention. Count them so that `null` stays distinguishable from zero, for
  example with
  `jq '.repositories[] | .branches | if . == null then "?" else length end'`;
  `--fail-on branches` checks for them directly.
- `last_fetch` is the time of the latest fetch of the repository, by any
  tool. `fetch_result` is `null` without `--fetch`, otherwise the `status`
  (`succeeded`, `failed`, `skipped`, or `cancelled`) and `error` of the fetch
  of this run.
- `error` collects configuration and inspection errors. A failed fetch is
  reported only in `fetch_result`, but it also sets `health` to `error` and
  adds `error` to `states`.
- `remotes` lists every remote with its `name` and `url`, in the order of
  the Git configuration, and is `[]` without a remote. `remote` is the
  primary one among them, as for the web address and the branch cleanup:
  the configured `remote_name`, else `origin`, else the alphabetically
  first; it is `null` without a remote.
- `expected_remote` is the remote that the `remote` and `remote_name` of a
  `[[repositories]]` entry assert, with `name` `origin` if no
  `remote_name` is given; `null` if the entry asserts none. A `missing`
  entry reports it too, and `mismatch` means that the remote of that name
  has another URL or does not exist.
- Text from repositories is stripped of control characters. URLs in fields,
  such as `remote.url`, lose the user information of HTTP(S) URLs and the
  password of other URLs, so that they stay usable; SSH user names such as
  `git@` stay. URLs within text, such as `error`, are redacted with `***@`.

## Recipes

These examples run in a POSIX shell such as `sh`, `bash`, or `zsh`; most
need [`jq`](https://jqlang.org/). They select repositories by `states` and
`health` rather than by display text, so they keep working when the
dashboard changes.

### Check for work left behind

Before shutting down or switching machines, stop if any repository has
uncommitted or unpushed work, stash entries, or a state that cannot be
read, and list those repositories:

```sh
#!/bin/sh
report=$(headquarters status --fail-on dirty,ahead,unpublished,stashed,unknown)
case $? in
0) echo "Nothing left behind." ;;
3)
    echo "Work left behind:" >&2
    printf '%s\n' "$report" | jq -r '.repositories[]
        | select(any(.states[]; IN("dirty", "ahead", "unpublished", "stashed", "unknown")))
        | "  \(.path): \(.states | join(" "))"' >&2
    exit 1 ;;
*) exit 2 ;;
esac
```

Exit status 3 means that the report was written and a repository matches;
any other status than 0 or 3 is an error of the check itself.

### List the paths of repositories in some states

`--filter` combines its tokens with AND. To select repositories in any of
several states, filter the report with `jq`, for example to feed the dirty
or diverged repositories to another tool:

```sh
headquarters status | jq -r '.repositories[] | select(.states | index("dirty") or index("diverged")) | .path'
```

### Process repositories one by one

`--format ndjson` writes one repository per line, so a shell loop can
process each one as it is read:

```sh
headquarters status --format ndjson --filter is:behind |
while IFS= read -r repo; do
    dir=$(printf '%s\n' "$repo" | jq -r .path)
    behind=$(printf '%s\n' "$repo" | jq -r .head.upstream.behind)
    echo "$dir: $behind incoming"
done
```

The variable is called `dir` rather than `path`, which in zsh is tied to
`PATH`.

### Show a counter in a status bar

Print a compact line from the summary, such as `●2 ↓1 ↑3 ✘0` for dirty,
behind, ahead, and critical or failed repositories:

```sh
headquarters status | jq -r '.summary.health | "●\(.dirty) ↓\(.behind) ↑\(.ahead) ✘\(.critical + .error)"'
```

Use it as the command of a custom module in waybar or i3status, or as
`#(…)` in the tmux status line. Every call inspects all repositories, so
an interval of a minute or more is enough; without `--fetch` the call
never accesses the network.

### Check periodically

A cron entry that checks every hour without network access and appends a
line to a log when work is left behind:

```text
0 * * * * headquarters status --fail-on dirty,ahead,unpublished >/dev/null || date >> "$HOME/headquarters-check.log"
```

With `--fetch`, the check also fetches the matching repositories first,
for example once a day as a systemd user service started by a timer:

```ini
# ~/.config/systemd/user/headquarters-check.service
[Service]
Type=oneshot
ExecStart=/bin/sh -c 'headquarters status --fetch --fail-on behind,diverged >/dev/null'

# ~/.config/systemd/user/headquarters-check.timer
[Timer]
OnCalendar=daily
Persistent=true

[Install]
WantedBy=timers.target
```

`systemctl --user enable --now headquarters-check.timer` starts the timer;
`systemctl --user status headquarters-check.service` shows the result of
the last run. A scheduled fetch has no terminal, so remotes that need a
passphrase fail with `fetch_result.status` `failed`, unless a credential
helper or an SSH agent is available to the job. cron and systemd run with a
minimal `PATH`; give the full path of `headquarters` if it is not found.

### Fetch on a schedule

The dashboard fetches only on a key. To keep `behind` and the fetch age
fresh without pressing `F`, a systemd user timer can run `--fetch`, for
example for the family `work` every 15 minutes:

```ini
# ~/.config/systemd/user/headquarters-fetch-work.service
[Unit]
Description=headquarters: fetch the repositories of the family work

[Service]
Type=oneshot
ExecStart=%h/.local/bin/headquarters status --fetch --filter family:work --fail-on error --format ndjson
# Only if the user manager does not know the socket of the SSH agent:
# Environment=SSH_AUTH_SOCK=%t/ssh-agent.socket
```

```ini
# ~/.config/systemd/user/headquarters-fetch-work.timer
[Unit]
Description=Fetch the repositories of the family work every 15 minutes

[Timer]
OnCalendar=*:0/15
Persistent=true

[Install]
WantedBy=timers.target
```

```sh
systemctl --user daemon-reload
systemctl --user enable --now headquarters-fetch-work.timer
systemctl --user list-timers                                  # next run
systemctl --user status headquarters-fetch-work               # result of the last run
journalctl --user -u headquarters-fetch-work --since today | grep '"failed"'  # failed fetches
```

- The report goes to the journal, one repository per line. With
  `--fail-on error`, a run fails, with exit status 3, if any repository
  matches `error`: a failed fetch, an entry that cannot be read, or a
  failed inspection. A failed run shows in
  `systemctl --user --failed`.
- Without `--filter`, the timer fetches every configured repository with
  the configured `fetch_parallelism` and `fetch_timeout`. systemd does not
  start a run while the previous one still runs, so a slow run delays the
  next one instead of overlapping it.
- `Persistent=true` catches up on a run missed while the computer was off
  or suspended. It works only with `OnCalendar=`, not with
  `OnUnitActiveSec=`.
- The job has no terminal. Remotes that need a passphrase fail, unless an
  SSH agent or a credential helper is available to the user manager. If
  the agent is started in the graphical session,
  `systemctl --user import-environment SSH_AUTH_SOCK` in the session
  startup makes it known to the user manager.
- systemd runs with a minimal `PATH`. `%h/.local/bin` is where the
  installer and `make install` put `headquarters`; give the full path if
  it is elsewhere.
- `family:` cannot match a family name that contains a space.
- An open dashboard shows the fetched state after `r` (visible
  repositories) or `R`. An `F`, `u`, or `U` in the dashboard that runs at
  the same time on the same repository can fail on a locked ref; `x` in
  the operations view retries it.

### Summarize the health per family

Print one line per family, such as `backend: ahead 1, dirty 1, ok 3`:

```sh
headquarters status | jq -r '.repositories | group_by(.family) | .[]
    | "\(.[0].family // "Ungrouped"): " + (group_by(.health) | map("\(.[0].health) \(length)") | join(", "))'
```

### Run a command in the matching repositories

headquarters runs no commands across repositories
([ADR 0001](adr/0001-product-boundaries-and-technology.md)). Select the
repositories with a filter and let another tool run the command, for
example the tests of the clean repositories of a family, four at a time:

```sh
headquarters status --filter "family:backend is:clean" |
    jq -j '.repositories[] | .path + "\u0000"' |
    xargs -0 -n1 -P4 sh -c 'cd "$1" && go test ./...' _
```

The paths are separated by NUL characters, so that spaces or quotes in a
path cannot split it. `xargs -P` interleaves the output of commands that run
in parallel; leave out `-P4` to run them one after another.
