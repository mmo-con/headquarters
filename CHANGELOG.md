# Changelog

All notable changes to headquarters are documented in this file. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the
project uses [Semantic Versioning](https://semver.org/spec/v2.0.0.html). The
public interface is the command line, the configuration file, the keys of
the interactive view, and the report of `headquarters status`
([docs/status.md](docs/status.md)); the layout, colors, and messages are
not. Patch releases fix bugs, minor releases add features or deprecate parts
of the interface, and only major releases change or remove them. A
deprecated option keeps working with a warning until the next major
release.

Before 1.0.0, versions 0.1.0 to 0.5.0 were development releases; they are
not listed.

## [Unreleased]

## [5.0.1] – 2026-12-29

### Fixed

- The operations view names a branch that the branch cleanup kept with the
  short reason of the preview, such as `unpushed` or `on server`. It showed
  the start of the full reason, which the selected row still shows below the
  list. During a rebase or bisect, the preview names the reason `rebasing`
  or `bisecting`, like the update, instead of `rebase running` or
  `bisect running`.
- In a terminal with 256 colors, the selected row stands out from the
  surface in every preset with fixed colors. In `tokyonight-day` it had
  the color of the surface, because only the darkest of the greys was
  taken into account for the nearest color. With all 24 greys, the shades
  of surfaces, bands, and selections change there.
- In a terminal with 256 colors, the diff of a file marks added and removed
  lines with `+` and `-` in `headquarters-dark`, `catppuccin-mocha`,
  `dracula`, `gruvbox-dark`, `one-light`, and `tokyonight-night`. They were
  tinted with colors far from those of the preset, such as teal and purple
  in `headquarters-dark`, which are one grey by the corrected distance.
- In a terminal with 256 colors, the `error` color of `one-dark`,
  `catppuccin-latte`, `headquarters-light`, and `tokyonight-day` is a red.
  It was shown as the darkest grey.
- A retry in the operations view (`x`) after a reload of the configuration
  runs with the reloaded configuration, such as a raised `fetch_timeout`,
  `fetch_prune`, or another Git executable. It ran with the configuration
  that the batch started with.
- A repository with another worktree at a path that contains a newline is
  inspected, and its branches are updated and cleaned up. Each of these
  failed with `unexpected git for-each-ref output`, so the repository was
  shown with an error.
- The table shows the whole name of a repository whose name contains a tab
  or a control character. Its column was measured before the character was
  replaced, so the name ended in `…`.
- A line of a diff with a character of several code points, such as `⚠️`,
  an emoji with a skin tone, or a family emoji, fills the box. The tint of
  a changed line ended before the edge, or the line ended in a wrong `…`;
  the output of a diff renderer was filled short of the edge or beyond it.
- A tab in a diff reaches the next tab stop behind a wide or a combined
  character too, such as a CJK character. The stops counted code points
  instead of cells, and differently in the output of a diff renderer.
- The view behind a dialog keeps its columns where the right edge of the
  dialog splits a wide character, such as a CJK character. The rest of
  such a line moved one cell to the left.

## [5.0.0] – 2026-12-18

### Upgrading from 4.x

- `unpublished`, as `is:unpublished` and in `--fail-on` and `states`, also
  matches the checked-out branch: without an upstream in a repository with a
  remote, with a gone upstream, or with commits ahead of its upstream. A
  check for work left behind no longer needs `ahead` and `noupstream`; see
  [docs/status.md](docs/status.md#check-for-work-left-behind).
- `noupstream` no longer matches a detached HEAD; `detached` selects it.
- The `schema` of the status report is 3, since both states changed their
  meaning. Scripts that check the number need the new one.
- `gone` of the upstream of a branch without commits is `null`, as are
  `ahead` and `behind`; see below.
- `r` refreshes all repositories instead of the visible ones; see below.
- A configuration file named with `--config` or `HEADQUARTERS_CONFIG` must
  exist, and `headquarters status` needs a configuration file or a path;
  otherwise they exit with status 2. See below.
- `max_age` above `"106751d"` is a configuration error; see below.
- An empty value of an option or argument, such as `--fail-on ""`, an
  empty path, or `init -o ""`, is a usage error with exit status 2 instead
  of being taken as not given. A script that passes an unset variable must
  leave the option out instead; see below.
- An empty string as the value of `icons`, `view`, `sort`, `untracked`,
  `preset`, or a color of `[ui.theme]` is a configuration error instead of
  the default. Leave the option out for the default.
- An argument of `[git_client]` that looks like a placeholder, such as
  `{path}`, is a configuration error; see below.
- The web address of an `http://` remote, as `{web_url}`, `{commit_url}`,
  and in the copy menu, starts with `http://` and keeps its port, instead
  of `https://` on the HTTP port, which a forge in a home network, such as
  `http://git.local:3000`, does not serve.
- A repository that cannot be read, such as without permission, has the
  `availability` `validation_failed` instead of `not_a_repository` in the
  report of `headquarters status`, and a configured path that leads
  through a file is `missing`; see below.

### Added

- The detail panel lists the unpublished commits of a checked-out branch
  without an upstream, or with a gone one, in a repository with a remote:
  the commits that no remote-tracking ref has, under `Unpublished` in the
  place of `Outgoing`. Before, all its commits stood under `Recent`, those
  that a remote has and those that exist only here alike.
  `[ui].outgoing_commits` limits this list too.
- The commit lists mark a merge with `◆` and other commits with a dim `○`
  (`M` and `.` with the `ascii` icon set), and the box of a merge says that
  its diff is everything the merge brought in, so that it is not taken for
  a separate change beside the commits it merged.
- The box of a commit names its parents by their short IDs, in Git's
  order, so that the first parent of a merge, against which its diff is
  read, and the merged commit can be told apart; a root commit says that
  it has none.
- The copy menu of a commit offers its web page (`w`), and the copy menu of
  a branch its upstream (`u`) and the full ID of its latest commit (`c`);
  without a value, they name the reason, as the launcher menu does.
- The file of a commit selected with `l` / `h` can be copied as a path,
  relative (`p`) or absolute (`f`), and the launcher menu offers the
  launchers with `{file}` for it, if the file is in the worktree.
- `f`, `u`, and `d` in the focused detail panel fetch, update, and clean up
  the repository shown, also while others are marked, and `b` opens the
  operations view; closing a confirmation or the view returns to the item.
- `headquarters status --fail-on` names each matching repository on standard
  error with the matched states and the reason of an error, such as a failed
  fetch. The report and the exit status are unchanged. A cron job that
  discards only standard output now gets mail for a match; see
  [docs/status.md](docs/status.md#check-periodically).
- Recipes in [docs/status.md](docs/status.md#recipes) that list your own
  recent commits in all repositories and search the files of the
  repositories that match a filter.
- The states `conflict`, `operation`, and `detached` for `is:` in the filter
  and for `--fail-on` select unresolved conflicts, an operation in progress
  such as a forgotten bisect, and a detached HEAD. `is:unknown` selects what
  `--fail-on unknown` already did. The report lists the new states in
  `states` and `summary.states`; its `schema` number is unchanged.

### Changed

- Relative ages have no blank between number and unit and write minutes
  as `m`, such as `45m`, `15h`, `21d`, or `3mo`, so that the Age column and
  the ages of commit lines take four cells instead of six. The ages of
  fetches and branches use the same scale, such as `3mo ago`, where they
  showed a date after two months.
- An argument of `[git_client]` that looks like a placeholder, such as
  `{path}`, is a configuration error, as for launchers; the Git client has
  no placeholders and got it as text.
- `r` in the table refreshes all repositories, also those hidden by a
  filter, a chosen family, or collapsed families, so that the table, the
  family rows, and the header counters are current after a fetch by
  another tool. It no longer names `z` or `Esc` instead.
- The footer of the table offers `d` beside the other keys of marks, and
  `o` on a repository whose launcher menu has entries. Both give way first
  when the footer is too narrow.
- The names of healthy repositories in the table are dim, so that the rows
  that need attention stand out. A repository whose state is unknown keeps
  its name plain.
- The last column of the table is titled `Age` instead of `Commit`, since
  it shows the age of the latest commit. The sort order keeps its name
  `commit`.
- Commit lines leave out the author, so that more of the subject fits; the
  boxes of a commit and of a branch name the author. The subjects of the
  lists start in one column also where Git abbreviated an ID further.
- The question of the branch cleanup names the repository when all branches
  to delete belong to one, such as `Delete 2 merged branches in api?`.
- `f` and `F` no longer open the operations view: the table stays active,
  the footer shows the progress, and a message reports the result, after a
  failure with a pointer to `b`, which opens the view.

### Fixed

- Without colors (`NO_COLOR`), the progress bar of a batch that had just
  started looked finished, since running rows differed only by color. They
  are now drawn with `▒` (`:` with the `ascii` set), between finished and
  queued rows.
- After a failed fetch, a new start showed the repository as just fetched,
  since Git touches `FETCH_HEAD` then too. Its fetch is now stale, in the
  dashboard, for `is:stale`, and in the report of `headquarters status`, and
  the detail panel says `not completed`. This also finds a background fetch
  by another tool that fails, such as with expired credentials.
- A failed fetch showed `git exited with status 128` in the operations view
  and the detail panel, cut off before the cause. Errors now consist of the
  message of Git or SSH, and a long one keeps its end, such as `Could not
  resolve host`. `headquarters status` reports the message alone as well.
- Without a configuration, the dashboard pointed to `examples/config.toml`,
  which an installation does not have. It now names `headquarters init`.
- Errors of SSH, such as `Permission denied (publickey).`, ended with a
  replacement character.
- The program crashed when the family picker was confirmed after a reload
  with fewer families had arrived behind the quit confirmation.
- An open launcher menu, copy menu, or error view acted on the next
  repository or item when an inspection removed its own from a filtered
  list, such as a launcher started in another repository than the one the
  menu was opened for. The menu now closes with a message that names the
  repository.
- A cancelled or timed-out Git process left a child behind that ignores
  `SIGTERM`, such as a credential helper or an SSH wrapper, without a
  limit. The rest of its process group is now killed after the grace
  period of 3 seconds, as for Git itself.
- A change in a submodule whose name is not valid UTF-8 was missed in a
  UTF-8 locale, so that the repository was reported as clean. `.gitmodules`
  is now read without a regular expression.
- Empty values passed as not given, as an unset variable in a script gives
  them: `headquarters status --fail-on ""` checked nothing and exited with
  0, an empty path scanned the current directory, `--config ""` used the
  default configuration file, and `init -o ""` printed the configuration
  instead of writing it. Each is now a usage error with exit status 2 that
  names the option or the empty path.
- `${}` in a path or a command of the configuration was dropped, so that
  `root = "${}/src"` became `/src`. A reference without a name is now a
  configuration error.
- With `follow_symlinks = true`, discovery could lose a repository that it
  finds without: a symbolic link that reached a directory before its direct
  path, in the order of names, hid it there, where the repository was then
  deeper than `max_depth` or did not match `include`. Only links to a
  directory above them now count as loops.
- Output of `git status` that headquarters does not fully understand, such
  as empty output of a `git.executable` or a status letter of a newer Git,
  could yield a clean worktree. It now fails the inspection, and the state
  stays unknown.
- A branch without commits whose upstream is configured, such as in a
  clone of an empty remote, counted as having a gone upstream: as
  `noupstream`, with the health `attention`, and with `"gone": true` in the
  report of `headquarters status`, also after someone had pushed to it.
  Git compares such a branch with nothing, so `gone`, `ahead`, and `behind`
  are now `null` for it, and the sort order by upstream puts it with the
  repositories without an upstream.
- Without colors, as with `NO_COLOR`, the selected entry of a dialog, the
  focused item of the detail panel, and the selected file of a commit could
  not be seen. They are now in reverse video.
- A launcher with `{path}` or `{workspace}` received a control character
  of a directory name; it now names the reason in the menu and does not
  run, as for the other placeholders.
- `$NAME` without braces as the executable of `[git]` or of a `command`
  was accepted and failed only when the program started; it is now a
  configuration error, as in paths. `${NAME}` that names a program without
  a slash, such as `${EDITOR}`, is looked up in `PATH` instead of next to
  the configuration file.
- A configuration file named with `--config` or `HEADQUARTERS_CONFIG` that
  does not exist was read as an empty configuration, so that
  `headquarters status --fail-on …` passed with an empty report after a
  typing error. It is now an error with exit status 2, as is
  `headquarters status` without a configuration file and without a path.
- `e` was ignored while the detail panel had the focus, although the panel
  names it for an error. It now opens the error view of the repository, and
  closing it, or a fetch in the terminal with `t`, returns to the item.
- `e` on a family row of the tree opened an empty dialog. It now lists the
  errors of the matching repositories of the family, and the footer offers
  `e` there if they have any. Without errors, or with an empty table, the
  dialog says so.
- `o` on a family row or in an empty table did nothing; it now says that a
  repository has to be selected.
- The recipe for work left behind, the cron entry, and the examples of
  `headquarters status --fail-on` in the README and
  [docs/status.md](docs/status.md#check-for-work-left-behind) missed a
  checked-out branch that was never pushed and commits on a detached HEAD.
  The recipe and the cron entry now check
  `dirty,unpublished,detached,stashed,operation,unknown`, which with the new
  meaning of `unpublished` also covers those, and stop for an unfinished
  operation. If you copied one of them, use the new list.
- An invalid duration or age in the configuration, such as
  `fetch_timeout = "10"`, did not name its option, and the check of the
  file stopped there. The error now names the option, such as
  `[git].fetch_timeout`, and comes with the other errors of the file.
- `max_age` above `"106751d"` overflowed into an arbitrary age, such as
  about 25 minutes for `"213504d"`. It is now a configuration error.
- A remote with a query or a fragment, such as `https://host/a/b.git?x=1`,
  gave a `{commit_url}` with `/commit/…` after the query, and a remote of a
  remote helper, such as `ext::sh -c …`, was read as `host:path` and gave a
  web address. The query and fragment are now dropped, and such a remote
  has no web address.
- A configured repository or its `.git` entry that could not be read, such
  as without permission, was reported as `not a repository` without the
  cause. It is now `validation failed` with the error.
- Discovery skipped a directory at the depth limit whose `.git` entry
  could not be read, such as without permission, without a warning, so a
  repository there was missing from the dashboard unnoticed. It now warns
  and names the directory, as it does one level higher.
- If another program switched the branch during an inspection, the
  latest commit could belong to the new branch while the old one was
  shown. It is now always the commit of the branch shown.
- With Git older than 2.35, a failed count of stash entries replaced an
  earlier error of the same inspection, such as one reading the fetch
  time. The first error is now kept.
- A submodule with a conflict and changes in its worktree counted as
  modified besides the conflict, while `git status` reports only the
  conflict.
- A repository whose main worktree was never fetched counted as never
  fetched, and as `stale`, also if the fetch time of a linked worktree
  could not be read, although that one may hold a fetch. Its state is now
  unknown: the health is unknown, `is:unknown` and `--fail-on unknown`
  match it, and the report of `headquarters status` has `known: false`.
- A marker of an operation in progress that could not be checked counted
  as no operation. The inspection now fails with the error, and the
  operation stays unknown.
- `headquarters init` left out a repository inside another repository
  without a word when Git failed to validate it, such as after a timeout.
  It now names it in a warning, as it does for the other repositories.
- `headquarters init` wrote the submodules of a linked worktree as nested
  repositories, commented out. It now skips them, as it does the
  submodules of the main worktree.
- `headquarters init` wrote absolute paths instead of `~/…` when `HOME`
  leads through a symbolic link, such as `/home` to `/var/home` on Fedora
  Silverblue.
- `headquarters init --force` replaced a file with mode `0600` by one that
  every user can read. The replaced file now keeps its mode.
- Ctrl+C did not end `headquarters status` while a discovery root did not
  respond, such as one on an unreachable network mount: it waited for the
  deadline of the discovery, 105 seconds by default, and then warned that
  the discovery had stopped at it. It now ends at once, without that
  warning.
- A diff renderer that is a wrapper script left its children running when
  it timed out, and they could read from the terminal while the dashboard
  owned it. The renderer now runs in a session of its own, and a timeout
  kills its whole process group. A renderer that exited successfully while
  a child of it kept its output open no longer loses that output.
- A failed write to standard output, such as to a full disk, went
  unreported: `--version` and `--check` exited with 0, and `init` with 1
  without a message. All three now exit with 1 and name the error, as
  `headquarters status` does.
- After `J` or `K` onto a repository whose commit lists were already read,
  the focus kept waiting for a read of the repository left, up to the
  inspection timeout, before it followed a change of the lists. Moving on
  now cancels such a read, also of the details and the diff of a commit.
- In the selected row, the `–` of a known zero kept its faint color on the
  selected background and could hardly be told from an empty cell. It now
  takes the selected foreground there.
- A change of the line end alone, such as `foo␍` to `foo`, showed two
  lines that look the same when the old version of the file ended without
  a newline. It is now marked with `␍`, as elsewhere.
- The last operation of a repository in the error view was green when it
  was cancelled, as if it had succeeded. It now has the color of its
  status, as in the operations view.
- The operations view and the quit confirmation counted the branches of a
  branch cleanup, and the pinned branches of an update, as repositories.
  They now count them as branches.
- Each failed reload of the configuration added its error to the
  warnings again. The warnings now hold the error of the last one.
- An update whose repositories all left the inventory during its fetch,
  such as after a reload, reported "all 0 repositories are up to date".
  It now says that nothing is left to update.
- Messages about an update or a branch cleanup to try again named the key
  that starts it for the selection, such as `press u to try again`, also
  after `U` or `D`. They now name the action instead, such as
  `update again`.
- Behind the quit confirmation opened while a filter was typed, such as
  `is:d`, the next inspection applied the unfinished filter and emptied
  the table, which stayed empty after `Esc`. The filter being typed now
  keeps its rows behind the confirmation too.
- An update that started behind the quit confirmation, opened in the
  operations view during the fetch of the update, kept the row selected
  before. The view now selects the first row of the update, as it does
  without the confirmation.

## [4.2.0] – 2026-12-15

### Upgrading from 4.1

- After a filter typed with `/`, `f`, `u`, and `d` without marks act on the
  matching repository under the cursor, not on the matches of a family.
  To reach those, use `F`, `U`, or `D`, a quick filter such as `2` on the
  family row, or `[` to go to the family row.

### Added

- The copy menu of a commit offers its message (`m`) and the body of the
  message (`b`), with their line breaks. The copy menus of a commit and of a
  changed file offer the diff (`d`), on a commit that of the file selected
  with `l` and `h` if there is one.
- The theme presets `gruvbox-material-dark` and `gruvbox-material-light`,
  `carbonfox` and `dayfox` of Nightfox, and `posterpole`, and the families
  `gruvbox-material` and `nightfox`, which choose the dark or light variant
  by the terminal background. Carbonfox, which has no yellow or orange of its
  own, takes those of IBM Carbon for changed worktrees and warnings.

### Fixed

- The column between the table and the detail panel has the color of the
  header and the footer in the presets with fixed colors. It showed the
  terminal's background, which drew a dark bar between the panels of a light
  preset in a dark terminal, or the reverse, and nothing where the terminal
  had the color of the panels.
- The message of a commit written with CRLF line ends no longer shows `�`
  at the end of each line in the box of the commit.
- The box of a commit shows its current refs after a refresh. Tags,
  branches, and remote-tracking branches created or moved since the commit
  was first shown, for example by a fetch or in the Git client, appeared
  only after `R` or a restart.
- The branch cleanup preview opened with `D` names `F`, not `f`, as the key
  that fetches its repositories, and `D` as the key that opens it again when
  a new inventory closed it.
- The keys for the visible repositories, `F`, `U`, `D`, `a`, and `r`, say why
  they do nothing with all families of the tree collapsed, or with a filter
  that matches nothing, and name the key that helps, instead of `no
  repository selected`, `refreshing 0 repositories`, or no message. The footer
  no longer offers `f`, `F`, `u`, and `U` when they have no repository to act
  on.
- The help names the files and branches that `c` and `Tab` reach in the
  detail panel besides the commits, and that `Shift+Tab` leads to its last
  list.
- The question of the update confirmation names the number of pinned branches
  besides that of the repositories, so that it matches the counts below it.
- The cursor goes to the first repository that a text filter finds, unless
  its own repository matches. In the tree it stayed on the family row, where
  `Enter` collapsed the family and hid the match, and in the list it could
  end on the last match. Without marks, `f`, `u`, and `d` after a filter typed
  in the tree therefore act on that repository, not on its family. `Esc` in
  the prompt returns to the row where `/` was pressed.

## [4.1.0] – 2026-12-13

### Added

- `l` and `h` in the focused detail panel select the next and the previous
  file of a commit, whose diff the box then shows alone, below the list of
  files; `h` before the first file shows the diff of the whole commit
  again. `→` and `←` act like `l` and `h`. A commit of many files is read
  file by file without the commit viewer.

### Changed

- The help view opens with the keys that act where it was opened, those of
  the table or those of the focused detail panel, which fit a terminal of
  120×30 without scrolling. All keys and the legend of the symbols, which
  took a third of its length, are pages of their own. `Tab` and
  `Shift+Tab` turn the pages; the title names the page shown and the footer
  the next one. The footer of the main view names the key `? keys` instead
  of `? all keys`.

### Fixed

- Launchers, the Git client, the commit viewer, and the interactive fetch
  get the worktree root as `PWD`, and the diff renderer the root directory.
  They inherited the `PWD` of the directory headquarters was started in, so
  that a program that trusts `PWD`, such as yazi, started there.

## [4.0.0] – 2026-12-13

### Upgrading from 3.x

Several configuration keys are renamed or removed, so most configuration
files have to be adapted. The error at startup names the line of a value of
the wrong type, such as the `command` of `[git_client]`, and then every
unknown key.

- Remove `version`.
- An argument of a launcher or of `[commit_viewer]` that looks like a
  placeholder but is unknown, such as `{brnach}`, is an error, and so is a
  `[commit_viewer]` without `{commit}`. Write an argument of this form that
  the program itself reads, such as `{name}` for `jq`, as `{ name }`.
- `include = []` in `[[discovery]]` is an error instead of including
  everything; leave the key out for that.
- In `[[repositories]]`, `expected_url` replaces `remote`, and
  `primary_remote` replaces `remote_name`.
- `expected_remote.url` in the report of `headquarters status` is `null` for
  an entry with `primary_remote` but without `expected_url`, so `schema` is
  2; no other field changed. The recipe
  `headquarters-record` in [docs/status.md](docs/status.md) skips such an
  entry if it is missing; update a copy of it.
- In `[ui]`, `recent_commits` replaces `detail_commits`.
- In `[ui.theme]`, `focus` replaces `active_border`, `rule` replaces
  `inactive_border`, and `family` replaces `title`. The colors are unchanged.
- The preset `default` in `[ui.theme]` is called `headquarters`, its other
  name until now. It remains the one that applies without `preset`.
- `[git_client].command` is an argument array like every other `command`,
  and `args` is gone: `command = "tig"` with `args = ["--all"]` becomes
  `command = ["tig", "--all"]`.
- `[git_client].enabled` is removed. With `false`, `Enter` reported an error
  instead of starting the client, as it does without an installed client.
- `[lazygit]`, renamed to `[git_client]` in 2.0.0, is reported like any other
  unknown block, without the hint at the new name.
- If `command` in `[git_client]` selects a panel of lazygit, such as
  `["lazygit", "status"]`, set `file_args` and `branch_args` to `[]`:
  `Enter` on a focused file or branch adds a panel of its own.
- Replace a `[commit_viewer]` that runs delta, as the documentation showed
  it, with `[diff_renderer]`. With `sh -c` and `delta --paging=always`, the
  repository configuration could start a program.
- In the focused detail panel, `PgDn` / `PgUp` scroll the box of the item
  instead of moving by a page of commits; `[` / `]` jump between the lists.

### Added

- Launchers get the placeholders `{branch}`, the checked-out branch,
  `{remote}`, the name of the primary remote, and `{upstream}`, the short
  name of the upstream, for example for
  `gh pr create --web --head {branch}`. A launcher whose placeholder has
  no value, such as `{branch}` on a detached HEAD, or a value that starts
  with `-`, names the reason in the menu ([#195](https://github.com/mmo-con/headquarters/issues/195)).
- `hosts` offers a launcher only for repositories whose primary remote is
  on one of the listed hosts, such as `gh` launchers for `github.com` and
  `glab` launchers for `gitlab.com`; launchers for different hosts may
  share a key. A host with a scheme, user, port, path, or spaces is a
  configuration error, since it would never match, and so is an empty list
  ([#194](https://github.com/mmo-con/headquarters/issues/194)).
- `wait = true` lets a launcher in the terminal show the result of its
  program, such as `exited with status 1`, and wait for Enter before the
  dashboard returns, instead of a shell that ends with
  `printf 'Press Enter to return'; read -r _`. The recipes use it
  ([#193](https://github.com/mmo-con/headquarters/issues/193)).
- The detail panel lists the changed files of the worktree in a *Changes*
  section before the commits, with the status letters of
  `git status --short`, a rename as `old → new`, and submodules marked. It
  lists up to 50 entries, conflicts first; the counts stay exact, and
  `+N more` names the rest. The list comes from the status run of the
  inspection and starts no Git process
  ([#192](https://github.com/mmo-con/headquarters/issues/192)).
- `c` and `Tab` also focus the changed files and the other branches of the
  detail panel. The box of a file shows its full path and the state of the
  index and the worktree in words, the box of a branch why it is listed;
  `Enter` opens the Git client, `y` copies the path or the name
  ([#197](https://github.com/mmo-con/headquarters/issues/197)).
- `J` and `K` in the focused detail panel step to the next or previous
  repository of the table and keep the focus in the same list, so that,
  for example after `is:dirty`, the changes of one repository after the
  other can be read; when a repository leaves the list, such as once its
  changes are committed, the focus moves on to the next one. `r` inspects
  the repository of the panel again
  ([#198](https://github.com/mmo-con/headquarters/issues/198)).
- The box of a focused changed file shows its diff against HEAD, read
  with one Git process when the focus rests on the file, colored and
  tinted by headquarters, with the line numbers of the new file, and cut
  at 2000 lines or 1 MiB; `i` hides the
  detail panel there too, so that the box of a file or a commit takes the
  whole main area
  ([#199](https://github.com/mmo-con/headquarters/issues/199)).
- `[diff_renderer]` lets a program such as delta draw the diffs of files and
  commits in the box: `command` reads the diff on its standard input and
  writes colored text, with `{width}` and `{background}` in its arguments,
  and `file_args` follow for the diff of one file. Only its colors pass;
  if it fails, headquarters draws the diff itself and names the reason.
  The commit that `Enter` shows in the whole terminal is drawn the same
  way, with `fullscreen_args`, such as `--side-by-side`, and scrolled by
  `$PAGER` or `less`; a `[commit_viewer]` is needed only for another
  program, such as `tig`.
- The diffs of files and commits mark the changed words of a line: where
  a removed line and the added line that replaces it share at least half
  of their words, the words that differ stand on a stronger tint, or in
  reverse video in a theme without tints.
- The box of a focused commit shows the diff of the commit below the list
  of its files, a section per file, drawn and cut like the diff of a
  changed file and read with one more Git process when the focus rests on
  the commit; a merge is shown against its first parent. `Enter` still
  opens the commit viewer.
- `{file}` in a launcher is the absolute path of the focused changed file,
  such as `["code", "--goto", "{file}"]`; such a launcher is offered only
  on a focused file and names the reason on a deleted one. On a focused
  branch, `{branch}` and `{upstream}` are those of that branch, for
  example for `gh pr view --web {branch}`
  ([#201](https://github.com/mmo-con/headquarters/issues/201)).

### Changed

- `[ui].recent_commits` accepts 0 to 50 like `incoming_commits` and
  `outgoing_commits`, instead of 1 to 20; `0` leaves the list out of the
  detail panel.
- `primary_remote` chooses the primary remote of a repository on its own;
  `remote_name` had no effect without `remote`. If the named remote does not
  exist, the repository shows a remote mismatch, because the primary remote
  then falls back to `origin`.
- From 150 columns, the focused detail panel keeps the repositories in
  view: the table shrinks to a rail with the health symbol and the name of
  each row, followed by the panel and the box of the item, so that `J` /
  `K` show where they are in the collection. On a narrower terminal, the
  box takes the place of the table as before, and a line above it names
  the repository, its position, and the repositories that `K` and `J`
  lead to; the zoomed box has this line at every width.
- The box of a focused file, commit, or branch scrolls beside the detail
  panel: `PgDn` / `PgUp` by a page, `Ctrl+D` / `Ctrl+U` by half a page. A
  box with more lines ends with their number and `PgDn scrolls`. `PgDn` /
  `PgUp` no longer move the focus by a page of items; `[` / `]` jump
  between the lists. The commit box shows every changed file and the whole
  message instead of shortening them.
- `Enter` on a file or a branch of the focused detail panel opens the Git
  client at its panel: lazygit with `status` or `branch`, tig with
  `status` or `refs`. `file_args` and `branch_args` in `[git_client]`
  replace these presets or set arguments for other clients. A
  configuration whose `command` selects a lazygit panel already, such as
  `["lazygit", "status"]`, sets both to `[]`
  ([#200](https://github.com/mmo-con/headquarters/issues/200)).
- The footer hint `c commits` reads `c inspect`, and the help names the
  keys of the focused panel "Items of the detail panel"
  ([#197](https://github.com/mmo-con/headquarters/issues/197)).
- The detail panel has its sections in the same order for every
  repository, by the risk of losing work: changes, outgoing commits, other
  branches, incoming commits, and recent commits. A list without entries
  is left out as before, but one whose state is unknown is named, such as
  `Changes ?`. The worktree and stash lines are always shown. The list titles are
  shorter: *Outgoing*, *Branches*, *Incoming*, and *Recent*. In a small
  panel, the repository section gives way first, then the lists are
  shortened, the changes last; titles stay. `c` and `Tab` start at the
  newest outgoing commit
  ([#196](https://github.com/mmo-con/headquarters/issues/196)).

### Fixed

- A configuration value of the wrong type is reported with its key and the
  expected type, such as `[git_client].command must be an array of strings,
  not a string`, instead of the Go types of the loader.
- `headquarters --check` names a `[commit_viewer]` that cannot be started,
  like the other configured programs.
- The documentation no longer shows delta as a `[commit_viewer]`. The
  example with `sh -c` and `delta --paging=always` let the repository
  configuration start a program: delta runs the `delta.pager` that it
  finds in the repository. Replace a copy of it, and the one with
  `pager.show`, with `[diff_renderer]`.

## [3.0.1] – 2026-12-13

### Fixed

- The branch cleanup keeps a branch that is a symbolic ref to another
  branch with the reason `alias of …`. It deleted the branch that the alias
  points to, which the preview did not name.
- The safe update no longer fast-forwards a pinned branch that is such an
  alias. It moved the branch that the alias points to, even while it was
  checked out, so that the incoming changes showed as staged reversals.

### Security

- The inspection, also at startup and in `headquarters status`,
  no longer runs a clean filter of the repository configuration whose name
  is empty, as in `[filter ""]`, or not valid UTF-8. Filters with other
  names were already disabled.
- The inspection, also at startup and in `headquarters status`,
  no longer contacts the server for an object that a partial clone lacks,
  which started the transport of the repository configuration, such as
  `core.sshCommand`. A renamed and edited file whose old content is missing
  counts as an added and a deleted file.

## [3.0.0] – 2026-12-12

### Upgrading from 2.x

- The launcher menu no longer has the built-in entry *Open remote in
  browser*, and `o` on a focused commit opens the launcher menu instead of
  the commit page. Add launchers for both, for example
  `command = ["xdg-open", "{web_url}"]` and
  `command = ["xdg-open", "{commit_url}"]` with `detach = true`; see
  [docs/configuration.md](docs/configuration.md).
- Scripts that read `commit_time` of the other branches in the report of
  `headquarters status` read `commit.time` instead: the entries of
  `branches` have a `commit` like `head.commit`. The `schema` number stays
  1.
- `remote.url` in the report no longer contains `***@` in place of the user
  information of an HTTP(S) URL; the user information is left out.
- `headquarters status --filter` with a `family:` token that no repository
  belongs to exits with status 2; it reported no repositories and exited
  with status 0. Check the family names in scripts.

### Added

- Launchers get the placeholders `{web_url}`, the HTTPS address of the
  primary remote, and `{commit}` and `{commit_url}` of the focused commit.
  `o` on a focused commit opens the launcher menu, which lists the
  launchers with a commit placeholder after those of the repository.
- `detach = true` starts a launcher without the terminal, for graphical
  programs such as a browser or an editor window: headquarters neither
  waits for it nor refreshes the repository afterward.
- A launcher's optional `key`, a letter or a digit, starts it in the open
  launcher menu, so `o` and the key start any launcher. The copy menus
  copy with fixed keys: `p`, `b`, `u`, and `w` on a repository, and `c`,
  `s`, `t`, `r`, `a`, `n`, and `e` on a commit. The sort, launcher, and
  copy menus show the keys as keycaps.
- `headquarters status` reports `store`, the common Git directory, and
  `linked` for a linked worktree, so that scripts can tell the worktrees
  of one repository from separate clones.
- The report of `headquarters status` lists every remote in `remotes`, as
  the detail panel does; `remote` stays the primary one.
- The report of `headquarters status` names the remote that the
  configuration expects in `expected_remote`, also for a missing entry.
- The report of `headquarters status` counts the submodules whose only
  change is their commit in `worktree.submodule_commits`.
- `worktree.untracked_mode` in the report of `headquarters status` says
  whether untracked files are checked, which explains an `untracked` of
  `null`. Every `null` of the report is now explained by `known` or by
  another field; see [docs/status.md](docs/status.md).
- `[ui].detail_panel = false` starts with the detail panel hidden; `i`
  shows it as before.
- The branch cleanup (`d`, `D`) also deletes a merged branch that is still
  checked out, for example after its pull request was merged: it
  fast-forwards the local default branch, switches the worktree to it, and
  then deletes the branch. The preview lists such a branch with
  `after switch`; a worktree with changes to tracked files or an operation
  in progress keeps its branch, and so does a partial clone.

### Changed

- `headquarters status --filter` inspects only the repositories that can
  match the name, `family:`, and `path:` tokens, and the other worktrees of
  their stores, so a check of one family starts far fewer Git processes.
  The report is unchanged.
- `remote.url` in the report of `headquarters status` leaves out the user
  information of HTTP(S) URLs instead of replacing it with `***@`, so that
  the URL can be passed to Git or a browser.
- The other branches in the report of `headquarters status` have their
  latest `commit` with hash, author, subject, and time, like `head.commit`,
  instead of only `commit_time`.
- On a narrow detail panel, such as beside the table from 130 to about 160
  columns, commit lines show only the start of the author's name, such as
  `Sam…`, so that the subject keeps 8 more cells.
- Without a launcher for the repository or the commit, `o` names
  `[[launchers]]` in the configuration instead of opening a menu.
- The theme presets other than `headquarters` give the states the roles of
  the headquarters colors: clean and up-to-date states are green instead of
  dim, ahead is purple or magenta instead of the green of success, and
  behind is cyan. The light presets and a few colors of the dark ones are
  adjusted to the contrast of the headquarters colors, so that badges stay
  readable; Gruvbox Light shows dirty entries in orange.
- The `high-contrast` preset selects rows on bright black instead of blue,
  which many terminal palettes show so light that the white text of the
  row was hard to read.

### Removed

- The built-in launcher entry *Open remote in browser* and the commit page
  on `o`; launchers with `{web_url}` and `{commit_url}` replace them.

### Fixed

- The update confirmation states how many repositories and pinned branches
  are updated, blocked, or up to date. In a low terminal or with many
  repositories, the list showed only the first rows, and nothing said that
  others are blocked. The list now takes room from the incoming commits
  before rows are hidden, and the rows stay under the title of their group
  when the list scrolls, also in the branch cleanup confirmation.
- `headquarters status --filter` with a `family:` token that no repository
  belongs to, such as a mistyped family or the first word of a family name
  with a space, exits with status 2 and names the families; it reported no
  repositories and exited with status 0, so that a `--fail-on` check
  passed without checking anything.
- A repository whose fetch time cannot be read, for example because
  `FETCH_HEAD` is not accessible, fails its inspection with the reason;
  `headquarters status` reported it with `known: true` and `last_fetch:
  null`, like a repository that was never fetched.
- Section titles drawn as rules, in the presets without a band such as
  `ansi`, are in the foreground color; they were bright white, which a light
  terminal background hid.
- The title of an inactive panel is in the selected foreground, like the
  key hints; in the presets other than `default` its color was hard to read
  on the selection background.

## [2.2.0] – 2026-12-08

### Upgrading from 2.1

- The help view closes only with `?`, `q`, or `Esc`; other keys no longer
  close it, and `Space`, `g`, `G`, `PgDn`, and `PgUp` page through it.

### Added

- The commit box shows the full commit ID, the author's email, and the
  author time, and the committer and the commit time where they differ,
  as after a rebase or a squash merge on a forge. `y` also copies the
  author as `Name <email>`, the name, or the email.
- `y` in the commit box copies a reference to the commit as
  `git log --format=reference` writes it, such as
  `e6b0da3 (docs: add a recipe, 2026-12-08)`, for citing it in a commit
  message or an issue.

### Changed

- The detail panel lists the repository section after the status and
  before the commit lists, without the family and the source, which the
  table and `--check` show. In a small panel, the other branches and then
  the repository section give way before the commits.
- Commit lines in the detail panel, the update confirmation, and the
  operations view show the subject before the author and the age, which
  stand in columns at the right edge.
- The dashboard builds only the table rows on screen and counts the
  quick filters in one pass, so that a large inventory stays responsive:
  with 2000 repositories, a frame takes about a tenth of the time and a
  fortieth of the memory.
- The help view scrolls by page with `PgDn`, `PgUp`, and `Space` and to
  its ends with `g`, `G`, `Home`, and `End`, and its bottom border names
  the lines shown when it is longer than the screen. Only `?`, `q`, and
  `Esc` close it; other keys no longer do, so that paging does not close
  it by accident.
- The launcher menu without configured launchers points at
  `[[launchers]]` in the configuration, and the help names every key of
  the sort menu.

### Fixed

- The footer keeps `?` beside a message and the progress of a batch, and
  a dialog keeps the key that closes it. Hints that do not fit are left
  out whole instead of cut off, in every view; a message is shortened
  first.
- The error view wraps long lines instead of cutting off the cause of an
  error, such as a host that Git could not resolve, and scrolls with `j`,
  `k`, `PgDn`, `PgUp`, `g`, and `G` when it is longer than the screen; its
  bottom border names the lines shown. The operations view wraps the
  output of a failed row as well.
- In a CJK locale, such as `ja_JP.UTF-8`, the columns after the counts and
  the health column no longer shift against their titles: symbols such as
  `–` and `●` take one cell everywhere.
- `c` in the operations view, pressed again while the fetch of a cancelled
  update still runs, reports that it cancels the batch.
- While a filter is typed, a state, family, branch, or path token that is
  not finished, such as `is:d` on the way to `is:dirty`, no longer hides
  every repository; it filters once it can match.

## [2.1.0] – 2026-12-06

### Upgrading from 2.0

- A plain filter token, in the dashboard and in
  `headquarters status --filter`, matches only the repository name. Scripts
  that select the repositories below a directory with a plain token, such
  as `--filter projects`, use `--filter path:projects` instead.

### Added

- The title line of the repository panel names the sort order, such as
  `by health`, unless the repositories are sorted by name.
- `i` hides the detail panel and shows it again. Hidden, the table takes
  the whole main area: more rows on a small terminal, fewer abbreviated
  cells beside the panel. Inspecting the commits of the panel shows it
  until the focus returns to the table; every start shows it.
- The filter token `path:<text>` selects repositories whose path contains
  the text, ignoring case, in the dashboard and in
  `headquarters status --filter`; a leading `~` stands for the home
  directory and matches only at the start of the path, so `path:~/work`
  selects the repositories below `~/work`.

### Changed

- The footer offers `e` on a row with an error and `c` when the detail
  panel lists commits. When it is too narrow, the hints for visible
  repositories give way first, so that `?` stays visible.
- The error view offers `t` only after a failed fetch.
- The launcher menu names why an entry cannot run, such as *Open remote in
  browser* without a web address, as the copy menu does, and stays open
  when it is chosen. The actions of a family row list `d`.
- The health column marks critical states with `▲` instead of `✘`, which
  looked like `✗` for errors in many fonts, and a detached HEAD is `@`
  instead of `⌀`, which looked like `∅` for no upstream.
- A small detail panel no longer drops its section titles, which left
  incoming and outgoing commits without a heading; whole sections give way
  from the bottom instead.
- Below the table, the detail panel takes the lines that the table does
  not need for all repositories and families instead of always 9 lines,
  and half of the height while its commits have the focus.
- On a terminal too narrow for the header, the application name gives way
  and then the labels of the counters are shortened, such as `div` for
  `diverged`, instead of cutting off the last counters.
- The columns of the table are as wide as all repositories need, so that
  typing a filter no longer narrows the table and moves the detail panel.
- Text columns of the repository table no longer grow beyond their maximum
  on wide terminals: a long branch, name, or state is abbreviated with `…`,
  and the detail panel gets the space and shows it in full.
- The number of other branches has its own column, Branches, instead of
  the `⎇n` marker in the State column.
- Count columns are always titled with their symbols, such as `✚` for
  staged entries, and are at least two cells wide, so their spacing stays
  even, their width no longer depends on the space, and a count reaching
  10 does not shift the table.
- The State column shows its findings as symbols in four fixed slots, so
  each kind of finding stands in its own column and the State column is 7
  cells wide (10 with ASCII symbols); the detail panel shows each symbol
  with its text. A gone upstream has its own symbol, `⊘`, a stale fetch
  shows `◷`, and a running, queued, or failed operation moved from the
  relation line of the detail panel to its fetch line.
- With the `unicode` icon set, a queued operation is shown as `◌` instead
  of `…`, which looked like an abbreviated cell.
- On wide terminals, the table spreads its columns by up to two cells
  instead of leaving all free space to the detail panel, which keeps at
  least 35 % of the width, up to 80 columns. Filtering, the tree, and
  expanded families do not change the spread.
- The active text filter is a solid badge in the accent color, such as
  `filter is:dirty`, in the title line of the repository panel, ending at
  the right edge of the table, instead of plain text at the right edge of
  the header, so that it is noticed, no longer cuts off the header
  counters, and stays in place when the detail panel is hidden; a filter
  too long for the title line is shortened within the badge.
- While a filter is typed, the footer shows its text in a field in the
  colors of a keycap instead of as plain text beside the key hints.
- If a filter hides all repositories, the title line of the list names
  `0 repos` before the total, as the tree does, instead of the total alone.

### Fixed

- A plain filter token matched every repository below a directory of the
  same name, such as `projects` for all of `~/projects`, and the path could
  not be left out. It now matches only the repository name, in the
  dashboard and in `headquarters status --filter`; `path:<text>` filters by
  path.
- Counts of one are singular, such as `1 conflict`, `≡1 entry`, and
  `Fetch and update 1 repository?`.
- Another branch whose upstream is gone shows `⊘` under Other branches,
  as the relation line does, instead of `∅` for no upstream.
- Values that do not apply stay empty instead of looking like a known zero
  or an unknown value: the Branch cell of an unavailable entry, its
  incoming commits (`↓?`), and its fetch age in the update confirmation.
  A repository without a remote shows `fetched no remote` instead of
  `never` in the warning color, which also no longer marks its row in the
  update confirmation. An unknown HEAD shows `?` in the Branch column.

## [2.0.0] – 2026-12-05

### Upgrading from 1.x

- Rename `[lazygit]` to `[git_client]` in the configuration file; 2.0.0
  does not start, and `headquarters status` exits with status 2, while the
  old name is present. The fields are the same.
- `Tab` and `Shift+Tab` no longer cycle through the families; `t` chooses
  a family by a few letters, and `[` and `]` move between the families of
  the tree. In the table, `Tab` now moves the focus into the commits of
  the detail panel, like `c`.
- The default colors changed; `preset = "ansi"` in `[ui.theme]` restores
  the colors of 1.x.
- Scripts that read the `health` field of `headquarters status` see
  `attention` instead of `ok` for repositories with a remote whose
  checked-out branch has no upstream.

### Added

- The theme family `headquarters`, with `headquarters-dark` and
  `headquarters-light`, is the new default and follows the terminal
  background; `preset = "default"` selects it. The previous default colors
  remain available as the preset `ansi`
  ([#108](https://github.com/mmo-con/headquarters/issues/108)).
- `[ui.theme]` keys `surface` and `band` set the background of the panels
  and of the header, footer, family rows, and section titles, and
  `foreground` the color of text on them, so that the presets with fixed
  colors stay readable whatever the terminal's own colors are
  ([#108](https://github.com/mmo-con/headquarters/issues/108)).
- `c` moves the focus onto the incoming, outgoing, and recent commits of
  the detail panel. The focused panel scrolls instead of dropping commits,
  and a commit box in place of the table shows the full message, author,
  commit time, refs, `+added −removed · n files`, and the changed files of the
  selected commit. `Enter` shows the commit in the new `[commit_viewer]`,
  `git show` by default, `y` copies its ID or subject, and `o` opens its
  web page. In a partial clone, the box fetches no missing objects and
  shows the message without the changes
  ([#103](https://github.com/mmo-con/headquarters/issues/103)).
- The filter token `branch:<text>` selects repositories whose checked-out
  branch contains the text, ignoring case, in the dashboard and in
  `headquarters status --filter`
  ([#117](https://github.com/mmo-con/headquarters/issues/117)).
- While typing a text filter, the footer suggests the kinds of tokens, the
  states, the families, and the checked-out branches that the token being
  typed can become, and `Tab` completes it. A finished token that cannot
  match, such as `is:dirt`, is reported instead of silently selecting
  nothing ([#117](https://github.com/mmo-con/headquarters/issues/117)).
- The filter token `is:noremote` and the `--fail-on` state `noremote`
  select repositories without any remote
  ([#100](https://github.com/mmo-con/headquarters/issues/100)).
- Release archives and the installer come with a signed build provenance
  attestation, which `gh attestation verify` checks, and the workflow runs
  its actions pinned to commits
  ([#118](https://github.com/mmo-con/headquarters/issues/118)).

### Changed

- A new look in the new default colors: panels stand on color surfaces
  instead of rounded borders, with their title as a pill and a blank line
  below it. Header and footer are bands; header counters are state badges
  with their key such as `1 dirty 3`, the active text filter is named at the
  right of the header instead of in the panel title, and keys in the footer
  and the help view are keycaps. Loading, inspecting, and batch progress
  moved from the header to the footer. Family rows and section titles are
  bands across the panel, aligned with the labels below them, the summary of
  a collapsed family colors only its symbols and counts, and the tree counts
  the repositories of collapsed families too, the relation to the upstream
  has its own `relation` line with a badge, the worktree line starts with a
  badge for its state, conflicts with their number, the fetch age follows
  the worktree, and an operation in progress is a badge. Dialogs, the
  operations view, and the help view use the same section titles, messages
  in the footer are badges, and known zeros in the count columns are
  fainter. The commit box names its list and position, shows refs as badges,
  the status of every file (`A`, `M`, `D`, `R`, `C`), and the changes as
  bars. With `icons = "nerd"`, badges, pills, and keycaps have rounded
  ends. Without colors, badges and keycaps are bracketed, section titles
  stay rules, and a rule separates the panels side by side, as it does for
  presets without a surface. Dialogs keep their border and, like the view
  behind them, the surface. The confirmations of `u`/`U` and `d`/`D` group
  their rows (`Update`, `Blocked`, `Up to date`; `Delete`, `Keep`), title
  every column, show rows like the table, label the reason like the detail
  panel, and keep their height while the selection moves, also with incoming
  commits. The theme keys keep working: `active_border` and
  `inactive_border` color the panel titles, and `header_background` and
  `header_foreground` the application name
  ([#108](https://github.com/mmo-con/headquarters/issues/108)).
- The progress bar of a batch shows completed, failed, and skipped rows in
  their colors, the running rows dim with a light running over them, and
  the queued rows as a faint track, so that a failure stays visible and a
  failed batch no longer ends in a green bar. The operations view counts
  the finished rows, such as `5/12 · 41%`, and leaves the counts per status
  to its group titles; the footer leaves the progress to the open
  operations view.
- Marked repositories show `■` (`nerd`: a checked box, `ascii`: `#`) in
  the color of the cursor instead of `◆` in the key color, which also
  colors running operations. In the `ascii` set, the mark no longer
  shares `*` with modified entries. The repository panel counts the
  marks as a badge, such as `■ 12 marked`, and leaves `A` to the footer,
  which leads with the keys for marks while any are set.
- `Tab` moves the focus into the commits of the detail panel, like `c`,
  and `Shift+Tab` onto the last commit section; in the panel they move
  between the sections and back to the table. They no longer cycle
  through the families; `t` chooses a family by a few letters
  ([#122](https://github.com/mmo-con/headquarters/issues/122)).
- The count columns of the table are titled with words only if no name,
  branch, state, or family is abbreviated for them; otherwise they show
  their symbols. Before, full titles could shorten these cells in most
  rows of a wide terminal. Beside the table, the detail panel takes the
  space that the symbols free; before, it stayed empty in the table
  ([#113](https://github.com/mmo-con/headquarters/issues/113)).
- A repository with a remote whose checked-out branch has no upstream
  needs attention: the health column shows `!`, sorting by health places
  it with the other repositories that need attention, and the status
  report gives it the health `attention` instead of `ok`. A repository
  without any remote keeps its health
  ([#100](https://github.com/mmo-con/headquarters/issues/100)).
- In a repository without any remote, other local branches without
  upstream are no longer reported, so local-only repositories no longer
  need attention for them
  ([#100](https://github.com/mmo-con/headquarters/issues/100)).
- The branch cleanup preview lists every branch that the detail panel
  reports, also when it is not merged: a branch without upstream as
  `not merged`, one ahead of its upstream as `unpushed`, and one whose
  upstream still exists as `on server`. Before, such a branch was left out,
  and the preview could be empty while the row showed `⎇`. Which branches
  are deleted is unchanged
  ([#111](https://github.com/mmo-con/headquarters/issues/111)).
- A repeated branch cleanup preview, for example after a deletion or `Esc`,
  is ready at once for branches whose upstream is gone: the result of the
  check whether the default branch contains their changes is kept for the
  session while neither the branch nor the default branch moved. The
  recheck before each deletion still runs the check
  ([#125](https://github.com/mmo-con/headquarters/issues/125)).

### Removed

- `[lazygit]`, the name of `[git_client]` before 1.1.0, is no longer read. A
  configuration that still contains it fails to load with an error that
  asks to rename it to `[git_client]`
  ([#122](https://github.com/mmo-con/headquarters/issues/122)).

### Fixed

- Ref-based branch cleanup removes the deleted branch's `branch.<name>`
  configuration, preventing a newly recreated branch from inheriting the
  old gone-upstream state.
- A job that finishes with a real Git or local-change failure after its
  batch was cancelled is reported as failed rather than cancelled.
- Discovery roots share one deadline of ten inspection timeouts, so a root
  on an unreachable mount no longer keeps the dashboard loading; a stalled
  root is left out and an interrupted walk keeps what it found, both with a
  warning.
- The `is:error` filter, quick filter `5`, and `headquarters status --filter`
  match a repository whose latest fetch or update failed, as the health
  column shows it.
- The branch cleanup preview no longer offers `Enter/y delete` in its
  footer when it lists no branch that can be deleted.

## [1.3.0] – 2026-12-01

### Added

- `[ui].expanded_families` lists the families that start expanded in the
  tree; all others start collapsed as before
  ([#83](https://github.com/mmo-con/headquarters/issues/83)).
- The help view (`?`) shows the version of headquarters in its bottom
  border.

### Changed

- Cancelling a batch or quitting no longer interrupts a fast-forward or
  branch deletion that has started, which could leave files of the new
  commit in a worktree whose HEAD and index stayed at the old one. Such a
  change runs to completion, or is stopped after 30 minutes with an error
  that the repository may be partly changed. Quitting says when it waits
  for running Git processes.
- The safe update names its reasons precisely: the kinds of local changes
  with their counts, the local and incoming commits of a diverged branch,
  the upstream, the error of a failed inspection, and what keeps a
  repository busy. The update confirmation shows a short label such as
  `diverged` or `local changes` in the row, the local and incoming commits
  in their own column (`↑2 ↓5`), and the full reason of the selected row
  below the list. The operations view shows the label, or the shortened
  first line of an error, in the row and the full reason of the selected
  row below the list, also for a failed fetch or a skipped branch cleanup.
  Skip reasons no longer start with `update skipped:` or `skipped:`, which
  repeated the status of the row.
- The branch cleanup deletes a squash- or rebase-merged branch also when
  the default branch changed its lines or the lines next to them after the
  merge, such as the next changelog entry; before, usually only the most
  recently merged branch was deleted. It searches the first 200 commits of
  the default branch since the branch for one that had all its changes,
  names that commit in the detail block, and keeps a branch beyond the
  search with the reason `search limit`. A branch whose changes were merged
  and later reverted is now deleted. With Git 2.40 or newer, the search
  runs in one Git process per branch
  ([#89](https://github.com/mmo-con/headquarters/issues/89)).
- The recent, incoming, and outgoing commits of the detail panel and the
  branch cleanup preview are read in a pool of their own, with the limit of
  `[git].inspection_parallelism`. Before, they waited until every
  inspection queued before them had finished, such as at the start or
  after `r`. The cleanup preview has the time of `[git].fetch_timeout`,
  like the deletion, instead of `[git].inspection_timeout`, which a large
  store could exceed.

### Fixed

- `headquarters --version` prints the module version instead of `dev` for
  a binary installed with `go install`.
- A Git command that finishes while its batch is cancelled or times out is
  reported as succeeded instead of cancelled or timed out, such as a branch
  that was deleted or fast-forwarded.
- The branch cleanup preview works for a repository whose path contains a
  colon. Before, it failed, or with Git 2.38 and 2.39 kept squash-merged
  branches as not merged.
- The recent commits of the detail panel start at the commit the row
  shows. Before, a commit made in another terminal since the last
  inspection appeared in them, next to a row that still showed the old
  HEAD.
- The branch cleanup keeps a branch without upstream that was created and
  never moved since, also after the default branch moved on. Before, a
  branch created for work about to start was deleted as merged after a
  pull of the default branch.
- The branch cleanup preview no longer fetches missing objects in a
  partial clone. A branch whose squash check needs such objects is kept
  with the reason `partial clone`; with Git older than 2.44, the squash
  check does not run in a partial clone.
- A file added with `git add -N` counts as modified. Before, the worktree
  counted as clean, and the safe update did not block it.
- The result of an update belongs only to the worktree it updated. Before,
  it was recorded for every worktree of the repository store: a failed
  update of one worktree could be hidden by the success of another, and a
  worktree that was not updated showed the error of its neighbor.
- The branch cleanup plans with the current inventory. Before, `d` pressed
  while `R` rebuilt the inventory, or a preview left open meanwhile, used
  the previous configuration, so a branch pinned just before could be
  deleted. Now `d` waits for the inventory, and a new inventory closes an
  open preview.
- `R` cancels the inspections of the previous inventory. Before, they ran
  to completion or to their timeout and delayed the inspections of the new
  inventory, whose results they could not change.
- While its branches are deleted, a repository row shows `deleting`.
  Before, it showed only the spinner.

### Security

- Inspecting a repository no longer runs a clean filter that the
  configuration of the repository or of one of its submodules defines;
  filters of the user's configuration, such as Git LFS, still run. A
  submodule that `.gitmodules` does not list counts as modified only if it
  is at another commit, not for changes in its worktree.

## [1.2.0] – 2026-11-29

### Added

- The safe update (`u`, `U`) also fast-forwards pinned branches, by default
  `main` and `master`, that no worktree has checked out, without touching
  the worktree; the confirmation and the operations view list them per
  branch ([#24](https://github.com/mmo-con/headquarters/issues/24)).
- The branch cleanup preview (`d`, `D`) shows for every branch whether its
  upstream exists on the server or is gone, how the default branch contains
  it (merged, by content after a squash or rebase merge, or not merged), and
  the age of its last commit, and a kept branch with a short reason such as
  `on server` or `unpushed`. A detail block below the list describes the
  selected row with the age of the last fetch, the last commit, and the
  deletion method or the full reason to keep it.
- The Tokyo Night theme presets `tokyonight-night`, `tokyonight-moon`, and
  `tokyonight-day`, and the family `tokyonight`, which chooses `night` or
  `day` by the terminal background.
- The release installer installs to the directory in
  `HEADQUARTERS_BIN_DIR`, by default still `~/.local/bin`; downloads with
  GNU `wget` if `curl` is missing, HTTPS only and with retries; installs the
  arm64 build under Rosetta on Apple Silicon; reports its steps and the
  previous and new version; warns if another `headquarters` comes first on
  `PATH`; and shows the `PATH` line for bash, zsh, or fish
  ([#78](https://github.com/mmo-con/headquarters/issues/78)).

### Changed

- The release installer writes all messages to standard error, groups them
  into its steps, the result with version and location, hints, and the next
  step, and no longer shows the output of the checksum tool. In a terminal,
  it uses the basic ANSI colors unless `NO_COLOR` is set; `CLICOLOR_FORCE=1`
  keeps them without a terminal.
- The README installs with `curl ... | sh`, so no `install.sh` remains in
  the current directory; [scripts/README.md](scripts/README.md) describes
  the installer, its environment variables, and how to inspect it first.

### Fixed

- The release installer runs only once it has been downloaded completely,
  so a download that breaks off while piped into `sh` runs nothing.
- The release installer runs the new binary before it replaces the existing
  one, so a binary that cannot run, for example on a `noexec` file system,
  no longer breaks a working installation.

## [1.1.0] – 2026-11-29

### Added

- The detail panel lists the outgoing commits, which the upstream lacks, of
  a branch that is ahead or diverged, between the incoming and the recent
  commits; recent commits listed there are not repeated.
  `[ui].outgoing_commits` (0–50, default 10) limits the list
  ([#58](https://github.com/mmo-con/headquarters/issues/58),
  [#76](https://github.com/mmo-con/headquarters/pull/76)).
- `[git_client]` configures the terminal Git client that `Enter` opens, such
  as lazygit, gitui, or tig; the help and the footer name the configured
  client ([#74](https://github.com/mmo-con/headquarters/pull/74)).

### Deprecated

- `[lazygit]` is the deprecated name of `[git_client]`. It is still read,
  with a warning, if `[git_client]` is absent; rename the block to
  `[git_client]`. It will not be removed before 2.0.0
  ([#74](https://github.com/mmo-con/headquarters/pull/74)).

## [1.0.10] – 2026-11-28

### Added

- Theme families with a dark and a light variant, chosen by the terminal
  background, and the presets `one-dark`, `one-light`, `one`, and `monokai`
  ([#69](https://github.com/mmo-con/headquarters/pull/69)).
- The `status` command reports why other branches need attention
  ([#66](https://github.com/mmo-con/headquarters/pull/66)).
- A skipped update names out-of-date submodules as the reason, and the
  branch cleanup preview hints at missing fetches
  ([#68](https://github.com/mmo-con/headquarters/pull/68)).

### Changed

- The `status` report was restructured: the checked-out branch is grouped
  under `head`, the worktree state is separate from the stash count, state
  counts in the summary are nested, each repository lists its matching
  states, times have whole seconds, fetch errors appear only in
  `fetch_result`, and unknown values such as a missing family or the
  upstream counts without an existing upstream are `null`. The format is
  pinned by a golden file
  ([#71](https://github.com/mmo-con/headquarters/pull/71)).
- Merged branches whose upstream still exists on the server are kept by the
  branch cleanup ([#68](https://github.com/mmo-con/headquarters/pull/68)).
- The help view is sized to its content and shows entries in full
  ([#67](https://github.com/mmo-con/headquarters/pull/67)).

### Removed

- The redundant `--json` flag of the `status` command and the
  `attention_branches` field of its report
  ([#66](https://github.com/mmo-con/headquarters/pull/66),
  [#71](https://github.com/mmo-con/headquarters/pull/71)).

### Fixed

- `is:stale` and the `status` command evaluate staleness at the time of the
  view or report ([#71](https://github.com/mmo-con/headquarters/pull/71)).

## [1.0.9] – 2026-11-28

### Changed

- Only failed operations count as health errors.

### Fixed

- The branch cleanup keeps the branches of rebases and bisects in progress.
- `--fail-on unknown` of the `status` command matches every repository with
  an unknown state ([#64](https://github.com/mmo-con/headquarters/pull/64)).

### Security

- headquarters runs no programs named by the configuration of a repository,
  such as an fsmonitor hook or a signature verification program.
- Passwords are redacted from URLs of every scheme, not only HTTP(S), and
  bidirectional formatting characters in displayed text are replaced
  ([#64](https://github.com/mmo-con/headquarters/pull/64)).

## [1.0.8] – 2026-11-27

### Added

- The branch cleanup also deletes squash- and rebase-merged branches
  ([#63](https://github.com/mmo-con/headquarters/pull/63)).

## [1.0.7] – 2026-11-27

### Added

- `d` and `D` delete merged local branches after a preview
  ([#61](https://github.com/mmo-con/headquarters/pull/61)).

### Fixed

- A race between submitting and cancelling batches in the job scheduler
  ([#62](https://github.com/mmo-con/headquarters/pull/62)).

## [1.0.6] – 2026-11-27

### Added

- The non-interactive `status` command for scripts
  ([#54](https://github.com/mmo-con/headquarters/pull/54)).
- The `family:` filter token, and sort orders chosen by letter
  ([#56](https://github.com/mmo-con/headquarters/pull/56)).
- The startup time is reported once.

### Changed

- The detail panel is ordered by urgency, and recent and incoming commits
  share one commit line with age and author
  ([#56](https://github.com/mmo-con/headquarters/pull/56)).
- Nerd icons tell other attention apart from local changes.

## [1.0.5] – 2026-11-26

### Added

- The update confirmation, the detail panel, and the operations view list
  the incoming upstream commits as of the last fetch
  ([#48](https://github.com/mmo-con/headquarters/pull/48)).
- Sorting by health, with the most urgent repositories on top
  ([#47](https://github.com/mmo-con/headquarters/pull/47)).

### Fixed

- Repositories whose validation did not finish are kept in the inventory
  ([#51](https://github.com/mmo-con/headquarters/pull/51)).

## [1.0.4] – 2026-11-25

### Security

- Vulnerabilities are checked in CI, and releases are built with the newest
  stable Go toolchain
  ([#37](https://github.com/mmo-con/headquarters/pull/37)).

## [1.0.3] – 2026-11-25

### Added

- Navigating and acting on families in the tree
  ([#34](https://github.com/mmo-con/headquarters/pull/34)).
- The stale fetch filter; repositories not fetched for a while are flagged.

### Changed

- A calmer table, tree, and detail panel
  ([#36](https://github.com/mmo-con/headquarters/pull/36)).

## [1.0.2] – 2026-11-24

### Added

- `headquarters init` generates a starting configuration
  ([#28](https://github.com/mmo-con/headquarters/pull/28)).
- `y` copies the path, branch, remote URL, or web URL of a repository to
  the clipboard ([#31](https://github.com/mmo-con/headquarters/pull/31)).

### Security

- User information is stripped from displayed HTTP(S) URLs.

## [1.0.1] – 2026-11-23

### Added

- A version-pinned installer script
  ([#13](https://github.com/mmo-con/headquarters/pull/13)).

## [1.0.0] – 2026-11-22

First stable release: a terminal dashboard for local Git repositories with
status overview, families, list and tree views, filters and sorting,
concurrent fetch, safe fast-forward updates after one confirmation, and
handover to lazygit.

[Unreleased]: https://github.com/mmo-con/headquarters/compare/v5.0.1...HEAD
[5.0.1]: https://github.com/mmo-con/headquarters/compare/v5.0.0...v5.0.1
[5.0.0]: https://github.com/mmo-con/headquarters/compare/v4.2.0...v5.0.0
[4.2.0]: https://github.com/mmo-con/headquarters/compare/v4.1.0...v4.2.0
[4.1.0]: https://github.com/mmo-con/headquarters/compare/v4.0.0...v4.1.0
[4.0.0]: https://github.com/mmo-con/headquarters/compare/v3.0.1...v4.0.0
[3.0.1]: https://github.com/mmo-con/headquarters/compare/v3.0.0...v3.0.1
[3.0.0]: https://github.com/mmo-con/headquarters/compare/v2.2.0...v3.0.0
[2.2.0]: https://github.com/mmo-con/headquarters/compare/v2.1.0...v2.2.0
[2.1.0]: https://github.com/mmo-con/headquarters/compare/v2.0.0...v2.1.0
[2.0.0]: https://github.com/mmo-con/headquarters/compare/v1.3.0...v2.0.0
[1.3.0]: https://github.com/mmo-con/headquarters/compare/v1.2.0...v1.3.0
[1.2.0]: https://github.com/mmo-con/headquarters/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/mmo-con/headquarters/compare/v1.0.10...v1.1.0
[1.0.10]: https://github.com/mmo-con/headquarters/compare/v1.0.9...v1.0.10
[1.0.9]: https://github.com/mmo-con/headquarters/compare/v1.0.8...v1.0.9
[1.0.8]: https://github.com/mmo-con/headquarters/compare/v1.0.7...v1.0.8
[1.0.7]: https://github.com/mmo-con/headquarters/compare/v1.0.6...v1.0.7
[1.0.6]: https://github.com/mmo-con/headquarters/compare/v1.0.5...v1.0.6
[1.0.5]: https://github.com/mmo-con/headquarters/compare/v1.0.4...v1.0.5
[1.0.4]: https://github.com/mmo-con/headquarters/compare/v1.0.3...v1.0.4
[1.0.3]: https://github.com/mmo-con/headquarters/compare/v1.0.2...v1.0.3
[1.0.2]: https://github.com/mmo-con/headquarters/compare/v1.0.1...v1.0.2
[1.0.1]: https://github.com/mmo-con/headquarters/compare/v1.0.0...v1.0.1
[1.0.0]: https://github.com/mmo-con/headquarters/releases/tag/v1.0.0
