# ADR 0081: Git processes

Status: Accepted

This record replaces, together with
[ADR 0082](0082-untrusted-repository-configuration.md), ADR 0003 (Git CLI
and process isolation), ADR 0021 (untrusted repository configuration),
ADR 0031 (clean filters of the repository configuration), and ADR 0032
(finishing started local changes), whose text is in the tree of the tag
`v4.2.0`. This record states how headquarters runs Git, ADR 0082 what it
keeps the configuration of a repository from running.

## Context

Git, the Git client, and the dashboard must agree on the state of a
repository. Background processes must not interfere with the terminal or be
redirected to another repository by inherited environment variables. And a
cancelled batch must not leave a repository half changed: `git merge
--ff-only` that received SIGTERM while writing files left them written with
HEAD and the index at the old commit, and a process that succeeded right
before the cancellation was reported as cancelled.

## Decision

### The Git CLI

headquarters uses only the installed official Git CLI, through the typed
client in `internal/git`; not `go-git` or another implementation. This
keeps the user's configuration, credential helpers, SSH agent and
`~/.ssh/config`, worktrees, sparse checkouts, and every Git feature, without
two implementations that can disagree. The client owns arguments, working
directory, environment, isolation, timeouts, cancellation, output capture,
and parsing into domain models; it implements no transport,
authentication, merge, or credential handling. No shell is involved, so
paths and URLs are data, and headquarters changes no Git configuration,
`safe.directory` included.

It parses machine-readable output only: porcelain v2, NUL delimiters, and
explicit formats, never localized or human-oriented output, colors, column
spacing, or stderr; the one exception is the message of a missing
configuration section ([ADR 0093](0093-deleting-branches.md)). Output it
does not fully understand makes the state unknown, which stays unknown
([ADR 0006](0006-domain-state-and-errors.md)): an entry type or status
letters it does not know, an entry without its path, or output without the
headers that name the branch. A header it does not know is ignored, as the
documentation of `git status` requires, since Git may add headers.

It reads files of the Git directory only where Git documents their location
and format: the layout of gitrepository-layout(5), such as operation
markers, `FETCH_HEAD`, and the `worktrees` directory, and the reflog lines of
git-update-ref(1). Markers and `FETCH_HEAD` are checked for existence and
modification time only. A file read saves a process per entry or branch;
the undocumented state directories of an operation in progress, such as
`rebase-merge`, are not read, since that would tie headquarters to Git
internals that can change in any release.

### Background processes

Every Git process that the client starts, in the dashboard and in
`headquarters status`, is a background process; only the interactive
children of the terminal handover
([ADR 0005](0005-terminal-handover-and-job-coordination.md)) are not. A
background process:

- cannot prompt or open an editor or a pager: `GIT_TERMINAL_PROMPT=0`,
  `GIT_PAGER=cat`, `PAGER=cat`, `--no-pager`, `GIT_EDITOR=true`, and
  `GIT_SEQUENCE_EDITOR=true`;
- reads `/dev/null`, has stdout and stderr captured, and starts in a new
  session without a controlling terminal, so SSH and credential helpers
  cannot open `/dev/tty`, while ssh-agent, credential helpers, and
  `*_ASKPASS` programs still work;
- leads its own process group; a cancellation or timeout sends `SIGTERM` to
  the group and `SIGKILL` after 3 seconds, and pipes are drained for at most
  2 seconds after Git exits;
- runs without `GIT_DIR`, `GIT_WORK_TREE`, `GIT_INDEX_FILE`,
  `GIT_COMMON_DIR`, `GIT_OBJECT_DIRECTORY`, and `GIT_NAMESPACE`, and
  inherits everything else, locale included; only the containment check of
  the branch cleanup sets object directories itself
  ([ADR 0092](0092-containment-check.md));
- when it only reads, also gets `GIT_OPTIONAL_LOCKS=0`, and
  `GIT_NO_LAZY_FETCH=1` with an empty `GIT_ALLOW_PROTOCOL`, so that it never
  contacts a server
  ([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)).

A background prompt therefore fails instead of touching the user
interface.

### Validation and inspection

Each candidate of the inventory is validated with one
`git rev-parse` that also resolves the worktree-specific paths of the
operation markers and `FETCH_HEAD` with `--git-path`; the results are
cached. Only paths with a `.git` entry are passed to Git: other paths are
classified through the file system, also bare repositories, which Git
refuses with `safe.bareRepository = explicit`. A path owned by another
user that Git refuses is classified as `untrusted owner` from the owner of
the file, not from Git's localized stderr. `rev-parse` has no NUL mode, so
paths with a newline are refused.

The inspection of an entry takes three processes: the configuration, read
first for ADR 0082, `git status` in porcelain v2, and `for-each-ref` for
the branches, their tracking state, and their latest commits. A detached
HEAD, a branch switched between the calls, Git 2.34 without the stash
header of `status`, and submodules (ADR 0082) add processes; the budget of
[ADR 0008](0008-compatibility-performance-and-testing.md) counts them.
Stash entries belong to the store, and the dashboard only reports them.
Operation markers and the last fetch come from `stat`; the last fetch of
an entry is the newest `FETCH_HEAD` of its store, so fetches by other tools
count. Git empties that file when a fetch starts, so an empty one is a fetch
that failed or still runs and makes the entry stale
([#292](https://github.com/mmo-con/headquarters/issues/292)). A remote
without commits leaves it empty too, so a repository without commits is left
out; a failure of only one of several remotes is not noticed.

### Started local changes run to completion

A cancellation stops queued jobs and running network and read-only
processes, but a local change that has started runs to completion: the
fast-forward of the checked-out branch, the update and the deletion of
another branch's ref, and the switch of a finished branch
([ADR 0094](0094-finishing-a-merged-checked-out-branch.md)). The cancellation is checked before
such a process starts; after 30 minutes, an emergency brake stops it with
an error that says the repository may be partly changed. A process that
exited successfully is reported as successful, whatever happened to its
batch, and an error counts as a timeout only if the timeout caused it.
Quitting waits for started local changes; its confirmation says so, and
after a second headquarters prints that it waits for Git.

## Consequences

- A cancelled or quit batch never interrupts a fast-forward while it
  writes the worktree; quitting can take as long as that, usually
  milliseconds, seconds for a large repository.
- The commands of the commit lists, the fetch and update, and the branch
  cleanup are in [ADR 0102](0102-commit-lists-of-the-selection.md),
  [ADR 0086](0086-batch-fetch-and-safe-update.md), and ADR 0090.
