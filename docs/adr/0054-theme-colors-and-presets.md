# ADR 0054: Theme colors and presets

Status: Accepted, amended by [ADR 0072](0072-consistency-of-the-configuration.md)

## Context

[ADR 0096](0096-surfaces-badges-and-progress.md) made panel titles pills: an
inactive title stands on the selection background, and its text kept the
color of the old border, `inactive_border`, which also draws the rules
where no band or surface is drawn. The two uses need different colors: the
rules stand on the panel background, the title on the selection background.
In the presets, `inactive_border` was still the grey of a border, so an
inactive title had a contrast of 1.4 to 2.5 to its background. In the ANSI
presets, which keep the terminal's background, no single color suits both
uses on light and dark terminals.

The presets with fixed colors were added before ADR 0096 and kept the roles
of that time: `clean` was the dim color, so that clean and up-to-date
badges looked disabled, `ahead` was the color of `success`, and in several
presets `behind` was the color of family names. The light presets took
their state colors from the original palettes, which are meant for text in
an editor; as badges on a tinted band and as solid badges with light text,
several had a contrast below 2. Two presets left `selected_foreground` at
the terminal's color although they set the surface.

This record amends the passages of ADR 0096 on the colors of panel titles
and on the meaning of `inactive_border`.

The headquarters theme, the palette of the design review, serves as the
model for the roles of the other presets.

## Decision

### Panel titles

An inactive panel title has the selected foreground on the selection
background, like a keycap. `rule`, named `inactive_border` before
[ADR 0072](0072-consistency-of-the-configuration.md), colors only the rules: section
titles drawn without a band, and the rule between panels side by side
without a surface.

### Roles of the preset colors

Every preset with fixed colors gives each color the role it has in the
headquarters theme, taken from its own palette:

- `clean` and `success` are its green; `ahead` its purple or magenta;
  `behind` its cyan; `dirty` its yellow, `warning` its orange, `error` its
  red. Where two of these are too alike in a palette, such as the yellow
  and green of Gruvbox Light, the next color of the palette takes one role.
  A palette that lacks a hue altogether, such as Carbonfox without yellow
  and orange, takes it from the palette it is built on, IBM Carbon, so that
  a changed worktree is never shown in the color of another state.
- `selected_accent`, `focus`, and `header_background` are one
  color that is none of `clean`, `dirty`, `error`, and `warning`, so that
  the cursor, the marks, and the filter badge are not taken for a state.
- `dim` is the grey of comments; it is not the color of a state.
- Every color is a `#rrggbb` color, so that no text falls back to the
  terminal's colors on a fixed surface.

### Contrast

A preset color that misses a contrast below is lightened toward white in
a dark preset, or darkened toward black in a light one, by the smallest
step that meets it. The ratios follow WCAG 2:

| Colors | On | At least |
|---|---|---|
| `foreground` | `surface`, `band` | 4.5 |
| `selected_foreground` | `selected_background`, `band` | 4.5 |
| `header_foreground` | `header_background` | 4.5 |
| state colors, `key`, `branch`, `family`, `selected_accent`, `focus` | `surface`, which also covers solid badges | 4.5 |
| the same colors | the tint of a soft badge | 3 |
| the same colors | `selected_background` | 3 |
| `family` | `band` | 4.5 |
| `dim` | `surface` / `band` | 3.5 / 3 |

Tests check these ratios and the separate roles for every preset with
fixed colors. The ANSI presets follow the terminal's palette, whose colors
are not known; they are checked by eye in light and dark palettes.

## Consequences

- An inactive title is as readable as the selected row and the keycaps in
  every theme whose selected colors suit each other.
- `rule` can be the grey of a rule without making a title
  unreadable.
- Clean and up-to-date states, ahead, and behind have the same hue in every
  preset, so that switching a preset changes the look but not the meaning
  of a color.
- The colors of the light presets, and of a few dark ones such as the red of
  Monokai, differ from their original palettes; they keep the hue.
- A new preset has to meet the same roles and ratios.
