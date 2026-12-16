# ADR 0101: Footer and help

Status: Accepted

This record replaces, together with
[ADR 0095](0095-principles-of-the-user-interface.md) and the records it
names, ADR 0036, ADR 0045, ADR 0046, ADR 0047, ADR 0048, ADR 0049,
ADR 0050, ADR 0052, ADR 0057, ADR 0061, ADR 0064, ADR 0065, ADR 0069, and
ADR 0074, whose text is in the tree of the tag `v4.2.0`. It states how the
footer and the help view name the keys.

## Context

A review at 205 and 117 columns found keys that a row offered but no place
named: a row with an error said `press e for details` in the detail panel
while the footer did not offer `e`, and inspecting the panel was found only
in the help. Adding hints made the footer too long for 120 columns, where
its end, `? all keys`, was cut off first. The help showed all keys and the
legends as one text of 55 lines at 160 columns and 110 at 80: a third
explained symbols, and a third listed keys of another part of the
interface than the one it was opened from.

## Decision

### Footer

The footer names the keys that apply to the current view, row, and marks,
as keycaps: `e` on a row with an error, also on a family row whose
repositories have errors, `c` when the panel lists items, `o` when the
launcher menu has entries, `d` beside the other keys of marks, and in the
focused panel `f` and `u`. Every key that a row offers is named in the
footer or in the detail panel, so the help is needed only for the rest; a
key whose condition does not hold, such as `t` in the error view without a
failed fetch, is not offered.

Hints that do not fit give way in a fixed order, so that the keys of marks,
`Enter`, `f`, `u`, `Esc`, and `?` stay; keys added later go first, so that
they never take the room of a hint shown before. A hint gives way whole and
is never cut off, and the last hint, `?` or the key that closes a dialog,
stays. A message is shortened so that this key keeps its room, and beyond a
short minimum the keys of marks; with less room it is left out. With marks,
their keys lead and keep their room beside a message and the progress of a
batch, so that `A`, which clears them, is not cut off. The order is in
[the key binding reference](../keybindings.md).

### Help

`?` opens the help on the page of the keys that act where it was opened:
the table, or the items of the focused panel. `Tab` and `Shift+Tab` turn to
the page of all keys, dialogs included, and to the page of the legends, in
a circle; the title names the page shown and the footer the page that `Tab`
shows, so that a key of another part is one `Tab` away. `?` always opens
the first page: nothing is kept between runs
([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)), and
within a run it is the page needed most. A group of keys states its
context, not each key; the groups of a page share two columns, and the
frame is as wide as the widest page, so it keeps its place between pages.
Dialogs do not offer `?`; their footers name their keys.

A searchable list of actions that runs the chosen one was considered
([#236](https://github.com/mmo-con/headquarters/issues/236)) and closed; the
pages would not stand in its way. Leaving out the keys of the tree while
the list is shown was rejected: it would save four lines but need a
condition per key instead of per group, and the entries say `tree:`.

## Consequences

- On a narrow terminal, the footer leaves out the keys for visible
  repositories before the keys of the row, and `?` always remains.
- In a terminal of 120×30, the keys of the table are read without
  scrolling; in one of 80×24, the first page still scrolls.
- A new group of keys has to state its context, or it is listed on the
  page of all keys alone; a test checks that every key of the help is in
  the key binding reference.
