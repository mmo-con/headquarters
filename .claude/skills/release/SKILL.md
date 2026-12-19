---
name: release
description: Prepare and publish a release of headquarters, in an interview with the maintainer, from the changelog to the published GitHub release.
disable-model-invocation: true
---

# Release headquarters

Only the maintainer starts this skill, with `/release`. It runs the whole
release: it proposes what needs judgment, asks once, and does the rest. It
stops at the three approvals below; each approval is the maintainer's
permission for exactly the outward-facing steps it lists, and for nothing
else. Never push, merge, tag, or publish outside them.

Stop and ask whenever something does not match this description, such as a
failing check you cannot fix on the release branch, an unexpected commit on
`main`, or an existing tag. Never force-push, delete or move a tag, change a
ruleset, or bypass a required check.

## Waiting for the CI

A run that is queued or in progress is not a failure, and neither is a run
that does not exist yet: GitHub creates it some seconds after a push, a
merge, or a tag. Wait for the run to appear, checking again for up to two
minutes, then follow it with `gh run watch ID --exit-status`. Stop only if
the run fails, is cancelled, or does not appear in that time. Where this
description says that a run passed, wait for it in this way.

## What the repository enforces

- Tags have the form `vMAJOR.MINOR.PATCH`. A ruleset forbids deleting or
  moving `v*` tags: once pushed, a tag is final, and a broken release is
  fixed by the next patch release.
- `main` changes only through pull requests, merged with rebase, after the
  checks `test (git 2.34)`, `test (latest git)`, `test (macos)`, and
  `govulncheck` pass.
- Pushing a tag runs the release job of `.github/workflows/ci.yml`: it
  writes the notes with `scripts/release-notes.sh`, builds the archives
  with `make release`, attests them, and creates a draft release. The notes
  are the section of the version in `CHANGELOG.md` and the link to its
  changes; the job fails if the section is missing.

## Phase 0: preflight, without questions

Check, and stop with the reason if one fails:

- the branch is `main`, the working tree is clean, and `main` equals
  `origin/main` after `git fetch`
- `gh auth status` succeeds
- the push run of the CI for `HEAD` on `main` passed, with all test jobs
  (`gh run list --branch main --event push --commit "$(git rev-parse HEAD)"`);
  the daily scheduled run only scans for vulnerabilities and does not count
- `## [Unreleased]` in `CHANGELOG.md` has entries

Collect the previous tag, which is the highest version
(`git tag --list 'v*' --sort=-v:refname | head -n 1`), the commits since it
(`git log --cherry-pick --right-only --format='%h %s' PREV...HEAD`), and the
pull requests merged since it. `git describe` would miss a patch release
from a maintenance branch such as `release/3.0`, whose tag `main` does not
contain. Of its commits, `--cherry-pick` leaves out those that `main` holds
unchanged; the section of the patch release in `CHANGELOG.md` names the
others, which are no news for the new release.

## Phase 1: interview

Prepare every proposal first, then ask all questions in one round. Give the
reasons with each proposal.

1. **Version.** Derive it from the rules at the top of `CHANGELOG.md`: a
   change or removal of the public interface (command line, configuration
   file, keys of the interactive view, report of `headquarters status`)
   makes a major release; `Added` or `Deprecated` entries make a minor
   release; only `Fixed` or `Security` entries make a patch release. The
   layout, colors, and messages are not part of the public interface: a
   `Changed` or `Removed` entry that touches only them makes a minor
   release. A key that the documentation names counts as public interface.
   A key that it covers only by a catch-all, such as "any other key closes
   the view", does not: narrowing the catch-all makes a minor release, with
   an entry under `Upgrading from X.Y`.
2. **Milestone.** Name the open milestone of the release and its open
   issues (`gh issue list --milestone TITLE --state open`). An open issue
   holds the release until it is closed or the maintainer moves it to the
   backlog. If the title of the milestone is not the derived version,
   propose to rename it. A release without a milestone, such as an urgent
   patch release, needs none.
3. **Changelog.** Compare the commits and pull requests with the entries
   under `Unreleased` and propose corrections:
   - a user-visible change without an entry
   - an entry that fixes or changes something added in the same release;
     it belongs to the entry of that feature, not under `Fixed`
   - an entry under the wrong heading; the headings are, in this order,
     `Upgrading from X.Y`, `Added`, `Changed`, `Deprecated`, `Removed`,
     `Fixed`, `Security`
   - a change that users or scripts must act on, such as a renamed option
     or a filter that matches differently; it needs an entry under
     `### Upgrading from X.Y` (the previous minor, or `X.x` for a major)
4. **Media.** Propose to keep the screenshot and the demo GIF unless the
   interface changed visibly or a feature that the README shows changed
   since they were taken (`git log -1 -- docs/images`). Every recording adds
   up to 600 kB to the history for good. Name the commits that would justify
   a new recording.
