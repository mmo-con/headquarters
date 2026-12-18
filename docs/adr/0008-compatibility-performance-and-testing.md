# ADR 0008: Compatibility, performance, and testing

Status: Accepted, amended by [ADR 0014](0014-dependency-security-and-go-toolchain.md),
[ADR 0082](0082-untrusted-repository-configuration.md), and
[ADR 0107](0107-unpublished-commits-of-the-checked-out-branch.md)

## Context

The application depends on Git process behavior and must stay responsive
across a collection of repositories. Tests need to exercise real Git
behavior without relying on a user's Git configuration.

## Decision

Support Linux and macOS, not Windows. Require Git 2.34 or newer and check
the version at startup. Inspect 200 repositories on a local SSD within two
seconds of cold start, excluding network activity.

Git 2.34 is the version of Ubuntu 22.04 LTS. Newer Git versions are used
where they help, and every difference is listed here:

| Git | Difference |
|---|---|
| 2.34 | the stash count needs one additional process per entry ([ADR 0081](0081-git-processes.md)) |
| 2.38 | the branch cleanup detects squash and rebase merges; older Git keeps such branches with a reason ([ADR 0092](0092-containment-check.md)) |
| 2.40 | the containment check of a branch runs in one process instead of one per commit ([ADR 0092](0092-containment-check.md)) |
| 2.44 | the containment check in a partial clone fails on missing objects instead of fetching them; older Git skips it in partial clones ([ADR 0092](0092-containment-check.md)); the commit box reads the changes of a commit in a partial clone if the clone has their objects; older Git shows only the message there ([ADR 0103](0103-inspecting-commits.md)) |

Raising the minimum would remove the first two rows, but Ubuntu 22.04 is
still in standard support; the minimum is reconsidered when that support
ends in 2027.

The process budget is three Git processes per entry and refresh, four for
detached HEAD, and one additional process with Git 2.34. A repository with
submodules needs more
([ADR 0082](0082-untrusted-repository-configuration.md)), and so
does a partial clone that lacks an object that `git status` needs
([ADR 0012](0012-no-persistent-state-and-no-automatic-activity.md)). Validation uses
one process per candidate on startup and rebuild. Selecting a repository
starts up to three read-only processes for its recent, incoming, and
outgoing commits, each only when its cache does not match
([ADR 0102](0102-commit-lists-of-the-selection.md)); without an upstream,
the unpublished commits take the place of the incoming and outgoing ones
with up to two
([ADR 0107](0107-unpublished-commits-of-the-checked-out-branch.md)). The specific
commands are in [ADR 0081](0081-git-processes.md).

Use unit tests for configuration, inventory, parsing, eligibility, fetch
deduplication, environment sanitization, scheduler limits, and TUI update
logic. Drive the TUI model with key messages. Git behavior is tested with
real temporary repositories, isolated from the user's Git configuration.

A test sets every configuration option to a value other than its default
and compares the whole configuration, and checks that it does so for every
field, so that an option that stops taking effect, also one added later,
fails a test; a reload is tested through every service it derives. Tests
fail rather than hang: a test that waits for events of the scheduler waits
through `testutil.Next`, which fails it at a deadline with a message that
names what it waited for, while the timeout of `go test` would end it only
with a dump of all goroutines. Scheduler tests that depend on the order of
goroutines run in a `testing/synctest` bubble and synchronize with
`synctest.Wait` instead of sleeping, so that they cannot pass because a job
has merely not started yet.

Integration tests cover worktree states, operations in progress, HEAD and
upstream states, remotes, linked worktrees, bare and invalid repositories,
inventory precedence, symlink loops, case-insensitive deduplication,
untrusted owners, inspection without `index.lock`, terminal isolation,
process-group termination, and fast-forward acceptance and rejection.
Expected states come from the Git CLI itself. Tests that need a particular
environment skip elsewhere: case-insensitive deduplication runs on
case-insensitive filesystems such as the macOS job, and untrusted owners
run as root, as in the Git 2.34 container job.

Handover tests use a controlled helper executable to report working directory
and environment and return chosen exit codes; they verify that events
produced during handover arrive afterward. Test the real handover to the
Git client manually, at least with the default lazygit, for alternate
screen, input, resize, redraw, and refresh.

## Consequences

A counting wrapper around real Git checks the process budget, a
scheduler test checks actual parallelism, and a TUI test checks that the
allocations of a frame do not grow with the number of repositories, since
the view is rendered after every message. These deterministic properties
guard performance without depending on machine speed.

`make perf` benchmarks 200 generated repositories locally. It is not in CI
because process startup on shared runners, especially macOS, is too erratic
for the two-second target. CI runs lint and race-detector tests with coverage
on Linux with Git 2.34, Linux with the latest Git, and macOS, checks the
code with staticcheck, which finds unused code that `go vet` misses, and
the shell scripts with shellcheck. A version-tag push creates a release
draft only after the matrix, staticcheck, and shellcheck pass; publication
is manual. [ADR 0014](0014-dependency-security-and-go-toolchain.md) sets the Go
version of the matrix and of releases and adds a vulnerability check that
the release draft also waits for.

The POSIX shell installer is shipped with each release and pins downloads
to its own release tag. It downloads over HTTPS only, including redirects,
with `curl` or GNU `wget`, verifies the archive's SHA-256 checksum before
extracting it, and replaces an existing binary only after the new one runs.
CI tests it on Linux and macOS with local archives and simulated downloads,
without contacting GitHub.
