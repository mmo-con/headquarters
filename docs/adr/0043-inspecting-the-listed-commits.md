# ADR 0043: Inspecting the listed commits

Status: Accepted, amended by [ADR 0045](0045-surfaces-and-badges.md),
[ADR 0050](0050-structure-of-the-detail-panel.md),
[ADR 0051](0051-launchers-and-keys-in-menus.md),
[ADR 0065](0065-focusing-files-and-branches.md),
[ADR 0066](0066-diff-of-a-changed-file.md),
[ADR 0069](0069-layout-of-the-focused-detail-panel.md),
[ADR 0070](0070-diff-of-a-commit.md),
[ADR 0071](0071-diff-renderer.md), and
[ADR 0075](0075-copying-text-of-several-lines.md)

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
files. File contents and diffs are always shown by an external program;
since [ADR 0066](0066-diff-of-a-changed-file.md), the box of a changed
file shows its diff, and since [ADR 0070](0070-diff-of-a-commit.md), the
box of a commit shows the diff of the commit below the list of its files,
read with a second process.
This amends ADR 0001.

### Focus

`c` or `Tab` moves the focus from the table into the detail panel, onto the
newest commit of the first commit section; `Shift+Tab` moves it onto the
first commit of the last section. Only commit lines are selectable; since
[ADR 0065](0065-focusing-files-and-branches.md), changed files and other
branches are as well.
`j`/`k` move across sections, `g`/`G` and `PgUp`/`PgDn` as in the table,
`[`/`]` and `Shift+Tab`/`Tab` jump to the previous or next section; since
[ADR 0069](0069-layout-of-the-focused-detail-panel.md), `PgUp`/`PgDn`
scroll the box instead. `[`
and `]` stop at the first and the last section; `Shift+Tab` and `Tab`
return to the table there, so that they move in a ring through the table
and the sections, as `Tab` moves between the parts of a dialog. `Esc`,
`c`, or `q` return to the table. The footer and help show the keys of the
focused panel, and the panel has the active border.

`Tab` and `Shift+Tab` cycled through the families before 2.0.0. That use
predates the detail panel and became redundant with the family picker `t`,
which reaches any family by a few letters, and with `[`/`]`, which move
between the families of the tree; with many families, cycling was slower
than picking. Keys are part of the public interface, so the change waited
for a major release.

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
not needed while the focus is in the panel; since
[ADR 0069](0069-layout-of-the-focused-detail-panel.md), from 150 columns
the table stays as a rail and the box stands right of the panel. The box shows the full commit
ID, the author, the absolute commit time with its age, the refs at the
commit, the merge parents, the full message wrapped, `+added −removed · n
files`, and the changed files with their line counts, `bin` for a binary
file. The box names the short ID in its title instead of the full ID, and
shows the age before the absolute time
([ADR 0045](0045-surfaces-and-badges.md)). Since
[ADR 0050](0050-structure-of-the-detail-panel.md), the full ID has a line again, the author is shown with
the email and the author time, and the committer and the commit time only
where they differ. When the box is too small, the files are shortened to five with
`… and n more`, then the message is cut off down to its subject, then the
files are shortened further, so the box never cuts off its last lines.
Since [ADR 0069](0069-layout-of-the-focused-detail-panel.md), the box
shows all its lines and scrolls instead.

The details are read with one process in the detail pool, without lock or
fetch:

```text
git diff-tree -z -r --root -M --raw --numstat --always --diff-merges=first-parent --no-color --no-ext-diff --no-textconv --format=%H%x00%P%x00%an%x00%ae%x00%at%x00%cn%x00%ce%x00%ct%x00%D%x00%B%x00 <commit> --
```

`--raw` adds the status of every file
([ADR 0045](0045-surfaces-and-badges.md)). `diff-tree` is plumbing: it
starts no pager, external diff, or textconv driver. A merge is counted against its first parent, which is what it
brought into the branch; a root commit against the empty tree. `--always`
keeps the header of a commit without changes. Like the commit lists, a
request for another commit cancels the pending one, so moving through the
lines runs at most one process at a time. Results are cached by store and
commit ID for the session
([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)). When
the repository is refreshed, a failed read is deleted, and a successful one
is marked stale and read again when its commit is focused, because the refs
at a commit (`%D`) move without the commit changing; until then the box
keeps showing it, so that its layout and scroll position stay. A read
pending at the refresh starts again, because it may have read the refs
before they moved.

