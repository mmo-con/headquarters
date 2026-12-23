# Using the dashboard

This reference describes the interactive view: its keys, the detail panel
and its items, batches with their confirmations and the operations view,
the columns and symbols of the table, and the filter syntax.

The help view (`?`) shows these bindings in short form, first those that
act where it was opened, and, on a page of its own, a legend of the health
column and the status symbols. The help view
and the footer show keys as keycaps; without colors they are bracketed, such
as `[Enter]`, and the selected entry of a dialog or of the detail panel is
in reverse video.

The footer shows the keys that apply to the current view, row, and marks:
`e` on a row with an error, also on a family row whose repositories have
errors, `c` when the detail panel lists items, `o` when the launcher menu
of the repository has entries, and `d` beside the other keys of marks.
When the footer is too narrow, hints give way in this order: `o`, `d`,
`U`, `F`, `y`, `c`, `e`, and `/`; the keys for marks, `Enter`, `f`, `u`, `Esc`, and
`?` stay as long as they fit, and then give way from the right, except
`?`. In dialogs, hints give way from the right, and the key that closes
the dialog stays. A hint gives way whole. A message in the footer is
shortened so that `?` keeps its room, and beyond a short minimum also the
keys of marks. The footer of the focused detail panel names its own keys;
there `f` and `u` give way first, then `[/]`, `J/K`, and `y`.

## Navigation

| Key | Action |
|---|---|
| `j` / `↓` | next row |
| `k` / `↑` | previous row |
| `g` / `G` | first / last row; `Home` / `End` also work |
| `PgUp` / `PgDn` | page up / down |
| `h` / `←` | in the tree: collapse the family; on a repository, select its family row and collapse it |
| `l` / `→` | in the tree: expand the family |
| `[` / `]` | in the tree: previous / next family row |

The repository list keeps up to two rows of context above and below the
cursor when space and list bounds allow. When you reverse direction, the
cursor moves within the current view before the list scrolls again.

## View

