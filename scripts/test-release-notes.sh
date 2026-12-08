#!/bin/sh
# Tests scripts/release-notes.sh against a changelog written for the tests.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
script=$here/release-notes.sh
tmp=$(mktemp -d "${TMPDIR:-/tmp}/headquarters-release-notes-test.XXXXXXXX")
trap 'rm -rf "$tmp"' 0
changelog=$tmp/CHANGELOG.md
failed=0

cat > "$changelog" <<'EOF'
# Changelog

The interface is described in [docs/status.md](docs/status.md).

## [Unreleased]

### Added

- An entry that is not released yet.

## [2.1.10] – 2026-12-09

### Fixed

- An entry of 2.1.10, see [the README](/README.md), [the status](./docs/status.md),
  and [the maintainer](MAILTO:maintainer@example.invalid).

## [2.1.0] – 2026-12-06

### Upgrading from 2.0

- A note for scripts.

### Added

- See [scripts/README.md](scripts/README.md),
  [#48](https://github.com/acme/hq/pull/48), and [above](#top).

## [2.0.0] – 2026-12-05

## [1.0.0] – 2026-11-01

### Added

- The first release.

[Unreleased]: https://github.com/acme/hq/compare/v2.1.10...HEAD
[2.1.10]: https://github.com/acme/hq/compare/v2.1.0...v2.1.10
[2.1.0]: https://github.com/acme/hq/compare/v2.0.0...v2.1.0
[2.0.0]: https://github.com/acme/hq/compare/v1.0.0...v2.0.0
[1.0.0]: https://github.com/acme/hq/releases/tag/v1.0.0
EOF

# notes VERSION [CHANGELOG] runs the script; its output goes to $tmp/stdout
# and $tmp/stderr, its exit status to $status.
notes() {
    status=0
    sh "$script" "$1" "${2:-$changelog}" > "$tmp/stdout" 2> "$tmp/stderr" || status=$?
}

ok() {
    printf 'ok - %s\n' "$1"
}

not_ok() {
    printf 'not ok - %s: %s\n' "$1" "$2"
    sed 's/^/    stdout: /' "$tmp/stdout"
    sed 's/^/    stderr: /' "$tmp/stderr"
    failed=1
}

# expect_notes NAME VERSION EXPECTED checks a successful run.
expect_notes() {
    notes "$2"
    printf '%s\n' "$3" > "$tmp/expected"
    if [ "$status" -ne 0 ]; then
        not_ok "$1" "exit status $status"
    elif ! cmp -s "$tmp/expected" "$tmp/stdout"; then
        not_ok "$1" "unexpected output, expected:$(printf '\n'; sed 's/^/    /' "$tmp/expected")"
    elif [ -s "$tmp/stderr" ]; then
        not_ok "$1" 'output on standard error'
    else
        ok "$1"
    fi
}

# expect_line NAME VERSION LINE checks that the notes contain LINE.
expect_line() {
    notes "$2"
    if [ "$status" -ne 0 ]; then
        not_ok "$1" "exit status $status"
    elif ! grep -Fqx -e "$3" "$tmp/stdout"; then
        not_ok "$1" "missing line: $3"
    else
        ok "$1"
    fi
}

# expect_failure NAME VERSION [CHANGELOG] checks that the run fails with a
# message and without notes.
expect_failure() {
    notes "$2" "${3:-}"
    if [ "$status" -eq 0 ]; then
        not_ok "$1" 'exit status 0'
    elif [ -s "$tmp/stdout" ]; then
        not_ok "$1" 'output on standard output'
    elif ! grep -Fq "$2" "$tmp/stderr"; then
        not_ok "$1" "message does not name $2"
    else
        ok "$1"
    fi
}

v210='### Upgrading from 2.0

- A note for scripts.

### Added

- See [scripts/README.md](https://github.com/acme/hq/blob/v2.1.0/scripts/README.md),
  [#48](https://github.com/acme/hq/pull/48), and [above](#top).

**Full Changelog**: https://github.com/acme/hq/compare/v2.0.0...v2.1.0'

expect_notes 'section with its subsections and the compare link' 2.1.0 "$v210"
expect_line 'compare link from the link reference' 2.1.0 \
    '**Full Changelog**: https://github.com/acme/hq/compare/v2.0.0...v2.1.0'
expect_line 'relative link points to the file at the tag' 2.1.0 \
    '- See [scripts/README.md](https://github.com/acme/hq/blob/v2.1.0/scripts/README.md),'
expect_line 'absolute link and anchor stay' 2.1.0 \
    '  [#48](https://github.com/acme/hq/pull/48), and [above](#top).'
expect_line 'root and dot relative links point to the file at the tag' 2.1.10 \
    '- An entry of 2.1.10, see [the README](https://github.com/acme/hq/blob/v2.1.10/README.md), [the status](https://github.com/acme/hq/blob/v2.1.10/docs/status.md),'
expect_line 'scheme in capitals stays' 2.1.10 \
    '  and [the maintainer](MAILTO:maintainer@example.invalid).'
expect_notes 'tag with a v prefix' v2.1.0 "$v210"
expect_notes 'last section ends before the link references' 1.0.0 '### Added

- The first release.

**Full Changelog**: https://github.com/acme/hq/releases/tag/v1.0.0'
expect_failure 'version that is a prefix of another' 2.1.1
expect_failure 'missing section' 3.0.0
expect_failure 'empty section' 2.0.0
grep -v '^\[1\.0\.0\]: ' "$changelog" > "$tmp/no-reference.md"
expect_failure 'missing link reference' 1.0.0 "$tmp/no-reference.md"

exit "$failed"
