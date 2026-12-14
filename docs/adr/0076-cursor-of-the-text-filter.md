# ADR 0076: Cursor of the text filter

Status: Accepted

## Context

The text filter is the most common way to reach one repository among many.
In the tree it expands every family with matches, so that matches are never
hidden ([ADR 0011](0011-families-in-the-tree.md)), but the cursor stayed on
the family row: the next `Enter` collapsed the family and hid the match. In
the list, a cursor whose row was hidden kept its position, which could be
the last match. In both views, a step on the way could lose a row that
matches the finished filter: while `is:dirty` is typed, `is` is part of a
name and can hide every row.

The row under the cursor also decides what `f`, `u`, and `d` act on without
marks ([ADR 0038](0038-batch-fetch-and-safe-update.md)).

## Decision

`/` searches, the quick filters narrow the table. In the list and in the
tree, the cursor follows the text while it is typed:

- It stays on the repository where `/` was pressed if that matches, and
  otherwise goes to the first matching repository shown. Every step starts
  from that row, not from the result of the step before.
- Without a filter that takes effect, because the text is empty or only an
  unfinished token such as `is:d`, it is on the row where `/` was pressed.
  `Esc` in the prompt therefore returns there.
- If an inspection brings the first match or hides the one under the cursor,
  the cursor looks for a match in the same way. It does not leave a match
  because another one is now first.

`Enter` keeps the row under the cursor. Clearing the applied filter keeps
it too, or goes to the family row if the family is collapsed again.

The rule applies to every token. Moving the cursor only for names was
rejected: `branch:` and `path:` find a repository as well, and the rule
would depend on the token.

The quick filters and the family filter do not move the cursor to a match.
On a family row, a quick filter such as `2` followed by `u` acts on the
matching repositories of that family, as ADR 0011 describes.

## Consequences

- `/`, part of a name, `Enter`, and `Enter` open a repository from any row.
- After a typed `is:behind`, `f`, `u`, and `d` act on one repository, not on
  the matches of a family. `F`, `U`, and `D` reach all matches shown, and
  `[` goes to the family row.
- A typed `is:dirty` and the quick filter `1` show the same rows, but can
  leave the cursor on different ones.
- In a family collapsed during the filter, matches are not shown, so the
  cursor does not go to them.
