#!/bin/sh
# Prints the release notes of a version: its section of the changelog and a
# link to its changes. The release job passes them to gh release create.
#
# Usage: release-notes.sh VERSION [CHANGELOG]
#
# VERSION may carry the v of the tag. CHANGELOG defaults to the CHANGELOG.md
# of the repository. The link comes from the link reference of the version
# at the end of the changelog. Relative links in the section point to the
# files at the tag, because the release page does not resolve them.
set -eu

version=${1:?usage: release-notes.sh VERSION [CHANGELOG]}
version=${version#v}
changelog=${2:-$(cd "$(dirname "$0")/.." && pwd)/CHANGELOG.md}

awk -v version="$version" '
# Prefixes are compared as strings, so that the dots of the version are not
# patterns, and with the closing bracket, so that 2.1.1 does not match 2.1.10.
BEGIN {
    heading = "## [" version "]"
    reference = "[" version "]: "
}
index($0, heading) == 1 { in_section = 1; found = 1; next }
/^## / || /^\[[^]]*\]: / { in_section = 0 }
index($0, reference) == 1 { url = substr($0, length(reference) + 1) }
in_section {
    lines[++n] = $0
    if ($0 ~ /[^ \t]/) {
        if (!first) first = n
        last = n
    }
}

# absolute points the relative link targets of line to the files at the tag.
function absolute(line,   out, target) {
    out = ""
    while (match(line, /[]][(][^)]+[)]/)) {
        target = substr(line, RSTART + 2, RLENGTH - 3)
        if (target !~ /^([A-Za-z][A-Za-z0-9+.-]*:|#)/) {
            sub(/^\.?\//, "", target)
            target = base "/blob/v" version "/" target
        }
        out = out substr(line, 1, RSTART + 1) target ")"
        line = substr(line, RSTART + RLENGTH)
    }
    return out line
}

function fail(message) {
    print "release-notes: " message > "/dev/stderr"
    status = 1
    exit 1
}

END {
    if (status) exit status
    if (!found) fail("no section for " version " in " FILENAME)
    if (!first) fail("the section for " version " is empty")
    if (url == "") fail("no link reference for " version " in " FILENAME)
    split(url, part, "/")
    base = part[1] "//" part[3] "/" part[4] "/" part[5]
    for (i = first; i <= last; i++) print absolute(lines[i])
    print ""
    print "**Full Changelog**: " url
}
' "$changelog"
