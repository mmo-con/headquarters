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

![Demo of headquarters: the family tree with the detail panel, a safe update
of a family, the diff of a changed file with the launcher menu, and the
branch cleanup of merged branches](docs/images/headquarters-demo.gif)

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
  include and exclude patterns and clear precedence rules. Linked worktrees
  are entries of their own; an expected remote URL per repository flags a
  clone of the wrong remote.
- Status per repository: branch, detached or unborn HEAD, operations in
  progress, staged/modified/deleted/renamed/conflicting/untracked entries,
  upstream state, stash entries, remotes, latest commit, and last fetch time.
  The detail panel has its sections in the same order for every
  repository, by the risk of losing work: the changed files with their
  status letters, as `git status --short` shows them (up to 50, conflicts
  first), the outgoing commits that the upstream lacks, or, for a branch
  without upstream, the unpublished ones that no remote has, other branches,
  the incoming upstream commits as of the last fetch, and the most recent
  commits (three by default); a list without entries is left out, and one
  whose state is unknown is named, such as `Changes ?`. `c` focuses these items: a file
  shows its diff against HEAD, its full path, and its state in words, a branch why it is listed,
  and a commit the full message, parents, author, commit time, `+added −removed`,
  changed files, and its diff, of all files or with `h` and `l` of one, which a renderer such as delta can draw; the box appears beside the panel, and `Enter`
  opens a commit in `git show` or a configured commit viewer, and the Git
  client at the panel of a file or a branch, such as `lazygit status`. `J` and `K` step to the next or previous
  repository and keep the focus in the same list, so that after `is:dirty`
  the changes of one repository after the other can be read. `i` hides
  the detail panel and gives its
  space to the table; `[ui].detail_panel = false` starts with it hidden.
  Repositories not fetched
  within seven days, or whose last fetch failed, are flagged. Stash entries are only reported; applying
  or dropping them stays with the Git client.
- Other local branches that need attention, such as a stale `main` or a
  branch with unpushed work, shown as a count with details in the detail
  panel;
  old and ignored branches are filtered out, pinned branches always count.
- A health level per repository, most urgent first: error, critical
  (conflicts, an operation in progress, divergence), dirty, behind, ahead,
  attention (such as other branches, stash entries, or a stale fetch), and
  healthy. The health column shows it, sorting by health puts the most
  urgent repositories on top, collapsed family rows summarize the health of
  their repositories, quick and state filters select the states behind it,
  and `headquarters status` reports it as `health`, while `--fail-on`
  checks the states behind it.
- Families as a filter or as a collapsible tree, with chosen families
  expanded at startup; name, path, family, branch, and state filters
  (`api`, `path:~/work`, `family:work`, `branch:feature/`, `is:dirty`,
  `is:behind`, …); sorting by name, family, latest commit, worktree state,
  upstream state, or health.
- `Enter` opens the selected repository in the terminal Git client
  configured in `[git_client]`, lazygit by default; the dashboard refreshes
  the repository afterward.
- Concurrent fetch of the marked or visible repositories with progress,
  cancellation, retry, and an interactive retry in the terminal for
  repositories that need a passphrase.
- Safe update after one confirmation that lists the incoming commits of each
  repository: the dashboard fetches first, then fast-forwards only branches
  that can be updated safely, without merge commits, rebases, or stashes, and
  lists every skipped repository with a short reason such as `diverged`;
  below the list, the selected row shows the full reason with counts, refs,
  and remedy. The operations view then
  serves as a worklist: open blocked repositories in the Git client, see
  which blockers are resolved, and continue. Pinned branches such as `main`
  are fast-forwarded too while another branch is checked out, also with
  local changes in the worktree.
- Delete merged local branches across repositories after a preview: only
  branches whose changes are all in the default branch, also after squash
  and rebase merges, and that no longer exist on the server; every kept
  branch is listed with the reason. A merged branch that is still checked
  out is finished: the worktree switches to the updated default branch
  first. Each row shows whether the branch still
  exists on the server, how it was merged, and its age; a detail block
  explains the selected branch.
