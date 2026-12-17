# ADR 0103: Inspecting commits

Status: Accepted

This record replaces, together with
[ADR 0102](0102-commit-lists-of-the-selection.md) and the records it
names, ADR 0037, ADR 0043, ADR 0066, ADR 0070, ADR 0071, and ADR 0073,
whose text is in the tree of the tag `v4.2.0`. It states how a listed
commit is read and handed over.

## Context

A commit line shows only a short ID, a subject cut at the panel edge, an
author, and an age. To review what an update brings or what is not pushed
yet, users still opened the Git client in each repository.

## Decision

### Product boundary

headquarters reads the commits that the detail panel lists: message,
author, times, refs, statistic, changed files, and their diff
([ADR 0104](0104-reading-diffs.md)). This amends
[ADR 0001](0001-product-boundaries-and-technology.md): reading stays in
headquarters, acting with the Git client
([ADR 0060](0060-reading-in-headquarters-acting-in-the-git-client.md)).
`Enter` on a commit hands over to the commit viewer, the full tool for
searching, a diff that the box cuts, or `tig`. The focus and the box are
stated by [ADR 0099](0099-focus-of-the-detail-panel.md) and
[ADR 0100](0100-layout-of-the-focused-detail-panel.md).

### Details

The details are read with one process in the detail pool, without a lock
or fetch:

```text
git diff-tree -z -r --root -M --raw --numstat --always --abbrev --diff-merges=first-parent --no-color --no-ext-diff --no-textconv --format=<fields> <commit> --
```

`diff-tree` is plumbing: it starts no pager, external diff, or textconv
driver. `--always` keeps the header of a commit without changes, and a root
commit is compared with the empty tree. `--abbrev` shortens the parents,
which the box names as `git show` does, so that they can be found in the
commit lines; it shortens the IDs of the raw records too, of which only the
status is read. A request for another commit
cancels the pending one, so moving through the lines runs at most one
process at a time. Results are cached by store and commit for the session.
On a refresh, a failed read is deleted, and a successful one is marked
stale and read again when its commit is focused, since the refs at a commit
move without the commit changing; until then the box keeps it, so that its
layout and scroll position stay. A read pending at the refresh starts
again, since it may have read the old refs.

### Merges

A merge is compared with its first parent: everything it brought into the
branch, which its header says. Most merges are clean, and the question
when reading incoming or recent commits is what came in; the first-parent
diff answers it in one place, as the commit pages of GitHub and GitLab do,
and matches the list of files and the selection of a file. The combined
diff (`--cc`) and `--remerge-diff` were rejected
([#245](https://github.com/mmo-con/headquarters/issues/245)): both are empty
for a clean merge, so a list of changed files would stand above no patch;
`--cc` has a format of its own that the box would need a second renderer
for, and `--remerge-diff` needs Git 2.36. They show how a conflict was
resolved, which the Git client shows one key away.

### Partial clones

The line counts need the blobs of the commit, which a partial clone may
lack; Git would fetch them from the promisor remote with the transport of
the repository configuration, only because the selection moved. The read
therefore sets `GIT_NO_LAZY_FETCH=1`, which Git 2.44 honors, and in a
partial clone where it fails reads only the commit object, with
`git log -1`, and names the reason instead of the statistic and files. Older
Git ignores the variable, so in a partial clone, detected as in
[ADR 0092](0092-containment-check.md), it reads only the commit object.

### The commit viewer

`Enter` starts the commit viewer in the worktree root as a foreground child
([ADR 0005](0005-terminal-handover-and-job-coordination.md)), like the Git
client, and the store is inspected again afterward. `[commit_viewer]`
names it, with `{commit}` as a complete argument; without it, headquarters
runs

```text
git -c pager.show=<pager> show --stat --patch --diff-merges=first-parent --no-ext-diff --no-textconv --no-show-signature <commit> --
```

through a configured diff renderer ([ADR 0106](0106-diff-renderer.md)).
`<pager>` is `$PAGER` or `less`. If `LESS` is not set, the viewer gets
`LESS=RX`: Git sets `LESS=FRX` only then, and `-F` would quit at once for a
commit that fits on one screen, so that the dashboard redraws over it
before it can be read; a `LESS` of the user is kept. `pager.show` is set,
because a `pager.show` of the repository configuration would take
precedence over `core.pager`; `GIT_PAGER` of the user still takes
precedence. The viewer is never taken from `diff.tool` or other repository
configuration. In a partial clone, `git show` may fetch the objects it
lacks; this is accepted, since the user started it with an explicit key in
that repository, as for the interactive fetch
([ADR 0082](0082-untrusted-repository-configuration.md)).

The Git client cannot be opened at a commit in general: lazygit and gitui
take no such argument, and users of tig configure `tig show {commit}` as
the commit viewer.

## Consequences

- Commits of an update or of unpushed work can be reviewed across
  repositories without opening the Git client in each.
- Selecting a commit starts one process per commit not cached or stale, one
  more for its diff, and with Git older than 2.44 one more to detect a
  partial clone.
- Commits beyond the list limits stay unreachable; loading more of them is
  a separate decision.
- Tests prove that neither the box nor the default viewer runs a pager,
  external diff, or textconv driver of the repository, and that the box
  fetches nothing in a partial clone.
