<h1 align="center">
  <img src="docs/images/headquarters.png" alt="" width="48" align="absmiddle" />
  headquarters
</h1>

<p align="center">
  A CLI dashboard that groups local Git repositories in a table view, runs batch fetches and safe fast-forward updates, and hands each repo over to a terminal Git client such as <a href="https://github.com/jesseduffield/lazygit"><code>lazygit</code></a>, <a href="https://github.com/gitui-org/gitui"><code>gitui</code></a>, or <a href="https://github.com/jonas/tig"><code>tig</code></a>.
</p>

<p align="center">
  <a href="https://github.com/mmo-con/headquarters/actions/workflows/ci.yml"><img src="https://github.com/mmo-con/headquarters/actions/workflows/ci.yml/badge.svg?branch=main" alt="Build status" /></a>
  <a href="https://github.com/mmo-con/headquarters/releases/latest"><img src="https://img.shields.io/github/v/release/mmo-con/headquarters?style=flat-square" alt="Release" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue?style=flat-square" alt="License: MIT" /></a>
</p>

---

> headquarters manages the repository collection. Your Git client manages
> the individual repository.

![Demo of headquarters: the flat list with the detail panel, switching to the
family tree, quick and text filters, sorting by health, fetching marked
repositories, a safe update of a family, and the branch cleanup of merged
branches](docs/images/headquarters-demo.gif)

## Quick start

