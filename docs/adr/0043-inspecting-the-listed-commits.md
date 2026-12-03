# ADR 0043: Inspecting the listed commits

Status: Accepted

## Context

The detail panel lists the incoming, outgoing, and recent commits of the
selection ([ADR 0037](0037-commit-lists-of-the-selection.md)), but a commit
line shows only a short ID, age, author, and a subject cut off at the panel
edge ([ADR 0036](0036-user-interface.md)). The body of a message was never
shown, and on small panels older commits were dropped. To review what an
update brings in or what is not pushed yet, users still opened the Git
client in each repository, and the panel took screen space without being
used.

[#55](https://github.com/mmo-con/headquarters/issues/55) proposed a
read-only commits overlay and was closed, because the Git client shows full
commits.
[#103](https://github.com/mmo-con/headquarters/issues/103) reconsidered
it, because the panel already lists the commits, and absorbed
[#105](https://github.com/mmo-con/headquarters/issues/105) (zoom and
scroll of the panel).

[ADR 0001](0001-product-boundaries-and-technology.md) leaves work within a
repository to the Git client.
[ADR 0021](0021-untrusted-repository-configuration.md) forbids running
programs named in the repository configuration.

## Decision

### Product boundary

headquarters may inspect, read-only, the commits that the detail panel
lists: message, author, time, refs, statistic, and the names of changed
files. File contents and diffs are always shown by an external program.
This amends ADR 0001.

### Focus

`c` moves the focus from the table into the detail panel, onto the newest
commit of the first commit section. Only commit lines are selectable.
`j`/`k` move across sections, `g`/`G` and `PgUp`/`PgDn` as in the table,
`[`/`]` and `Shift+Tab`/`Tab` jump to the previous or next section. `Esc`,
`c`, or `q` return to the table. The footer and help show the keys of the
focused panel, and the panel has the active border.

While focused, the panel scrolls around the selected commit and drops no
commit line; other lines scroll out of view. The unfocused panel keeps the
drop order of ADR 0036. This amends ADR 0036.

The focus is tied to the commit ID. When the lists are read again, it stays
on that commit; while a list is being read, it waits. If the commit is
gone, the focus moves to the top of its section, or to the first commit
when the section is gone too, and back to the table when no commit is
left.

### Commit box

While the panel has the focus, a commit box takes the place of the table:
beside the panel in the wide layout, above it in the stacked one. Placing
it over the panel would hide the lines being navigated, and the table is
not needed while the focus is in the panel. The box shows the full commit
ID, the author, the absolute commit time with its age, the refs at the
commit, the merge parents, the full message wrapped, `+added −removed · n
files`, and the changed files with their line counts, `bin` for a binary
file. When the box is too small, the files are shortened to five with
`… and n more`, then the message is cut off.

The details are read with one process in the detail pool, without lock or
fetch:

```text
git diff-tree -z -r --root -M --numstat --always --diff-merges=first-parent --no-color --no-ext-diff --no-textconv --format=%H%x00%P%x00%an%x00%ct%x00%D%x00%B%x00 <commit> --
```

`diff-tree` is plumbing: it starts no pager, external diff, or textconv
driver. A merge is counted against its first parent, which is what it
brought into the branch; a root commit against the empty tree. `--always`
keeps the header of a commit without changes. Like the commit lists, a
request for another commit cancels the pending one, so moving through the
lines runs at most one process at a time. Results are cached by store and
commit ID for the session
([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)); a
failed read is read again after the repository is refreshed.

### Actions

- `Enter` starts the commit viewer in the worktree root as a foreground
  child ([ADR 0005](0005-terminal-handover-and-job-coordination.md)), like
  the Git client, and the store is inspected again afterward.
- `y` offers the full commit ID, the short ID, and the subject for copying
  ([ADR 0010](0010-copying-to-the-clipboard.md)). The message is not
  offered, because the clipboard refuses line breaks.
- `o` opens `<web URL>/commit/<ID>`, with the web URL of *Open remote in
  browser*; the path is that of GitHub, GitLab, and Gitea.

`[commit_viewer].command` names the viewer; `{commit}` is a complete
argument replaced by the full commit ID. Without it, headquarters runs:

```text
git -c pager.show=<pager> show --stat --patch --diff-merges=first-parent --no-ext-diff --no-textconv --no-show-signature <commit> --
```

`<pager>` is `$PAGER` or `less`. A merge is shown against its first
parent, as the box counts it; the combined diff that `git show` shows by
default is empty for a clean merge. `pager.show` is set, because a
`pager.show` of the repository configuration takes precedence over
`core.pager`; `GIT_PAGER` of the user's environment still takes precedence
over both. The viewer is never taken from `diff.tool` or other repository
configuration.

## Consequences

- Commits of an update or of unpushed work can be reviewed across
  repositories without opening the Git client in each.
- The user interface has a second focus with its own keys, footer, and
  help; the table cannot be navigated while the panel has the focus.
- Selecting a commit starts one Git process per commit not yet cached.
- The Git client cannot be opened at a commit in general: lazygit and
  gitui take no such argument. Users of tig configure `tig show {commit}`
  as the commit viewer.
- Commits beyond the list limits of ADR 0037 stay unreachable; loading more
  of them is a separate decision.
- Tests prove that neither the box nor the default viewer runs a pager,
  external diff, or textconv driver of the repository.
