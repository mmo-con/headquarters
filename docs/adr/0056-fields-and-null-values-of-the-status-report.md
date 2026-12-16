# ADR 0056: Fields and null values of the status report

Status: Accepted, amended by [ADR 0072](0072-consistency-of-the-configuration.md)

## Context

[ADR 0016](0016-non-interactive-status-command.md) defines the report of
`headquarters status`: unknown state is `null`, and an entry with any
unknown part is `known: false`. A review of the report found that this
rule says when a value is `null`, but not what a `null` means:

- `null` also stands for a value that does not apply, such as the branch of
  a detached HEAD. Most such values are explained by a field next to them,
  such as `head.state`, but two were not. `last_fetch` was `null` both for a
  repository that was never fetched and for one whose fetch time could not
  be read, while the entry stayed `known: true`; `worktree.untracked` was
  `null` when untracked files are not checked, which the report did not
  say.
- Remote URLs were redacted with `***@`, as for display
  ([ADR 0006](0006-domain-state-and-errors.md)). A redacted URL is not a
  URL: a script that clones or opens it fails. The clipboard had already
  removed user information instead, so that the URL stays usable
  ([ADR 0078](0078-copying-to-the-clipboard.md)).
- Linked worktrees could not be told from repositories: two entries of one
  store looked like two clones of the same remote. A script that restores
  the collection from the report would clone the linked worktree as a
  repository of its own, and a sum over `stashes` counted the stash
  entries of a store once per worktree.

Many JSON interfaces leave out a field without a value instead of writing
`null`. In Go this usually means `omitempty`, which also leaves out `0`,
`false`, and `""`, so that a missing field means zero or unknown. In `jq`,
the main consumer of the report, a missing field and `null` are read alike.

## Decision

**Every field is always present.** The report leaves out no field, so
every entry has the same keys. `0`, `false`, `""`, and `[]` are always
known values; `null` means that there is no value.

**Every `null` is explained**, either by `known: false`, when the value
could not be determined, or by another field of the same entry, when the
value does not apply. The one exception is `branches`, which
`[branches].enabled = false` turns off for every entry alike:

| `null` | explained by |
|---|---|
| `family` | the repository has no family; the dashboard shows it as Ungrouped |
| `head.branch`, `head.commit` | `head.state` `detached` or `unborn` |
| `name` of an upstream | no upstream is configured; for a branch, its `state` `noupstream` |
| `ahead`, `behind` of an upstream | its `name` `null` (no upstream) or `gone` |
| `upstream`, `commit` of an entry of `branches` | its `state` `missing` |
| `store`, `linked`, and the inspected state | `availability` other than `available` |
| `worktree.untracked` | `worktree.untracked_mode` `no` |
| `branches` | `known: false`, or `[branches].enabled = false` in the configuration |
| `remote` | `remotes` `[]` |
| `expected_remote` | neither `primary_remote` nor `expected_url` configured for the entry |
| `url` of `expected_remote` | no `expected_url` configured for the entry |
| `fetch_result` | no `--fetch`, or the repository was not fetched |
| `fetch_result.error` | `fetch_result.status` other than `failed` |
| `error` | no error |

With `known: true`, `last_fetch` `null` therefore means that the
repository was never fetched. A fetch time that cannot be read, other than
a missing `FETCH_HEAD`, is an inspection error, like an unreadable stash
count.

**URLs in fields stay usable.** The URLs of `remote`, `remotes`, and
`expected_remote` lose the user information of HTTP(S) URLs and the
password of other URLs, as on the clipboard; SSH user names such as `git@`
stay. URLs within text, such as an error message, keep the redaction marker
of ADR 0006, because the text is for reading.

**The report describes stores.** `store` is the common Git directory, the
identity of a repository store
([ADR 0002](0002-inventory-and-repository-identity.md)), and `linked` is
`true` for a linked worktree, so that consumers can group the entries of a
store, count `stashes` once, and leave linked worktrees out of a restore.

**Counts, not contents.** The report counts changed files and the commits
ahead and behind, but does not list them, unlike the detail panel. The
commits would cost further Git processes per repository
([ADR 0008](0008-compatibility-performance-and-testing.md)) on every run,
also of a status bar or a cron job that needs only the counts. The names
of changed files are read anyway, but would make the report grow with
every untracked file. A script that needs contents selects the
repositories with the report and asks Git itself, as the recipes in
[docs/status.md](../status.md#recipes) do. Reconsider it if a real use
cannot be served by such a recipe.

This amends ADR 0016.

## Consequences

- A consumer can tell unknown from not applicable without knowing the
  rules of each field: `known` and the explaining fields are in the data.
- A new field needs an entry in the table above if it can be `null`, and a
  `null` value that nothing explains is a defect. A test walks the report
  of every entry with `known: true` and checks each `null` against the
  table and its explanation.
- A URL from the report can be passed to Git or a browser. Whether a URL
  had user information is no longer visible in the report.
- The changes of this record keep `schema` 1, although they rename,
  remove, and change fields: no consumer outside the project existed when
  they were made. The versioning rule of ADR 0016 applies to every later
  change.
