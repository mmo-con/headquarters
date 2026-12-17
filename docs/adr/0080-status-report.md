# ADR 0080: Status report

Status: Accepted

This record replaces, together with [ADR 0079](0079-status-command.md),
ADR 0016, ADR 0056, and ADR 0058, whose text is in the tree of the tag
`v4.2.0`. It states the report of `headquarters status`.

## Context

The report of `headquarters status` is read by scripts, status bars, and
AI agents, mostly with `jq`, which reads a missing field and `null` alike.
A review found that `null` stood both for an unknown value and for one
that does not apply, without saying which: `last_fetch` was `null` for a
repository never fetched and for an unreadable fetch time. Redacted remote
URLs could not be cloned or opened, and linked worktrees could not be told
from clones, so a restore cloned them twice and a sum of `stashes` counted
a store once per worktree.

## Decision

**Versioned.** The report is JSON with a `schema` number, a summary, and
one entry per repository; `--format ndjson` prints one entry per line, each
with its `schema`. Adding fields keeps the number; renaming, removing, or
changing the meaning of a field increments it. The states are part of that
meaning: a state that matches other repositories than before increments
it, as `unpublished` and `noupstream` did for schema 3
([ADR 0089](0089-reported-branches-and-unpublished-work.md)).
Each entry lists the `--fail-on` states it is in, so that consumers need
not repeat rules such as the age of a stale fetch.

**Every field is always present**, so every entry has the same keys, and
`0`, `false`, `""`, and `[]` are always known values. Leaving out fields
without a value, as `omitempty` does in Go, was rejected: it also leaves
out `0`, `false`, and `""`, so a missing field would mean zero or unknown.

**Every `null` is explained**: by `known: false`, when the value could not
be determined, or by another field of the entry, when it does not apply,
such as `head.state` for the branch of a detached HEAD. The one exception
is `branches`, which the configuration can turn off for every entry. The
table of these fields is in [docs/status.md](../status.md#report); a test
walks the report of every known entry and checks each `null` against it.
Unknown state is never reported as clean or up to date
([ADR 0006](0006-domain-state-and-errors.md)). A fetch time that cannot be
read, other than a missing `FETCH_HEAD`, is an inspection error, so that
`last_fetch` `null` with `known: true` means never fetched. Since the
worktrees of a store share the newest fetch time, an entry whose own time
is known but whose store time is not, because another worktree of the
store cannot be read, has `known: false`.

**URLs in fields stay usable.** The URLs of `remote`, `remotes`, and
`expected_remote` lose the user information of HTTP(S) URLs and the
password of other URLs, as on the clipboard
([ADR 0078](0078-copying-to-the-clipboard.md)); SSH user names such as
`git@` stay. URLs within text, such as an error, keep the redaction marker
of ADR 0006, since that text is for reading. All text from repositories
passes through `domain.Printable`.

**The report describes stores.** `store` is the common Git directory, the
identity of a store ([ADR 0002](0002-inventory-and-repository-identity.md)),
and `linked` marks a linked worktree, so that consumers can group the
entries of a store, count `stashes` once, and leave linked worktrees out
of a restore.

**Counts, not contents.** The report counts changed files and the commits
ahead and behind, but does not list them, unlike the detail panel. The
commits would cost further Git processes per repository
([ADR 0008](0008-compatibility-performance-and-testing.md)) on every run,
also of a status bar that needs only the counts, and the names of changed
files would make the report grow with every untracked file. A script that
needs contents selects the repositories with the report and asks Git
itself, as the recipes in [docs/status.md](../status.md#recipes) do.
Reconsider it if a real use cannot be served by such a recipe.

## Consequences

- A consumer tells unknown from not applicable without knowing the rules
  of each field: `known` and the explaining fields are in the data.
- A new field that can be `null` needs a row in the table, and a `null`
  that nothing explains is a defect.
- A URL from the report can be passed to Git or a browser; whether it had
  user information is no longer visible.
