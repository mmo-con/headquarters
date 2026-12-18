# ADR 0096: Surfaces, badges, and progress

Status: Accepted

This record replaces, together with
[ADR 0095](0095-principles-of-the-user-interface.md) and the records it
names, ADR 0036, ADR 0045, ADR 0046, ADR 0047, ADR 0048, ADR 0049,
ADR 0050, ADR 0052, ADR 0057, ADR 0061, ADR 0064, ADR 0065, ADR 0069, and
ADR 0074, whose text is in the tree of the tag `v4.2.0`. It states the
visual language.

## Context

The interface looked dated next to other Bubble Tea tools on the same
framework: rounded borders around every panel, little padding, counters as
bracketed text, and section titles as grey rules that hardly stood out
([#108](https://github.com/mmo-con/headquarters/issues/108)). A design
review compared mockups of the whole view, of state badges, of the
position of the health symbol, of section titles, and of the fallbacks
without color and without Unicode.

## Decision

### Surfaces

Panels stand on a surface instead of a border: a panel is a title line,
a pill, and its content, with one cell of padding at each side, so it
needs the same width as with a border and gains its lines. Dim information
follows a title, such as the view, the order, the position, and the marks
of the repository panel, which names an order other than by name, so that
an order set with `[ui].sort` explains itself. The active text filter is a
solid badge in that title line, `filter <text>`, at the right edge of the
table, so that hiding the detail panel does not move it. The header does
not name it: beside the counters, even a short filter needs more than 150
columns.

The header and the footer are bands. Section titles, family rows, and the
group titles of dialogs are bands across the whole panel, or titled rules
without a band. Side by side, one column in the band color separates the
panels, the same in every terminal, whereas the terminal background would
draw a bar where it differs from the surface and nothing where it matches.
Dialogs keep a rounded border, since they are drawn over a dimmed view and
need an edge; the dimmed view and the dialog stay on the surface, so
opening one does not change the background.

`surface`, `band`, and `foreground` carry the surfaces. `foreground` is
needed because a background without a foreground leaves text in the
terminal's foreground, unreadable when a dark preset runs in a light
terminal. The default colors are the palette of the design review, the
family `headquarters` with a dark and a light variant; the presets based on
ANSI colors, such as `ansi`, keep the terminal's colors and suit both
backgrounds.

### Badges

A badge is a symbol and a word with one cell of padding at each side. Its
intensity follows the urgency of the state: solid, a background in the
state color, for errors, unavailable entries, failed fetches, operations
in progress, and the active quick filter; soft, a tint of the state color,
for diverged, behind, ahead, dirty, stale, detached, and upstream states
and header counters; quiet, a tint in regular weight, for clean, up to date,
queued, and running. The tint needs `#rrggbb` colors; otherwise a badge has
the band as background.

Badges appear in the header and the detail panel. The table keeps a colored
health symbol in its own column: a badge in every row made it restless and
hid the family rows between the states. The mark of a row has the color of
the cursor, since both select rows; no state symbol is square.

Header counters with matches are soft badges with their key, label, and
count; the key takes the place of a state symbol, because with both the
counters no longer fit 120 columns, and without it the filter of a counter
beyond the first few is not obvious. Counters without matches are dim.
Keys in the footer, the help, and the actions of a family are keycaps.

With the `nerd` icon set, the half circles of the Powerline symbols round
the ends of badges, pills, and keycaps at the same width. The rounding
follows the icon set rather than an option: it needs a Nerd Font, which the
icon set already states, and an option would multiply the combinations of
a look that is no public interface.

### Progress

The progress bar of a batch shows the outcome as well as the progress:
finished rows in their state colors, running rows dim, queued rows as a
faint track. Only outcomes have state colors, since running rows in the key
color, cyan in most presets, were hard to tell from completed ones in
green. A failed row stays visible however narrow the bar, and a failed
batch never ends in a green bar. Bars are drawn with `▉`, which leaves a
fine seam between cells, and a light runs over the running rows. Without
colors, dim and the light are lost, so running rows get `▒` and queued rows
`░`; otherwise a batch that has just started looked finished
([#338](https://github.com/mmo-con/headquarters/issues/338)). While the
operations view is open, the footer leaves the progress to it.

### Confirmations

The update confirmation and the cleanup preview group their rows by what
the batch does with them, with bands that name the group and its count,
in place of an action column. Rows look like rows of the table, and the
dialog keeps its height while the selection moves, so it does not jump;
long lists follow [ADR 0059](0059-long-lists-in-confirmations.md).

## Consequences

- Panels gain no width but lose the lines of their borders.
- One badge language appears in the header and the detail panel, while the
  table stays calm and the family rows stand out.
- Themes without `#rrggbb` colors cannot tint badges.
- With the `nerd` icon set, a terminal whose line height exceeds the font's
  may leave a seam around a cap.
