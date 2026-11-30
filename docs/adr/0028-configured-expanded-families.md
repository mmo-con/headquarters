# ADR 0028: Configured expanded families

Status: Accepted

## Context

[ADR 0011](0011-families-in-the-tree.md) lets every family start collapsed
in the tree. Users who work mainly in the tree expand the same few families
after every start, while other families are rarely relevant; `z` expands all
of them. [ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)
rules out remembering the expansion state between runs
([#83](https://github.com/mmo-con/headquarters/issues/83)).

## Decision

`[ui].expanded_families` lists the families that start expanded in the
tree; all others start collapsed. Names match exactly and case-sensitively,
without patterns, because families are free-form names from
`[[repositories]]` and `[[discovery]]`
([ADR 0002](0002-inventory-and-repository-identity.md)) and a family can
come from several entries. An empty name is a configuration error.

The setting is a default, not state:

- Expanding or collapsing at runtime overrides it for that family; nothing
  is written back.
- On `R`, a changed setting resets the expansion of every family to the new
  value; otherwise the runtime state is kept, as for `view` and `sort`. A
  family that first appears after a reload starts with its configured
  default. The order of the names does not count as a change.
- Filters behave as in ADR 0011; clearing a filter restores the expansion
  including the configured defaults.

A listed name that no family of the inventory carries is shown as a warning
in the dashboard and by `--check`. It is not an error, because a family can
be missing only because a discovery root is unavailable. `headquarters
status` has no tree and ignores the setting
([ADR 0016](0016-non-interactive-status-command.md)), and a scan with
`headquarters <path>` replaces the configured families on purpose, so
neither reports it; the setting still applies in the scan.

## Consequences

- The families a user cares about are visible at startup without a key,
  and the configuration stays the only place that keeps this choice.
- Because `a`, `F`, and `U` act on the expanded families (ADR 0011), the
  setting also decides what "all visible" means right after startup.
- A renamed family silently stops matching in a scan, and in `status`; in
  the dashboard and `--check` the warning shows it.
