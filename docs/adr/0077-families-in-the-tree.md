# ADR 0077: Families in the tree

Status: Accepted

This record replaces ADR 0011 (families in the tree) and ADR 0028
(configured expanded families), whose text is in the tree of the tag
`v4.2.0`. It states both decisions as they hold today.

## Context

The tree view groups repositories by family under collapsible family rows;
families themselves are defined by
[ADR 0002](0002-inventory-and-repository-identity.md).
[ADR 0038](0038-batch-fetch-and-safe-update.md) defines batch targets for a
flat list: marked repositories, the cursor row, or all visible rows. In the
tree, the cursor can rest on a family row, and the repositories of
collapsed families are not displayed. Users want to act on a whole family
without marking each repository, but a batch must not include rows that
the user did not choose.

Users who work mainly in the tree expand the same few families after every
start, while others are rarely relevant.
[ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md) rules out
remembering the expansion between runs
([#83](https://github.com/mmo-con/headquarters/issues/83)).

## Decision

### What a family row stands for

A family row stands for its **matching repositories**: the repositories of
the family that pass the active filters, whether or not it is expanded.

- Without marks, `f`, `u`, and `d` on a family row act on its matching
  repositories, also when it is collapsed. The user chose the family, so
  its repositories do not count as hidden; the update confirmation and the
  cleanup preview list every target.
- `Space` marks its matching repositories, or unmarks them if all are
  marked.
- `e` shows the errors of its matching repositories that its health
  summary counts as errors, so that a collapsed family tells what is wrong
  without expanding it. Keys that act on one repository, such as `o`, `y`,
  and `c`, say that a repository has to be selected instead of doing
  nothing.
- The visible rows of the tree are the matching repositories of expanded
  families, so `a`, `F`, `U`, and `D` leave collapsed families out; rows
  outside the viewport still count. `r` refreshes every repository
  regardless (ADR 0012).
- Marks survive filters and collapsing. Marked targets in collapsed
  families count as hidden in the fetch message and the confirmations, as
  ADR 0038 requires for marks hidden by a filter.

Unavailable repositories stay members of their family. A fetch leaves them
out; the update confirmation lists them as blocked with their state.

### Order and expansion

Families are listed alphabetically, with the current sort order within
each family. The expansion is kept when switching between list and tree.

A text or quick filter expands every family with matches, so that a match
is never hidden in a collapsed family. Expanding or collapsing during such
a filter lasts until it is cleared, which restores the expansion from
before. The family filter selects families and does not expand them. The
keys of the tree act only in the tree.

### Families expanded at startup

`[ui].expanded_families` lists the families that start expanded; all
others start collapsed. Names match exactly and case-sensitively, without
patterns: families are free-form names from `[[repositories]]` and
`[[discovery]]`, and a family can come from several entries. An empty name
is a configuration error.

The setting is a default, not state. Expanding or collapsing at runtime
overrides it for that family, and nothing is written back. On `R`, a
changed setting resets the expansion of every family; otherwise the
runtime expansion is kept, as for `view` and `sort`. A family that first
appears after a reload starts with its default. The order of the names
does not count as a change. Clearing a filter restores the expansion with
these defaults.

A listed name that no family of the inventory carries is a warning in the
dashboard and of `--check`, not an error, because a family can be missing
only because a discovery root is unavailable. `headquarters status` has no
tree and ignores the setting
([ADR 0016](0016-non-interactive-status-command.md)); a scan with
`headquarters <path>` replaces the configured families on purpose. Neither
warns, and the setting still applies in the scan.

## Consequences

- A family action is a single key and needs no marks; marks remain the way
  to combine repositories across families.
- `F`, `U`, and `D` never reach into collapsed families, so collapsing a
  family removes it from "everything visible", and the configured families
  decide what that is right after startup.
- The families a user cares about are visible at startup without a key,
  and the configuration stays the only place that keeps this choice.
- A renamed family silently stops matching in a scan and in `status`; in
  the dashboard and `--check`, the warning shows it.
- Concrete keys are listed in [the key binding reference](../keybindings.md).
