# ADR 0060: Reading in headquarters, acting in the Git client

Status: Accepted

## Context

[ADR 0001](0001-product-boundaries-and-technology.md) leaves work within a
repository to the Git client. Other multi-repository dashboards commit,
push, amend, discard, stash, switch branches, and show the state of pull
requests and CI themselves. Compared with them, opening the Git client for
a small task felt cumbersome, and
[#185](https://github.com/mmo-con/headquarters/issues/185) asked which
simple actions headquarters should offer itself.

The review used real collections of 12 and of 150 to 200 repositories,
with commits in four or more repositories a day. It found that the
requests came from comparing features, not from a gap in the workflow:
headquarters is useful in tandem with the Git client, which is one `Enter`
away, and what it lacks is on the level of the collection, where the Git
client cannot help, because it sees one repository. This record keeps the
result, so that the same comparison does not have to be argued again.

## Decision

**headquarters shows what is needed to decide what to do in a
repository; acting happens in the Git client.** It closes the gaps that
only a view of the collection can close: which files are changed and what
changed in them, a detail panel with a fixed structure, opening the Git
client at the panel that belongs to the selection, and launchers that fit
forges and the items of the panel
([#190](https://github.com/mmo-con/headquarters/issues/190)). The batches
of headquarters, fetch, safe update, and branch cleanup, act on the
collection and stay as they are.

### Actions that stay with the Git client

- **Commit, amend, discard, stash, push of a single repository, and
  switching branches.** They are work within one repository, which the
  Git client does better and with more options. Each would need the
  safety analysis that the safe update and the branch cleanup needed:
  hooks and their output, signing that needs a terminal, partial clones,
  clean filters, locks, and cancellation. The benefit would be the saved
  handover, which is one key.
- **A full-screen workspace for one repository**, with changes, commits,
  and diff. It hides the collection and is then a second Git client.

### Forge state

The state of pull requests, reviews, and CI is not shown. It would need
two APIs with different models (pull requests and merge requests, reviews
and approvals, checks and pipelines), a mapping of remotes and branches to
projects and pull requests that also covers forks, batched queries for 200
repositories, and authentication through `gh` and `glab` with several
accounts. Above all, CI state changes minutes after a push; loaded only on
an explicit key
([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)), the
table would show outdated CI state most of the time. Launchers with forge
CLIs answer these questions per repository, and `gh search prs` across
repositories.

### Boundary for write actions

A write action proposed in the future is considered only if it satisfies
all of these rules:

1. **Whole units:** it acts on whole files, commits, or branches, never on
   hunks or lines. Selecting hunks needs an interactive diff editor, the
   core of a Git client.
2. **No operation left in progress:** it never leaves a merge, rebase,
   cherry-pick, or conflict behind. headquarters cannot resolve such a
   state, and the user would be left halfway. This excludes a pull with
   merge or rebase and applying a stash.
3. **Nothing published is rewritten:** history is changed only where no
   remote-tracking branch contains it, and pushes are fast-forward only.
   The effect on others cannot be previewed.
4. **No silent loss:** uncommitted work is discarded only per file after
   its diff was shown, or recoverably. Git cannot restore uncommitted
   work.
5. **Batches only for uniform effects** that a confirmation can list, such
   as fetch, update, push, and branch cleanup. Creating or discarding work
   is single-repository: a confirmation can list commits and branches, not
   the meaning of file changes.
6. **Forges are read, not acted on.** Their CLIs and web interfaces cover
   creating, reviewing, and merging.

The safe update ([ADR 0086](0086-batch-fetch-and-safe-update.md)) and the
branch cleanup ([ADR 0090](0090-branch-cleanup.md),
[ADR 0094](0094-finishing-a-merged-checked-out-branch.md)) satisfy these
rules. A batch push of branches that are strictly ahead
([#95](https://github.com/mmo-con/headquarters/issues/95)) would satisfy
them too and remains a candidate; satisfying the rules is necessary, not
sufficient.

## Consequences

- New features of the interactive view read and explain; the Git client,
  started at the matching panel, acts.
- A request for an action within one repository is answered with this
  record, unless it brings a workflow that the tandem with the Git client
  cannot serve.
- The boundary gives a reason for every rejected action, so a rejection
  does not rest on a reference to this record alone.
- Forge state stays outside the table; a user who wants it per repository
  configures launchers.
