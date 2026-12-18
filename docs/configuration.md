# Configuration

headquarters reads a TOML file. The file is located in this order:

1. the `--config <path>` command-line option;
2. the `HEADQUARTERS_CONFIG` environment variable;
3. `$XDG_CONFIG_HOME/headquarters/config.toml`, falling back to
   `~/.config/headquarters/config.toml`.

If no file exists at the default location, headquarters starts with an
empty inventory and shows the expected path; `headquarters status` without
a path exits with status 2, since it has nothing to check. A file named
with `--config` or `HEADQUARTERS_CONFIG` must exist; otherwise every
command exits with status 2, so that a typing error cannot pass as an empty
inventory.

After upgrading from the previous project name, move the existing configuration
file to the new location or select it with `--config` or `HEADQUARTERS_CONFIG`.
The previous configuration location and environment variable are not read
automatically.

`headquarters <path>` replaces `[[repositories]]` and `[[discovery]]` with a
single discovery below `<path>` with the defaults described below
(`max_depth = 3`, no exclusions, family `Ungrouped`, symbolic links not
followed). All other settings of the file apply; `R` scans the same path
again. `headquarters --check` validates the file and prints the
resolved inventory without starting the user interface.

Syntax errors, type errors, unknown fields, and invalid values, such as a
value out of range or a launcher key used twice, prevent startup. An empty
string is an invalid value for an option with fixed values or a format, such
as `icons`, `untracked`, a color, or a duration; leave the option out to get
the default. Problems with individual entries, such as a missing path, are
shown as entry states.

A complete example is in [../examples/config.toml](../examples/config.toml).

## Generating a configuration

```sh
headquarters init [--max-depth N] [-o FILE] [--force] DIR...
```

`init` scans the directories once with the discovery rules below and prints
a commented configuration that contains only `[[discovery]]` and
`[[repositories]]` entries. Review it before use; all
other sections keep their defaults. `init` does not read a configuration
file, uses `git` from `PATH`, and never changes repositories.

| Option | Default | Description |
|---|---|---|
| `--max-depth N` | `3` | directory levels below each directory that are scanned, as for `headquarters <path>` |
| `-o FILE` | standard output | write the configuration to `FILE`; missing parent directories are created and the file is replaced atomically; an empty value is an error |
| `--force` | off | replace an existing `FILE`, which keeps its mode; a symbolic link is kept and its target is replaced |

`init` must be the first argument, and options precede the directories. A
directory named `init` is scanned with `headquarters ./init`.

For each directory, the generated configuration covers the scanned area, so
repositories cloned later are found as well:

- Every first-level directory that contains repositories becomes a
  `[[discovery]]` entry with the directory name as `family` and
  `max_depth = N - 1`.
- The directory itself becomes a `[[discovery]]` entry with family
  `Ungrouped` and `max_depth = N` that excludes the grouped directories.
- A directory that is itself a repository becomes a `[[repositories]]`
  entry.
- Nested repositories are written as commented-out `[[repositories]]`
  entries; submodules are skipped.

Paths below the home directory are written as `~/…`. A directory that
overlaps an earlier one is skipped. Paths that contain `$` or are not valid
UTF-8 cannot be written; affected directories stay `Ungrouped` or are
skipped. Every warning is printed to standard error and repeated as a
`# warning:` comment at the top of the generated file.

The exit status is `0` on success, also with warnings; `1` if Git is
unusable, no repository is found (nothing is written), or the file or
standard output cannot be written, including an existing file without
`--force`; and `2` for usage errors such as a missing directory.

## Paths

All path values (`path`, `root`, `workspace`, `[git].executable`, and the
first element of every `command`) support:

- `~` and `~/` at the beginning;
- environment variables in the form `${NAME}`; an undefined or empty
  variable is an error. `$NAME` without braces and `${}` without a name are
  rejected.

Relative paths are resolved against the directory of the configuration file,
except that of `workspace`, which is resolved against the repository.
A command without a slash, such as `lazygit`, is looked up in `PATH`, also
when it comes from a variable, such as `${EDITOR}` set to `nvim`.

## `[[repositories]]`

Explicit repositories. They are always included, even below directories that
a discovery rule excludes.

