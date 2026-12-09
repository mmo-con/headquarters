# ADR 0053: Go version of the macOS tests

Status: Accepted

## Context

The test matrix builds with the minimum Go version from `go.mod`, so that
CI shows that the stated requirement holds
([ADR 0014](0014-dependency-security-and-go-toolchain.md)). With Go 1.26.0,
the macOS job hung in about one run in eight
([#170](https://github.com/mmo-con/headquarters/issues/170)): the race
detector of Go 1.26.0 to 1.26.4 on darwin instruments a system call that a
forked child makes before `exec`, so the child crashes or hangs
([golang/go#79804](https://github.com/golang/go/issues/79804)). The parent
then waits in `exec.Cmd.Start`, which no context can end. Go 1.26.5 and
Go 1.27 contain the fix. Only race-built binaries are affected; release
binaries are built without the race detector and with the newest stable Go.

Raising the `go` line to 1.26.5 would raise the requirement for building
from source because of a bug that affects only tests. Testing the minimum
minor version at its newest patch would no longer show that the code builds
with `.0`. Testing macOS without the race detector would drop a check.

This record amends the passage of ADR 0014 on the Go version of the test
matrix.

## Decision

The Linux jobs of the test matrix build with the minimum Go version from
`go.mod`. The macOS job builds with the newest stable Go release, including
its latest patch, like the release build.

## Consequences

- The minimum Go version is shown to hold on Linux only; a difference
  between Go versions that appears only on darwin goes unnoticed until the
  newest stable Go has it too.
- The macOS job tests the toolchain that builds the darwin release
  binaries.
- A new Go release can fail the macOS job for a change that did not cause
  it.