5. **Major release only.** List the `Deprecated` entries since the previous
   major release and ask whether they were removed. Deprecations are made in
   feature pull requests before the release, never in the release itself.

## Phase 2: prepare the branch

1. Create `doc/release-X.Y.Z` from `main`.
2. If the media are retaken: run, with the fixtures from `HQ_DEMO_FIXTURES`
   (ask for the path if it is not set),

   ```sh
   scripts/demo/record.sh
   TAPE=screenshot.tape scripts/demo/record.sh
   ```

   `scripts/demo/compress.sh` fails if a file is larger than its limit. Then
   shorten the tape or make its terminal smaller; do not raise the limit
   without the maintainer's consent.

   Look at the screenshot and at one frame per second of the GIF, for
   example `ffmpeg -i docs/images/headquarters-demo.gif -vf fps=1 DIR/%02d.png`
   with a temporary directory: no local paths and no email addresses other
   than `example` ones, readable text, the colors of the states, current
   symbols and footer hints, the update with its progress bar and skipped
   rows, the diff of a changed file, the launcher menu, and the branch
   cleanup. If the content of the demo changed, adjust its description in
   `README.md`. Commit `docs: update the screenshot and the demo`.
3. Edit `CHANGELOG.md`: apply the agreed corrections, turn `## [Unreleased]`
   into `## [X.Y.Z] – YYYY-MM-DD` (an en dash, today's date), add an empty
   `## [Unreleased]` above it, point the `[Unreleased]` link reference at
   `compare/vX.Y.Z...HEAD`, and add
   `[X.Y.Z]: https://github.com/mmo-con/headquarters/compare/vPREV...vX.Y.Z`
   below it. Commit `docs: prepare the changelog for X.Y.Z`, with a body
   that names the corrections.
4. Run what the CI runs, and stop on any failure: `make lint`,
   `make staticcheck`, `go test -race ./...`, `make test-installer`, `make test-release-notes`,
   `make shellcheck`, `make vuln`. Then `sh scripts/release-notes.sh X.Y.Z`
   must print the notes, and `make release VERSION=vX.Y.Z` must build;
   remove `dist/` afterwards with `make clean`.

## Approval 1: push and pull request

Show the commits, `git diff --stat main`, the notes from
`scripts/release-notes.sh`, and the pull request text: title
`Prepare the X.Y.Z release`, body after `.github/pull_request_template.md`
(Problem, Change per commit, Behavior changes "None; documentation only",
Verification). After the approval:

- `git push -u origin doc/release-X.Y.Z` and `gh pr create`
- watch the checks with `gh pr checks --watch`; fix a failure with a new
  commit on the branch and report it

## Approval 2: merge and tag

This is the point of no return. Show the pull request with its passed
checks and the tag to be created. After the approval:

1. `gh pr merge NUMBER --rebase`, then `git switch main` and
   `git pull --ff-only`.
2. Check that `main` holds exactly the commits of the pull request on top of
   the previous `main`, and that its tree equals the tree of the branch
   (`git diff --quiet doc/release-X.Y.Z main`). Stop if not.
3. Wait until the push run of the CI for the new `HEAD` of `main` passed.
4. `make tag TAG=vX.Y.Z` and `git push origin vX.Y.Z`.

## Phase 3: check the draft

Wait for the CI run of the tag (`gh run list --branch vX.Y.Z`). If a job
failed for a reason outside the code, such as a runner problem, rerun it
with `gh run rerun --failed`; never create a second tag for the same version.
Then check, in a temporary directory:

- the draft has the four archives `headquarters_vX.Y.Z_{linux,darwin}_{amd64,arm64}.tar.gz`,
  `checksums.txt`, and `install.sh` (`gh release view vX.Y.Z --json isDraft,assets,body`)
- `gh release download vX.Y.Z` and `sha256sum -c checksums.txt` pass
- `gh attestation verify FILE --repo mmo-con/headquarters` passes for every
  archive and for `install.sh`
- the body matches the output of `scripts/release-notes.sh X.Y.Z`,
  ignoring line endings and trailing whitespace, which GitHub may change
- the binary of the archive for this machine prints `headquarters vX.Y.Z`
  with `--version`

## Approval 3: publish

Show the results of phase 3 and the draft URL. Until the release is
published, the URL has the form `releases/tag/untagged-…`; that is not an
error. After the approval:

- `gh release edit vX.Y.Z --draft=false --latest`
- close the milestone of the release, if it has one:
  `gh api -X PATCH repos/mmo-con/headquarters/milestones/NUMBER -f state=closed`
- install the published release into a temporary directory and check the
  version:

  ```sh
  dir=$(mktemp -d)
  curl -fsSL https://github.com/mmo-con/headquarters/releases/download/vX.Y.Z/install.sh |
    HEADQUARTERS_BIN_DIR="$dir" sh
  "$dir/headquarters" --version
  rm -rf "$dir"
  ```
- report the release URL and what was checked
