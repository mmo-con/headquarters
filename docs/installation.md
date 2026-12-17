# Installation and command line

## Requirements

- Linux or macOS
- Git 2.34 or newer; 2.40 or newer is recommended: the branch cleanup
  detects squash and rebase merges from Git 2.38 and checks them in one
  process per branch from Git 2.40
- a terminal Git client such as lazygit, gitui, or tig, optional, for
  `Enter`
- `pbcopy` on macOS, or `wl-copy`, `xclip`, or `xsel` on Linux, optional,
  for copying with `y`
- Go 1.26 or newer to build from source

## Install

### Installer

On Linux or macOS, amd64 or arm64:

```sh
curl -fsSL https://github.com/mmo-con/headquarters/releases/latest/download/install.sh | sh
```

It installs to `~/.local/bin` without `sudo` and verifies the SHA-256
checksum of the release. To choose another directory or to inspect the
installer first, see [scripts/README.md](../scripts/README.md).

### Manual installation

Download the archive for your platform and `checksums.txt` from the same
[release](https://github.com/mmo-con/headquarters/releases), verify the
SHA-256 checksum of the archive, then extract it and copy the
`headquarters` binary to a directory on your `PATH`.

Releases after v1.3.0 come with a signed build provenance attestation. With
the [GitHub CLI](https://cli.github.com/), verify that an archive was built
by the release workflow of this repository:

```sh
gh attestation verify headquarters_vX.Y.Z_linux_amd64.tar.gz --repo mmo-con/headquarters
```

The macOS binaries are not notarized. Downloads with `curl` run as they
are; if you download an archive with a browser, macOS blocks the binary
until you remove the quarantine attribute with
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

The configuration in `~/.config/headquarters`, or
`$XDG_CONFIG_HOME/headquarters`, stays; remove it separately if you no
longer need it.

## Command line

```sh
headquarters [--config FILE] [PATH]   # start the dashboard
headquarters --check [--config FILE] [PATH]
headquarters --version
headquarters status [options] [PATH]
headquarters init [options] DIR...
```

| Command | Effect |
|---|---|
| `headquarters` | start the dashboard with the configuration file, found as [Configuration](configuration.md) describes |
| `headquarters PATH` | show the repositories below `PATH`, or `PATH` itself if it is a repository, instead of the configured ones; all other settings of the configuration file, such as the theme, the Git client, and launchers, still apply |
| `--config FILE` | use this configuration file; it must exist, and an empty value is an error |
| `--check` | validate the configuration, print the resolved inventory and the warnings, and exit |
| `--version` | print the version and exit |
| `status` | print the status of the repositories as JSON and exit; see [the status reference](status.md) |
| `init` | print or write a starting configuration for directories; see [Generating a configuration](configuration.md#generating-a-configuration) |

Options must come before the path. An empty path, as `"$DIR"` gives with
`DIR` unset, is an error rather than the current directory. `-h` after a
command shows its options.

| Exit status | Meaning |
|---|---|
| 0 | success |
| 1 | runtime error, such as an unusable Git executable |
| 2 | usage error or invalid configuration, also a configuration file named with `--config` or `HEADQUARTERS_CONFIG` that does not exist |

`status` adds exit status 3 for a match of `--fail-on`, and `init` has
statuses of its own; their references describe them.
