# ADR 0057: Configured detail panel

Status: Accepted

## Context

[ADR 0036](0036-user-interface.md) lets `i` hide the detail panel and show
it again, for a user who scans many repositories and needs the details only
now and then, and shows the panel at every start. Below 130 columns the
panel takes 9 lines of the main area; such a user presses `i` after every
start. [ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)
rules out remembering the choice between runs.

## Decision

`[ui].detail_panel`, a boolean, decides whether the detail panel is shown
at startup; the default `true` shows it. A boolean suffices because the
panel is either shown or hidden; where it is placed is a separate question
that the layout answers by the terminal width, and a setting for it would
be a key of its own.

The setting is a default, not state:

- `i` overrides it at runtime; nothing is written back.
- On `R`, a changed setting takes effect; otherwise the runtime state is
  kept, as for `view` and `sort`
  ([ADR 0028](0028-configured-expanded-families.md)).
- Inspecting the commits of the panel shows a hidden panel until the focus
  returns to the table, as with `i`
  ([ADR 0043](0043-inspecting-the-listed-commits.md)).

The commit lists of the selection are read whether the panel is shown or
hidden, as ADR 0036 states for `i`, so the setting starts no process and
the process budget of
[ADR 0008](0008-compatibility-performance-and-testing.md) is unchanged.
`headquarters status` has no detail panel and ignores the setting
([ADR 0016](0016-non-interactive-status-command.md)).

## Consequences

- A user who rarely needs the details starts with the full table without a
  key, and the configuration stays the only place that keeps this choice.
- Hidden at startup, the panel's information is one key away. Only the
  help names `i`, as before; a user who sets `false` has chosen to hide
  the panel and knows the key.
