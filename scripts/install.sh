#!/bin/sh

version='@VERSION@'

say() {
    printf '%s\n' "$@" >&2
}

step() {
    say "  $dim$*$reset"
}

die() {
    say "${red}headquarters installer:$reset $*"
    exit 1
}

# tilde shows a path below HOME as ~/...
tilde() {
    case "$1" in
        "${HOME:-/nonexistent}"/*) printf '~%s\n' "${1#"$HOME"}" ;;
        *) printf '%s\n' "$1" ;;
    esac
}

cleanup() {
    if [ -n "$staged" ]; then rm -f "$staged"; fi
    rm -f "$work/$archive" "$work/checksums.txt" "$work/headquarters"
    rmdir "$work"
}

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

# main runs only after the whole script has arrived, so a download that
# breaks off while piped into sh runs nothing.
main() {
    # Colors only for a terminal, or if CLICOLOR_FORCE asks for them; NO_COLOR
    # turns them off. The basic ANSI colors follow the terminal's theme.
    bold='' dim='' green='' yellow='' red='' reset=''
    if [ -z "${NO_COLOR:-}" ] && {
        [ "${CLICOLOR_FORCE:-0}" != 0 ] || { [ -t 2 ] && [ "${TERM:-dumb}" != dumb ]; }
    }; then
        esc=$(printf '\033')
        bold="${esc}[1m" dim="${esc}[2m" green="${esc}[32m" yellow="${esc}[33m" red="${esc}[31m"
        reset="${esc}[0m"
    fi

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
        rosetta=yes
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
    trap cleanup 0
    trap 'exit 1' HUP INT TERM

    say "Setting up headquarters $bold$version$reset for $os/$arch"
    if [ -n "${rosetta:-}" ]; then step 'Running under Rosetta; installing the arm64 build'; fi
    step "Downloading $archive"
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
    step 'Verified SHA-256 checksum'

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
        result="headquarters $version installed"
    elif [ -z "$previous" ]; then
        result="headquarters $version installed, replacing an unknown version"
    elif [ "$previous" = "$version" ]; then
        result="headquarters $version reinstalled"
    else
        result="headquarters updated from $previous to $version"
    fi
    say '' "$green$result$reset" '' \
        "  ${dim}Version:$reset  $version" \
        "  ${dim}Location:$reset $(tilde "$dest")"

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
        case "$dest" in
            *[[:space:]]*) run="\"$dest\"" ;;
            *) run=$(tilde "$dest") ;;
        esac
        if [ -n "$found" ]; then
            say '' "${yellow}Warning:$reset $(tilde "$found") comes first on PATH and runs instead of $(tilde "$dest")."
        fi
        # Write directories below HOME as $HOME/... in the line to add.
        shown=$bindir
        case "$bindir" in
            "${HOME:-/nonexistent}"/*) shown=\$HOME${bindir#"$HOME"} ;;
        esac
        line="export PATH=\"$shown:\$PATH\""
        case ":$PATH:" in
            *":$bindir:"*) ;;
            *)
                case "${SHELL:-}" in
                    */bash|bash) if [ "$os" = darwin ]; then file=.bash_profile; else file=.bashrc; fi ;;
                    */zsh|zsh) file=.zshrc ;;
                    *) file= ;;
                esac
                case "${SHELL:-}" in
                    */fish|fish)
                        intro='Add it in fish:'
                        line="fish_add_path \"$shown\"" ;;
                    *)
                        if [ -n "$file" ]; then
                            intro="Add this line to ~/$file:"
                        else
                            intro="Add this line to your shell's startup file:"
                        fi ;;
                esac
                say '' "$(tilde "$bindir") is not on PATH. $intro" '' "    $bold$line$reset"
                ;;
        esac
    fi
    say '' "Next: Run $bold$run --check$reset to check your setup." \
        "      ${dim}Configuration: https://github.com/mmo-con/headquarters/blob/$version/docs/configuration.md$reset"
}

main "$@"
