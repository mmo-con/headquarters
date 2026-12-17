# Status command

`headquarters status` inspects the repositories and prints their status
without starting the user interface. It never changes the branches, the
worktree, or the configuration of a repository; only `--fetch` accesses the
network and updates remote-tracking refs
([ADR 0079](adr/0079-status-command.md)).

The command is the machine interface of headquarters. Scripts, status bars,
and AI agents read its versioned JSON report, so headquarters needs no
plugins, hooks, or MCP server; the [recipes](#recipes) show complete
examples.

```sh
headquarters status [--config FILE] [--format json|ndjson]
                    [--filter EXPR] [--fetch] [--fail-on STATES] [PATH]
```

```sh
headquarters status                                     # one JSON document
headquarters status --filter "is:dirty family:work"     # dashboard filter syntax
headquarters status --format ndjson                     # one repository per line
headquarters status --fail-on dirty,unpublished,unknown # exit 3 and name the repositories that match
headquarters status --fetch --fail-on behind            # fetch the matching repositories first
```

## Options

- `--filter` accepts the text filter of the dashboard
  ([filter syntax](keybindings.md#filter-syntax)) except `is:marked`. A
  `family:` token that no repository belongs to is an invalid filter, so
  that a mistyped or renamed family does not pass as an empty report. A
  family name that contains a space cannot be written as a token and is
  therefore rejected as well. Only the repositories that pass the name,
  `family:`, and `path:` tokens are inspected, with the other worktrees of
  their stores; a check of one family therefore does not pay for the whole
  collection.
- `--fetch` works like `F` in the dashboard: it fetches the repositories that
  match the filter, with the configured fetch parallelism and timeout, then
  inspects them again and applies the filter to the new state; `is:error`
  then also matches a failed fetch. Since the filter chooses what is
  fetched, `--filter is:error` fetches only repositories that are errors
  already; find failed fetches with `--fail-on error` instead.
- `--fail-on` takes the states of the filter language without `is:`, such as
  `dirty`, `behind`, `ahead`, `diverged`, `unpublished`, `stashed`, `stale`,
  `noremote`, `conflict`, `operation`, `detached`, `error`, or `unknown`.
  `unknown` matches every repository with `known: false`, such as an
  unavailable entry or a failed inspection; `error` also matches a failed
  fetch. Add `unknown` to checks such as `--fail-on dirty`, so that a
  repository whose state cannot be read does not pass unnoticed.
  `headquarters status -h` lists all states. Each matching repository is
  named on standard error; see [Exit status](#exit-status). An empty value,
  as `--fail-on "$STATES"` gives with `STATES` unset, is a usage error
  rather than a check of nothing.
- A path argument replaces the configured repositories as in the dashboard.
  Options must come before it. An empty path, and an empty value of
  `--config`, are usage errors rather than the current directory or the
  default configuration file.

The report follows the configured sort order.

## Exit status

| Exit status | Meaning |
|---|---|
| 0 | report written, no `--fail-on` state found |
| 1 | runtime error, such as an unusable Git executable or an interrupt |
| 2 | usage error, invalid filter, invalid configuration, or no configuration file: one named with `--config` or `HEADQUARTERS_CONFIG` that does not exist, or none at the default location without a path |
| 3 | report written, and a repository matches a `--fail-on` state |

With exit status 3, standard error names each matching repository on a line
of its own, in the order of the report: its path, those of the `--fail-on`
states that it is in, and for `error`, `unknown`, and `unavailable` the
reason, if there is one:

```text
headquarters: /home/me/src/web: dirty, ahead
headquarters: /home/me/src/old: error, unknown: configured repository is missing
headquarters: /home/me/src/api: error: fetch failed: fatal: …
```

The lines are for people and logs, and their wording can change; scripts
read `states`, `error`, and `fetch_result` of the report. Without a match,
nothing is added to standard error.

## Report

Only the report is written to standard output; warnings and the
repositories that match `--fail-on` go to standard error. The document has
a `schema` version, which increases only when a field is renamed, removed,
or changes its meaning:

```json
{
  "schema": 3,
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
  `validation_failed` means that the entry may be a repository but could
  not be checked: Git crashed or timed out, or the directory or its `.git`
  entry could not be read, such as without permission; `error` names the
  cause.
- `head` describes the checked-out branch: `state` is `attached`,
  `detached`, or `unborn`; `branch` is `null` when HEAD is detached, and
  `commit` is `null` when it is unborn. `commit.short_hash` is the
  abbreviation that Git prints for the commit, a unique prefix whose length
  depends on the size of the repository and `core.abbrev`; it is not the
  first seven characters of `hash`.
- `upstream`, in `head` and in each entry of `branches`, has the same
  fields: `name` is `null` when no upstream is configured, `gone` reports an
  upstream that no longer exists, and `ahead` and `behind` are `null` unless
  the upstream exists. For a branch without commits, `head.state`
  `unborn`, `gone`, `ahead`, and `behind` are `null`: Git compares such a
  branch with nothing, so whether its upstream exists is not known, and
  it is neither `noupstream` nor `gone`.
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
  `null` is explained ([ADR 0080](adr/0080-status-report.md)):
  either `known` is `false`, because a part of the state could not be
  determined, or another field of the entry says why the value does not
  apply. An unknown repository is never reported as clean or up to date.

  | `null` | explained by |
  |---|---|
  | `family` | the repository has no family; the dashboard shows it as Ungrouped |
  | `head.branch`, `head.commit` | `head.state` `detached` or `unborn` |
  | `name` of an upstream | no upstream is configured; for a branch, its `state` `noupstream` |
  | `gone` of an upstream | `head.state` `unborn` |
  | `ahead`, `behind` of an upstream | its `name` `null` (no upstream), `gone`, or `head.state` `unborn` |
  | `upstream`, `commit` of an entry of `branches` | its `state` `missing` |
  | `store`, `linked`, and the inspected state | `availability` other than `available` |
  | `worktree.untracked` | `worktree.untracked_mode` `no` |
  | `branches` | `known` `false`, or `[branches].enabled = false` in the configuration |
  | `remote` | `remotes` `[]` |
  | `expected_remote` | neither `primary_remote` nor `expected_url` configured for the entry |
  | `url` of `expected_remote` | no `expected_url` configured for the entry |
  | `fetch_result` | no `--fetch`, or the repository was not fetched |
  | `fetch_result.error` | `fetch_result.status` other than `failed` |
  | `error` | no error |

  Any other `null`, such as `worktree`, `stashes`, `head`, or
  `head.upstream`, comes with `known: false`. With `known: true`,
  `last_fetch` `null` means that the repository was never fetched; a fetch
  time that cannot be read fails the inspection, and leaves the other
  worktrees of the store with `known: false`.
- `branches` lists the other local branches that need attention, as in the
  detail panel: pinned branches first, then the others by latest commit.
  `state` is `missing`, `noupstream`, `gone`, `diverged`, `ahead`, or
  `behind`; `commit` is its latest commit, with the fields of `head.commit`.
  `branches` is `[]` when no branch needs attention; count them so that
  `null` stays distinguishable from zero, for example with
  `jq '.repositories[] | .branches | if . == null then "?" else length end'`;
  `--fail-on branches` checks for them directly.
- `last_fetch` is the time of the latest fetch of the repository, by any
  tool, also of a failed one, since Git rewrites `FETCH_HEAD` then too. The state
  `stale` tells such a fetch, if it brought nothing from any remote. `fetch_result` is `null` without `--fetch`, otherwise the `status`
  (`succeeded`, `failed`, `skipped`, or `cancelled`) and `error` of the fetch
  of this run.
- `error` collects configuration and inspection errors. A failed fetch is
  reported only in `fetch_result`, but it also sets `health` to `error` and
  adds `error` to `states`.
- `remotes` lists every remote with its `name` and `url`, in the order of
  the Git configuration, and is `[]` without a remote. `remote` is the
  primary one among them, as for the web address and the branch cleanup:
  the configured `primary_remote`, else `origin`, else the alphabetically
  first; it is `null` without a remote.
- `expected_remote` is the remote that the `primary_remote` and
  `expected_url` of a `[[repositories]]` entry assert, with `name` `origin`
  if no `primary_remote` is given and `url` `null` if no `expected_url` is
  given; `null` if the entry asserts none. A `missing` entry reports it too,
  and `mismatch` means that the remote of that name has another URL or does
  not exist.
- In text from repositories, control characters are replaced by `�`, and
  tabs and line breaks by spaces. URLs in fields,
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
uncommitted work, a branch with commits that were never pushed, commits on
a detached HEAD, stash entries, an unfinished operation such as a merge or
bisect, or a state that cannot be read, and list those repositories:

```sh
#!/bin/sh
headquarters status --fail-on dirty,unpublished,detached,stashed,operation,unknown >/dev/null
case $? in
0) echo "Nothing left behind." ;;
3)
    echo "Work left behind in the repositories above." >&2
    exit 1 ;;
*) exit 2 ;;
esac
```

`--fail-on` lists the repositories on standard error. Exit status 3 means
that the report was written and a repository matches; any other status than
0 or 3 is an error of the check itself.

`unpublished` covers every local branch, the checked-out one included:
one without upstream, with a gone upstream, or with commits ahead of it,
and a pinned branch that is missing.
Repositories without a remote are not reported for a branch without
upstream, since they have nowhere to publish to. `detached` adds commits on
a detached HEAD; it does not look at the commits, so it also matches a
detached HEAD with nothing new, such as a checked-out tag.

### Restore the collection on a new machine

headquarters does not clone repositories
([ADR 0001](adr/0001-product-boundaries-and-technology.md)), but its report
records where each repository lives and where it comes from. Two small
scripts restore the collection from it: one records the repositories in a
file before the machine is set up again, the other clones them afterward.
Keep the file with your dotfiles, next to the configuration of
headquarters, whose discovery roots and families apply to the clones.

Save the scripts in a directory on your `PATH`, such as `~/.local/bin`, and
make them executable. `headquarters-record` writes one line per repository
with its path, the name of its remote, and the URL, separated by tabs.
Paths below the home directory start with `~/`, so that a new user name or
home directory does not matter:

```sh
#!/bin/sh
# Record every repository with the URL of its remote, to clone it again on
# a new machine. Paths below the home directory are written as ~/.
file=${1:?usage: headquarters-record FILE}
home=$(cd ~ && pwd -P)
report=$(headquarters status --format ndjson) || exit 1
printf '%s\n' "$report" | jq -r --arg home "$home/" '
    select(.linked != true)
    | (.remote // .expected_remote) as $r
    | select($r.url != null)
    | [if .path | startswith($home) then "~/" + .path[($home | length):] else .path end,
       $r.name, $r.url]
    | @tsv' > "$file" || exit 1
printf '%s\n' "$report" | jq -r '
    select(.linked == true or (.remote == null and .expected_remote.url == null))
    | "not recorded (\(if .linked == true then "linked worktree"
        elif .availability != "available" then .availability
        elif .known == false then "state unknown"
        else "no remote" end)): \(.path)"' >&2
