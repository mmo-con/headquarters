# ADR 0108: Theme colors in 256 colors

Status: Accepted

## Context

The presets of [ADR 0054](0054-theme-colors-and-presets.md) have `#rrggbb`
colors. A terminal without true color, such as one reached over SSH, which
does not pass `COLORTERM` on, shows the nearest of its 256 colors: a cube
of six levels of red, green, and blue, and 24 greys. Lip Gloss leaves the
choice to termenv, which compares the nearest color of the cube with the
darkest grey only, by a distance of the color library go-colorful.

A dark color of little saturation, as the surface, the band, and the
selection of a dark preset are, thus became that grey or a saturated color
of the cube, whichever the library found closer, and light ones became
colors of the cube. Which colors stayed apart was a matter of chance: in
`tokyonight-day`, the selection had the color of the surface. go-colorful
1.5.0 measures the distance differently, which shows reds as reds that
were the darkest grey before, such as `error` of `one-dark`, and makes the
surface, the band, and the selection of `headquarters-dark`, the default,
and of two Tokyo Night presets one color
([#349](https://github.com/mmo-con/headquarters/pull/349)).

## Decision

Where the terminal has 256 colors, headquarters maps the `#rrggbb` colors
of a theme itself: to the nearest color of the cube or the nearest of the
24 greys, whichever is closer, with `Convert256` of `charmbracelet/x/ansi`,
which the application depends on already. The colors are mapped when the
theme is made, since Lip Gloss offers no place to do it when it renders.
Colors that are mixed, such as the tints of badges
([ADR 0096](0096-surfaces-badges-and-progress.md)) and of diffs
([ADR 0105](0105-drawing-diffs.md)), are therefore mixed before, from the
`#rrggbb` colors.

The greys are ten steps apart, and some have a color of the cube beside
them that differs by less. Two of the 256 colors that differ by no more
than neighboring greys count as one color where a rule asks whether the
terminal tells two colors apart, as for the tints of a diff.

A test checks for every preset with fixed colors that the selection
differs from the surface in 256 colors, by more than such a pair.

Rejected alternatives:

- Leaving the mapping to termenv, with a selection that shows by its bold
  text alone: the default theme is among the presets this hits, and the
  result changes with the color library.
- Keeping go-colorful at 1.4.1: it only postpones the change, since later
  versions of the Charm modules require the newer one, and it keeps the
  reds that are shown as the darkest grey.

## Consequences

- In 256 colors, the shades of the presets change: a color that is
  closest to a grey becomes that grey, not the darkest one or a color of
  the cube. The selection differs from the surface in every preset.
- The choice between the cube and the greys still uses a distance of
  go-colorful, so a new version can move a color to a neighbor. Which
  presets keep the tints of a diff in 256 colors depends on it; a preset
  that loses them shows the markers `+` and `-`.
- The band can still have the color of the surface there; the title of a
  section is bold on it.
- The mapping to 16 colors stays with termenv.
