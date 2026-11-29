#!/bin/sh

version='@VERSION@'

say() {
    printf '%s\n' "$@" >&2
}

die() {
    printf 'headquarters installer: %s\n' "$*" >&2
    exit 1
}

case "$version" in
    ''|*[!a-zA-Z0-9._-]*) die 'Use install.sh from a published headquarters release.' ;;
esac

system=$(uname -s) || die 'Could not detect the operating system.'
machine=$(uname -m) || die 'Could not detect the architecture.'
case "$system" in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    *) die "Unsupported operating system: $system (expected Linux or macOS)." ;;
esac
case "$machine" in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) die "Unsupported architecture: $machine (expected amd64 or arm64)." ;;
esac
# A shell translated by Rosetta reports x86_64 on Apple Silicon.
if [ "$os/$arch" = darwin/amd64 ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null)" = 1 ]; then
    arch=arm64
    say 'Running under Rosetta; installing the arm64 build.'
fi

bindir=${HEADQUARTERS_BIN_DIR:-}
if [ -z "$bindir" ]; then
    [ -n "${HOME:-}" ] || die 'HOME is not set.'
    bindir=$HOME/.local/bin
fi
case "$bindir" in
    /*) ;;
    *) die 'HEADQUARTERS_BIN_DIR must be an absolute path.' ;;
esac
if command -v curl >/dev/null 2>&1; then
    fetch=curl
elif command -v wget >/dev/null 2>&1; then
    fetch=wget
else
    die 'curl or wget is required.'
fi

name=headquarters_${version}_${os}_${arch}
archive=$name.tar.gz
base=https://github.com/mmo-con/headquarters/releases/download/$version
work=$(mktemp -d "${TMPDIR:-/tmp}/headquarters-install.XXXXXXXX") ||
    die 'Could not create a temporary directory.'
staged=
cleanup() {
    if [ -n "$staged" ]; then rm -f "$staged"; fi
    rm -f "$work/$archive" "$work/checksums.txt" "$work/headquarters"
    rmdir "$work"
}
trap cleanup 0
trap 'exit 1' HUP INT TERM

# wget cannot restrict redirects to HTTPS, so wget_download follows them
# itself and accepts only https:// locations.
wget_download() {
    url=$base/$1
    hops=0
    while :; do
        headers=$(wget -q -S --max-redirect=0 --tries=3 --connect-timeout=10 \
            -O "$work/$1" "$url" 2>&1) && return 0
        location=$(printf '%s\n' "$headers" | LC_ALL=C awk '
            { sub(/\r$/, "") }
            $1 ~ /^HTTP\// { status = $2; location = "" }
            tolower($1) == "location:" { location = $2 }
            END { if (status ~ /^3/) print location }
        ')
        [ -n "$location" ] || return 1
        case "$location" in
            https://*) ;;
            *) die "Refused a redirect to a non-HTTPS URL for $1." ;;
        esac
        hops=$((hops + 1))
        [ "$hops" -le 5 ] || die "Too many redirects for $1."
        url=$location
    done
}

download() {
    if [ "$fetch" = curl ]; then
        curl -q -fsSL --proto '=https' --proto-redir '=https' --retry 3 --connect-timeout 10 \
            -o "$work/$1" "$base/$1"
    else
        wget_download "$1"
    fi || die "Could not download $1 from release $version."
}
say "Downloading headquarters $version for $os/$arch"
download "$archive"
download checksums.txt

checksum=$(LC_ALL=C awk -v file="$archive" '
    $2 == file || $2 == "*" file {
        count++
        if (NF == 2 && length($1) == 64 && $1 ~ /^[[:xdigit:]]+$/) hash = $1
    }
    END {
        if (count != 1 || hash == "") exit 1
        print hash
    }
' "$work/checksums.txt") || die "Expected exactly one valid SHA-256 entry for $archive."

(
    cd "$work" || exit 1
    if command -v sha256sum >/dev/null 2>&1; then
        printf '%s  %s\n' "$checksum" "$archive" | sha256sum -c - >/dev/null 2>&1
    elif command -v shasum >/dev/null 2>&1; then
        printf '%s  %s\n' "$checksum" "$archive" | shasum -a 256 -c - >/dev/null 2>&1
    else
        die 'sha256sum or shasum is required.'
    fi
) || die "SHA-256 verification failed for $archive."
say 'Verified SHA-256 checksum'

tar -xOzf "$work/$archive" "$name/headquarters" > "$work/headquarters" &&
    [ -s "$work/headquarters" ] || die "Could not extract headquarters from $archive."

dest=$bindir/headquarters
mkdir -p "$bindir" || die "Could not create $bindir."
[ ! -d "$dest" ] || die "$dest is a directory."
# The previous version is empty if the existing file does not report one.
existing=
previous=
if [ -e "$dest" ]; then
    existing=yes
    reported=$("$dest" --version 2>/dev/null </dev/null) || reported=
    previous=${reported#headquarters }
    case "$previous" in
        "$reported"|*[!a-zA-Z0-9._-]*) previous= ;;
    esac
fi
# Stage next to the destination so replacement is a rename on the same filesystem.
staged=$(mktemp "$bindir/.headquarters.XXXXXXXX") || die "Could not stage the binary in $bindir."
install -m 755 "$work/headquarters" "$staged" || die "Could not install headquarters in $bindir."
# Run the staged copy so that a binary that cannot run here, for example
# for another architecture or on a noexec filesystem, does not replace a
# working one.
staged_version=$("$staged" --version 2>/dev/null </dev/null) ||
    die "The headquarters binary from $archive does not run on this system."
[ "$staged_version" = "headquarters $version" ] ||
    die "The headquarters binary from $archive reports '$staged_version' instead of 'headquarters $version'."
mv -f "$staged" "$dest" || die "Could not install headquarters in $bindir."
staged=

if [ -z "$existing" ]; then
    say "Installed headquarters $version to $dest"
elif [ -z "$previous" ]; then
    say "Replaced $dest (unknown version) with headquarters $version"
elif [ "$previous" = "$version" ]; then
    say "Reinstalled headquarters $version in $dest"
else
    say "Updated headquarters $previous -> $version in $dest"
fi
# The shell finds the new binary if the first headquarters on PATH is in
# the target directory, possibly through a symbolic link.
found=$(command -v headquarters 2>/dev/null) || found=
found_dir=
case "$found" in
    /*) found_dir=$(cd "${found%/*}/" 2>/dev/null && pwd -P) || found_dir= ;;
esac
if [ -n "$found_dir" ] && [ "$found_dir" = "$(cd "$bindir" && pwd -P)" ]; then
    run=headquarters
else
    run=$dest
    if [ -n "$found" ]; then
        say "Warning: $found comes first on PATH and runs instead of $dest."
    fi
    # Show directories below HOME as $HOME/... in the hint.
    shown=$bindir
    case "$bindir" in
        "${HOME:-/nonexistent}"/*) shown=\$HOME${bindir#"$HOME"} ;;
    esac
    case ":$PATH:" in
        *":$bindir:"*) ;;
        *)
            case "${SHELL:-}" in
                */bash|bash) if [ "$os" = darwin ]; then file=.bash_profile; else file=.bashrc; fi ;;
                */zsh|zsh) file=.zshrc ;;
                */fish|fish) file= ;;
                *) file=unknown ;;
            esac
            if [ -z "$file" ]; then
                say "$bindir is not on PATH. Add it in fish:" "  fish_add_path \"$shown\""
            elif [ "$file" = unknown ]; then
                say "$bindir is not on PATH. Add this line to your shell's startup file:" \
                    "  export PATH=\"$shown:\$PATH\""
            else
                say "$bindir is not on PATH. Add this line to ~/$file:" \
                    "  export PATH=\"$shown:\$PATH\""
            fi
            ;;
    esac
fi
say "Next, run '$run --check' and see the configuration guide:" \
    "  https://github.com/mmo-con/headquarters/blob/$version/docs/configuration.md"