```

`headquarters-restore` clones every recorded repository whose path does not
exist, six at a time:

```sh
#!/bin/sh
# Clone every recorded repository whose path does not exist, six at a time.
file=${1:?usage: headquarters-restore FILE}
tr '\t\n' '\0\0' < "$file" | xargs -0 -r -n 3 -P 6 sh -c '
    case $1 in "~/"*) dir=$HOME/${1#"~/"} ;; *) dir=$1 ;; esac
    if [ -e "$dir" ]; then echo "exists: $dir"; exit 0; fi
    mkdir -p "$(dirname "$dir")" &&
        git clone -q --origin "$2" -- "$3" "$dir" &&
        echo "cloned: $dir" || { echo "failed: $dir" >&2; exit 1; }
' sh
```

Before the machine is set up again, run
[the check for work left behind](#check-for-work-left-behind), then record
the collection and commit the file with your dotfiles:

```sh
headquarters-record ~/dotfiles/headquarters/repositories.tsv
```

On the new machine, after the dotfiles and the configuration are back:

```sh
headquarters-restore ~/dotfiles/headquarters/repositories.tsv
```

- A repository is recorded with its primary remote, or, if its path is
  missing, with the `expected_url` of its `[[repositories]]` entry, so
  that an entry that is already missing is not dropped from the file.
- `headquarters-record` lists what it leaves out on standard error: linked
  worktrees, which belong to a repository and are created again with
  `git worktree add`, repositories without a remote, and entries whose
  state or remote is unknown.
- A clone checks out the default branch. Local branches, stash entries,
  uncommitted work, remotes other than the primary one, and submodules are
  not restored; run `git submodule update --init` in repositories with
  submodules.
- An existing path is never changed, and `git clone` removes the directory
  of a clone that fails, so running `headquarters-restore` again clones only
  what is still missing. It exits with a non-zero status if a clone failed.
- Six clones run at the same time, so prompts for a passphrase or password
  would mix. Use an SSH agent or a credential helper, or change `-P 6` to
  `-P 1` so that one clone at a time can ask.
- `headquarters-record` needs `jq`, and `headquarters-restore` an `xargs`
  with `-0`, `-r`, and `-P`, such as the ones of GNU and of macOS. Paths that contain a tab or a line break are
  not supported.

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

A cron entry that checks every hour without network access and, when work
is left behind, appends the repositories and the time to a log:

```text
0 * * * * headquarters status --fail-on dirty,unpublished,detached,stashed,operation,unknown >/dev/null 2>>"$HOME/headquarters-check.log" || date >> "$HOME/headquarters-check.log"
```

Without `2>>`, cron mails the lines on standard error instead, if mail is
set up.

With `--fetch`, the check also fetches the matching repositories first,
for example once a day as a systemd user service started by a timer:

```ini
# ~/.config/systemd/user/headquarters-check.service
[Service]
Type=oneshot
ExecStart=/bin/sh -c 'headquarters status --fetch --fail-on behind,diverged'
StandardOutput=null
StandardError=journal

# ~/.config/systemd/user/headquarters-check.timer
[Timer]
OnCalendar=daily
Persistent=true

[Install]
WantedBy=timers.target
```

`systemctl --user enable --now headquarters-check.timer` starts the timer;
`systemctl --user status headquarters-check.service` shows the result of
the last run with the repositories that matched. A scheduled fetch has no
terminal, so remotes that need a passphrase fail with
`fetch_result.status` `failed`, unless a credential helper or an SSH agent
is available to the job (see below). cron and systemd run with a minimal
`PATH`; give the full path of `headquarters` if it is not found.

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
ExecStart=%h/.local/bin/headquarters status --fetch --filter family:work --fail-on error
StandardOutput=null
StandardError=journal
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
journalctl --user -u headquarters-fetch-work --since today    # failures with their reason
```

- With `--fail-on error`, a run fails, with exit status 3, if any
  repository matches `error`: a failed fetch, an entry that cannot be read,
  or a failed inspection. A failed run shows in `systemctl --user --failed`.
- `StandardOutput=null` discards the report, so that the journal has only
  the repositories that failed, each on a line with the reason, besides
  warnings and the messages of systemd. `StandardError=journal` is needed
  with it, because standard error otherwise follows standard output.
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
- An open dashboard shows the fetched state after `r` or `R`. An `F`, `u`, or `U` in the dashboard that runs at
  the same time on the same repository can fail on a locked ref; `x` in
  the operations view retries it.

### Speed up fetches

A fetch of a remote over SSH spends most of its time setting up the
connection, often more than a second, and little on the transfer when
there is not much new. Inspecting the repositories, the report format, and
`[git].fetch_prune` hardly count, so leave them as they are. Two settings
shorten `--fetch` and `F` in the dashboard alike:

- `[git].fetch_parallelism` runs more fetches at once; with 15 repositories,
  the default of 4 takes four rounds, 8 takes two. Some servers limit
  concurrent connections, and the value also limits `u` and `U`.
- SSH can reuse a connection instead of setting up a new one for each
  fetch:

  ```text
  # ~/.ssh/config
  Host github.com
      ControlMaster auto
      ControlPath ~/.ssh/cm-%C
      ControlPersist 10m
  ```

  The first fetch to a host opens a connection that later fetches to the
  same host share; fetches that start before it is up open their own. In
  the dashboard, the connection stays open between two `F` for
  `ControlPersist`. A systemd service as in
  [Fetch on a schedule](#fetch-on-a-schedule) stops it at the end of each
  run, so there it saves time only within a run with more repositories
  than `fetch_parallelism`.

To compare the settings on your own repositories, keep a copy of the
configuration with the changed value:

```sh
hyperfine -r 5 \
  'headquarters status --fetch --filter family:work --format json' \
  'headquarters status --config ~/fast.toml --fetch --filter family:work --format json'
```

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

### List your own recent commits

What you committed in the last week in all repositories, the latest day
first:

```sh
headquarters status |
    jq -j '[.repositories[] | select(.availability == "available")] |
        sort_by(.linked) | unique_by(.store)[] | .path + "\u0000"' |
    xargs -0 -n1 sh -c 'cd "$1" && email=$(git config user.email) &&
        git log --branches --no-merges --since="1 week ago" --author="<$email>" \
            --date=short --format="%cd  ${1##*/}  %h  %s"' _ |
    sort -r
```

- The commits are those on local branches by the `user.email` that applies
  in each repository, so different addresses for work and private
  repositories are respected. A repository without one is left out.
- Worktrees of one repository share their branches, so `unique_by(.store)`
  asks only one of them, the main worktree if it is listed.
- The date is the commit time, which a rebase or an amend renews.

### Search the files of the matching repositories

Which repositories of a family contain a text, for example the name of a
library, with the repository in front of each match:

```sh
headquarters status --filter "family:backend" |
    jq -j '.repositories[] | select(.availability == "available") | .path + "\u0000"' |
    xargs -0 -n1 sh -c 'cd "$2" && git grep -n -I -F -e "$1" |
        repo=${2##*/} awk "{ print ENVIRON[\"repo\"] \"/\" \$0 }"' _ "log4j"
```

`git grep` searches the tracked files as they are in the worktree, without
binary files. `-F` takes the text literally; leave it out to search for a
regular expression.
