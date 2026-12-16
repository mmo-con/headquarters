# ADR 0040: Unpublished checked-out branch and local-only repositories

Status: Accepted

## Context

This record amends the reporting of other branches in
[ADR 0038](0038-batch-fetch-and-safe-update.md#other-branches).

The health column ([ADR 0036](0036-user-interface.md)) rated a repository
whose checked-out branch has no upstream as healthy. The State column showed
`no upstream`, but the health symbol was `✓`, sorting by health placed the
repository among the healthy ones, and `summary.health` of
`headquarters status` ([ADR 0016](0016-non-interactive-status-command.md))
counted it as `ok`. Another local branch without upstream, in contrast,
made the repository need attention
([ADR 0038](0038-batch-fetch-and-safe-update.md#other-branches)). The
checked-out branch is the one most likely to hold new work, and work on a
branch without upstream is not published anywhere. No record gave a reason
for the difference
([#100](https://github.com/mmo-con/headquarters/issues/100)).

Repositories without any remote are a different case: they are often local
on purpose, such as experiments or notes, and have nowhere to publish to.
Yet another local branch without upstream made such a repository need
attention, so a local-only repository with more than one branch never
looked healthy.

## Decision

A repository with at least one remote whose checked-out branch has no
upstream needs attention, like one whose upstream is gone. The State column
keeps its no-upstream symbol `∅`
([ADR 0047](0047-symbol-state-and-count-titles.md)); the health column
shows the attention symbol. The rule
applies regardless of commits: a branch just created with `git switch -c`
is flagged as well, as other branches are, because deciding whether it has
commits of its own would need a comparison with the default branch on every
refresh, beyond the process budget of
[ADR 0008](0008-compatibility-performance-and-testing.md).

A repository without any remote keeps its health. Unknown remotes flag
nothing, as for the stale fetch and the remote mismatch. A detached HEAD
stays attention for its own reason, and an unborn HEAD, which has no
commits to publish, stays unchanged.

In a repository known to have no remote, other local branches are not
reported for having no upstream either, so local-only repositories are
consistently healthy. They are still reported for other reasons: a missing
pinned branch, or a local upstream, which is another branch of the
repository, that they are ahead of or behind. With unknown remotes, they
are reported as before.

The filter token `is:noremote`, and with it the `--fail-on` state
`noremote`, selects the repositories known to have no remote, so that
local-only repositories can be found and checked deliberately. It is an
additional state, so the version of the status report does not change.

**`unpublished` includes the checked-out branch.** The filter token
`is:unpublished`, and with it the `--fail-on` state, matches a repository
in which any local branch holds work that exists only locally, by one rule
for all branches: no upstream, a gone upstream, or commits ahead of it.
The name suggested this, while it meant only the other branches, so a
check for work left behind had to combine `unpublished`, `ahead`, and
`noupstream`, and the combination also reported local-only repositories
([#265](https://github.com/mmo-con/headquarters/issues/265)). The
exceptions of this record apply: in a repository known to have no remote,
a branch without upstream does not count. An unborn HEAD has no commits. A
detached HEAD has no branch; whether its commits are on one would need a
Git process per repository, beyond the budget of
[ADR 0008](0008-compatibility-performance-and-testing.md), and the state
`detached` selects it. Unknown state matches `unknown`, never
`unpublished`. The branch column, the quick filter of other branches, and
`branches` of the status report still describe only the other branches.

**`noupstream` needs a branch.** `is:noupstream` matches a checked-out or
unborn branch without upstream or with a gone one, no longer a detached
HEAD, which has no branch that could have an upstream.

Both change the meaning of a state of the status report, so its `schema`
is 3 ([ADR 0016](0016-non-interactive-status-command.md)).

## Consequences

- Sorting by health, the health summary of family rows, and
  `summary.health` place unpublished work on the checked-out branch with
  the other repositories that need attention.
- A repository that only ever lives locally does not need an upstream to
  look healthy, also with several branches; `is:branches`,
  `is:unpublished`, and `branches` of the status report no longer list its
  branches without upstream. Adding a remote makes them visible.
- Scripts that treated `health: ok` as "nothing to publish" now see such
  repositories as `attention`; `states` still names `noupstream` as the
  reason.