- [`headquarters status`](#status-for-scripts) prints the same status as a
  versioned JSON report for scripts, status bars, and AI agents, so no
  plugin or MCP interface is needed.
- Configurable launchers for a shell, an editor, a file manager, a browser,
  or a forge CLI such as `gh` or `glab` for pull requests and CI, for the
  repository or a focused commit, file, or branch, in the terminal or
  detached from it;
  `o` and a launcher's key start it.
- `y` copies the worktree path, branch name, primary remote URL, or its web
  URL (HTTPS, also for SSH remotes) of the selected repository to the
  clipboard.
- Panels on color surfaces instead of borders: one column per count
  (staged, modified, untracked, stashed, other branches, ahead, behind) plus
  a State column of symbols in fixed slots, like the mode string of
  `ls -l`, which the detail panel explains; state badges in the header and
  the detail panel, header counters that double as quick filters, footer
  keys as keycaps, and dialogs as overlays.
- Configurable colors, theme presets (such as high contrast, Catppuccin,
  Dracula, Gruvbox, Gruvbox Material, Monokai, Nightfox, One, Posterpole, and
  Tokyo Night; Catppuccin, Gruvbox, Gruvbox Material, Nightfox, One, and Tokyo
  Night follow the terminal's light or dark background), and symbol sets
  (Unicode, Nerd Font, ASCII). `NO_COLOR` is honored.

headquarters uses the official Git CLI for everything. Background Git
processes run without a controlling terminal, so they can never prompt in or
write into the user interface.

## Requirements

- Linux or macOS
- Git 2.34 or newer; 2.40 or newer recommended: the branch cleanup detects
  squash and rebase merges from Git 2.38 and checks them in one process per
  branch from Git 2.40
- a terminal Git client such as lazygit, gitui, or tig (optional, for
  `Enter`)
- `pbcopy` on macOS, or `wl-copy`, `xclip`, or `xsel` on Linux (optional,
  for copying to the clipboard with `y`)
- Go 1.26 or newer to build from source

## Installation

### Quick install

On Linux or macOS (amd64 or arm64):

```sh
curl -fsSL https://github.com/mmo-con/headquarters/releases/latest/download/install.sh | sh
```

It installs to `~/.local/bin` without `sudo` and verifies the SHA-256
checksum of the release. To choose another directory or to inspect the
installer first, see [scripts/README.md](scripts/README.md).

### Manual installation

Download the archive for your platform and `checksums.txt` from the same
[release](https://github.com/mmo-con/headquarters/releases), verify the
archive's SHA-256 checksum, then extract it and copy the `headquarters`
binary to a directory on your `PATH`.

Releases after v1.3.0 also come with a signed build provenance attestation.
With the [GitHub CLI](https://cli.github.com/), verify that an archive was
built by the release workflow of this repository:

```sh
gh attestation verify headquarters_vX.Y.Z_linux_amd64.tar.gz --repo mmo-con/headquarters
```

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
headquarters status                                     # one JSON document
headquarters status --filter "is:dirty family:work"     # dashboard filter syntax
headquarters status --format ndjson                     # one repository per line
headquarters status --fail-on dirty,unpublished,unknown # exit 3 and name the repositories that match
headquarters status --fetch --fail-on behind            # fetch the matching repositories first
```

The options, exit statuses, and report fields are described in
[docs/status.md](docs/status.md), together with
[recipes](docs/status.md#recipes) for shutdown checks, status bars, cron
jobs, a scheduled fetch with a systemd timer, faster fetches, restoring
the collection on a new machine, and running a command in the selected
repositories with another tool.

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

## Changelog

Changes and the compatibility promise are described in
[CHANGELOG.md](CHANGELOG.md).

## Development

```sh
make test             # unit and integration tests (requires git)
make test-installer   # offline tests for the release installer
make test-race        # tests with the race detector
make coverage         # race-detector tests with a Markdown coverage report
make perf             # local benchmark: 200 repositories within 2 seconds
make lint             # go vet and gofmt check
make staticcheck      # staticcheck, among others for unused code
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
