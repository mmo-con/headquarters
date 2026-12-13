# ADR 0064: Fixed structure of the detail panel

Status: Accepted, amended by [ADR 0072](0072-consistency-of-the-configuration.md)

## Context

The detail panel showed a section only when it had content, and in a
small panel whole sections gave way, the other branches first, and came
back when another left room ([ADR 0049](0049-consistency-of-the-user-interface.md),
[ADR 0050](0050-structure-of-the-detail-panel.md)). From one repository
to the next, the same information stood in a different place, and
whether a list was empty, unknown, or did not apply could only be
inferred from its absence. The order of the lists, incoming, outgoing,
recent commits, and other branches, did not follow what needs attention
first, and the changes of
[ADR 0061](0061-changed-files-in-the-detail-panel.md) needed a place in
it. In practice the panel was hidden with `[ui].detail_panel = false`:
it had no recognizable structure
([#196](https://github.com/mmo-con/headquarters/issues/196)).

## Decision

This record amends ADR 0036, ADR 0049, ADR 0050, and ADR 0061, and states
the whole structure of the panel of a repository.

**Sections.** The sections stand in the same order for every repository:

1. **Status**, with fixed lines: branch with upstream, relation,
   worktree, stash, and fetch age; an operation in progress and a
   mismatching remote are added when they apply. The worktree and the stash
   lines are always shown, with `?` for an unknown and `–` for a known zero.
2. **Error**, when there is one.
3. **Repository**: path, workspace, remotes, and linked worktrees.
4. The lists, in the order of the risk of losing work: **Changes**,
   **Outgoing**, **Branches**, **Incoming**, **Recent**. Uncommitted
   changes are lost with the worktree, outgoing commits with the machine,
   other branches hold unpublished work; incoming commits only wait for an
   update, and recent commits are information.

The list titles are short. A list that the configuration turns off,
`incoming_commits = 0`, `outgoing_commits = 0`, `recent_commits = 0`
([ADR 0072](0072-consistency-of-the-configuration.md)), or other branches that are
not read, is left out for every repository. Recent is left out when all
its commits are listed as outgoing.

**Empty and unknown lists.** A list that is known to be empty, or that
does not apply, is left out: the status, which always has its lines, says
so already, with a clean worktree and a relation such as `up to date`,
`no upstream`, `upstream gone`, or `detached`. Only for the other branches
it does not, and that none needs attention is not worth a line. A list
whose state is unknown must not look empty
([ADR 0006](0006-domain-state-and-errors.md)): it is a line with its
title, in the style of the section titles so that it still reads as a
section, and `?`. Consecutive unknown lists share a line, separated by
` · `, which wraps at the edge of the panel.

A line for every empty list, such as
`Changes – · Outgoing no upstream · Branches –`, was tried, so that each
title would keep its place. It repeated the status, was hard to read, and
did not keep the places, since every list with entries moves those below
it; what helps the eye is the order, which stays the same.

**Small panel.** When the panel is too small:

1. the repository section gives way as a whole;
2. the lists are shortened in the reverse order of the risk, down to one
   entry each: older recent commits, incoming commits, other branches,
   outgoing commits, and changes;
3. blank lines are dropped;
4. the lists other than the latest commit are shortened down to their
   title and the line that counts the rest, in the same order.

A list is never shortened by a single entry, since the line that would
count it takes the same room. Titles and the lines of unknown lists are never
dropped; if they do not fit, the end is cut off. Sections no longer come
back when another leaves room. While the panel has the focus, it scrolls,
as before ([ADR 0043](0043-inspecting-the-listed-commits.md)).

**Focus.** The commits are selected in the order of the panel: `c` and
`Tab` start at the newest outgoing commit when there is one.

## Consequences

- A title stands in the same place for every repository with the same
  kind of lists, and a list that is missing is empty or does not apply,
  never unknown.
- A clean repository that is up to date shows its status, the repository
  section, and its recent commits.
- A small panel keeps the status and every title before it shows the
  repository section; in a very small one, the latest commit can be cut
  off at the end.
- The stash line takes a line also for repositories without stash
  entries.
