# ADR 0068: Launchers for focused files and branches

Status: Accepted

## Context

Since [ADR 0051](0051-launchers-and-keys-in-menus.md), a launcher with
`{commit}` or `{commit_url}` is offered in the menu of a focused commit.
[#195](https://github.com/mmo-con/headquarters/issues/195) added `{branch}`,
the checked-out branch, `{remote}`, the name of the primary remote, and
`{upstream}`, the short name of the upstream, under the rules of ADR 0051:
complete arguments only, and a value with control characters or a leading
`-` is never passed. Changed files and other branches can be focused since
[ADR 0065](0065-focusing-files-and-branches.md), but no launcher could act
on them: opening a changed file in an editor, or the pull request of
another branch, needed the Git client or a shell
([#201](https://github.com/mmo-con/headquarters/issues/201)).

## Decision

This record amends ADR 0051.

**`{file}`** is the absolute path of the focused changed file, the worktree
root joined with the path that Git reports. Absolute, so that a file name
that starts with `-` can never become an option of the program. A launcher
with `{file}` is a file launcher: it is offered only in the menu of a
focused file, after the repository launchers, as commit launchers are on a
commit. A launcher with `{file}` and `{commit}` or `{commit_url}` would
never be offered and is a configuration error. Launchers that never share
a menu still may not share a key; the rule stays simple.

A file launcher on a deleted file names the reason and cannot run. A
deleted file is told by the status letters, without a look at the
worktree: a deletion in the worktree, or a conflict that both sides
deleted. In other conflicts Git leaves the remaining version in the
worktree, so the launcher runs. A deletion staged alone, `D.`, says
nothing about the worktree, since the index lacks the path: after
`git rm --cached` the file stays, and its untracked entry may be missing,
as an ignored file, inside an untracked directory, beyond the listed
entries, or with `untracked = "no"`. Unknown is not "deleted", so the
launcher runs, and a program started on a missing file reports it. An
untracked directory gives the path of the directory.

**A file of a commit**, selected with `l` and `h`
([ADR 0073](0073-file-of-a-commit.md)), is a file as well: its menu adds the
file launchers after the commit launchers. `{file}` keeps its one meaning,
the file in the worktree, not the version of the commit: a launcher that
needs the version would need it written to a temporary file, and the
commit viewer already shows it. The worktree may lack the file, which the
commit deleted or which was renamed since; the launcher then names the
reason. This needs a look at the file system, but no Git process. Only a
file known to be missing counts; with another error, the launcher runs and
its program reports it, as above. The copy menu offers the path of the
file, relative (`p`) and absolute (`f`); `a`, the key of the absolute path
of a changed file, is the author on a commit. `{file}` together with
`{commit}` stays an error.

**`{branch}` and `{upstream}`** are those of the focused branch in the
panel, and those of the checked-out branch everywhere else: in the table
and on a focused file or commit. Both follow the focus together, so that a
launcher such as `git log {upstream}..{branch}` never mixes two branches.
A focused branch without an upstream, or with one that is gone, names the
reason for `{upstream}`. `{remote}` stays the primary remote.

## Consequences

- An editor or a viewer opens a changed file in one key from the panel,
  and a forge CLI acts on another branch, such as
  `gh pr view --web {branch}`, without a shell.
- A launcher with `{branch}` acts on a different branch in the panel than
  in the table; its name should not say "current branch".
- The status letters can be outdated until the next inspection, like
  everything else in the panel; a program started on a file deleted since
  then reports the missing file itself.
