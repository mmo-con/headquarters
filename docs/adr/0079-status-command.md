# ADR 0079: Status command

Status: Accepted

This record replaces, together with
[ADR 0080](0080-status-report.md), ADR 0016 (non-interactive status
command), ADR 0056 (fields and null values of the status report), and
ADR 0058 (status inspects only the candidates of the filter), whose text is
in the tree of the tag `v4.2.0`. This record states the command, ADR 0080
its report.

## Context

The overview of the repositories was only available in the terminal user
interface. Status bars, scripts, and cron jobs could not reuse it, for
example to check for unpushed work before shutting down a machine
([#10](https://github.com/mmo-con/headquarters/issues/10)). Further
consumers are foreseeable, such as a read-only MCP server
([#46](https://github.com/mmo-con/headquarters/issues/46)), and a second
consumer of an inspection driven by the user interface would have
duplicated it.

## Decision

`headquarters status` collects the status of the repositories without
starting the user interface, prints it, and exits. It is a single run, not
a server: it accepts no commands and keeps no state afterward
([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)).

**Read-only.** It never updates and never changes a repository, and it
fetches only with `--fetch`, which runs the fetch batch of
[ADR 0086](0086-batch-fetch-and-safe-update.md) like `F` in the dashboard:
the filter before the fetch selects the targets, the fetched stores are
inspected again, and the report applies the filter to the state after it.
A failed fetch is reported in the fetch result of its entry, not again in
its error, and makes the repository an error, as in the health column.

**One implementation.** The inventory, the inspection, the fetch batch, the
filter language, the health, and the report model live in `internal/app`;
the user interface and the command are frontends of the same services, and
`cmd/headquarters` only parses arguments, encodes the report, and chooses
the exit status. A service that keeps batch state is owned by one
goroutine, which delivers the events of its batches to it: the update loop
of the user interface, or a synchronous loop of the command that waits
until its batches are finished. A future frontend follows the same rule.

**Only the candidates of the filter are inspected.** A check of one family
paid for the whole collection: 216 repositories and a family of 10 took 842
Git processes and 2.4 seconds
([#180](https://github.com/mmo-con/headquarters/issues/180)). The name,
family, and path of an entry are final once the inventory is built, so the
command inspects only the entries that pass the name, `family:`, and
`path:` tokens, and every entry that shares a store with one of them,
whose `FETCH_HEAD` decides whether an entry is stale. The `is:` and
`branch:` tokens are applied after the inspection. One method of the
compiled filter decides the first group, and matching an entry calls it, so
an entry that is not a candidate fails the filter in every state; the
fetch targets and the report come from the candidates only, so no entry
appears with a state that was never determined
([ADR 0006](0006-domain-state-and-errors.md)). The validation of the
inventory still runs for every entry, since the names, the discovered
directories, and the families need it; filtering before it is not part of
the decision. The dashboard inspects every entry, since it shows them.

**Checks.** `--fail-on` takes states of the filter language and `unknown`,
which matches every entry with `known: false`; `error` also matches a
failed fetch. A state that is not determined thus fails an `unknown` check
instead of passing a `dirty` check unnoticed. The exit status is 0 without
a match, 3 with one, 2 for a usage or configuration error, and 1 for
another error ([docs/status.md](../status.md#exit-status)).

Each matching repository is named on standard error, with its path, its
matched states, and the reason of an error, an unknown state, or an
unavailable entry
([#253](https://github.com/mmo-con/headquarters/issues/253)), so that a
scheduled run that discards the report still logs what failed and why. The
line is built from the report and has its sanitized text. A shorter report
for this purpose was rejected: it would be a second format to keep stable.
Without a match nothing is printed. The wording is not part of the
interface; only the report goes to standard output.

A `family:` token that no entry belongs to is an invalid filter, reported
before any Git process runs: an empty selection must not pass as success,
after a typing error, a renamed family, or the first word of a family name
with a space, which a token cannot contain. For the same reason, a
configuration file named with `--config` or `HEADQUARTERS_CONFIG` must
exist, and the command needs a configuration file or a path.

**No coordination across processes.** Store locks and batch limits apply
within one process. A dashboard and a `status --fetch` can fetch the same
store at once; Git's ref locks protect the repository, and the losing fetch
is reported as failed.

## Consequences

- Scripts and status bars get the state, filter results, and health of the
  dashboard, and an exit status for checks.
- Without a filter, the command costs as many local Git processes as
  starting the dashboard; a filter by name, family, or path costs one
  validation per entry and the inspection of the candidates, about 240
  processes instead of 842 in the measurement above.
- Accepting commands, streaming progress, or serving several clients, as an
  MCP server or a web backend would, requires a new record that defines the
  protocol, its security, and the ownership of the shared services.
