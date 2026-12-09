# ADR 0054: Theme colors and presets

Status: Accepted

## Context

[ADR 0045](0045-surfaces-and-badges.md) made panel titles pills: an
inactive title stands on the selection background, and its text kept the
color of the old border, `inactive_border`, which also draws the rules
where no band or surface is drawn. The two uses need different colors: the
rules stand on the panel background, the title on the selection background.
In the presets, `inactive_border` was still the grey of a border, so an
inactive title had a contrast of 1.4 to 2.5 to its background. In the ANSI
presets, which keep the terminal's background, no single color suits both
uses on light and dark terminals.

This record amends the passages of ADR 0045 on the colors of panel titles
and on the meaning of `inactive_border`.

## Decision

### Panel titles

An inactive panel title has the selected foreground on the selection
background, like a keycap. `inactive_border` colors only the rules: section
titles drawn without a band, and the rule between panels side by side
without a surface.

## Consequences

- An inactive title is as readable as the selected row and the keycaps in
  every theme whose selected colors suit each other.
- `inactive_border` can be the grey of a rule without making a title
  unreadable.
