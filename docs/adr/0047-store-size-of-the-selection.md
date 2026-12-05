# ADR 0047: Store size of the selection

Status: Accepted

## Context

Other repository dashboards show the disk usage of each repository. It
helps to find repositories that grew large or need `git gc`. Measuring a
whole worktree means walking every file, including build output and
dependency directories such as `node_modules`; for a collection of many
repositories that is slow and contends with the inspections
([ADR 0008](0008-compatibility-performance-and-testing.md)).

The object store is what Git itself adds, and Git reports its size
without walking the worktree. This record adds a read to the reads of the
selection in [ADR 0037](0037-commit-lists-of-the-selection.md); that record
is not changed.

## Decision

The detail panel shows the size of the object store of the selected
repository in its repository section as `objects`, in binary units with one
decimal below 100, such as `13.4 MiB` or `512 KiB`. It is read with

```text
git count-objects -v
```

and is the sum of `size`, `size-pack`, and `size-garbage`, which Git
reports in KiB. Objects of alternates are not counted. Linked worktrees
share the store of their repository and show the same size.

The read follows the commit lists of ADR 0037: a read-only job in the
detail pool that takes no lock, with the inspection timeout; only for the
selected repository and only while the detail panel is shown
([ADR 0046](0046-compact-table-and-optional-detail-panel.md)); at most one
pending request, cancelled when the selection moves on. The result is
cached by repository and inspection, so a refresh, fetch, or update, which
inspect the repository again, read it again, and `R` drops the cache. Until
the size is read, the line is left out; a size that cannot be read is shown
as `unknown` and read again after the next inspection.

The size is not a table column, not a sort order, and not part of the
report of `headquarters status`: reading it for every repository would add
a process per repository to every inspection.

## Consequences

- Large stores can be found by browsing, though not by sorting.
- Selecting a repository starts one more read-only Git process, once per
  inspection.
- Worktree files, such as build output, are not included; the size is not
  the disk usage of the repository directory.
