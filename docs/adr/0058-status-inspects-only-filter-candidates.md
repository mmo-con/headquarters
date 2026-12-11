# ADR 0058: Status inspects only the candidates of the filter

Status: Accepted

## Context

[ADR 0016](0016-non-interactive-status-command.md) lets
`headquarters status` inspect every repository of the inventory and apply
`--filter` afterwards; only the fetch of `--fetch` is limited to the
matches. A status bar or script that checks one family pays for the whole
collection
([#180](https://github.com/mmo-con/headquarters/issues/180)): with 216
repositories and a family of 10, the command started 842 Git processes and
took 2.4 seconds, almost all of it in the inspection of repositories that
the filter then dropped.

Some filter tokens do not need the inspection. The name, the family, and
the path of an entry are final once the inventory is built, including the
disambiguation of names. The `is:` and `branch:` tokens need the inspected
state.

## Decision

After the inventory, the command inspects only the filter candidates: the
entries of the inventory that can match the filter. They are not the
candidates of the inventory, the directories that validation checks
([ADR 0008](0008-compatibility-performance-and-testing.md)).

- An entry is a filter candidate if it passes the name, `family:`, and
  `path:` tokens. The `is:` and `branch:` tokens are passed at this point and
  applied after the inspection, as before. One method of the compiled
  filter decides the first group, and matching an entry calls it, so that
  an entry that is not a filter candidate fails the filter in every
  state.
- Every entry that shares a store with a filter candidate is one too. The
  last fetch time of an entry is the newest `FETCH_HEAD` of its store, so a
  linked worktree outside the filter still decides whether an entry inside
  it is stale; a fetch inspects every entry of the fetched stores again, as
  in [ADR 0038](0038-batch-fetch-and-safe-update.md).
- The fetch targets and the report are selected from the filter
  candidates only, so an entry that was not inspected cannot appear with a
  state that was never determined
  ([ADR 0006](0006-domain-state-and-errors.md)).

The validation of the inventory still runs for every entry: the
disambiguation of names, dropping discovered directories that are not
repositories, and the check that a `family:` token names a family of the
inventory need all of them. Filtering before the validation is not part of
this decision.

The dashboard is not affected; it shows and therefore inspects every
entry.

## Consequences

- A filter with a name, `family:`, or `path:` token costs one validation
  process per entry and the inspection of the filter candidates only,
  which the
  process budget of
  [ADR 0008](0008-compatibility-performance-and-testing.md) counts per
  entry. For the measurement above that is about 240 Git processes instead
  of 842.
- A filter without such tokens, or no filter, costs as much as before.
- The report, `--fail-on`, and `--fetch` give the same result for every
  filter as when every entry was inspected.