| Key | Type | Default | Description |
|---|---|---|---|
| `path` | string | required | worktree root of the repository; a subdirectory is reported as `config error` |
| `name` | string | directory name | name shown in the dashboard |
| `family` | string | discovery family or `Ungrouped` | family shown in the dashboard |
| `workspace` | string | discovery workspace or the repository | directory for the launcher placeholder `{workspace}`; a relative path is resolved against the repository, for example `".."` |
| `enabled` | boolean | `true` | `false` removes the repository, even if discovery finds it |
| `primary_remote` | string | `origin`, else the alphabetically first remote | name of the primary remote, which `{web_url}`, `{remote}`, `hosts`, the clipboard, and the branch cleanup use; a remote of this name that does not exist is shown as a mismatch (`≠`), and the default applies |
| `expected_url` | string | none | URL that `primary_remote`, or `origin` if it is not set, must have; another URL or a missing remote is shown as a mismatch (`≠`) |
| `untracked` | `"normal"` or `"no"` | `[git].untracked` | `no` skips untracked-file detection for large repositories |
| `pinned_branches` | array of strings | `[branches].pinned` | replaces the global pinned branches; listed branches that do not exist are reported as `missing`. Names are short, such as `main`; an empty name or one starting with `refs/` is an error |

## `[[discovery]]`

Bounded discovery below a root directory.

| Key | Type | Default | Description |
|---|---|---|---|
| `root` | string | required | directory to scan; missing roots produce a warning |
| `max_depth` | integer | `3` | number of directory levels below `root` that are scanned |
| `family` | string | `Ungrouped` | family of every discovered repository |
| `workspace` | string | the repository | `{workspace}` directory of every discovered repository; a relative path is resolved against each repository |
| `include` | array of strings | `["**"]` | a repository must match at least one pattern; an empty array is an error, since nothing would match |
| `exclude` | array of strings | `[]` | matching directories are skipped and not traversed |
| `follow_symlinks` | boolean | `false` | follow symbolic links; loops are detected |

Rules:

- Patterns use doublestar glob syntax (`*`, `**`, `?`, `[...]`, `{a,b}`) and
  are matched case-sensitively against the slash-separated path relative to
  `root`, for example `company/api`.
- A pattern ending in `/**` also matches the directory itself.
- Discovery never descends into a repository. Nested repositories, including
  submodules, must be configured explicitly.
- Bare repositories are never discovered.
- A linked worktree is an entry of its own, found and configured like a
  repository. Worktrees of the same repository share their fetch and are
  never changed by two operations at once.
- A directory that cannot be read, such as without permission, produces a
  warning that names it, also at the depth limit, and is skipped.
- If several discovery entries find the same repository, the first entry in
  the file supplies the family, and a warning is shown. A repository listed
  twice under `[[repositories]]` uses the first entry, with a warning too.

### Names

A repository is named after its directory unless `[[repositories]].name` is
set. If several repositories share a directory name, or a directory name
equals a configured name, those repositories are named by as many trailing
path components as needed to tell them apart, for example `hsm1/src` and
`hsm2/src`. Configured names are never changed.

### Precedence

| Explicit entry | Found by discovery | Result |
|---|---|---|
| none | yes | included with the discovery settings |
| `enabled = true` | no, excluded, or outside every root | included with the explicit settings |
| `enabled = true` | yes | included once; explicit fields override discovery fields |
| `enabled = false` | any | excluded |

## `[git]`

