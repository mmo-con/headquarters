# headquarters — Architecture

headquarters manages a collection of local Git repositories and hands
single-repository work over to a terminal Git client, lazygit by default.
This page is a map of the code and its architecture decisions; the ADRs are
the source of truth for the decisions, their rationale, and their
constraints.

## Packages

| Package | Responsibility |
|---|---|
| `cmd/headquarters` | flags, configuration lookup, version check, `--check`, `init`, `status` |
| `internal/config` | TOML decoding, defaults, paths, validation, themes |
| `internal/inventory` | discovery, patterns, identity, precedence, validation states |
| `internal/initconfig` | one-time scan and generation of a starting configuration, atomic file writing |
| `internal/git` | isolated Git command runner, parsers, inspection, fetch, update, branch fast-forward, branch deletion |
| `internal/jobs` | scheduler, timeouts, store locks, event queue |
| `internal/app` | application services, inspections, operations, branch cleanup, handover, health classification, filters, sorting, status collection and report |
| `internal/launcher` | Git client, commit viewer, launchers, diff renderer, web addresses |
| `internal/clipboard` | native clipboard tools, value checks |
| `internal/domain` | repository and operation models |
| `internal/tui` | Bubble Tea model, views, layout, theme, icons, key map |
| `internal/testutil` | real Git repositories for tests |

The TUI and the `status` command are frontends of the same services in
`internal/app`. The `status` command is read-only: it inspects the
repositories once and fetches only with `--fetch`; it never updates or
changes a repository ([ADR 0079](adr/0079-status-command.md)).

A package exports only what another package or a black-box test
(`package x_test`) uses; constants of an exported enumeration stay exported
together.

## Architecture decision records

The [ADR index](adr/README.md) explains how the records are maintained.

| Topic | Record |
|---|---|
| Product boundaries, technology, and configuration | [ADR 0001](adr/0001-product-boundaries-and-technology.md) |
| Inventory, identity, and repository stores | [ADR 0002](adr/0002-inventory-and-repository-identity.md) |
| Terminal handover and job coordination | [ADR 0005](adr/0005-terminal-handover-and-job-coordination.md) |
| Domain state and error handling | [ADR 0006](adr/0006-domain-state-and-errors.md) |
| Compatibility, performance, and testing | [ADR 0008](adr/0008-compatibility-performance-and-testing.md) |
| Generating a starting configuration | [ADR 0009](adr/0009-starting-configuration-generation.md) |
| No persistent state and no automatic activity | [ADR 0012](adr/0012-no-persistent-state-and-no-automatic-activity.md) |
| Dependency security and Go toolchain | [ADR 0014](adr/0014-dependency-security-and-go-toolchain.md) |
| Pinned actions and release provenance | [ADR 0044](adr/0044-pinned-actions-and-release-provenance.md) |
| Go version of the macOS tests | [ADR 0053](adr/0053-go-version-of-the-macos-tests.md) |
| Theme colors and presets | [ADR 0054](adr/0054-theme-colors-and-presets.md) |
| Long lists in confirmations | [ADR 0059](adr/0059-long-lists-in-confirmations.md) |
| Reading in headquarters, acting in the Git client | [ADR 0060](adr/0060-reading-in-headquarters-acting-in-the-git-client.md) |
| Consistency of the configuration | [ADR 0072](adr/0072-consistency-of-the-configuration.md) |
| Cursor of the text filter | [ADR 0076](adr/0076-cursor-of-the-text-filter.md) |
| Families in the tree | [ADR 0077](adr/0077-families-in-the-tree.md) |
| Copying to the clipboard | [ADR 0078](adr/0078-copying-to-the-clipboard.md) |
| Status command | [ADR 0079](adr/0079-status-command.md) |
| Status report | [ADR 0080](adr/0080-status-report.md) |
| Git processes | [ADR 0081](adr/0081-git-processes.md) |
| Untrusted repository configuration | [ADR 0082](adr/0082-untrusted-repository-configuration.md) |
| Git client | [ADR 0083](adr/0083-git-client.md) |
| Launchers | [ADR 0084](adr/0084-launchers.md) |
| Keys in menus | [ADR 0085](adr/0085-keys-in-menus.md) |
| Batch fetch and safe update | [ADR 0086](adr/0086-batch-fetch-and-safe-update.md) |
| Pinned branches in the safe update | [ADR 0087](adr/0087-pinned-branches-in-the-safe-update.md) |
| Reasons and the operations view | [ADR 0088](adr/0088-reasons-and-the-operations-view.md) |
| Reported branches and unpublished work | [ADR 0089](adr/0089-reported-branches-and-unpublished-work.md) |
| Branch cleanup | [ADR 0090](adr/0090-branch-cleanup.md) |
| The branch cleanup preview | [ADR 0091](adr/0091-the-branch-cleanup-preview.md) |
| Containment check | [ADR 0092](adr/0092-containment-check.md) |
| Deleting branches | [ADR 0093](adr/0093-deleting-branches.md) |
| Finishing a merged checked-out branch | [ADR 0094](adr/0094-finishing-a-merged-checked-out-branch.md) |
| Principles of the user interface | [ADR 0095](adr/0095-principles-of-the-user-interface.md) |
| Surfaces, badges, and progress | [ADR 0096](adr/0096-surfaces-badges-and-progress.md) |
| The repository table | [ADR 0097](adr/0097-the-repository-table.md) |
| The detail panel | [ADR 0098](adr/0098-the-detail-panel.md) |
| Focus of the detail panel | [ADR 0099](adr/0099-focus-of-the-detail-panel.md) |
| Layout of the focused detail panel | [ADR 0100](adr/0100-layout-of-the-focused-detail-panel.md) |
| Footer and help | [ADR 0101](adr/0101-footer-and-help.md) |
| Commit lists of the selection | [ADR 0102](adr/0102-commit-lists-of-the-selection.md) |
| Inspecting commits | [ADR 0103](adr/0103-inspecting-commits.md) |
| Reading diffs | [ADR 0104](adr/0104-reading-diffs.md) |
| Diff renderer | [ADR 0106](adr/0106-diff-renderer.md) |
| Unpublished commits of the checked-out branch | [ADR 0107](adr/0107-unpublished-commits-of-the-checked-out-branch.md) |
| Theme colors in 256 colors | [ADR 0108](adr/0108-theme-colors-in-256-colors.md) |

Installation and the command line, the configuration, the dashboard, and the
status command are documented in [installation.md](installation.md),
[configuration.md](configuration.md), [usage.md](usage.md), and
[status.md](status.md).
