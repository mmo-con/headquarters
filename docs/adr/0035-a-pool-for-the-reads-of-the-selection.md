# ADR 0035: A pool for the reads of the selection

Status: Accepted

## Context

The recent commits ([ADR 0003](0003-git-cli-and-process-isolation.md)),
the incoming commits ([ADR 0015](0015-showing-incoming-commits.md)), the
outgoing commits ([ADR 0025](0025-showing-outgoing-commits.md)), and the
branches of the branch cleanup preview
([ADR 0018](0018-deleting-merged-branches.md)) were read by jobs in the
inspection pool. That pool is filled by bulk inspections: at the start, on
`r`, on `R`, and after a fetch, one job per repository. A review found that
the detail panel then showed `loading…`, and the cleanup preview could not
be confirmed, until every inspection queued before them had finished.

## Decision

These reads run in a pool of their own. It has the limit of the inspection
pool, `[git].inspection_parallelism`, so that the cleanup preview of many
stores reads as many stores at once as before. Timeouts, locks, and
cancellation are unchanged: the reads are read-only, take no lock, and use
the inspection timeout.

## Consequences

- The details of the selected repository and the cleanup preview appear
  while inspections are still running.
- While both pools are busy, up to twice `inspection_parallelism` Git
  processes read repositories at once. The reads for the selection keep at
  most one request of each kind pending, so this happens only while a
  cleanup preview reads many stores during inspections.

This amends [ADR 0015](0015-showing-incoming-commits.md) and
[ADR 0025](0025-showing-outgoing-commits.md), whose reads ran in the
inspection pool.
