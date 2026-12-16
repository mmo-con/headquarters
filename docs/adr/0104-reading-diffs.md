# ADR 0104: Reading diffs

Status: Accepted

This record replaces, together with
[ADR 0102](0102-commit-lists-of-the-selection.md) and the records it
names, ADR 0037, ADR 0043, ADR 0066, ADR 0070, ADR 0071, and ADR 0073,
whose text is in the tree of the tag `v4.2.0`. It states which diffs the
box of a focused item reads and how.

## Context

The box of a changed file showed which file changed but not what changed
in it; deciding whether a change matters or is debris needs the diff, and a
handover to a pager per file would leave the dashboard for every file of a
triage ([#199](https://github.com/mmo-con/headquarters/issues/199)). The
box of a commit showed its files, and what changed in them only in the
commit viewer, so reading was split by the kind of item, although both
answer the same question. Embedding the commit viewer in a panel was
rejected: it is an interactive program for the whole terminal and would
need a pseudo-terminal, a terminal emulator, a rule for which keys go to
it, and it would write the escape sequences of file contents to the
terminal. lazygit does not embed a viewer either; it runs `git diff` and
draws the result.

## Decision

**One rule for every item.** The box shows what is needed to read an item;
`Enter` hands over to the full tool, the commit viewer on a commit and the
Git client on a file or a branch.

**A changed file.** When the focus rests on it, its diff against HEAD is
read with one Git process in the detail pool, without a lock. A rename or
copy is read with both paths, an untracked file or a file of an unborn HEAD
against `/dev/null` with `--no-index`, which exits with 1 for a difference,
and an untracked directory or a symbolic link to one has no diff, which the
box says. `--literal-pathspecs` keeps a file name such as `:(top)x` from
being read as pathspec magic, a file named `-` is passed as `./-`, and
`diff.suppressBlankEmpty=false` keeps the space of a blank context line,
which the line numbers count. The result is kept per repository, since
linked worktrees have changes of their own, until the next inspection.

**A commit.** Its diff is read with one `git diff-tree -p` beside the
process that reads its details, so that the message and the list of files
stand at once and a large diff follows. A merge is compared with its first
parent ([ADR 0103](0103-inspecting-commits.md)) and a root commit with the
empty tree, and `core.quotePath` is off, so that a file name reaches
`domain.Printable` with its bytes. No diff is read for a commit whose
details could not read the changes. The diff is kept until the next
inspection and only for the commits of one repository: a commit never
changes, but the diffs of every repository stepped through, up to 1 MiB
each, would fill the memory.

**A file of a commit.** `l` and `h` select the next or previous file of
the focused commit, and the box shows the diff of that file alone below the
unchanged list, in which it is marked; `h` before the first returns to the
whole commit. No process runs: the lines of the commit's diff are divided
where a file starts. The selection belongs to the commit and ends with
another item. When the commit does not fit, the box moves to the list of
files and stays there for every file, since a box that moved up for each
short diff would move the list at every step. A tree of the files below
the commit, as lazygit has, was rejected: a third level of the focus with
rules of its own for every key, and 1.45 times the lines. A key to scroll
to the next file was rejected: with a renderer, headquarters does not know
where a file starts. A window of eight files was tried and dropped, since it
hid files from everyone.

**Limits.** A diff is cut at 2000 lines or 1 MiB, the box says so, and
`Enter` shows all of it. A failed read is an error, never an empty diff. In
a partial clone no object is fetched: with `GIT_NO_LAZY_FETCH` (Git 2.44) a
missing object fails the read, and older Git reads no diff there.

**Programs of the repository.** No external diff, textconv driver, or pager
of the repository configuration runs, and `--submodule=short` overrides a
`diff.submodule` that would run `git diff` in a submodule without these
options. Clean filters, such as Git LFS, run for the diff of a changed file:
entering the panel of a repository is an explicit choice of it, the trust
model of the safe update, and disabling them would show every file tracked
by a filter as changed. The inspection still runs none
([ADR 0082](0082-untrusted-repository-configuration.md)), and the diff of a
commit reads no file of the worktree.

## Consequences

- A triage reads the changes of a file and of a commit without leaving the
  dashboard.
- Resting on a file starts one Git process, on a commit two, and moving
  quickly through items starts at most one of each kind at a time.
- After an inspection, or after another repository's commits were read, a
  commit's diff is read again when the focus returns.
- Selecting a file of a commit is optional; `h`, `l`, `←`, and `→` are taken
  in the focused panel.
