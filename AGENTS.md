# Agent instructions

headquarters is a Go terminal application for managing a collection of local
Git repositories. Before changing code, read the relevant decisions linked
from [docs/architecture.md](docs/architecture.md). The accepted ADRs are the
source of truth for design decisions and their constraints.

## Commands

```sh
make build              # ./bin/headquarters
make lint               # go vet and gofmt check
make staticcheck        # staticcheck, a pinned version; CI runs it
make shellcheck         # shellcheck for scripts/*.sh; CI runs it
make vuln               # govulncheck; CI runs it with the newest stable Go
go test -race ./...     # all tests; CI also runs make coverage
make perf               # local performance benchmark
```

## Tests

- Add focused tests for new or fixed behavior to the existing test files.
- A bug fix starts with a test that reproduces the bug and fails before the
  fix.
- For temporary Git repositories, use the helpers in `internal/testutil`
  (`IsolateGit`, `InitRepo`, `Commit`, `Git`).
- TUI tests use `newModel`, `keys`, and `pump` (see
  `internal/tui/model_test.go` and `workflow_test.go`) and check rendered
  views with `plain` or `m.View()`.
- Follow the testing decisions in
  [ADR 0008](docs/adr/0008-compatibility-performance-and-testing.md).

## Invariants

Check every change against these; each comes from an accepted ADR.

- Unknown is not zero: an inspection failure must not yield a clean worktree
  or `Behind = 0`
  ([ADR 0006](docs/adr/0006-domain-state-and-errors.md)).
- Text from repositories, such as commit subjects, names, stderr, and
  directory names, passes through `domain.Printable` before display, also
  the output of a diff renderer, of which only color sequences are kept
  besides ([ADR 0106](docs/adr/0106-diff-renderer.md)), and
  remote URLs through `domain.RedactURL`
  ([ADR 0006](docs/adr/0006-domain-state-and-errors.md)); a URL that must
  stay usable, on the clipboard or in a field of the status report, through
  `domain.StripURLUserInfo`
  ([ADR 0078](docs/adr/0078-copying-to-the-clipboard.md),
  [ADR 0080](docs/adr/0080-status-report.md)).
- Only `internal/git` builds Git commands, and `internal/tui` does not import
  it; `internal/domain` depends on no other internal package
  ([ADR 0006](docs/adr/0006-domain-state-and-errors.md)).
- A change that adds Git processes stays within the process budget and
  updates the tests that use `countingGit` in
  `internal/git/integration_test.go`
  ([ADR 0008](docs/adr/0008-compatibility-performance-and-testing.md)).
- No state is kept between runs, and network access and inspection happen
  only on the triggers that
  [ADR 0012](docs/adr/0012-no-persistent-state-and-no-automatic-activity.md)
  lists.
- No new module dependency without the checks of
  [ADR 0014](docs/adr/0014-dependency-security-and-go-toolchain.md).

## Documentation

Keep documentation consistent with the change:

| Change | Update |
|---|---|
| configuration option | `docs/configuration.md`, `examples/config.toml` |
| key, symbol, or filter | `docs/usage.md`, help view in `internal/tui/keymap.go`, legend in `internal/tui/icons.go` |
| `status` option, exit status, or report field | `docs/status.md` |
| design decision or constraint | the relevant ADR; follow [ADR maintenance](docs/adr/README.md) |
| package structure | `docs/architecture.md` |
| user-visible feature | `README.md` |
| installer option or behavior | `scripts/README.md` |
| requirement, installation, or command-line option | `docs/installation.md` |
| user-visible change, fix, or deprecation | `CHANGELOG.md` under `Unreleased` |

Documentation and code comments are written in English.

## Issues and milestones

- Every issue has exactly one type label: `bug`, `feature`, `refactoring`
  (code maintenance without visible change, also tests), `performance`
  (same behavior, faster or fewer Git processes), `documentation`,
  `tooling` (CI, release, build, demo scripts, agent skills), or `concept`
  (a discussion, plan, or umbrella issue whose work is in other issues).
- Add `breaking` when the issue changes the public interface that the head
  of `CHANGELOG.md` defines, and a `priority:` label when its order
  matters. `deferred` marks a known limitation that is implemented only on
  actual demand.
- An issue that was discussed and rejected is closed as not planned, with
  a comment that gives the reason, and gets no label for it. A deferred
  issue is closed as not planned too, and keeps `deferred`, so
  `reason:"not planned" -label:deferred` finds the rejected ones.
- A milestone is a planned release. It is named after the expected version
  and renamed to the next major version when a `breaking` issue joins it.
  Its scope is set when it is created: a new issue goes to the backlog,
  without a milestone, unless the maintainer adds it or it makes an action
  fail or shows a wrong state.
- There are no open-ended milestones such as `5.x`; the backlog is ordered
  by the `priority:` labels. `/release` checks the milestone and closes it.

## Commits

- Each commit holds one logically complete change, and every commit passes
  the tests on its own.
- Commit subjects have the form `<area>: <summary>`. The area is usually the
  package, such as `tui`, `app`, or `git`, or `docs`, `ci`, or `deps` for
  changes outside the code; for example
  `tui: name a sort order other than name in the repository panel` or
  `docs: update the screenshot and the demo`.

## Definition of done

A change is done when:

- `make lint`, `make staticcheck`, and `go test -race ./...` pass;
  `make shellcheck` too if `scripts/` changed.
- Every new or fixed behavior has a focused test.
- The invariants above still hold.
- The documentation table above is satisfied.
- A user-visible TUI change was checked in the running application, not only
  through `m.View()`.
