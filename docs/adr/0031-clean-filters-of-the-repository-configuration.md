# ADR 0031: Clean filters of the repository configuration

Status: Accepted, amended by [ADR 0055](0055-finishing-a-merged-checked-out-branch.md)

## Context

[ADR 0021](0021-untrusted-repository-configuration.md) promises that
inspecting a repository runs no program that its configuration names. A
review found a third such setting: a filter driver. `.git/config` can define
`filter.<driver>.clean` or `filter.<driver>.process`, and
`.git/info/attributes` or a committed `.gitattributes` can assign the driver
to files. `git status` hashes a file whose stat data no longer matches the
index, which is always the case right after a copy or unpack, and runs the
clean filter to do so. A repository below a discovery root could thus run a
program at startup, on `r` and `R`, and in `headquarters status`.

Disabling every filter would break filters that the user installed, such as
Git LFS in the global configuration: their files would show as modified.

## Decision

The inspection reads the remotes and the clean filters with one process
before `git status`:

```text
git config -z --show-scope --get-regexp '^(remote\..+\.url$|filter\.|submodule\..+\.ignore$|diff\.ignoresubmodules$)'
```

The pattern matches every key below `filter`, and the drivers with a
`clean` command or a `process` are selected from the output: the name of a
driver can be empty, as in `[filter ""]`, or contain bytes that are not
valid UTF-8, which no regular expression matches in a UTF-8 locale. A
pattern for the name would miss such a driver, and `git status` would run
it.

For every driver defined in a scope other than `system`, `global`, or
`command`, that is, in the configuration of the repository or its
worktree, `git status` gets

```text
-c filter.<driver>.clean= -c filter.<driver>.process= -c filter.<driver>.required=false
```

An empty command is no filter; `required=false` keeps Git from failing on
the missing filter and makes it hash the file as it is. A driver whose name
contains `=` cannot be passed with `-c`; the inspection fails instead of
running it. If the configuration cannot be read, `git status` does not run.

**Submodules.** `git status` runs `git status` in every checked-out
submodule, also one that `.gitmodules` does not list, with the
configuration of the submodule and thus its clean filters, whose names the
inspection does not know. It therefore runs with
`--ignore-submodules=dirty`: Git still reports a submodule at another
commit, but does not look into its worktree. Every checked-out submodule
that `.gitmodules` lists is then inspected the same way on its own, with the
clean filters of its own configuration disabled, and counts as modified if
it has changes, as `git status` would count it. Nested submodules follow,
up to a depth of eight.

- `.gitmodules` is read with `git config --file .gitmodules` only if the
  file exists and is not a symbolic link, like Git does. A path that leaves
  the worktree, also through a symbolic link, is not followed.
- The ignore settings apply as in Git, because the command-line option
  overrides them: `submodule.<name>.ignore` of the configuration, else of
  `.gitmodules`, else `diff.ignoreSubmodules`. With `all`, the submodule
  does not count, except for a staged change; with `dirty`, only its commit
  counts; with `untracked`,
  its untracked files do not count. Untracked files of a submodule count
  only if the inspection reads untracked files.
- The configuration of a submodule is read with Git only if its
  configuration file contains `filter`, `include`, `submodule`, or `diff`
  in any case; without these words, a file cannot define a filter, include
  another file, or set an ignore setting. A file that cannot be found is
  read with Git.

## Consequences

- Inspecting a repository runs no clean filter that its configuration
  defines. Filters of the user's and the system's configuration, such as
  Git LFS, still run.
- A filter that the repository configuration defines, for example after
  `git lfs install --local`, is not run: a file whose stat data changed can
  show as modified until the user's next `git status`, which runs the
  filter and refreshes the index.
- The inspection of a repository without `.gitmodules` starts no
  additional process; reading the remotes moved before `git status`.
- A repository with submodules costs one process for `.gitmodules` and one
  `git status` per checked-out submodule, plus one for the configuration
  of a submodule that can define a filter. With ten submodules, the
  inspection of that repository took about 50 ms instead of 15 to 45 ms.
- A submodule that `.gitmodules` does not list counts only if it is at
  another commit, not for changes in its worktree.
- Filters still run after an explicit key: the fast-forward of the safe
  update and the switch of a branch that the branch cleanup finishes
  ([ADR 0055](0055-finishing-a-merged-checked-out-branch.md)) run clean
  and smudge filters for the files they change, like
  merge drivers and hooks
  ([ADR 0021](0021-untrusted-repository-configuration.md)).
- An integration test defines a required clean filter in the repository
  configuration and one in the global configuration, and checks that
  inspection runs only the global one. Others check that a filter with an
  empty name or one that is not valid UTF-8 does not run, that the filter of a
  submodule, listed in `.gitmodules` or not, does not run, that a changed
  submodule counts as `git status` counts it, and the process budget of a
  submodule.
