# ADR 0045: Surfaces and badges

Status: Accepted, amended by [ADR 0049](0049-consistency-of-the-user-interface.md),
[ADR 0050](0050-structure-of-the-detail-panel.md),
[ADR 0054](0054-theme-colors-and-presets.md),
[ADR 0059](0059-long-lists-in-confirmations.md), and
[ADR 0072](0072-consistency-of-the-configuration.md)

## Context

The interface looked dated next to other Bubble Tea tools, although it uses
the same framework: rounded borders around every panel, little padding,
counters as bracketed text, and section titles as grey rules that hardly
stood out from the labels below them
([#108](https://github.com/mmo-con/headquarters/issues/108)). A design
review compared mockups of the whole view, of state badges, of the
position of the health symbol, of section titles, and of the fallbacks
without color and without Unicode symbols.

Layout and colors are not part of the public interface (see
`CHANGELOG.md`), and the change carries no function. The new style
therefore replaces the old one in version 2.0; no legacy style is kept.
The principles of [ADR 0036](0036-user-interface.md) stay: color is never
the only carrier of information, `NO_COLOR` is honored, and every symbol
has a fallback.

This record amends the passages of ADR 0036 on panels, emphasis, the
header, family rows, and the sections of the detail panel, the passage of
[ADR 0043](0043-inspecting-the-listed-commits.md) on the content of the
commit box, and the passages of
[ADR 0086](0086-batch-fetch-and-safe-update.md) on the order of the rows
of the update confirmation, the prefix of their reason, and the room of
the incoming commits. The confirmation of
[ADR 0091](0091-the-branch-cleanup-preview.md) gains groups, which add to its layout.
The confirmations still showed the old style after the panels changed:
whole rows in one state color, an action column with `✗ delete` in the
symbol of failures, headers without titles for the first columns, three
or four lines of explanation, and a dialog whose height changed with the
incoming commits of the selected row.

## Decision

### Surfaces instead of borders

The repository panel, the detail panel, and the commit box that replaces
the table have no border. A panel is a title line followed by its content,
with one cell of padding on the left and right, so a panel needs the same
width as before. The title is a pill: the active panel's title in the
`focus` color on a tint of it, an inactive title on the selection
background, in the selected foreground since
[ADR 0054](0054-theme-colors-and-presets.md). Dim information follows the title: in the repository panel the
view, the sort order, the family, the position in the list or, in the tree,
the number of matching repositories, also in collapsed families, and the
total if a filter hides repositories; if it hides all of them, the list
names `0 repos` before the total, as the tree does. Like the list view,
sorting by name is evident and not named; another sort order is named,
such as `by health`, so that an order set with `[ui].sort` explains
itself. The number of marks
follows as a soft badge in the color of the mark, such as `■ 12 marked`; it
names no key, because keys are
keycaps in the footer, which starts with the keys for marks while any are
set, so that `A`, which clears them, is not cut off beside the progress of
a batch. The active text filter is named in the title line as a solid
badge in the accent color, `filter <text>`, so that it is noticed and is
recognizable without color. The badge ends at the right edge of the
table, above the end of the last column, so that hiding the detail panel,
which leaves the table its width, does not move it; aligned to the edge
of the panel, it jumped to the edge of the terminal. Only if the detail
panel abbreviated cells, which grow when it is hidden, does the badge
move with the widened table. The columns follow
the rows shown, so the badge follows the edge of the table when a filter
narrows it; since [ADR 0049](0049-consistency-of-the-user-interface.md),
a filter no longer narrows the table. Where the information leaves too little room before the
table edge, the badge reaches further right, after two columns of space,
up to the edge of the panel; a filter too long for that is shortened
within its badge before the information is, and a panel too narrow for
the title and the shortest badge leaves the badge out. A blank line
follows the title of a panel of at least eight lines. Header and footer
are bands and need no blank line to set them apart from the panels. Side
by side, one empty column in the band color separates the panels, so that
it looks the same in every terminal: the terminal background would draw a
bar where it differs from the surface and nothing where it matches it.
Without a surface, which would set them apart, the column is a rule. Stacked, the title line of the detail panel separates them.

Dialogs keep their rounded border: they are drawn over a dimmed view and
need an edge. The dimmed view and the dialog stay on the surface, so that
opening a dialog does not change the background. Their section titles, the group titles of the operations view
with symbol and count, and the titles of the help view are bands like the
section titles of the detail panel.

Three theme colors carry the surfaces. `surface` is the background of the
panels; without it, the terminal background shows. `band` is the
background of the header and footer lines, family rows, and section titles.
`foreground` is the color of text without a color of its own on both: a
background without a foreground would leave that text in the terminal's
foreground, which is unreadable when a dark preset runs in a light terminal
or the reverse. The ANSI-based presets, `ansi` included, set all three to
`default` and keep the terminal's colors, so they suit light and dark
backgrounds; without a band, section titles are rules. Existing theme keys keep working with a new meaning:
`active_border` colors the active panel title, `inactive_border` the rules
drawn without color, and `header_background` and `header_foreground` the
application name. Since [ADR 0054](0054-theme-colors-and-presets.md),
`inactive_border` no longer colors inactive titles. Since
[ADR 0072](0072-consistency-of-the-configuration.md), the keys are named after
what they color: `focus` is the former `active_border`, `rule` the former
`inactive_border`, and `family` the former `title`.

The default colors are the palette of the design review, the theme family
`headquarters` with a dark and a light variant; it applies without
`preset`. The previous ANSI defaults remain available as the preset `ansi`.

### Badges

A badge is a symbol and a word with one cell of padding on each side, such
as ` ✓ clean `. Its intensity follows the urgency of the state:

| Tier | Look | States |
|---|---|---|
| solid | background in the state color, bold | errors, unavailable entries, failed fetches, operations in progress, the active quick filter |
| soft | background tinted with the state color, text in the state color, bold | diverged, behind, ahead, dirty, stale, detached, no or gone upstream, header counters |
| quiet | tinted background, regular weight | clean, up to date, queued, running |

The tint mixes the state color into the band if both are `#rrggbb`
colors; otherwise the badge has the band as its background. Without
colors, brackets replace the padding, as in `[✓ clean]`, so a badge keeps
its width. A solid badge in the terminal's default color, which has no
color to fill with, is inverted.

With the `nerd` icon set, the rounded half circles of the Powerline
symbols, `U+E0B6` and `U+E0B4`, replace the padding of badges, of panel
titles and the application name, which are pills, and of keycaps, so that
their ends are round and their width stays the same. A cap is drawn in the
fill color of its badge, the background or, for an inverted badge, the
text color, on the background of the line around it. A badge without a
fill color, which shares the background of its line, keeps its padding.
Every Nerd Font contains these symbols, and several terminals draw them
themselves; Unicode has no half circle of a reliable width, so the other
icon sets keep the padding. The rounding follows the icon set rather than
an option of its own: it needs a Nerd Font, which the icon set already
states, and a further option would only multiply the combinations of a
look that is no public interface. The dimmed view behind a dialog has no
colors, so it shows blanks in place of the caps.

Badges appear in the header and the detail panel. The table keeps the
colored health symbol in its own column: a badge in every row made the
table restless and hid the family rows between the states. In the tree,
the symbol follows the tree guide and precedes the name, so the left edge
belongs to the family rows. The mark of a row, `■`, a checked box, has the
color of the cursor beside it: both select rows, while the key color
stands for running operations. No state symbol is square, and the `ascii`
mark `#` is no state symbol either.

### Emphasis

Bold marks the names of repositories with errors or critical states,
solid and soft badges, panel titles, and section titles. Metadata such as
ages, paths, and labels stays dim.

### Header and footer

The header is a band. The application name is a pill in the header
colors; on a terminal too narrow for it and the counters, it gives way
([ADR 0049](0049-consistency-of-the-user-interface.md)). Header counters with matches are soft badges with key, label, and
count, such as ` 1 dirty 3 `; counters without matches are dim text, such
as `5 errors 0`. The key is not bold, so it stands apart from label and
count. It takes the place of a state symbol: with both, the counters would
no longer fit 120 columns, and without the key, the filter of a counter
beyond the first few is not obvious. Dim counters share their padding, so
that only badges are set apart by an extra column.
The active quick filter is a solid badge. The header does not name the
text filter: the counters take up to about 130 columns with two-digit
counts, so beside them even a short filter such as `branch:feature` needs
more than 150, and the counters had to give way to it on most terminals.
The title line of the repository panel names it instead.

The footer is a band. Keys are keycaps, in the selected foreground on the
selection background, followed by a space and their dim description;
three spaces separate the hints. The help view and the actions of a family
show their keys as keycaps as well; the symbols of the legends in the help
view are no keys and have no cap. Without colors, brackets replace the
padding of a keycap, as in `[Enter]`. The activity that the
header showed, loading, inspecting, and the progress of a batch, moves to
the right side of the footer, before a message, which is a solid badge in
the success or error color. One column of space separates shortened hints
from the activity and keeps the message off the right edge. While the
filter is typed, the footer shows its text in a field in the colors of a
keycap, at least an eighth of the width wide, up to 16 cells, so that the
prompt stands apart from the key hints and leaves room for suggestions.

Known zeros in the count columns are fainter than dim text, a mix of the
dim color into the panel background, so that counts stand out.

### Family rows

A family row is a band across the whole panel, its padding included, like a
section title, with its toggle, its name in
the `family` color, and its count. The summary of a collapsed family starts
in the State column as before; only its symbols and counts have their state
colors, the words are dim, and nothing is bold, so that the summary stays
calm next to the states of the repositories. With a family row selected, the detail panel
has the sections Summary, with the number of matching repositories and the
health summary, and Actions, with the keys as keycaps.

### Detail panel

A section title is a band across the whole panel, its padding included,
with the title in bold in the selected foreground, starting in the column
of the labels below it. Without colors or a band, the titled rule
`── Status ──` remains. The status lists the branch with its upstream, the
relation to the upstream on its own `relation` line with a badge, an
operation in progress as a solid badge, the worktree, stash entries, the
fetch age, and a remote mismatch, in this order. The worktree line starts
with a badge for its state, solid for conflicts with their number, soft
for other changes, and quiet for a clean worktree; its other counts follow
as colored text. Lines
of the panel start at its left edge, without indentation, and remote
names in the label column are dim like the labels, like the other
metadata of the repository section, which no longer lists the family
([ADR 0050](0050-structure-of-the-detail-panel.md)). Short commit IDs are in
the warning color, also in the detail of the branch cleanup.

### Commit box

The commit box names the short ID in its title, followed by the list of the
commit and its position there, such as `incoming · 2 of 5`; the full ID is
offered by `y` and, since [ADR 0050](0050-structure-of-the-detail-panel.md), has a line of its own
again, in the warning color like short IDs. The author and commit times
show their age first and the absolute time dimmed, and an email follows
its name dimmed. Refs are quiet badges, tags in
the warning color, and a merge is a soft badge. The message and the changes
have section titles like the detail panel, each after a blank line. The statistic and every changed
file have a bar of their added and deleted lines, scaled to the largest
change, and the directory of a file is dimmed. Every file starts with its
status letter in a state color, `A`, `M`, `D`, `R`, or `C`, which the same
`git diff-tree` process reports with `--raw`.

### Confirmations

The update confirmation and the branch cleanup confirmation group their
rows by what the batch does with them, with bands like the groups of the
operations view: `Update`, `Blocked`, and `Up to date`, each with the
repositories before the pinned branches, and `Delete` and `Keep`. A band
names its group and the number of rows; the group replaces the action
column of a row. Rows look like rows of the table: the repository in the
text color, the branch in its color, the counts in their colors, ages and
the server and merge columns dim, and a short reason in the warning
color. A dim header line titles every column. The question is followed by
one dim line of explanation; the update confirmation adds one for pinned
branches when it lists them, and the number of rows per group
([ADR 0059](0059-long-lists-in-confirmations.md)).

The reason of the update and the detail block of the cleanup have the
lowercase labels of the detail panel, `reason`, `upstream`, `default`,
`commit`, and `decision`, and short IDs have the warning color. The
incoming commits of the selected row take a room of fixed height: a blank
line, the title, and as many lines as the row with the most incoming
commits needs, up to `[ui].incoming_commits` and a line for the rest; a
long list shortens it
([ADR 0059](0059-long-lists-in-confirmations.md)). The dialog keeps its height while the selection moves, so it does not jump.
A grouped list keeps at least six lines, three rows and the titles of two
groups with the blank line between them.

### Progress bars

The progress bar of a batch, in the head of the operations view and in the
footer, shows the outcome as well as the progress: completed, failed,
skipped, and cancelled rows in their state colors, then the running rows
in the dim color, then the queued rows as a faint track. Only outcomes
have state colors: running rows in the key color, which is cyan in most
presets, were hard to tell from the green of completed rows, so rows that
are not finished differ by lightness alone. A failed row
stays visible however wide the bar is, and a batch that failed does not
end in a green bar. Every status with rows takes at least one cell, taken
from the widest part, so that a single failure among many rows shows even
in the twelve cells of the footer. The head of the operations view counts
only the finished rows and their percentage; the group titles count the
rows by status.

Bars are drawn with `▉`, which fills seven eighths of a cell: terminals
draw block elements themselves, so the eighth that stays empty leaves a
fine seam between the cells, the texture of the design. The track uses
the same symbol in the faint color; without colors, it is `░`, so that the
progress stays visible. A light runs over the running rows with the
spinner, the dim color mixed halfway into the foreground, and pauses for
three frames before it starts over, so that a single running cell blinks
instead of glowing. While the operations view is open, the footer leaves
the progress to it. The change bars of the commit box use the same symbols.

## Consequences

- Panels gain no width but lose two lines of border; the table shows one
  more row.
- The same badge language appears in the header and the detail panel; the
  table stays calm and the family rows stand out.
- Without colors, panels have no surfaces and are separated by a rule
  side by side, section titles are rules, and badges and keycaps are
  bracketed; the badge of the text filter keeps the word `filter`.
- Themes without `#rrggbb` colors cannot tint badges; their badges share
  the band as background.
- With the `nerd` icon set, badges, pills, and keycaps are round; a
  terminal whose line height exceeds the font's may leave a seam above and
  below a cap. Further palettes are left for later.
