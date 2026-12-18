<h1 align="center">
  <img src="docs/images/headquarters.png" alt="" width="48" align="absmiddle" />
  headquarters
</h1>

<p align="center">
  A terminal dashboard for a collection of local Git repositories. It shows which of them need attention, fetches and updates them safely in one go, and finds work you left behind. For everything inside one repository, it opens your Git client.
</p>

<p align="center">
  <a href="https://github.com/mmo-con/headquarters/actions/workflows/ci.yml"><img src="https://github.com/mmo-con/headquarters/actions/workflows/ci.yml/badge.svg?branch=main" alt="Build status" /></a>
  <a href="https://github.com/mmo-con/headquarters/releases/latest"><img src="https://img.shields.io/github/v/release/mmo-con/headquarters?style=flat-square" alt="Release" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue?style=flat-square" alt="License: MIT" /></a>
</p>

![Demo of headquarters: the family tree with the detail panel, a safe update
of a family, the diff of a changed file with the launcher menu, and the
branch cleanup of merged branches](docs/images/headquarters-demo.gif)

## Why

When you work across dozens of repositories, their state drifts out of
sight: a branch that was never pushed, a stash from last month, a checkout
three weeks behind, branches merged long ago. Checking them one by one
takes long enough that it doesn't happen.

headquarters puts the whole collection in one table that shows what needs
attention, and does the few things that are safe across many repositories
at once: fetch, fast-forward, and delete merged branches. Reading the
history in depth, committing, and resolving conflicts stay in your Git
client, such as lazygit, gitui, or tig, which `Enter` opens on the selected
repository.

## Try it

Install it on Linux or macOS, then point it at a directory that holds your
repositories. No configuration is needed:

```sh
curl -fsSL https://github.com/mmo-con/headquarters/releases/latest/download/install.sh | sh
headquarters ~/src
```

`j` / `k` move, `c` inspects the changes and commits of a repository,
`Enter` opens it in the Git client, `f` fetches, `u` updates after a
confirmation, `?` shows all keys, and `q` quits.

To keep groups and settings, write a configuration that groups the
repositories by their first-level directory, and review it:

```sh
headquarters init -o ~/.config/headquarters/config.toml ~/src
```

## What you can do

**See what needs attention.** Each row shows uncommitted changes, stash
entries, other branches that need attention, and how far the branch is
ahead of or behind its upstream. Families group the repositories; filters such as
`is:dirty` and sorting by health put the urgent ones first.
[Table and filters](docs/usage.md#table-columns)

**Fetch and update many at once.** Fetch the selected, marked, or visible
repositories in parallel. After one confirmation that lists the incoming
commits, an update fetches, then fast-forwards only what can be updated
safely; every skipped repository says why. [Updates](docs/usage.md#update-confirmation)

**Read what changed without leaving.** The detail panel lists the changed
files, the commits that are not pushed yet, and the incoming ones. Each
opens with its diff. Configurable launchers open a shell, an editor, or a
pull request.
[Detail panel](docs/usage.md#detail-panel)

**Clean up merged branches.** Delete local branches whose work is in the
default branch and whose upstream is gone, also after a squash or rebase
merge, across repositories. A preview lists every branch, kept ones with
their reason.
[Branch cleanup](docs/usage.md#branch-cleanup-confirmation)

**Find work left behind.** `is:unpublished` shows every repository with
commits or branches that exist only on this machine, and
`headquarters status --fail-on` checks for them before you shut down.
[Work left behind](docs/status.md#check-for-work-left-behind)

**Use the status in scripts.** `headquarters status` prints the same state
as JSON, for status bars, cron jobs, or a scheduled fetch.
[Status reference and recipes](docs/status.md)

## Safe to try

- headquarters changes branches and worktrees only after a confirmation
  that lists what it will change. A fetch changes neither.
- An update is a fast-forward: no merge commits, rebases, or stashes.
- It contacts a server only when you fetch or update, keeps no state
  between runs, and runs the official Git CLI.
- Git runs in the background without a terminal, so it cannot prompt in
  the dashboard; `t` retries a failed fetch in the terminal, for example to
  enter a passphrase.

## Installation

Besides the installer above, release archives can be installed by hand and
verified with their build attestation, and `make install` builds from
source. Git 2.34 or newer is required, and 2.40 or newer is recommended. See
[installation and command line](docs/installation.md).

## Documentation

- [Using the dashboard](docs/usage.md): keys, the detail panel, updates,
  the branch cleanup, columns, symbols, and the filter syntax
- [Configuration](docs/configuration.md): repositories and families, the
  Git client, launchers, and themes
- [Status for scripts](docs/status.md): options, the report, and recipes
- [Installation and command line](docs/installation.md)
- [Changelog](CHANGELOG.md) with the compatibility promise

## Development

```sh
make build        # ./bin/headquarters
make test         # unit and integration tests, with temporary repositories
make lint         # go vet and gofmt check
make staticcheck  # staticcheck, which CI runs
```

[AGENTS.md](AGENTS.md) lists all checks, and
[docs/architecture.md](docs/architecture.md) the packages and the
[decision records](docs/adr/README.md).

## License

Licensed under the [MIT License](LICENSE).
