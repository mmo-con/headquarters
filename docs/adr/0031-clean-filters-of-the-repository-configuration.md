# ADR 0031: Clean filters of the repository configuration

Status: Accepted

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
git config -z --show-scope --get-regexp '^(remote\..+\.url|filter\..+\.(clean|process))$'
```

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

## Consequences

- Inspecting a repository runs no clean filter that its configuration
  defines. Filters of the user's and the system's configuration, such as
  Git LFS, still run.
- A filter that the repository configuration defines, for example after
  `git lfs install --local`, is not run: a file whose stat data changed can
  show as modified until the user's next `git status`, which runs the
  filter and refreshes the index.
- The inspection starts no additional process; reading the remotes moved
  before `git status`.
- `git status` still runs the filters of submodules, whose names are in the
  configuration of each submodule.
- Filters still run after an explicit key: the fast-forward of the safe
  update runs clean and smudge filters for the files it changes, like
  merge drivers and hooks
  ([ADR 0021](0021-untrusted-repository-configuration.md)).
- An integration test defines a required clean filter in the repository
  configuration and one in the global configuration, and checks that
  inspection runs only the global one.