The line counts need the blobs of the commit. A partial clone may lack
them, and Git would fetch them from the promisor remote, which starts the
transport of the repository configuration, such as `core.sshCommand`,
only because the selection moved. The read therefore sets
`GIT_NO_LAZY_FETCH=1`, which Git 2.44 honors: a missing object fails the
read. If it fails in a partial clone, the box reads only the commit
object:

```text
git log -1 --no-color --no-show-signature --format=<as above> <commit> --
```

and shows the reason `objects missing from the partial clone` instead of
the statistic and files. Older Git ignores the variable, so in a partial
clone, detected as in [ADR 0039](0039-branch-cleanup.md), it reads only
the commit object, with the reason `needs Git 2.44`.

### Actions

- `Enter` starts the commit viewer in the worktree root as a foreground
  child ([ADR 0005](0005-terminal-handover-and-job-coordination.md)), like
  the Git client, and the store is inspected again afterward.
- `y` offers the full commit ID, the short ID, and the subject for copying
  ([ADR 0010](0010-copying-to-the-clipboard.md)), and since
  [ADR 0050](0050-structure-of-the-detail-panel.md) a reference in the form of `git log --format=reference`
  and the author with the email, the name, and the email once the details
  are read, and since [ADR 0075](0075-copying-text-of-several-lines.md)
  the message and its body.
- `o` opens the launcher menu with the repository and the commit
  launchers, which can open the commit page with `{commit_url}`
  ([ADR 0051](0051-launchers-and-keys-in-menus.md)).

`[commit_viewer].command` names the viewer; `{commit}` is a complete
argument replaced by the full commit ID. Without it, headquarters runs:

```text
git -c pager.show=<pager> show --stat --patch --diff-merges=first-parent --no-ext-diff --no-textconv --no-show-signature <commit> --
```

`<pager>` is `$PAGER` or `less`. If `LESS` is not set, the viewer, default
or configured, gets `LESS=RX`: Git sets `LESS=FRX` for its pager only if
`LESS` is not set, and `-F` would quit at once for a commit that fits on
one screen, so that the user interface redraws over it before it can be
read. This keeps every `less` that Git starts open, from `PAGER` or
`GIT_PAGER` and with any arguments; a `LESS` of the user is kept. Since
[ADR 0071](0071-diff-renderer.md), a configured diff renderer, such as
delta, draws the commit before this pager. A merge
is shown against its first
parent, as the box counts it: everything the merge brought into the branch,
which its header says. The combined diff that `git show` shows by default
(`--cc`) and `--remerge-diff` were rejected
([#245](https://github.com/mmo-con/headquarters/issues/245)): both are
empty for a clean merge, the common case, so a list of changed files would
stand above no patch, and a file selected with `l` would have none;
`--cc` has a format of its own, with `@@@` hunks and two columns of signs,
which the box would need a second renderer for, and `--remerge-diff` needs
Git 2.36. They show how a conflict was resolved, which the Git client
shows one key away. `pager.show` is set, because a
`pager.show` of the repository configuration takes precedence over
`core.pager`; `GIT_PAGER` of the user's environment still takes precedence
over both. The viewer is never taken from `diff.tool` or other repository
configuration.

In a partial clone, `git show` fetches the objects it lacks from the
promisor remote with the transport of the repository configuration. This
is accepted: the user started the viewer with an explicit key in that
repository, as for the interactive fetch
([ADR 0021](0021-untrusted-repository-configuration.md)).

## Consequences

- Commits of an update or of unpushed work can be reviewed across
  repositories without opening the Git client in each.
- The user interface has a second focus with its own keys, footer, and
  help; the table cannot be navigated while the panel has the focus.
- Selecting a commit starts one Git process per commit not yet cached or
  stale after a refresh; with Git older than 2.44, one more to detect a partial clone, and in a partial
  clone that lacks the objects, one more to read the commit object.
- The Git client cannot be opened at a commit in general: lazygit and
  gitui take no such argument. Users of tig configure `tig show {commit}`
  as the commit viewer.
- Commits beyond the list limits of ADR 0037 stay unreachable; loading more
  of them is a separate decision.
- Tests prove that neither the box nor the default viewer runs a pager,
  external diff, or textconv driver of the repository, and that the box
  fetches nothing in a partial clone.
