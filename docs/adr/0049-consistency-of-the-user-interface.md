# ADR 0049: Consistency of the user interface

Status: Accepted, amended by [ADR 0050](0050-structure-of-the-detail-panel.md),
[ADR 0051](0051-launchers-and-keys-in-menus.md), and
[ADR 0064](0064-fixed-structure-of-the-detail-panel.md)

## Context

A review of the interface with a set of repositories in every state, at
205 and 117 columns and without colors, found places where the interface
was inconsistent with its own principles
([ADR 0036](0036-user-interface.md),
[ADR 0045](0045-surfaces-and-badges.md)).

The footer showed only the actions that apply, but not all of them: a row
with an error said `press e for details` in the detail panel, while the
footer did not offer `e`, and inspecting the commits of the panel with `c`
was found only in the help view. Adding hints made the footer too long for
120 columns, where its end, `? all keys`, was cut off first. The error view
offered `t fetch in terminal` for every repository, also without a failed
fetch or a remote. The launcher menu offered *Open remote in browser* for a
remote without a web address and reported the reason only after it was
chosen, while the copy menu named the same reason in its list. The actions
of a family row did not list `d`, which also acts on families.

Symbols that share a column were hard to tell apart in common fonts: the
health column marked errors with `✗` and critical states with `✘`, in the
same color and weight, and the HEAD and upstream slot of the State column
([ADR 0047](0047-symbol-state-and-count-titles.md)) showed a detached HEAD
as `⌀` beside `∅` for no upstream. In the review, an unavailable entry and
a diverged repository looked the same.

A detail panel too small for its content dropped its section titles after
its blank lines. Below the table, at 117 columns, it then listed an
incoming commit, `… and 2 more`, and an outgoing commit without a title,
so that the incoming and the outgoing commit could not be told apart.
The detail panel below the table had a fixed height of 9 lines, while the
table above it left many lines empty with a small inventory. The header
counters need 120 columns with single-digit counts and 128 with
two-digit ones, so below the 130 columns of the side-by-side layout the
last counters, stashed and stale, were cut off.

The columns of the table were as wide as the widest cells of the rows
shown. Typing a filter narrowed them with every character, and beside the
table, the detail panel moved left by up to a third of the terminal,
although [ADR 0048](0048-spreading-the-table-on-wide-terminals.md) had
made the spread independent of the filter for the same reason.

This record adds to the passages of ADR 0036 and ADR 0045 on the footer
and the dialogs, and amends the symbol of a detached HEAD in ADR 0047, the
passage of ADR 0036 on a small detail panel, the passage of ADR 0045
on the application name in the header, and the passages of ADR 0036 and
ADR 0045 on the column widths and the filter badge.

## Decision

### Applicable actions

The footer of the main view adds `e errors` on a row with an error,
`c commits` when the detail panel lists commits, `o launch` on a repository
whose launcher menu has entries, and `d` beside the other keys of marks.
Hints that do not fit give way in a fixed order: `o`, `d`, `U`, `F`, `y`,
`c`, `e`, and `/`, so that the keys for marks, `Enter`, `f`, `u`, `Esc`,
and `?` stay visible; `o` and `d` go first, so that they never take the
room of a hint that was there before them. If these do not fit either,
they give way from the right, except `?`. In the footer of a family row
and of the dialogs, hints give way from the right,
except the last one, which closes the dialog. A hint gives way whole and
is never cut off. A message in the footer is shortened so that `?` or the
key that closes the dialog keeps its room, and beyond a short minimum
also the keys of marks; with less room, the message is left out.

The error view offers `t` only when the last operation of the repository
is a failed fetch, which a fetch in the terminal can retry, for example
with a passphrase; otherwise `t` does nothing. The detail panel names `e`
as a keycap, like the footer.

An item of the launcher menu that cannot run for the selected repository
names the reason, dimmed, as the copy menu does: since
[ADR 0051](0051-launchers-and-keys-in-menus.md), a launcher whose
placeholder has no value, such as `{web_url}` without a remote, and a
launcher whose program was not found. Choosing it keeps the
menu open and reports the reason.

The actions of a family row list `d` with `f` and `u`.

### Symbols

Symbols that share a column differ in their shape, not in a detail such as
the weight of a stroke. The health column marks critical states with `▲`
in the `unicode` icon set; `✘` remains the symbol of conflicts in the
State column and the worktree badge, where `✗` marks only a failed fetch
in another slot. A detached HEAD is `@` in the `unicode` icon set, as in
the `ascii` one and in Git's notation of revisions; the HEAD and upstream
slot then holds `○`, `@`, `∅`, and `⊘`. The `nerd` icon set already uses
distinct glyphs. The untracked count keeps `?`, the symbol of Git prompts,
although `?` also marks an unknown value: a count column is titled with
the symbol, and an unknown value has the warning color.

### Small detail panel

Since [ADR 0064](0064-fixed-structure-of-the-detail-panel.md), only the
repository section gives way, before the lists are shortened, and no
section comes back; the rest of this passage is replaced by that record.

A section title is never dropped. When the lists are shortened and the
blank lines dropped as before, and the panel is still too small, whole
sections give way, in the order of
[ADR 0050](0050-structure-of-the-detail-panel.md) (before it, from the
bottom, the static repository section first), and the remaining sections
are fitted again with their lists as long as possible. Only a first section that is too long by itself is cut off at
its end.

Below the table, the detail panel takes the lines that the table does not
need for the rows of all repositories and families, and at least 9 lines,
or a third of a small terminal, as before. The table's need follows the
inventory, not the rows shown, so that filtering, the tree, and expanding
families do not move the panels. While the panel has the focus, the
commit box in place of the table and the panel share the height.

### Header

When the header is too narrow for the application name and all counters,
the name gives way first; if the counters still do not fit, their labels
are shortened: `diverged` to `div`, `errors` to `err`, `branches` to `br`,
and `stashed` to `stash`. The counters then need about 89 columns with
single-digit counts. A version or a name is not needed to use the view,
while a counter that is cut off hides a quick filter.

### Column widths

The columns are as wide as the widest cells of all repositories, including
those that a filter hides, as the list shows them, and of the rows shown,
which add the tree guides. They are measured with the spread of ADR 0048
and kept until a new inventory or an inspection changes a repository.
Filtering no longer changes the widths, the place of the filter badge, or
the width of the detail panel beside the table.

## Consequences

- Every key that a row offers is named in the footer or the detail panel,
  so that the help view is needed only for the rest.
- On a narrow terminal, the footer leaves out the keys for visible
  repositories before the keys of the row; `?` always remains.
- The launcher menu is as wide as the copy menu, so that a reason fits.
- An error and a critical state are told apart by the symbol alone, as
  are a detached HEAD and a missing upstream.
- Every line of the detail panel stands under the title of its section; a
  small panel shows fewer sections instead.
- With a small inventory, the stacked detail panel shows all its sections;
  with a large one, it keeps 9 lines and the table scrolls.
- Below 120 columns, or 128 with two-digit counts, the header no longer
  names the application.
- A filter that leaves only short names keeps the table as wide as the
  inventory needs, so the detail panel does not grow; a repository hidden
  by the filter can abbreviate the cells of the rows shown, as it can keep
  the table from spreading.