| Key | Action |
|---|---|
| `/` | text filter with suggestions and `Tab` completion; see [Text filter](#text-filter) |
| `1` … `8` | quick filter: dirty, behind, ahead, diverged, errors, other branches, stashed, stale fetch; it replaces the text filter, and pressing it again clears it |
| `Esc` | clear the text filter or close the current overlay; `q`, and the key that opened a menu or the error view, such as `s`, `o`, `y`, or `e`, close it too. In menus and confirmations, `j` / `k` wrap around at the ends; the operations view stops there, and the family picker moves with `↑` / `↓`, since letters search |
| `t` | search and choose a family |
| `v` | switch between the flat list and the family tree |
| `z` | in the tree: collapse all families if any is expanded, otherwise expand all |
| `i` | hide the detail panel and show it again; hidden, the table takes its place. `c`, `Tab`, and `Shift+Tab` show it while its items have the focus, and a start shows it unless `[ui].detail_panel = false` |
| `s` | choose sorting: name, family, latest commit, worktree state, upstream state, or health; name and path break ties. In the menu, `n`, `f`, `c`, `w`, `u`, or `h` sorts at once |
| `r` | refresh the state of all repositories, also those hidden by a filter or in collapsed families, for example after a scheduled fetch; marks, filter, and cursor stay |
| `R` | reload configuration, rebuild inventory, refresh all; a new Git executable, parallelism limits, the Git client, the commit viewer, the diff renderer, launchers, the theme, and changed `[ui]` defaults take effect at once. When started with a path, the same path is scanned again |
| `e` | show error details and warnings; on a family row, those of its matching repositories with errors; see [Error view](#error-view) |
| `b` | show the operations view |
| `?` | help: the keys of the table, then all keys and the symbols; see [Help view](#help-view) |
| `q` / `Ctrl+C` | quit; while a fetch, update, or branch cleanup batch runs, asks first, because quitting cancels it; a fast-forward or branch deletion that has started finishes first. `Enter`, `y`, or `q` confirm quitting, and `Esc` or `n` keep it running |

The header shows the quick filters `1` to `8` in key order, each with its
key and the number of matching repositories in the current family. A
counter with matches is a badge in its state color, such as `1 dirty 3`, a
counter without matches is dimmed, such as `5 errors 0`, and the active quick filter is a solid badge. The title line
of the repository panel names the active text filter in a solid badge
that ends at the right edge of the table, for example `filter is:dirty`,
so it is recognizable without colors. Without colors, badges are bracketed, such as
`[1 dirty 3]`. On a terminal too narrow for all counters, the application
name gives way first, then the labels are shortened to `div`, `err`, `br`,
and `stash`, so that every counter stays visible.

## Text filter

While you type after `/`, the footer shows the text in a field and
suggests what the token being typed can become; see
[Filter syntax](#filter-syntax) for the tokens:

| Token being typed | Suggestions |
|---|---|
| none (empty filter or after a space) | the kinds: name, `branch:`, `family:`, `is:`, `path:` |
| plain text, such as `fa` | the kinds that start with it, such as `family:` |
| `is:<text>` | the states that contain the text |
| `family:<text>` | the families that contain the text, except names with spaces |
| `branch:<text>` | the checked-out branches of the repositories that contain the text |

Suggestions that do not fit are counted as `+N`. A finished token that
is invalid, an unknown state such as `is:dirt` followed by a space or a
prefix such as `family:` without a value, is shown as an error instead; the
token being typed is not checked. A valid token that matches nothing, such
as an unknown family, just leaves the table empty.

The table follows the filter while you type. A state, family, branch, or
path token being typed takes part once it can match: `is:dirty` filters,
`is:d` leaves the table as the tokens before it select. A token without a
colon is part of a name and filters at once. `Enter` applies the whole
text.

In the list and in the tree, the cursor stays on its repository while that
matches, and otherwise goes to the first match, so that `Enter` after
`/wish` and `Enter` opens the repository found. Without marks, `f`, `u`, and
`d` then act on this repository; `F`, `U`, and `D` act on all matches shown.
Erasing the text or pressing `Esc` in the prompt returns the cursor to the
row where `/` was pressed. The quick filters `1` to `8` do not move the
cursor from a family row with matches to a repository.

| Key | Action |
|---|---|
| `Tab` | complete the token being typed: a single suggestion replaces it, followed by a space unless it is a kind such as `family:`; several suggestions extend it to their longest common part, as long as that still contains the typed text |
| `Enter` | apply the filter; an invalid token is reported in the status line |
| `Esc` | clear the filter, close the prompt, and return to the row where `/` was pressed |
| `Ctrl+U` | erase the filter text |

## Repository

| Key | Action |
|---|---|
| `Enter` | open selected repository in the Git client (`[git_client]`, lazygit by default; the footer shows its name), or expand/collapse a selected family row |
| `o` | open the menu of the launchers for the repository (`[[launchers]]`); an entry that cannot run for the repository names the reason, such as `no web URL for this remote`, and keeps the menu open when chosen; without such launchers, `o` names `[[launchers]]` in the configuration instead of opening a menu. In the menu, a launcher's `key` starts it at once |
| `y` | copy the worktree path, branch name, primary remote URL, or its web URL to the clipboard; in the menu, `p`, `b`, `u`, or `w` copies at once |
| `c` / `Tab` | inspect the changed files, commits, and other branches of the detail panel; see [Items of the detail panel](#items-of-the-detail-panel) |
| `Shift+Tab` | inspect the items of the last list of the detail panel |

The copy menu shows each value before it is copied. An entry is unavailable,
with the reason, when the value does not exist or is unknown: a detached
HEAD has no branch, and a repository may have no remote or not yet be
inspected. An unborn HEAD copies the branch it will create. Remote URLs are
copied without credentials: HTTPS URLs without user information such as
`user:token@`, other URLs without a password, keeping an SSH user name such
as `git@`. Values that contain
control characters are never copied. The primary remote is the configured
`primary_remote`, else `origin`, else the alphabetically first remote. The web
URL is the address that launchers get as `{web_url}`, also for SSH
remotes; see [configuration](configuration.md) for how it is derived.

headquarters copies with `pbcopy` on macOS and with `wl-copy` (Wayland),
`xclip`, or `xsel` (X11) on Linux, trying them in this order. Without a
usable tool, for example in an SSH session without a display, copying
reports an error; the terminal clipboard (OSC 52) is not used.

## Detail panel

The detail panel shows the selected repository, with its sections in the
same order for every repository:

- **Status:** the branch and its upstream, the relation to it, the
  worktree, stash entries, and the age of the last fetch; an operation in
  progress and a remote mismatch when they apply.
- **Error**, if there is one; `e` shows the details.
- **Repository:** the path, the workspace, the remotes, and linked
  worktrees.
- **The lists**, in the order of the risk of losing work: the changed files
  with their status letters as `git status --short` shows them (up to 50,
  conflicts first); the outgoing commits that the upstream lacks, or, for
  a branch without upstream, the unpublished ones that no remote has;
  other branches that need attention; the incoming commits as of the last
  fetch; and the most recent commits (`[ui].recent_commits`, three by
  default).

A list without entries is left out, since the status says why, and a list
whose state is unknown is named, such as `Changes ?`. In a small panel,
the repository section gives way first, then the lists are shortened,
least risky first. `i` hides the panel, and `c` inspects its items.

## Items of the detail panel

`c` or `Tab` moves the focus from the table into the detail panel, onto the
first item of the first list in the order of the panel: changed files,
outgoing or unpublished commits, other branches, incoming commits, or
recent commits; `Shift+Tab` moves it onto the first item of the last list.
While the panel has the focus, a box shows the selected item. From 150
columns, the main
area then shows the repositories, the panel, and the box from left to
right: the table shrinks to a rail with the mark, the health symbol, and
the name of each row, whose title names the position among the
repositories, such as `3 of 17`. On a narrower terminal, the box takes the
place of the table, and a line above it names the repository, its
position, and the repositories that `K` and `J` lead to, such as
`auth-service  3 of 17   K audit-log   J billing`; the zoomed box has this
line at every width.

The box of a changed file shows its diff against HEAD below its details,
read with one Git process when the focus rests on the file, without color
and colored by headquarters, cut at 2000 lines or 1 MiB, and with binary
files named only. The header lines of the diff are left out, a hunk
header is a rule with its context, such as `── func foo ──`, and each line
has its number in the new file. Where the theme has `#rrggbb` colors
that the terminal tells apart, added and removed lines are tinted across
the box instead of marked with `+` and `-`. Where a removed line and the added
line that replaces it share at least half of their words, the words that
differ stand out: on a stronger tint, or in reverse video in a theme
without tints. With a [`[diff_renderer]`](configuration.md#diff_renderer), a
program such as delta draws the diff of a file or a commit in its place. A changed line end alone, such
as from CRLF to LF, is marked with `␍`. It also shows its full path, the original path of a
rename, the state of the index (`staged`) and of the worktree in words, a
conflict as `git status` names it, such as `both modified`, whether it is
a submodule, and that a file changed in both the index and the worktree is
partially staged. The box of another branch shows its upstream, why it is
listed, such as `2 commits ahead of its upstream, not pushed`, and its
latest commit with its author.

The commit box shows the selected commit: its short ID, list, and position in the
title, the full ID, the short IDs of its parents, or `none` for a root
commit, the author with the email and the author time, the
committer and the commit time where they differ, refs, the full message
wrapped,
`+added −removed · n files`, and the changed files with their status
(`A` added, `M` modified, `D` deleted, `R` renamed, `C` copied), line
counts, and a bar of their changes. Below the files follows the diff of
the commit, a section per file titled with its path, a rename as
`old → new`, drawn like the diff of a changed file and cut at the same
limits; a binary file is named only. It is read with a second Git process
when the focus rests on the commit and kept until the next inspection of
the repository. The details are read once per
commit with one Git process, which starts no pager, external diff, or
textconv driver of the repository configuration, and are kept for the
session. A merge is counted against its first parent: its parent line marks
it as a merge that shows all it brought in, and the commit lists mark it with `◆`. In a partial clone,
the box never fetches missing objects from the promisor remote: if the
line counts need objects the clone lacks, or always with Git older than
2.44, it shows the message and the reason instead of the changes and the diff; `Enter`
shows them in the commit viewer, which may fetch them.

`l` selects the next file of the commit and `h` the previous one: the box
then shows the diff of that file alone, below the list of files, in which
it is marked. `h` before the first file returns to the diff of the whole
commit, and another commit or repository ends the selection. The diff of
the file is a part of the diff that was read, so no Git process runs; a
file whose diff lies behind the cut says that `Enter` shows it.

The focused panel scrolls instead of dropping lines, so every listed item
is reachable; the numbers of listed commits are those of
[`[ui]`](configuration.md). When the lists are read again, the focus stays
on its item, a file by its path, a commit by its ID, a branch by its name;
if the item is gone, it moves to the top of its list, and back to the table
when no item is left. When the repository itself leaves the table, such as
a dirty one after `is:dirty` once its changes are committed in the Git
client, the focus moves on to the repository then selected, in the same
list, and the status line names both; without a repository left, it
returns to the table.

| Key | Action |
|---|---|
| `j` / `k` | next / previous item, across lists; `↓` / `↑`, `g` / `G`, and `Home` / `End` also work |
| `PgDn` / `PgUp` | scroll the box of the item by a page; `Ctrl+D` / `Ctrl+U` scroll half a page. The box starts at its top when the focus moves to another item or repository. A box with lines below its place ends with `… 37 more lines · PgDn scrolls`, and the footer then offers `PgDn/PgUp` |
| `[` / `]` | previous / next section; they stop at the first and the last |
| `l` / `h` | on a commit, show the diff of its next / previous file alone; `h` before the first file shows the diff of the whole commit again; `→` / `←` also work |
| `Shift+Tab` / `Tab` | previous / next section; before the first and after the last, back to the table, so that `Tab` and `Shift+Tab` move in a ring through the table and the sections |
| `i` | hide the detail panel, as `i` does in the table: the box of the item takes the whole main area, and `j` / `k`, `g` / `G`, and `Space` then scroll it too, since the items it would move between are hidden; `i`, `Esc`, or `q` returns. The other keys of the panel act as there, so that `Enter`, `o`, or `J` follow the reading; `J` / `K` keep the box zoomed. The title of the box of a file names its path |
| `J` / `K` | select the next / previous repository of the table, as filtered and sorted, and keep the focus in the same list, or on the first list with items; family rows and repositories without items are skipped, and the status line says when the first or the last repository is reached. While the commit lists of the next repository are read, the focus rests on its first item and moves to the list once they are read. After `/is:dirty`, this steps through the dirty repositories |
| `Enter` | on a commit, show it in the commit viewer in the terminal: `git show`, drawn by the [`[diff_renderer]`](configuration.md#diff_renderer) if there is one, or the program of `[commit_viewer]`; on a file or a branch, open the Git client at its panel: lazygit with `status` or `branch`, tig with `status` or `refs`, other clients as `Enter` in the table does, unless `[git_client]` sets the arguments; the footer shows the name |
| `y` | on a file, copy its path relative to the worktree (`p`) or absolute (`a`), or its diff (`d`); on a branch, its name (`b`), its upstream (`u`), or the full ID of its latest commit (`c`); on a commit, copy the full commit ID, the short ID, the subject, its web page as `{commit_url}` has it (`w`), or, once the details are read, a reference as `git log --format=reference` writes it, such as `e6b0da3 (docs: add a recipe, 2026-12-08)`, the whole message, its body without the subject, the author as `Name <email>`, the name, or the email, or the diff that the box shows, of the whole commit or of the file selected with `l` / `h`, and of that file its path relative to the worktree (`p`) or absolute (`f`). In the menu, `c`, `s`, `t`, `w`, `r`, `m`, `b`, `a`, `n`, `e`, `p`, `f`, or `d` copies at once. A diff that was cut in the box cannot be copied |
| `o` | open the launcher menu with the launchers for the repository and, on a commit, then those for commits, such as one that opens the commit page with `{commit_url}`, or on a file those for files, with `{file}`, also after those for commits once a file of the commit is selected with `l` / `h`, if it is in the worktree; on a branch, `{branch}` and `{upstream}` are those of the branch; closing it returns to the item |
| `r` | inspect the repository again, such as after a change in an editor; the focus stays on its item |
| `e` | show the errors and warnings of the repository, which the panel names for an error; closing them, or `t` after a failed fetch, returns to the item |
| `f` / `u` | fetch / update the repository shown, after the confirmation of the update; marks are ignored and kept |
| `d` | delete merged branches of the repository shown, not the focused item, after the preview, which names the repository; marks are ignored and kept |
| `b` | show the operations view |
| `Esc` / `c` | back to the table; `q` also works |

The other keys of the table, such as `F`, `U`, `D`, `Space`, `a`, `A`, `/`,
`s`, `t`, `v`, `z`, `R`, and `1` … `8`, act only in the table, because they
concern the rows of the collection or the view rather than the repository
shown. Closing a confirmation or the operations view opened in the panel
returns to the item.

## Batch

| Key | Action |
|---|---|
| `Space` | toggle mark; on a family row, mark its matching repositories, or unmark them if all are marked |
| `a` | mark all visible repositories |
| `A` | clear all marks |
| `f` | fetch marked repositories, or the repository or family under the cursor if none are marked; the footer shows the progress, `b` the operations view |
| `F` | fetch visible repositories |
| `u` | safe update of marked repositories, or the repository or family under the cursor if none are marked |
| `U` | safe update of visible repositories |
| `d` | delete merged branches of marked repositories, or of the repository or family under the cursor if none are marked |
| `D` | delete merged branches of visible repositories |

A fetch starts at once. An update and deleting branches ask for
confirmation first.

The view at startup is set with `[ui].view` in the configuration, the sort
order with `[ui].sort`. The title line of the repository panel names the
sort order, such as `by health`, unless the repositories are sorted by name,
which is evident. When the first inventory is loaded and inspected,
the status line shows once how long it took, unless it shows a configuration
warning. In the
tree, families are listed alphabetically, with the current sort order
applied within each family. Filters still apply. Families start collapsed,
except those listed in `[ui].expanded_families`, and retain their expansion
state when you switch between views. While a text or
quick filter is active, every family with matches is expanded; expanding or
collapsing during the filter lasts until the filter is cleared, which
restores the previous state. The family filter does not expand families.
A collapsed family row summarizes the health of its matching repositories in
the State column, for example `✗1 error  ●2 dirty`, or shows `✓` if all are
healthy; an expanded family row has no summary.
`h`, `l`, `z`, `[`, and `]` act only in the tree.

`a`, `F`, `U`, and `D` act only on matching repositories in expanded families,
regardless of marks. Rows outside the viewport still count. With all families
collapsed, these keys do nothing but name `z`, which expands the
families; with a filter that matches nothing, they name `Esc`, which clears
it. The footer then leaves out the keys that have no repository to act on.
Marks persist
when filters change or families collapse. A batch on marked repositories
includes all of them; the update confirmation and the fetch message state
how many are hidden. Without marks, `f`, `u`, and `d` on a family row act on all
its matching repositories, also when the family is collapsed.
The title of the repository panel shows the total number of marks as a
badge, such as `■ 12 marked`, whenever any marks are set, including when
all marked rows are hidden. With marks, the footer starts with `f`, `u`, `d`,
and `A`, which clears them; `d` gives way first.

## Update confirmation

| Key | Action |
|---|---|
| `j` / `k` | move |
| `Enter` / `y` | fetch, then update |
| `Esc` / `n` | cancel |

The confirmation groups the rows by what the update does with them:
`Update`, `Blocked`, and `Up to date`, each with the repositories before the
pinned branches. The question names the number of both, such as `Fetch and
update 76 repositories and 8 pinned branches?`. With more than one group, a
line below the question counts their rows, such as `30 to update · 20
blocked`, also when the list is too long to show every group. The rows show the state before the fetch,
including the number of incoming upstream commits as of the last fetch
(`↓3`, or `↓?` if the upstream state is unknown), of local commits not in
the upstream (`↑2`), and the age of the last fetch, which stays empty for an
unavailable entry and a repository without a remote. A row that is not
updated shows a short reason from the table below. Below the list, the
selected row shows the full reason after `reason`, with refs, counts, and
the remedy, in up to two lines, followed by the incoming commits of the
selected repository, up to `[ui].incoming_commits`, or fewer beside a long
list; the dialog keeps its height while the selection moves. In a narrow
terminal, the name and branch columns are shortened so that the short reason
stays complete.

| Row | Full reason |
|---|---|
| `unavailable` | the entry is missing, not a repository, or cannot be used; the full reason names its state and error |
| `state unknown` | the inspection failed, with the error of Git, or has not finished; press `r` to inspect again |
| `merging`, `rebasing`, `cherry-picking`, `reverting`, `bisecting` | the operation is in progress; finish or abort it |
| `submodules` | the only change: submodules are not at the commits that HEAD records; run `git submodule update` |
| `local changes` | tracked files are staged, modified, deleted, renamed, or conflicted, with their counts; untracked files do not block the update |
| `detached HEAD` | no branch is checked out |
| `no commits` | the branch has no commits yet |
| `no upstream` | the branch has no upstream |
| `upstream gone` | the upstream no longer exists as of the last fetch |
| `diverged` | the branch has local and incoming commits; merge or rebase manually |
| `ahead` | the branch has local commits and nothing to fast-forward |
| `upstream unknown` | the commit of the upstream is unknown; fetch again |
| `store busy` | a fetch, update, branch cleanup, or Git client session uses the repository; the full reason names it |

The update fetches again, so it can bring more commits than listed. After confirming, the operations view shows the fetch; once it and the
following inspection are finished, the update starts on its own with the
fetched state. Repositories whose fetch failed are skipped with the fetch
error, even if they looked eligible before. Closing the operations view does
not stop the update; it then runs without opening the view again. `c`
cancels the fetch and with it the update.

A repository that changed after the update was planned, for example because
another tool fetched new upstream commits, is skipped with
`… since the update was planned; update again`.

The update also fast-forwards the pinned branches of `[branches]` that no
worktree of the repository store has checked out, such as `main` while you
work on a feature branch. It moves only the branch ref, so local changes in
the worktree do not block it. The confirmation lists these branches after
the repositories of their group with `↓n`, or under `Blocked` with the
reason they are kept: `diverged`
from the upstream, `local upstream` for an upstream that is a local
branch, `alias` for a symbolic ref to another branch, `rebasing` or `bisecting`, or `store busy`. Only branches behind their
upstream are listed; checked-out branches are left to the update of their
row. Each branch gets its own row in the operations view; it is skipped
if it changed since the update was planned, and it does not change the
health of its repository.

A fast-forward does not update submodules: a submodule stays at its old
commit and the repository counts as modified. If that is its only change,
the next update is skipped with `submodules` and
`… run git submodule update` instead of `local changes`.

## Branch cleanup confirmation

| Key | Action |
|---|---|
| `j` / `k` | move |
| `Enter` / `y` | delete the listed merged branches |
| `Esc` / `n` | cancel; nothing is deleted |

The confirmation opens at once and reads the local branches of every
target without network access; it can be confirmed once they are read. It
groups the branches under `Delete` and `Keep` and lists the branches whose changes are all in the default branch, the target
of `refs/remotes/<remote>/HEAD` of the primary remote, and whose upstream
is gone or that have none. Merged branches are
deleted with `git branch -d`, never `-D`. Branches whose upstream is gone
are also deleted after a squash or rebase merge, if merging them into a
commit of the default branch since they branched off would change nothing
(Git 2.38 or newer), even if the default branch changed their lines later;
the search covers the first 200 commits of the default branch since the
branch, and they are deleted only if they still point to the checked
commit. Remote branches are not
changed.

A merged branch that is checked out in the worktree of a target
repository is finished: the preview lists it under `Delete` with
`after switch`, and the question counts the worktrees that switch. The
local default branch, such as `main` for `origin/main`, is fast-forwarded
to `origin/main` if it is behind, the worktree switches to it, and the
branch is deleted. This needs a worktree without changes to tracked files
and without an operation in progress, and a local default branch that
exists, is no alias of another branch, has no commits of its own, and is
not checked out elsewhere; otherwise the branch is kept with `checked out`
and the condition.
Untracked files stay; a switch that would overwrite an ignored or
untracked file fails, and the branch stays checked out. Submodules stay at
their commits. In a partial clone, the branch is kept, because the switch
would fetch the files it lacks from the server.

Branches that are merged or whose upstream is gone, but are kept, and every
other branch that the detail panel reports under "Branches" are
listed with the reason:

| Reason | Row | Meaning |
|---|---|---|
| `checked out`, `checked out in …`, `checked out with changes to tracked files …`, `checked out; there is no local branch …`, `checked out; … is an alias of …`, `checked out; … has commits that … lacks`, `checked out; … is checked out in …`, `checked out in a partial clone …`, `checked out; whether this is a partial clone was not read …`, `checked out; the state of the worktree is unknown …`, `checked out, … in progress …` | `checked out` | checked out in another worktree, or checked out here and it cannot be finished for the reason given |
| `alias of …` | `alias` | a symbolic ref that points to another branch, for example after `git symbolic-ref refs/heads/master refs/heads/main`; deleting it would delete that branch |
| `pinned` | `pinned` | a pinned branch of `[branches]` or of any entry of the repository store |
| `upstream gone, changes not in …` | `changes left` | merging it into any commit of the default branch since the branch would change something, for example because it was never merged or applied with different whitespace; check it in the Git client |
| `upstream gone, changes not in the first 200 commits of … since the branch` | `search limit` | no commit within the first 200 commits of the default branch since the branch had all its changes; it may have been merged later; check it in the Git client |
| `upstream gone; squash check needs Git 2.38` | `needs Git 2.38` | not merged by ancestry; detecting squash and rebase merges needs Git 2.38 |
| `upstream gone; squash check needs objects missing from this partial clone`, `upstream gone; squash check in a partial clone needs Git 2.44` | `partial clone` | not merged by ancestry; in a partial clone, the squash check fetches no missing objects and needs Git 2.44 to avoid it |
| `rebase in progress; finish it first`, `bisect in progress; finish it first` | `rebasing`, `bisecting` | upstream gone and deleted without `git branch -d`, or checked out here and to be finished, which would move the local default branch, while a rebase or bisect runs in a worktree of the repository; finish or abort it and press `d` again |
| `has commits not pushed to …` | `unpushed` | ahead of its upstream, merged or not |
| `upstream … still exists` | `on server` | its upstream still exists on the server, for example `develop`, a release branch, or a branch behind its upstream; a merged one is deleted once its upstream is gone |
| `has no upstream and is not merged into …; push it or delete it in the Git client` | `not merged` | without upstream and not merged into the default branch, for example work in progress that was never pushed |
| `… update <branch> first` | `update first` | without upstream, merged into the default branch, but not yet into HEAD, which `git branch -d` requires; a safe update fixes it |
| `no commits of its own` | `no own commits` | without upstream and at the commit of the default branch, for example just created, or created and never moved since, also if the default branch moved on |

The default branch itself is not listed, nor are branches that are not
merged and that the detail panel does not report, for example because of
`[branches].max_age` or `ignore`.

Every branch row shows three columns and the short form of the reason from
the column Row above; the detail block below shows the full reason. In a
narrow terminal the columns are left out and the row shows the full reason,
truncated to the width of the dialog:

| Column | Values |
|---|---|
| Server | `none`: no upstream; `exists`: the upstream exists on the server; `gone`: the upstream was deleted on the server, each as of the last fetch |
| Merge | `merged`: the default branch contains the branch; `by content`: merging it would change nothing, after a squash or rebase merge; `not merged`; `unchecked`: the squash check needs Git 2.38 or could not run in a partial clone |
| Age | age of the last commit of the branch |

Below the list, a detail block describes the selected row: for a branch,
its upstream with the age of the last fetch, how the default branch
contains it, after a squash or rebase merge with the first commit at which
it had all its changes, its last commit, and the decision, which names the deletion
method (`git branch -d`, or a compare-and-delete at the checked commit),
preceded by the switch to the default branch for a finished branch, or
the full reason to keep it; for a repository that cannot be planned, its
primary remote, the age of the last fetch, and the reason with its remedy.
The block is left out if the terminal is too short.

A branch deleted on the server counts as gone only after a fetch. The
confirmation therefore states how many repositories with remotes were not
fetched since headquarters started, and names the key that fetches them, `f`
after `d` and `F` after `D`; press it first to find these branches.
A repository without a remote or without `refs/remotes/<remote>/HEAD` is
listed with the hint `git remote set-head <remote> --auto`.

After confirming, the operations view lists one row per branch, including
the kept ones. Each branch is checked again just before its deletion; a
branch that changed since the preview is skipped.

## Operations view

| Key | Action |
|---|---|
| `j` / `k` | select a row; skipped and failed rows show their full reason, failed rows also their stderr, rows with incoming commits list them |
| `Enter` | open the repository of the selected row in the Git client; the view stays open |
| `c` | cancel the running batch, or the update that waits for its fetch; a fast-forward or branch deletion that has started finishes |
| `x` | retry failed and cancelled operations |
| `u` | update batch: confirm a new update of every repository that was not updated |
| `t` | retry the selected failed fetch in the terminal |
| `Esc` / `b` | close the view; the batch continues |

The head of the view shows a progress bar and counts the finished rows,
such as `5/12 · 41%`. The bar shows completed, failed, skipped, and
cancelled rows in their colors, then the running rows dim with a light
running over them, then the queued rows as a faint track; every status with rows
takes at least one cell. Without colors, finished rows are `▉`, running
rows `▒`, and queued rows `░` (`#`, `:`, and `.` with the `ascii` set). The
footer shows the same bar while the view is closed.

A skipped or failed row shows a short reason: the label from the update
confirmation or the cleanup preview, such as `diverged`, `fetch failed`,
`branch moved`, or `unpushed`, or the cause that Git or SSH names, of which a long one loses its start, or the
first line of another error, shortened to 32 characters. Below the list,
the selected row shows the full reason after `Skipped:` or `Failed:` in up
to two lines.

An update row lists the commits its fast-forward applies, as planned after
the fetch, also once the update is finished. A fetch row lists the incoming
commits of its repository after the fetch.

An update batch also lists the repositories that the update skipped, except
those that were already up to date, so that every blocked repository can be
opened from the list. After a repository is inspected again, its row shows
`→ now eligible` or `→ now up to date`; after a Git client session opened from
the row, it shows `→ still blocked: <reason>` with the short reason if the
blocker remains. Nothing
is updated until the new update is confirmed.

## Error view

The error view wraps long lines, such as the output of Git. When it is
longer than the screen, its bottom border names the lines shown.

On a family row, the view lists every matching repository that the health
summary of the family counts as an error, under its name and in the order of
the table. `t` acts only on a single repository and is not offered there.

| Key | Action |
|---|---|
| `j` / `k` | scroll one line; `↓` / `↑` also work |
| `PgDn` / `PgUp` | scroll one page; `Space` also scrolls down |
| `g` / `G` | top / end; `Home` / `End` also work |
| `t` | after a failed fetch, fetch the selected repository again in the terminal, for example to enter a passphrase |
| `Esc` / `q` / `e` | close the view |

## Help view

The help view has three pages. The first lists the keys that act where the
help was opened: those of the table (navigation, view, repository, and
batch) or, from the focused detail panel, those of its items. The second
lists all keys, including the main keys of the confirmations, the
operations view, and the error view, whose other keys and those of the
menus are named in their footers, and the third explains the symbols. The title names the page shown and the footer the page that `Tab`
shows. A page starts at its top, and the help always opens on the first
page.

The bottom border of the help view shows the version of headquarters and,
when the page is longer than the screen, the lines shown.

| Key | Action |
|---|---|
| `j` / `k` | scroll one line; `↓` / `↑` also work |
| `PgDn` / `PgUp` | scroll one page; `Space` also scrolls down |
| `g` / `G` | top / end; `Home` / `End` also work |
| `Tab` / `Shift+Tab` | next / previous page, in a circle |
| `?` / `q` / `Esc` | close |

## Table columns

| Column | Content |
|---|---|
| (untitled) | health symbol: the most important state of the row |
| Repository | name |
| Family | family of the repository; hidden in the tree, whose family rows name it, and under a family filter |
| Branch | checked-out branch, or the commit of a detached HEAD; `?` if HEAD is unknown, empty for an unavailable entry |
| State | what the counts do not show, as symbols in four slots, like the mode string of `ls -l`, so that each finding has its own place: conflicts `✘` or an operation in progress `↻`; no commits `○`, a detached HEAD `@`, no upstream `∅`, or a gone upstream `⊘`; a remote mismatch `≠`; and a running `⠋` or queued `◌` fetch, update, or branch cleanup, a failed fetch `✗`, or else a repository with remotes that was never fetched, not within seven days, or incompletely the last time `◷`. The first slot shows `?` if the worktree is unknown, the second if HEAD or the upstream is. The fetch line, relation line, and other status lines of the detail panel show each symbol with its text. An unavailable entry shows its reason instead, across the count columns |
| `✚` Staged | staged entries |
| `●` Modified | entries modified or deleted in the worktree and not staged, and files added with `git add -N` |
| `?` Untracked | untracked entries |
| `≡` Stashed | number of stash entries of the repository; linked worktrees share them. Stash entries are only reported; applying or dropping them stays with the Git client |
| `⎇` Branches | other local branches that need attention, in the warning color if one holds unpublished work; empty if other branches are not read (`[branches] enabled = false`) |
| `↑` Ahead / `↓` Behind | commits ahead of / behind the upstream as of the last fetch; both in the error color if the branch diverged |
| Age | age of the latest commit: `now`, minutes, hours up to two days, days up to two months, then months and years, such as `15h` or `21d`; the commit lists of the detail panel show the same age |

In the count columns, `–` is a known zero and `?` an unknown value. A cell
is empty while the repository loads and where the count does not apply:
ahead and behind without an upstream, for which the State column names the
reason, and Branches if other branches are not read
(`[branches] enabled = false`). `off` means that untracked files are not
checked (`untracked = "no"`). The count columns are titled with their
symbols, shown above for the `unicode` icon set; the status symbols below
list their ASCII forms.

## Status symbols

| Unicode | ASCII | Meaning |
|---|---|---|
| `✓` | `ok` | clean worktree or up to date; the detail panel shows the badges `✓ clean` and `✓ up to date` |
| `✚n` | `+n` | staged entries |
| `●n` | `*n` | modified entries |
| `−n` | `-n` | deleted entries |
| `?n` | `?n` | untracked entries |
| `✘` | `!` | conflicting entries; the detail panel shows their count, such as `✘ 2 conflicts` |
| `↑n` / `↓n` | `^n` / `vn` | commits ahead of / behind the upstream |
| `⎇` | `br` | title of the Branches column: other local branches that need attention |
| `≡n` | `$n` | stash entries |
| `↻` | `%` | operation in progress, such as a rebase; the detail panel names it |
| `○` | `.` | before the short ID of a commit: a commit that is no merge |
| `◆` | `M` | before the short ID of a commit: a merge, whose diff is everything it brought in |
| `○` | `0` | the branch has no commits yet |
| `@` | `@` | detached HEAD |
| `∅` / `⊘` | `-` / `/` | no upstream / upstream gone |
| `≠` | `!=` | remote URL differs from the configured `remote` |
| `⠋` | `\|` | fetch, update, or branch cleanup running, or the repository still loading; the symbol spins |
| `◌` | `...` | fetch, update, or branch cleanup queued |
| `◷` | `t` | stale fetch: a repository with remotes that was never fetched, not within seven days, or incompletely the last time, such as `not completed, 5m ago` after a failure |
| `✗` | `x` | unavailable entry or failed fetch |
| `■` | `#` | marked for batch operations, in the color of the cursor |
| `▸` / `▾` | `[+]` / `[-]` | collapsed / expanded family in the tree |

## Health column

The untitled first column shows only the most important state of the row,
by priority from top to bottom; the other columns and the detail panel show
the rest.

| Unicode | ASCII | Meaning |
|---|---|---|
| `✗` | `x` | error or unavailable entry |
| `▲` | `!` | conflict, operation in progress, or divergence |
| `●` | `*` | local changes in the worktree |
| `↓` | `v` | behind the upstream |
| `↑` | `^` | ahead of the upstream |
| `!` | `~` | other attention: other branches, stash entries, a remote mismatch, a detached HEAD, a gone upstream, a checked-out branch without upstream in a repository with a remote, or a stale fetch; the State, Stashed, or Branches column shows it |
| `✓` | `ok` | healthy |
| empty | empty | state unknown, as `is:unknown` selects it: not inspected yet, or a last fetch that cannot be read in another worktree |

Sorting by health uses the same priority, most urgent first. Repositories
whose state is unknown, including those not inspected yet, come after other
attention and before healthy repositories.

## Filter syntax

Press `t` and type part of a family name to narrow the family picker. Use
`↑` / `↓` and `Enter` to select, `Ctrl+U` to erase the search, or `Esc` to cancel. Choose **All families**
to remove the family filter. The `/` text filter and quick filters still
apply to the selected family.

The text filter consists of space-separated tokens that must all match.
Plain tokens match the name case-insensitively. `path:<text>` matches
repositories whose path contains the text, ignoring case, for example
`path:work/`. A leading `~` stands for the home directory and matches
only at the start of the path: `path:~/work` matches the repositories
below `~/work`. `family:<name>`
matches the family name exactly, ignoring case, for example `family:work`;
family names with spaces cannot be written as a token yet. It combines with
the family picker. `branch:<text>` matches repositories whose checked-out
branch contains the text, ignoring case, for example `branch:feature/`; a
detached HEAD has no branch, and an unborn HEAD matches by the branch it will
create. State tokens:

| Token | Matches |
|---|---|
| `is:dirty` / `is:clean` | worktree with or without entries |
| `is:behind` / `is:ahead` / `is:diverged` | upstream state |
| `is:noupstream` | the checked-out branch has no upstream or its upstream is gone; not a detached HEAD |
| `is:noremote` | the repository has no remote |
| `is:error` | configuration, inspection, or validation errors, or a failed fetch or update |
| `is:unavailable` | missing, invalid, or unsupported entries |
| `is:mismatch` | the expected remote differs or does not exist |
| `is:marked` | marked repositories |
| `is:branches` | other local branches need attention |
| `is:unpublished` | a local branch, the checked-out one included, has no upstream, a gone upstream, or unpushed commits, or a pinned branch is missing; a branch without upstream counts only in a repository with a remote, and an unborn or detached HEAD never |
| `is:stashed` | the repository has stash entries |
| `is:stale` | the repository has remotes and was never fetched, not within seven days, or incompletely the last time: the fetch failed, also by another tool, or still runs; a repository without commits is not counted as fetched incompletely |
| `is:conflict` | unresolved conflicts; `is:dirty` matches them too |
| `is:operation` | a merge, rebase, cherry-pick, revert, or bisect is in progress, also with a clean worktree |
| `is:detached` | detached HEAD; `is:noupstream` does not match it |
| `is:unknown` | the state is not completely known: not inspected yet, a failed inspection, an unavailable entry, or a last fetch that cannot be read in another worktree of the repository |
