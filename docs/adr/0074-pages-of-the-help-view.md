# ADR 0074: Pages of the help view

Status: Accepted

## Context

`?` showed all keys and, below them, the legends of the symbols as one
text ([ADR 0036](0036-user-interface.md)). With the keys of the focused
detail panel and of the dialogs it had grown to 55 lines in a terminal of
160 columns and to 110 lines in one of 80: it covered the screen and
still had to be scrolled. Of these lines, a third explained symbols, not
keys, and a third listed keys of another part of the interface than the
one the help was opened from: the keys of the table do not act in the
focused detail panel, those of the panel not in the table, and a dialog
names its keys in the footer
([ADR 0049](0049-consistency-of-the-user-interface.md)).

A list of actions that is searched and that runs the chosen action was
considered ([#236](https://github.com/mmo-con/headquarters/issues/236)).
It answers more, also in a terminal of 24 lines, but it needs decisions of
its own and a prototype. The pages do not stand in its way: a search can
be added to them.

Leaving out the keys that act only in the tree while the list is shown was
considered too. It would save four lines and need a condition per key
instead of per group; the entries say `tree:`.

## Decision

This record amends ADR 0036.

**The help view has three pages.** `Tab` shows the next page and
`Shift+Tab` the previous one, in a circle. The title names the page shown,
such as `Help ─ table`, and the footer the page that `Tab` shows. A page
starts at its top.

**The first page lists the keys that act where the help was opened.** From
the table these are the keys of navigation, view, repository, and batch;
from the focused detail panel, the keys of its items. `?` always opens
this page; no page is remembered
([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md) keeps
nothing between runs, and within a run the first page is the one that is
needed most).

**The second page lists all keys**, including those of the dialogs, as
the help did before.

**The third page explains the symbols**: the health column and the other
symbols, in the icon set in use.

**A group of keys belongs to one context.** The table, the detail panel,
or a dialog is stated per group in the list of key bindings, not per key.
The groups of a page are shared between two columns of about the same
height; a narrow terminal shows one column.

**The frame is as wide as the widest page**, so that it keeps its place
between the pages.

## Consequences

- In a terminal of 120×30, the keys of the table are read without
  scrolling; the keys of the detail panel take 13 lines.
- A key of another part of the interface is one `Tab` away. The footer of
  the help names that page, so that it is found.
- In a terminal of 80×24, the page of the table still scrolls: one column
  has 41 lines there.
- A new group of keys has to state its context, or it is listed on the
  page of all keys alone.
- `?` is not offered in the dialogs; their footers name their keys.
