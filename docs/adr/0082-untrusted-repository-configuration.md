# ADR 0082: Untrusted repository configuration

Status: Accepted

This record replaces, together with [ADR 0081](0081-git-processes.md),
ADR 0003, ADR 0021, ADR 0031, and ADR 0032, whose text is in the tree of
the tag `v4.2.0`. It states which programs the configuration of a
repository may not start during an inspection.

## Context

Git runs with the user's configuration, which includes the `.git/config` of
every repository, and some settings name programs that Git starts. At
startup, on `R` and `r`, and in `headquarters status`, headquarters inspects
every repository of the inventory, also every one that discovery finds
below a root. A repository copied, unpacked, or cloned there could thus run
a program as soon as headquarters started. Reviews found three ways:

- `core.fsmonitor` names a hook that `git status` runs; `headquarters
  status` ran a script named there.
- `log.showSignature` makes `git log` verify signatures with a program of
  `gpg.program`, `gpg.ssh.program`, or `gpg.x509.program`.
- A filter driver: `filter.<driver>.clean` or `.process` of `.git/config`,
  assigned to files by `.git/info/attributes` or a committed
  `.gitattributes`. `git status` runs it for a file whose stat data no
  longer matches the index, as always right after a copy.

`SECURITY.md` asks users to work with trusted repositories, but starting the
dashboard is no decision to trust every directory below a root.

## Decision

Every background Git process ([ADR 0081](0081-git-processes.md)) gets
`-c core.fsmonitor=`, which disables the hook and the built-in daemon in
every supported Git version, and every `git log` gets
`--no-show-signature`.

**Clean filters of the repository.** The inspection reads the configuration
before `git status`, with `git config -z --show-scope --list`, which also
supplies the remotes. For every driver defined in a scope other than
`system`, `global`, or `command`, that is, by the repository or its
worktree, `git status` gets `-c filter.<driver>.clean= -c
filter.<driver>.process= -c filter.<driver>.required=false`: an empty
command is no filter, and `required=false` makes Git hash the file as it
is instead of failing.

- Disabling every filter was rejected: filters that the user installed,
  such as Git LFS in the global configuration, would show their files as
  modified.
- The keys are selected from the complete list, not with `--get-regexp`:
  the name of a driver can be empty or contain bytes that are not valid
  UTF-8, which a regular expression may not match, depending on the C
  library, and a driver that a pattern misses would run.
- A driver whose name contains `=` cannot be passed with `-c`, so the
  inspection fails instead of running it. If the configuration cannot be
  read, `git status` does not run. An error never quotes the list, which
  can contain credentials.

**Submodules.** `git status` would run `git status` in every checked-out
submodule, with the submodule's own filters, whose names the inspection
does not know. It therefore runs with `--ignore-submodules=dirty`, which
still reports a submodule at another commit, and every submodule that
`.gitmodules` lists is inspected on its own the same way, with its filters
disabled, and counts as modified as `git status` would count it; nested
submodules follow up to a depth of eight.

- `.gitmodules` is read with `git config --file` only if it exists and is
  not a symbolic link, as Git does, and a path that leaves the worktree is
  not followed.
- The ignore settings apply as in Git, since the option overrides them:
  `submodule.<name>.ignore` of the configuration, else of `.gitmodules`,
  else `diff.ignoreSubmodules`.
- The configuration of a submodule is read with Git only if its file
  contains `filter`, `include`, `submodule`, or `diff`, in any case; without
  them it can define no filter, include no file, and set no ignore setting.

The interactive children of the terminal handover, the Git client,
launchers, and the interactive fetch, run as the user started them in that
repository ([ADR 0005](0005-terminal-handover-and-job-coordination.md)).
The configuration itself is never changed.

## Consequences

- Inspecting a repository runs no program that its configuration names and
  starts no transport
  ([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)).
- A filter that the repository defines, for example after
  `git lfs install --local`, does not run during inspection, so a file can
  show as modified until the user's next `git status` refreshes the index.
  A submodule that `.gitmodules` does not list counts only at another
  commit.
- A user's own fsmonitor does not speed up headquarters' `git status`; the
  inspection stays within the budget of
  [ADR 0008](0008-compatibility-performance-and-testing.md) for usual
  repositories. The fast-forward of the safe update rewrites the index
  without the fsmonitor extension, which the user's next `git status`
  restores.
- A repository without `.gitmodules` costs no extra process; with
  submodules, one for `.gitmodules`, one `git status` per checked-out
  submodule, and one per submodule configuration that may define a filter;
  with ten submodules, the inspection took about 50 ms instead of 15 to 45.
- Programs named by the configuration still run after an explicit key for
  that repository: transports, `core.sshCommand`, and credential helpers
  during a fetch; merge drivers during the containment check of the branch
  cleanup preview ([ADR 0092](0092-containment-check.md)); clean and smudge
  filters during the fast-forward of the safe update, the switch of a
  finished branch, and, clean filters only, the diff of a changed file in
  the focused panel ([ADR 0066](0066-diff-of-a-changed-file.md)); and the
  hooks `reference-transaction`, `post-merge`, and `post-checkout` of the
  update and the cleanup ([ADR 0086](0086-batch-fetch-and-safe-update.md)).
  `SECURITY.md` describes this trust assumption.
- Integration tests configure each of these settings with a program that
  leaves a marker, including filters with an empty or invalid name and in
  submodules, and check that the inspection does not start it, nor, for
  the fsmonitor and the signature program, the fast-forward; a filter of
  the global configuration still runs. The CI runs them with Git 2.34 and
  the latest Git.