| Key | Type | Default | Description |
|---|---|---|---|
| `executable` | string | `git` | Git executable; version 2.34 or newer is required |
| `inspection_parallelism` | integer | `8` | concurrent inspections; also limits the reads for the selected repository and the branch cleanup preview, which have a pool of their own |
| `inspection_timeout` | duration | `"10s"` | timeout per inspection |
| `fetch_parallelism` | integer | `4` | concurrent fetches, updates, and branch deletions; see [Speed up fetches](status.md#speed-up-fetches) |
| `fetch_timeout` | duration | `"120s"` | timeout per fetch, update, or deleted branch, and per store of the branch cleanup preview |
| `fetch_prune` | boolean | `true` | add `--prune` to `git fetch --all` |
| `untracked` | `"normal"` or `"no"` | `"normal"` | default untracked-file detection |

Durations use Go syntax, for example `"500ms"`, `"10s"`, or `"2m"`, and must be positive.

## `[branches]`

Besides the checked-out branch, headquarters reports other local branches
(`refs/heads`) that need attention. The table shows only their number in
the Branches column; the detail panel lists them. The State column, the
header counters `1`–`5`, and the sort orders other than `health` keep
referring to the checked-out branch only; the Health column and the health
order count a reported branch as attention. The safe update
also fast-forwards pinned branches that no worktree has checked out; with
`enabled = false`, it updates only the checked-out branch.

| Key | Type | Default | Description |
|---|---|---|---|
| `enabled` | boolean | `true` | `false` reads only the checked-out branch |
| `pinned` | array of strings | `["main", "master"]` | branches that are always evaluated, regardless of `ignore` and `max_age`, and that the safe update fast-forwards when they are not checked out; missing ones are not reported. Names are short, such as `main`; an empty name or one starting with `refs/` is an error |
| `ignore` | array of strings | `[]` | doublestar patterns of branch names that are not reported, for example `"archive/**"` |
| `max_age` | age | `"30d"` | branches whose latest commit is older are not reported; `"0"` disables the age filter |

A branch needs attention if it has no upstream, its upstream is gone, or it is
ahead of or behind its upstream. In a repository without any remote, a branch
without upstream is not reported, because it has nowhere to be published.
Branches checked out in any worktree are not listed because the worktree has
its own row. The marker is shown in the
warning color if at least one branch holds unpublished work (no upstream,
upstream gone, ahead, or missing), otherwise in the behind color.

Ages are a number of days such as `"30d"`, at most `"106751d"`, a Go
duration such as `"36h"`, or `"0"`.

## `[git_client]`

| Key | Type | Default | Description |
|---|---|---|---|
| `command` | array of strings | `["lazygit"]` | executable and arguments; no placeholders, and an argument that looks like one, such as `{path}`, is an error |
| `file_args` | array of strings | preset | arguments directly after the executable on a focused changed file |
| `branch_args` | array of strings | preset | arguments directly after the executable on a focused branch |

`Enter` starts the terminal Git client in the worktree root of the selected
repository; headquarters takes the terminal back when it exits. Any client
that works on the repository in its current directory fits, for example
lazygit, gitui, or tig:

```toml
[git_client]
command = ["tig"]
```

`headquarters --check` warns about a client that cannot be started.
`Enter` on a file or a branch of the focused detail panel (`c`) adds the
arguments of its context, so that the client starts at the matching panel;
on a commit, `Enter` starts the commit viewer. lazygit and
tig, recognized by the base name of the executable, have presets; other
clients, and wrapper scripts with another name, have none:

| Context | lazygit | tig |
|---|---|---|
| `file_args` | `["status"]` | `["status"]` |
| `branch_args` | `["branch"]` | `["refs"]` |

They come before the other arguments of `command`, since tig reads a
subcommand such as `status` only as its first argument; those of
`[diff_renderer]` come last instead, so that they can override an option.
A configured key replaces the preset of its
context, and an empty array turns it off. lazygit selects only the panel,
not the file or the branch. If `command` selects a panel already, such as
`command = ["lazygit", "status"]`, set `file_args = []` and
`branch_args = []`: lazygit takes one panel only and shows its help when
given two.

`[git_client]` configures the program for single-repository work; `[git]`
configures the Git executable that headquarters itself runs.

## `[commit_viewer]`

| Key | Type | Default | Description |
|---|---|---|---|
| `command` | array of strings | required | executable and arguments; `{commit}` is replaced by the full commit ID |

`Enter` on a commit of the focused detail panel (`c`) starts the commit
viewer in the worktree root, like the Git client. This block replaces it
with another program, such as [tig](https://jonas.github.io/tig/); for
other colors or a side-by-side view of the diff,
[`[diff_renderer]`](#diff_renderer) is enough. `headquarters --check` names
a viewer that cannot be started. The command must contain `{commit}`, the
only placeholder, as a complete argument; no shell is involved:

```toml
[commit_viewer]
command = ["tig", "show", "{commit}"]
```

Without this block, headquarters runs `git show --stat --patch` and shows a
merge against its first parent, as the commit box counts it. With
`[diff_renderer]`, the renderer draws the commit, and `$PAGER`, else
`less`, scrolls it. Otherwise the pager is that of `GIT_PAGER`, else
`$PAGER`, else `less`. A pager, external diff, textconv driver, or diff
tool of the repository configuration is never used, by the default viewer
or for the commit box.

If `LESS` is not set, the viewer, default or configured, gets `LESS=RX`.
Git would set `LESS=FRX` for its pager, and `-F` quits at once for a commit
that fits on one screen, before headquarters redraws over it. A `LESS` of
your own is kept; without `F`, short commits stay open, and without `R`,
`less` shows color sequences as text.

A configured viewer has to keep this protection itself. One that runs
`git show` needs `--no-ext-diff`, `--no-textconv`, and
`--no-show-signature`, and sets its pager with `pager.show`, because a
`pager.show` of the repository takes precedence over `core.pager`. delta
reads the configuration of the repository it starts in and runs the
program that `delta.pager` names there, unless `--pager` is given.

## `[diff_renderer]`

| Key | Type | Default | Description |
|---|---|---|---|
| `command` | array of strings | required | executable and arguments of a program that reads a diff on its standard input and writes it as colored text |
| `file_args` | array of strings | `[]` | arguments that follow those of `command` for the diff of one file in the box |
| `fullscreen_args` | array of strings | `[]` | arguments that follow those of `command` when `Enter` shows a commit in the whole terminal |

Without this block, headquarters draws the diffs of changed files and of
commits itself. With it, the renderer draws them, in the same box, which
scrolls and zooms as before, and also the commit that `Enter` shows in the
whole terminal, unless [`[commit_viewer]`](#commit_viewer) names another
program. For example, with
[delta](https://github.com/dandavison/delta):

```toml
[diff_renderer]
command = ["delta", "--paging=never", "--width={width}", "--{background}"]
file_args = ["--file-style=omit"]
fullscreen_args = ["--side-by-side"]
```

The arguments reach the program as they are written; no shell interprets
them. Two placeholders are replaced, also within an argument; other braces,
such as a format of delta with `{nm}`, are passed on as they are:

- `{width}` is the width of the box, or of the terminal for `Enter`, in
  cells. A renderer that ignores it has its lines cut at the edge of the
  box.
- `{background}` is `dark` or `light`, the background of the terminal as
  headquarters determined it at startup.

`file_args` are for what a renderer draws to name the file: the box of a
changed file names it already, while the diff of a commit needs these
headers between its files. `fullscreen_args` are for what needs the width
of the terminal, such as two columns, which are narrow in the box.

The renderer gets the diff as Git writes it without color and must write
and end: an interactive pager does not work, and delta needs
`--paging=never`. Other programs of this kind work as well, such as
`["bat", "-l", "diff", "--color=always", "--style=plain", "--paging=never", "--terminal-width={width}"]`.
A program that expects the colored diff of Git as its input, such as
diff-so-fancy, has little to color.

Of the output for the box, headquarters keeps the text and the colors; every
other escape sequence, such as a hyperlink, is dropped. The renderer starts in the
root directory, so that it reads your Git configuration but not that of
the repository, runs with the timeout of an inspection, and has up to
8 MiB of its output kept. If it cannot be started, fails, or writes
nothing, headquarters draws the diff itself, below a line with the reason;
`headquarters --check` names a program that cannot be started. For `Enter`,
a renderer that cannot be started is left out, and the message of one that
fails is shown in the pager. Without colors, such as with `NO_COLOR`, the
renderer is not run. With a renderer, the line numbers, tints, and marked
words are those that the renderer draws.

## `[ui]`

| Key | Type | Default | Description |
|---|---|---|---|
| `icons` | `"unicode"`, `"nerd"`, or `"ascii"` | `"unicode"` | symbol set; `nerd` requires a Nerd Font and also rounds the ends of badges, panel titles, and keycaps; `ascii` suits limited terminals |
| `view` | `"list"` or `"tree"` | `"list"` | repository view at startup; `v` switches at runtime. After `R`, a changed value takes effect, otherwise the current view is kept |
| `expanded_families` | array of strings | `[]` | families that start expanded in the tree; all others start collapsed. Names match exactly and case-sensitively, an empty name is an error, for example `["Work", "Ungrouped"]`. `h`, `l`, and `z` change the expansion at runtime; after `R`, a changed value resets it, otherwise the runtime expansion is kept. A name that no family carries is shown as a warning, except by `status` and in a scan with `headquarters <path>` |
| `sort` | `"name"`, `"family"`, `"commit"`, `"worktree"`, `"upstream"`, or `"health"` | `"name"` | sort order at startup; `health` puts the most urgent repositories on top. `s` chooses at runtime. After `R`, a changed value takes effect, otherwise the current sort order is kept |
| `detail_panel` | boolean | `true` | show the detail panel at startup; `false` gives its space to the table. `i` hides and shows it at runtime. After `R`, a changed value takes effect, otherwise the current state is kept |
| `recent_commits` | integer, 0–50 | `3` | recent commits of the selected repository in the detail panel; with `1`, only the latest commit is shown and no extra Git process runs. With `0`, the detail panel has no Recent section |
| `incoming_commits` | integer, 0–50 | `10` | incoming upstream commits listed as of the last fetch in the detail panel, the update confirmation, and the operations view; more are summarized as `… and n more`. With `0`, only the counts are shown, the detail panel has no Incoming section, and no extra Git process runs |
| `outgoing_commits` | integer, 0–50 | `10` | outgoing commits, which the upstream lacks, listed in the detail panel for a branch that is ahead or diverged, and in their place the unpublished commits, which no remote has, for a checked-out branch without an existing upstream; more are summarized as `… and n more`. Recent commits listed here are not repeated. With `0`, only the counts are shown, the detail panel has neither section, and no extra Git process runs |

## `[ui.theme]`

`preset` selects a built-in color scheme; the color keys below override
single colors of the preset.

| Preset | Description |
|---|---|
| `headquarters` | the default: `headquarters-dark` or `headquarters-light`, by the terminal background, with the colors listed below |
| `headquarters-dark` / `headquarters-light` | the colors of headquarters, dark / light background |
| `ansi` | the ANSI colors that were the default before 2.0, on the terminal's background |
| `high-contrast` | bright ANSI colors and the terminal's default foreground for secondary text |
| `low-color` | only the eight basic ANSI colors, for limited terminals |
| `monochrome` | no hues; the selected row is inverted |
| `catppuccin` | `catppuccin-mocha` or `catppuccin-latte`, by the terminal background |
| `catppuccin-mocha` / `catppuccin-latte` | Catppuccin, dark / light background |
| `dracula` | Dracula, dark background |
| `gruvbox` | `gruvbox-dark` or `gruvbox-light`, by the terminal background |
| `gruvbox-dark` / `gruvbox-light` | Gruvbox, dark / light background |
| `gruvbox-material` | `gruvbox-material-dark` or `gruvbox-material-light`, by the terminal background |
| `gruvbox-material-dark` / `gruvbox-material-light` | Gruvbox Material, dark / light background |
| `monokai` | Monokai, dark background |
| `nightfox` | `carbonfox` or `dayfox`, by the terminal background |
| `carbonfox` / `dayfox` | Carbonfox / Dayfox of Nightfox, dark / light background; Carbonfox, which has no yellow or orange, takes those of IBM Carbon |
| `one` | `one-dark` or `one-light`, by the terminal background |
| `one-dark` / `one-light` | One Dark / One Light, dark / light background |
| `posterpole` | Posterpole, dark background |
| `tokyonight` | `tokyonight-night` or `tokyonight-day`, by the terminal background |
| `tokyonight-night` / `tokyonight-moon` | Tokyo Night, dark background |
| `tokyonight-day` | Tokyo Night, light background |

The ANSI-based presets (`ansi`, `high-contrast`, `low-color`, and
`monochrome`) follow the terminal's palette and suit light and dark
backgrounds. The other presets use fixed `#rrggbb` colors and look best in
a terminal with true color support; others get the nearest of 256 colors.
They give the states the roles of the headquarters colors, such as green for
clean and up-to-date states, and adjust the colors of their palette where
these are too faint for the view.
`headquarters`, `catppuccin`, `gruvbox`, `gruvbox-material`, `nightfox`,
`one`, and `tokyonight` choose the dark or light variant themselves:
headquarters asks the terminal for its background color once at startup and
keeps the answer for reloads with `R`. A terminal that does not answer, such as tmux without
passthrough, counts as dark; choose the variant explicitly there. Color
keys override both variants.

```toml
[ui.theme]
preset = "gruvbox"
selected_accent = "#fe8019"
```

Colors are ANSI names (`black`, `red`, `green`, `yellow`, `blue`, `magenta`,
`cyan`, `white`, `gray`, `bright-red`, …, `default`), numbers `0`–`255`, or
`#rrggbb`. Unset keys keep their defaults. If the `NO_COLOR` environment
variable is set, no colors are used; every state remains readable through
symbols and text, and badges are bracketed, such as `[✓ clean]`.

Badges in the header and the detail panel have a background tinted with
their state color if the state color and `band` are both `#rrggbb` colors;
otherwise their background is `band`, and without a band they are
bracketed. The ANSI-based presets set `surface`, `band`, and `foreground`
to `default`, so they suit light and dark backgrounds. The other presets
set all three, so that their text stays readable whatever the terminal's
own colors are.

| Key | Default (dark / light) | Used for |
|---|---|---|
| `focus` | `#7aa7ff` / `#2f5fd0` | title of the focused panel, border of dialogs |
| `rule` | `#d6dae4` / `#1d2130` | section rules where no band is drawn, and the rule between panels side by side where no surface is drawn |
| `family` | `#c0a6ff` / `#6b3fc4` | family names, the merge badge of the commit box |
| `selected_background` | `#262c3f` / `#dde3f3` | selected row, background of key hints in the footer and of inactive panel titles |
| `selected_foreground` | `#f2f4f8` / `#1d2130` | names, secondary text, and text in the terminal's default color in the selected row, key hints in the footer, titles of other panels; other semantic colors are kept |
| `selected_accent` | `#7aa7ff` / `#2f5fd0` | cursor of the selected row, marks |
| `header_background` | `#7aa7ff` / `#2f5fd0` | background of the application name |
| `header_foreground` | `#101219` / `#ffffff` | application name |
| `key` | `#7aa7ff` / `#2f5fd0` | key hints, running operations |
| `branch` | `#8fb8ff` / `#2f5fd0` | branch names |
| `clean` | `#79d28f` / `#1f6b35` | clean and up-to-date states |
| `dirty` | `#e6b65c` / `#8a5d00` | modified and deleted entries |
| `ahead` | `#b79cff` / `#6b3fc4` | commits ahead, staged entries |
| `behind` | `#63c7d6` / `#0d6470` | commits behind |
| `success` | `#79d28f` / `#1f6b35` | finished operations and their part of progress bars, confirmations |
| `error` | `#ff7a85` / `#c8243b` | conflicts, divergence, failures |
| `warning` | `#d9c27a` / `#7a5f00` | warnings, stale fetches, remote mismatch |
| `dim` | `#737b90` / `#5b6275` | secondary text and table titles, the running part of progress bars, whose light mixes it into the foreground; known zeros in the count columns are fainter, mixed into the panel background |
| `surface` | `#151823` / `#f7f7f4` | background of the panels; `default` keeps the terminal background |
| `band` | `#1d2130` / `#e9eaf0` | background of the header and footer lines, family rows, and section titles; with `default`, section titles are drawn as rules and family rows have no background |
| `foreground` | `#d6dae4` / `#1d2130` | text without a color of its own on panels and bands; `default` keeps the terminal's foreground |

## `[[launchers]]`

Launchers are the entries of the menu opened with `o`; headquarters has
no built-in entries. `headquarters --check` warns about a launcher whose
program cannot be started.

| Key | Type | Default | Description |
|---|---|---|---|
| `name` | string | required | label in the menu |
| `command` | array of strings | required | executable and arguments |
| `key` | string | none | a letter `a` to `z` or a digit `0` to `9` that starts the launcher in the open menu |
| `detach` | boolean | `false` | `true` starts the program without the terminal |
| `wait` | boolean | `false` | `true` shows the result after the program exits and waits for Enter; not together with `detach` |
| `hosts` | array of strings | every host | offers the launcher only for repositories whose primary remote is on one of these hosts; an empty array is an error |

No shell is involved. Placeholders must be complete arguments, and an
argument that looks like one but is unknown, such as `{brnach}`, is an
error. If a program itself reads such an argument, write it differently,
such as `{ name }` instead of `{name}` for `jq`:

- `{path}` is replaced by the worktree root.
- `{workspace}` is replaced by the repository's `workspace`, or the worktree
  root if none is configured. Use it to open a directory that contains the
  repository, for example `hsm1` for the repository `hsm1/src`.
- `{web_url}` is replaced by the web address of the primary remote. An
  HTTP or HTTPS remote keeps its scheme and port and loses credentials and
  `.git`. For SSH remotes it is the HTTPS address of the remote host and
  repository path, dropping the SSH user and port. This assumes the web
  interface is available on that host at the same path; SSH host aliases
  are not resolved.
- `{commit}` is replaced by the full ID of the focused commit, and
  `{commit_url}` by its page on the host, `{web_url}/commit/{commit}`, the
  path of GitHub, GitLab, and Gitea.
- `{branch}` is replaced by the checked-out branch, for an unborn HEAD the
  branch it will create; `{remote}` by the name of the primary remote; and
  `{upstream}` by the short name of the upstream, such as `origin/main`.
  On a focused branch of the detail panel, `{branch}` and `{upstream}` are
  those of that branch.
  For example, `["gh", "pr", "create", "--web", "--head", "{branch}"]` or
  `["sh", "-c", "git log --oneline \"$1\"..", "sh", "{upstream}"]`.
- `{file}` is replaced by the absolute path of the focused changed file,
  or of the file of a focused commit selected with `l` / `h`, for example
  `["code", "--goto", "{file}"]`. It is always the file in the worktree,
  not the version of the commit, which the commit viewer shows.

The menu shows a launcher's `key` as a keycap before its name; `o` and the
key start it. `j`, `k`, `o`, and `q` are keys of the menu itself, and a
key may belong to only one launcher, unless the launchers are for
different hosts; otherwise the configuration is rejected. A key acts only
in the open menu, never in the main view.

A launcher with `hosts` is offered only for a repository whose primary
remote has its web address on one of these hosts, the host of `{web_url}`;
case does not matter. A repository without such a remote does not offer it.
List host names alone, such as `github.com`: a name with a scheme, a user,
a port, a path, or spaces, such as `https://github.com` or
`github.com:443`, would never match and is an error.
SSH host aliases are not resolved, so list an alias such as `github-work`
itself. Launchers whose host lists have no host in common may share a key,
so that one key starts the pull request launcher of GitHub or the merge
request launcher of GitLab, whichever fits the repository.

A launcher with `{commit}` or `{commit_url}` is listed only in the menu of
a focused commit, and one with `{file}` only in the menu of a focused file
or of a commit with a selected file, after the launchers of the repository
and of the commit; `{file}` together with `{commit}`
or `{commit_url}` is an error. A launcher whose
placeholder has no value names the reason in the menu and cannot run:
`{web_url}` and `{commit_url}` without a remote or a web address,
`{branch}` on a detached HEAD, `{remote}` without a remote,
`{upstream}` without an upstream or when it is gone, and `{file}` on a
deleted file, as the status letters show it, or on a file of a commit that
is not in the worktree, such as one deleted or renamed since. A value with control
characters, or one that starts with `-` and would become an option of the
program, is never passed.

Launchers start in the worktree root, take over the terminal like the Git client,
and the repository is refreshed afterward. A launcher with `detach = true`,
for a graphical program such as a browser or an editor window, starts
without the terminal: headquarters does not wait for it and does not
refresh the repository, and only a failed start is reported. A program
that needs the terminal must not be detached.

With `wait = true`, headquarters writes the result after the program
exits, such as `finished` or `exited with status 1`, and returns to the
dashboard on Enter, so that the output of a program that only prints
stays readable. It waits also after a program was cancelled, for example
with `Esc` in `fzf`.

```toml
[[discovery]]
root = "~/src/hsm1"
max_depth = 1
include = ["src"]
workspace = ".."

[[launchers]]
name = "VS Code"
command = ["code", "--new-window", "{workspace}"]
detach = true
```

### Recipes

These launchers connect headquarters to other tools; each needs the tools
it names. headquarters returns as soon as a command ends, so a command that
only prints and exits needs `wait = true`, as in some examples below.
Placeholders must be complete arguments, so a shell script receives
`{path}` as `$1`: `["sh", "-c", "script", "sh", "{path}"]`.

#### Browser

```toml
# Open the repository and a focused commit in the default browser; on
# macOS, use "open" instead of "xdg-open".
[[launchers]]
name = "Open in browser"
key = "b"
command = ["xdg-open", "{web_url}"]
detach = true

[[launchers]]
name = "Commit in browser"
key = "c"
command = ["xdg-open", "{commit_url}"]
detach = true
```

#### Terminal and files

```toml
# Open a new tmux window in the repository. headquarters stays open in the
# current window; this works only inside a tmux session.
[[launchers]]
name = "tmux window"
command = ["tmux", "new-window", "-c", "{path}"]

# Browse the files of the repository with yazi; quitting yazi returns to
# headquarters.
[[launchers]]
name = "Files"
command = ["yazi"]
```

#### Committing and switching branches

headquarters does not commit, and it switches a branch only to finish a
merged one. For a small change, these launchers do it without opening the
Git client; the second one needs [`fzf`](https://github.com/junegunn/fzf):

```toml
# Commit what is staged, or all changes to tracked files if nothing is.
[[launchers]]
name = "Commit"
command = ["sh", "-c", "if git diff --cached --quiet; then git commit -a -v; else git commit -v; fi"]
wait = true

# Choose a local branch, the latest commit first, and switch to it.
[[launchers]]
name = "Switch branch"
command = ["sh", "-c", '''
branch=$(git for-each-ref --sort=-committerdate --format='%(refname:lstrip=2)' refs/heads |
  fzf --prompt='switch to> ')
[ -n "$branch" ] || exit 0
git switch "$branch"
''']
wait = true
```

- `git commit -v` opens your editor with the diff below the message, so you
  see what is committed. Saving an empty message cancels and leaves the
  index as it was. Hooks and signing work as in a terminal.
- Untracked files are listed in the editor but not committed; stage them
  in the Git client first. If something is staged, only that is committed.
- `git switch` takes uncommitted changes along to the other branch and
  lists the files. It refuses to switch if it would overwrite a change or if
  another worktree has the branch checked out. `Esc` in `fzf` cancels.

#### Pull requests and CI

headquarters shows the local Git state, not pull requests, CI runs, or
reviews, and does not integrate forges itself. Forge CLIs such as
[`gh`](https://cli.github.com/) and [`glab`](https://gitlab.com/gitlab-org/cli)
detect the repository and the checked-out branch in the worktree root, where
launchers start, and use their own credentials:

```toml
# Pull request of the branch in the browser (GitHub CLI): the checked-out
# branch, or the focused branch of the detail panel.
[[launchers]]
name = "Pull request in browser"
key = "p"
command = ["gh", "pr", "view", "--web", "{branch}"]
hosts = ["github.com"]

# Create a pull request for the current branch in the browser.
[[launchers]]
name = "Create pull request"
command = ["gh", "pr", "create", "--web"]

# Pull requests and CI runs of the repository; waits for Enter before
# returning to headquarters.
[[launchers]]
name = "Pull requests and CI"
command = ["sh", "-c", "export GH_PAGER=cat; gh pr status; gh run list --limit 5"]
wait = true

# Follow the checks of the current branch's pull request until they finish,
# then wait for Enter, so the result stays visible.
[[launchers]]
name = "Watch checks"
command = ["gh", "pr", "checks", "--watch"]
wait = true

# Interactive dashboard of pull requests and issues (gh-dash extension).
[[launchers]]
name = "gh-dash"
command = ["gh", "dash"]
```

With `hosts`, launchers for GitHub and GitLab can share a key; each is
offered only for repositories on its host:

```toml
# Merge request of the branch in the browser (GitLab CLI).
[[launchers]]
name = "Merge request in browser"
key = "p"
command = ["glab", "mr", "view", "--web", "{branch}"]
hosts = ["gitlab.com"]

# Merge requests and the pipeline of the current branch (GitLab CLI).
[[launchers]]
name = "Merge requests and CI"
command = ["sh", "-c", "glab mr list; glab ci status"]
hosts = ["gitlab.com"]
wait = true
```

#### Cloning from GitHub

headquarters does not clone repositories, but a launcher can. This one asks
for an owner, a user or an organization; Enter accepts the owner of the
selected repository, or your own account if it has no GitHub remote. You
then pick one of the owner's repositories with
[`fzf`](https://github.com/junegunn/fzf), and it is cloned next to the
selected repository. `Esc` in `fzf` cancels without cloning.

```toml
[[launchers]]
name = "Clone from GitHub"
command = ["sh", "-c", '''
owner=$(gh repo view --json owner --jq .owner.login 2>/dev/null) ||
  owner=$(gh api user --jq .login) || exit 1
printf 'Owner [%s]: ' "$owner"; read -r input
owner=${input:-$owner}
list=$(gh repo list "$owner" --limit 1000 --json nameWithOwner,description \
  --jq '.[] | [.nameWithOwner, .description // ""] | @tsv') || exit 1
repo=$(printf '%s\n' "$list" | fzf --delimiter='\t' --prompt="$owner> " | cut -f1)
[ -n "$repo" ] || exit 0
dest=$(dirname "$1")/${repo#*/}
gh repo clone "$repo" "$dest" && printf 'Cloned to %s; press R to show it.\n' "$dest"
''', "sh", "{path}"]
wait = true
```

Afterward, `R` rebuilds the inventory; the clone appears if it lies below a
`[[discovery]]` root. To clone into a fixed directory instead, replace
`$(dirname "$1")` with it, for example `"$HOME/src"`. Other forge CLIs can
be used the same way.
