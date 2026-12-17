# ADR 0085: Keys in menus

Status: Accepted

This record replaces, together with [ADR 0084](0084-launchers.md),
ADR 0051, ADR 0062, ADR 0063, and ADR 0068, whose text is in the tree of
the tag `v4.2.0`. It states how entries of the launcher, copy, and sort
menus are chosen with a key.

## Context

Choosing an entry of a menu was slow: a menu opens on its first entry and
wraps at both ends, so with nine launchers an entry took up to six keys,
about four on average, and every choice needed a look at the cursor before
`Enter`. [#42](https://github.com/mmo-con/headquarters/issues/42) proposed
launcher keys in the main view and was closed: they would collide with the
built-in keys of the main view, which use almost every letter, and with
future ones, and the help view would have to explain keys from the
configuration. The sort menu already chose an entry with a letter.

## Decision

**A key acts only in its open menu**, which shows it, so it cannot collide
with the keys of the main view, and the help view names the keys of the
menus in general, not each configured one. A key moves the cursor to its
entry and acts like `Enter`; on an entry that cannot run or copy, the menu
stays open and reports the reason. A key without an entry does nothing.
`j`, `k`, `Enter`, `Esc`, and `q` work in every menu, `o` closes the
launcher menu, and `y` the copy menu.

- **Launchers:** `key` is optional, one letter `a` to `z` or digit `0` to
  `9`; a launcher without one is chosen with the cursor.
- **Copy menus:** fixed keys per item, listed in
  [the key binding reference](../keybindings.md). A key keeps its meaning
  across menus where it can, such as `w` for a web address; an entry that
  appears once the details of a commit are read keeps its key, and no two
  entries of one menu share one
  ([ADR 0078](0078-copying-to-the-clipboard.md)).
- **Sort menu:** the first letter of each order.

**A menu keeps its target.** The launcher menu, the copy menu, and the
error view act on the row they were opened for, a repository or a family.
If an inspection or a new inventory selects another row while one of them
is open, such as when its repository leaves a filtered list, it closes
with a message that names the repository, also behind the quit
confirmation. Otherwise its keys would start a launcher, copy a value, or
fetch in the terminal for a repository the user did not choose, while only
the title of the menu changed; some launchers have side effects, such as
creating a pull request.

The menus show a key as a keycap in a column before the title, as the
footer and the help view show keys; an entry without a key leaves the
column empty, and a launcher menu in which no launcher has a key has none.

**Validation.** A launcher key is a configuration error if it is not a
single letter or digit, if it is `j`, `k`, `o`, or `q`, which the menu
itself uses, or if another launcher has it. Keys are unique across all
launchers, also between file and commit launchers, which never share a
menu, so that the rule stays simple. Two launchers may share a key only if
both list `hosts` and no host is in both lists, since a menu then offers at
most one of them ([ADR 0084](0084-launchers.md)); otherwise the message
names the shared host. Like other configuration errors, a key error names
the launcher, prevents the start and a reload with `R`, which keeps the
previous configuration, and `headquarters --check` reports it. The
reserved keys are fixed: reserving another later would reject
configurations that use it.

**Rejected alternatives.**

- Launcher keys in the main view (#42), for the reasons above.
- Digits by position for entries without a key: they shift when a launcher
  is added, removed, or moved and then start another program without
  warning, while some launchers have side effects, such as creating a pull
  request.
- A required key: every entry stays reachable with the cursor, so it would
  only add a configuration error.
- The first or the last launcher winning a duplicate key: a silent rule
  would let a key start another program than expected.
- Keeping a menu open on the row it was opened for once another row is
  selected: the menu would name a repository that the table no longer
  shows, while closing it shows that the state has changed.
- Opening the menu on the launcher chosen last: `o` and a key are as short
  as `o` and `Enter`.
- Launchers in `headquarters init`: it generates only the inventory
  ([ADR 0009](0009-starting-configuration-generation.md)); the example
  configuration and the documentation show them.

## Consequences

- `o` followed by a key starts a launcher, and `y` followed by a key copies
  a value, in two keys.
- The main view never changes its keys because of the configuration.
- A configuration error names a launcher key that is invalid, reserved, or
  used twice.
