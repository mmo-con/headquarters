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
changes a repository ([ADR 0016](adr/0016-non-interactive-status-command.md)).

## Architecture decision records

The [ADR index](adr/README.md) explains how the records are maintained.

| Topic | Record |
|---|---|
| Product boundaries, technology, and configuration | [ADR 0001](adr/0001-product-boundaries-and-technology.md) |
| Inventory, identity, and repository stores | [ADR 0002](adr/0002-inventory-and-repository-identity.md) |
| Git commands, parsing, and process isolation | [ADR 0003](adr/0003-git-cli-and-process-isolation.md) |
| Terminal handover and job coordination | [ADR 0005](adr/0005-terminal-handover-and-job-coordination.md) |
| Domain state and error handling | [ADR 0006](adr/0006-domain-state-and-errors.md) |
| Compatibility, performance, and testing | [ADR 0008](adr/0008-compatibility-performance-and-testing.md) |
| Generating a starting configuration | [ADR 0009](adr/0009-starting-configuration-generation.md) |
| Copying values to the clipboard | [ADR 0010](adr/0010-copying-to-the-clipboard.md) |
| Families in the tree | [ADR 0011](adr/0011-families-in-the-tree.md) |
| No persistent state and no automatic activity | [ADR 0012](adr/0012-no-persistent-state-and-no-automatic-activity.md) |
| Dependency security and Go toolchain | [ADR 0014](adr/0014-dependency-security-and-go-toolchain.md) |
| Non-interactive status command | [ADR 0016](adr/0016-non-interactive-status-command.md) |
| Untrusted repository configuration | [ADR 0021](adr/0021-untrusted-repository-configuration.md) |
| Configurable Git client | [ADR 0024](adr/0024-configurable-git-client.md) |
| Configured expanded families | [ADR 0028](adr/0028-configured-expanded-families.md) |
| Clean filters of the repository configuration | [ADR 0031](adr/0031-clean-filters-of-the-repository-configuration.md) |
| Finishing started local changes | [ADR 0032](adr/0032-finishing-started-local-changes.md) |
| User interface | [ADR 0036](adr/0036-user-interface.md) |
| Commit lists of the selection | [ADR 0037](adr/0037-commit-lists-of-the-selection.md) |
| Batch fetch, safe update, and operations view | [ADR 0038](adr/0038-batch-fetch-and-safe-update.md) |
| Branch cleanup | [ADR 0039](adr/0039-branch-cleanup.md) |
| Unpublished checked-out branch and local-only repositories | [ADR 0040](adr/0040-unpublished-checked-out-branch-and-local-only-repositories.md) |
| Reported branches in the cleanup preview | [ADR 0042](adr/0042-reported-branches-in-the-cleanup-preview.md) |
| Inspecting the listed commits | [ADR 0043](adr/0043-inspecting-the-listed-commits.md) |
| Pinned actions and release provenance | [ADR 0044](adr/0044-pinned-actions-and-release-provenance.md) |
| Surfaces and badges | [ADR 0045](adr/0045-surfaces-and-badges.md) |
| Bounded table columns | [ADR 0046](adr/0046-bounded-table-columns.md) |
| Symbol state and count titles | [ADR 0047](adr/0047-symbol-state-and-count-titles.md) |
| Spreading the table on wide terminals | [ADR 0048](adr/0048-spreading-the-table-on-wide-terminals.md) |
| Consistency of the user interface | [ADR 0049](adr/0049-consistency-of-the-user-interface.md) |
| Structure of the detail panel | [ADR 0050](adr/0050-structure-of-the-detail-panel.md) |
| Launchers and keys in menus | [ADR 0051](adr/0051-launchers-and-keys-in-menus.md) |
| Narrow author column of commit lines | [ADR 0052](adr/0052-narrow-author-column-of-commit-lines.md) |
| Go version of the macOS tests | [ADR 0053](adr/0053-go-version-of-the-macos-tests.md) |
| Theme colors and presets | [ADR 0054](adr/0054-theme-colors-and-presets.md) |
| Finishing a merged checked-out branch | [ADR 0055](adr/0055-finishing-a-merged-checked-out-branch.md) |
| Fields and null values of the status report | [ADR 0056](adr/0056-fields-and-null-values-of-the-status-report.md) |
| Configured detail panel | [ADR 0057](adr/0057-configured-detail-panel.md) |
| Status inspects only the candidates of the filter | [ADR 0058](adr/0058-status-inspects-only-filter-candidates.md) |
| Long lists in confirmations | [ADR 0059](adr/0059-long-lists-in-confirmations.md) |
| Reading in headquarters, acting in the Git client | [ADR 0060](adr/0060-reading-in-headquarters-acting-in-the-git-client.md) |
| Changed files in the detail panel | [ADR 0061](adr/0061-changed-files-in-the-detail-panel.md) |
| Launchers that wait for Enter | [ADR 0062](adr/0062-launchers-that-wait-for-enter.md) |
| Launchers for the hosts of repositories | [ADR 0063](adr/0063-launchers-for-the-hosts-of-repositories.md) |
| Fixed structure of the detail panel | [ADR 0064](adr/0064-fixed-structure-of-the-detail-panel.md) |
| Focusing files and branches | [ADR 0065](adr/0065-focusing-files-and-branches.md) |
| Diff of a changed file | [ADR 0066](adr/0066-diff-of-a-changed-file.md) |
| Git client at the focused item | [ADR 0067](adr/0067-git-client-at-the-focused-item.md) |
| Launchers for focused files and branches | [ADR 0068](adr/0068-launchers-for-focused-files-and-branches.md) |
| Layout of the focused detail panel | [ADR 0069](adr/0069-layout-of-the-focused-detail-panel.md) |
| Diff of a commit | [ADR 0070](adr/0070-diff-of-a-commit.md) |
| Diff renderer | [ADR 0071](adr/0071-diff-renderer.md) |
| Consistency of the configuration | [ADR 0072](adr/0072-consistency-of-the-configuration.md) |
| File of a commit | [ADR 0073](adr/0073-file-of-a-commit.md) |
| Pages of the help view | [ADR 0074](adr/0074-pages-of-the-help-view.md) |
| Copying text of several lines | [ADR 0075](adr/0075-copying-text-of-several-lines.md) |
| Cursor of the text filter | [ADR 0076](adr/0076-cursor-of-the-text-filter.md) |

User-facing configuration, keys, and the status command are documented in
[configuration.md](configuration.md), [keybindings.md](keybindings.md), and
[status.md](status.md).
