# Scripts

| Script | Purpose |
|---|---|
| `install.sh` | Release installer, published with every release |
| `test-installer.sh` | Offline tests for the installer (`make test-installer`) |
| `coverage-summary.sh` | Markdown coverage report (`make coverage`) |
| `release-notes.sh` | Release notes of a version from `CHANGELOG.md`, used by the release job |
| `test-release-notes.sh` | Tests for the release notes (`make test-release-notes`) |
| `demo/record.sh` | Records the demo GIF and the screenshot of the README |

`make shellcheck` checks all scripts.

## Release installer

```sh
curl -fsSL https://github.com/mmo-con/headquarters/releases/latest/download/install.sh | sh
```

Environment variables go before `sh`:

```sh
curl -fsSL https://github.com/mmo-con/headquarters/releases/latest/download/install.sh |
  HEADQUARTERS_BIN_DIR=/opt/bin sh
```

To inspect the installer before running it, download it to a temporary
file:

```sh
script=$(mktemp) &&
  curl -fsSL https://github.com/mmo-con/headquarters/releases/latest/download/install.sh -o "$script" &&
  less "$script" &&
  sh "$script"; rm -f "$script"
```

The script runs only once it has arrived completely: everything happens in a
function that its last line calls, so a download that breaks off while
piped into `sh` runs nothing.

The installer is a POSIX shell script for Linux and macOS on amd64 and
arm64. It installs the release it belongs to; `make installer` fills in the
version when the release is built, so `scripts/install.sh` itself refuses to
run.

### Environment

| Variable | Effect |
|---|---|
| `HEADQUARTERS_BIN_DIR` | Absolute target directory; default `~/.local/bin` |
| `NO_COLOR` | No colors |
| `CLICOLOR_FORCE=1` | Colors even if standard error is not a terminal |

### What it does

1. Detects the platform; under Rosetta on Apple Silicon it picks the arm64
   build.
2. Downloads the archive and `checksums.txt` of its release with `curl` or,
   without `curl`, GNU `wget`: HTTPS only, including redirects, with three
   attempts and a ten-second connection timeout.
3. Verifies the archive's SHA-256 checksum with `sha256sum` or `shasum`
   before extracting it. The checksum comes from the same release; it is not
   an independent signature. To check where an archive was built, verify its
   build provenance with `gh attestation verify`, see
   [Manual installation](../docs/installation.md#manual-installation).
4. Stages the binary in the target directory and runs it with `--version`;
   only a binary that reports the release version replaces the existing one,
   by a rename.
5. Reports the installed version, and the previous one if there was a
   binary.
6. Warns if another `headquarters` comes first on `PATH`, and shows the line
   to add for bash, zsh, fish, or another shell if the directory is not on
   `PATH`. It does not edit shell startup files.

All messages go to standard error. Colors are used only for a terminal,
unless `CLICOLOR_FORCE` or `NO_COLOR` says otherwise.

### Tests

`make test-installer` runs the installer against local archives with
simulated `curl`, `wget`, `uname`, and `sysctl`, in an empty environment
whose `PATH` holds only the mocks and links to the required tools, both as a
file and from standard input. It also runs every truncated prefix of the
script and checks that none of them does anything. It does not contact
GitHub.

## Demo recording

`demo/record.sh` records `docs/images/headquarters-demo.gif` from
`demo/demo.tape` and `docs/images/headquarters-screenshot.png` from
`demo/screenshot.tape`. It needs [vhs](https://github.com/charmbracelet/vhs)
2, ffmpeg, ImageMagick 7, and the font MesloLGS Nerd Font Mono:

```sh
HQ_DEMO_FIXTURES=~/path/to/fixtures scripts/demo/record.sh
HQ_DEMO_FIXTURES=~/path/to/fixtures TAPE=screenshot.tape scripts/demo/record.sh
```

The fixtures, Git repositories with their remotes and a configuration, are
not part of the repository; the comment at the top of `record.sh` describes
their layout. The script records from an anonymized copy and leaves them
unchanged.

Every recording adds its images to the history of the repository for good.
Retake them only for a visible change of the interface or a feature that
the README shows. `demo/compress.sh` therefore compresses them and fails if
the GIF is larger than 500 kB or the screenshot larger than 100 kB. What
counts for the GIF is the number of scenes and the size of the terminal, not
the duration; the comments in `demo.tape` and `compress.sh` explain how to
stay within the limit.
