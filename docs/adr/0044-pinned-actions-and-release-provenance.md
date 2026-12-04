# ADR 0044: Pinned actions and release provenance

Status: Accepted

## Context

[ADR 0014](0014-dependency-security-and-go-toolchain.md) keeps the
dependencies and the toolchain of the release binaries current. It does not
cover how a downloaded archive can be traced back to the build that made it.

Release archives come with `checksums.txt` from the same release, and the
installer verifies the archive against it
([ADR 0008](0008-compatibility-performance-and-testing.md)). A checksum
detects a damaged download, but not a replaced release: whoever can replace
an archive can replace its checksum too.

The workflow referenced its actions by tags such as `actions/checkout@v7`.
Tags can be moved, so the release job, which may write releases, could run
other code than the one reviewed.

## Decision

**Pinned actions.** Every action in the workflow is referenced by a full
commit SHA, with its version as a comment, for example
`actions/checkout@<sha> # v7.0.1`. Dependabot keeps proposing updates
weekly ([ADR 0014](0014-dependency-security-and-go-toolchain.md)) and
updates the SHA and the comment together.

**Build provenance.** After building and checking the archives, the release
job creates a signed SLSA build provenance attestation with `actions/attest`
for the four archives and `install.sh`. It records the repository, the
workflow, the commit, and the tag that built them, signed with a short-lived
Sigstore certificate and stored in the attestations of the repository. Only
the release job gets the `id-token: write` and `attestations: write`
permissions this needs.

Anyone can verify an archive with
`gh attestation verify <archive> --repo mmo-con/headquarters`. The installer
keeps verifying the checksum only, so it does not depend on `gh`.

No SBOM is published. Go binaries embed their module list, which
`go version -m headquarters` prints, and an SBOM generator would add another
third-party action to the release job.

## Consequences

- An archive can be tied to the workflow run and commit that built it,
  independently of the release page.
- A moved tag of an action no longer changes what the workflow runs; updates
  arrive only as reviewed Dependabot pull requests.
- Attestations are created only for releases built after this decision.
- The release job depends on the attestation service; if it fails, no
  release draft is created.