[Install headquarters](#installation), then point it at a directory containing
your repositories. No configuration file is needed:

```sh
headquarters ~/src
```

To keep the result, generate a starting configuration that groups the
repositories by their first-level directory, then review it:

```sh
headquarters init -o ~/.config/headquarters/config.toml ~/src
```

Use `j` / `k` to navigate, `Enter` to open a repository in the Git client,
`f` to fetch, and `u` for a safe update after confirmation. Press `?` for
help or `q` to quit. See [key bindings](docs/keybindings.md) for all
shortcuts.

## Features

- Explicit repositories plus bounded discovery below root directories, with
  include and exclude patterns and clear precedence rules.
- Status per repository: branch, detached or unborn HEAD, operations in
  progress, staged/modified/deleted/renamed/conflicting/untracked entries,
  upstream state, stash entries, remotes, latest commit, and last fetch time;
  the detail panel lists the most recent commits (three by default), the
  incoming upstream commits as of the last fetch, and the outgoing commits
  that the upstream lacks. Repositories not fetched
  within seven days are flagged. Stash entries are only reported; applying
  or dropping them stays with the Git client.
- Other local branches that need attention, such as a stale `main` or a
  branch with unpushed work, shown as a count with details in the detail
  panel;
  old and ignored branches are filtered out, pinned branches always count.
- Families as a filter or as a collapsible tree; text, family, and state
  filters (`family:work`, `is:dirty`, `is:behind`, …); sorting, also by
  health with the most urgent repositories on top.
- `Enter` opens the selected repository in the terminal Git client
  configured in `[git_client]`, lazygit by default; the dashboard refreshes
  the repository afterward.
- Concurrent fetch of the marked or visible repositories with progress,
  cancellation, retry, and an interactive retry in the terminal for
  repositories that need a passphrase.
- Safe update after one confirmation that lists the incoming commits of each
  repository: the dashboard fetches first, then fast-forwards only branches
  that can be updated safely, without merge commits, rebases, or stashes, and
  lists every skipped repository with the reason. The operations view then
  serves as a worklist: open blocked repositories in the Git client, see
  which blockers are resolved, and continue. Pinned branches such as `main`
  are fast-forwarded too while another branch is checked out, also with
  local changes in the worktree.
- Delete merged local branches across repositories after a preview: only
  branches whose changes are all in the default branch, also after squash
  and rebase merges, and that no longer exist on the server; every kept
  branch is listed with the reason. Each row shows whether the branch still
  exists on the server, how it was merged, and its age; a detail block
  explains the selected branch.
- [`headquarters status`](#status-for-scripts) prints the same status as
  JSON for scripts and status bars.
- Configurable launchers for a shell, an editor, or a file manager, and
  opening the remote in the browser.
- `y` copies the worktree path, branch name, primary remote URL, or its web
  URL (HTTPS, also for SSH remotes) of the selected repository to the
  clipboard.
- lazygit-style panels: one column per count (staged, modified, untracked,
  stashed, ahead, behind) plus a State column, header counters that double
  as quick filters, and dialogs as overlays.
- Configurable colors, theme presets (such as high contrast, Catppuccin,
  Dracula, Gruvbox, Monokai, One, and Tokyo Night; Catppuccin, Gruvbox,
  One, and Tokyo Night follow the terminal's light or dark background), and symbol sets (Unicode, Nerd
  Font, ASCII). `NO_COLOR` is honored.

headquarters uses the official Git CLI for everything. Background Git
processes run without a controlling terminal, so they can never prompt in or
write into the user interface.

## Requirements

- Linux or macOS
- Git 2.34 or newer; detecting squash and rebase merges in the branch
  cleanup needs Git 2.38
- a terminal Git client such as lazygit, gitui, or tig (optional, for
  `Enter`)
- `pbcopy` on macOS, or `wl-copy`, `xclip`, or `xsel` on Linux (optional,
  for copying to the clipboard with `y`)
- Go 1.26 or newer to build from source

## Installation

### Quick install

On Linux or macOS (amd64 or arm64), download the installer and run it:

```sh
curl -fsSL https://github.com/mmo-con/headquarters/releases/latest/download/install.sh -o install.sh &&
  sh install.sh
```

You can inspect `install.sh` before running it. It installs to `~/.local/bin`
without `sudo`; set `HEADQUARTERS_BIN_DIR` to an absolute path to choose
another directory:

```sh
HEADQUARTERS_BIN_DIR=/opt/bin sh install.sh
```

The installer downloads over HTTPS only, with `curl` or, if `curl` is
missing, GNU `wget`, and retries failed downloads. It verifies the archive
against the SHA-256 checksum from the same release; the checksum is not an
independent signature. Under Rosetta on Apple Silicon, it installs the native
arm64 build. Before replacing an existing binary, it checks that the new one
runs, and it reports the previous and the new version. If the directory is
not on `PATH`, it shows the line to add for your shell; if another
`headquarters` comes first on `PATH`, it warns. In a terminal, it uses the
terminal's basic colors; `NO_COLOR` turns them off, and `CLICOLOR_FORCE=1`
keeps them when the output is not a terminal. If the selected release does
not include `install.sh`, use [manual installation](#manual-installation).

### Manual installation

Download the archive for your platform and `checksums.txt` from the same
[release](https://github.com/mmo-con/headquarters/releases), verify the
archive's SHA-256 checksum, then extract it and copy the `headquarters`
binary to a directory on your `PATH`.

The macOS binaries are not notarized. `curl` downloads run as they are; if
you download an archive with a browser, macOS blocks the binary until you
remove the quarantine attribute with
`xattr -d com.apple.quarantine headquarters`.

### Build from source

```sh
make build            # builds ./bin/headquarters
make install          # installs into ~/.local/bin, like the installer
```

`make install PREFIX=/usr/local` installs into `/usr/local/bin`; `BINDIR`
sets the directory directly, and `DESTDIR` stages the installation for
packaging.

### Uninstall

Remove the binary from the directory you installed it to, by default:

```sh
rm ~/.local/bin/headquarters
```

The configuration in `~/.config/headquarters` (or
`$XDG_CONFIG_HOME/headquarters`) stays; remove it separately if you no longer
need it.

## Usage

```sh
headquarters                      # uses ~/.config/headquarters/config.toml
headquarters ~/src                # repositories below ~/src, no inventory configuration needed
headquarters --config path.toml   # explicit configuration file
headquarters --check              # validate the configuration and print the inventory
headquarters --version
headquarters status               # print the status as JSON and exit, see below
headquarters init ~/src ~/work    # print a starting configuration for these directories
headquarters init -o config.toml ~/src   # write it to a file; --force replaces an existing file
```

With a path, headquarters shows the repositories found below that directory
(or the directory itself if it is a repository) instead of the configured
ones. All other settings of the configuration file, such as the theme, the
Git client, and launchers, still apply. Options must precede the path.

`headquarters init` scans directories once and prints a commented
configuration with `[[discovery]]` entries, using each first-level
directory that contains repositories as a family. It never changes
repositories or overwrites a file without `--force`. See
[Generating a configuration](docs/configuration.md#generating-a-configuration).

### Status for scripts

`headquarters status` inspects the repositories and prints their status
without starting the user interface, for example to check for uncommitted or
unpushed work before shutting down. It never changes a repository and
accesses the network only with `--fetch`.

```sh
headquarters status                                           # one JSON document
headquarters status --filter "is:dirty family:work"           # dashboard filter syntax
headquarters status --format ndjson                           # one repository per line
headquarters status --fail-on dirty,ahead,unpublished,unknown # exit 3 if any repository matches
headquarters status --fetch --fail-on behind                  # fetch the matching repositories first
```

The options, exit statuses, and report fields are described in
[docs/status.md](docs/status.md).

## Configuration

The configuration file is looked up in this order: `--config`, the
`HEADQUARTERS_CONFIG` environment variable, and
`$XDG_CONFIG_HOME/headquarters/config.toml` (falling back to
`~/.config/headquarters/config.toml`). After upgrading from the previous
project name, move your existing configuration to the new location and
update any environment variable or scripts that refer to the old name.

Start with [examples/config.toml](examples/config.toml). All options are
described in [docs/configuration.md](docs/configuration.md), and all keys in
[docs/keybindings.md](docs/keybindings.md).

## Versioning

headquarters follows [Semantic Versioning](https://semver.org). Its public
interface is:

- the command line: subcommands, flags, and arguments;
- the configuration file: blocks, options, and their meaning;
- the keys of the interactive view;
- the report of `headquarters status`: fields, values, and exit statuses
  ([docs/status.md](docs/status.md)).

A patch release (1.0.x) only fixes bugs. A minor release (1.x.0) adds
features or deprecates parts of the interface. A deprecated option keeps
working with a warning and is removed no earlier than the next major
release (x.0.0), which is the only kind of release that may change or remove
parts of the interface. The layout of the interactive view, colors, and
messages are not part of the interface.

Changes are listed in [CHANGELOG.md](CHANGELOG.md).

## Development

```sh
make test             # unit and integration tests (requires git)
make test-installer   # offline tests for the release installer
make test-race        # tests with the race detector
make coverage         # race-detector tests with a Markdown coverage report
make perf             # local benchmark: 200 repositories within 2 seconds
make lint             # go vet and gofmt check
make shellcheck       # shellcheck for the shell scripts
make vuln             # govulncheck for modules and the Go standard library
make release          # cross-compiled archives, checksums, and installer in ./dist
```

Integration tests create temporary Git repositories and ignore the user's
global Git configuration.

The package structure, the architecture, and the decisions behind it are
documented in [docs/architecture.md](docs/architecture.md), with individual
[architecture decision records](docs/adr/README.md).

## License

Licensed under the [MIT License](LICENSE).
