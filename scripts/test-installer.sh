#!/bin/sh
# Tests scripts/install.sh against local archives and simulated downloads.
# The installer runs with an empty environment and a PATH that holds only
# mocks and links to the tools it needs, so missing tools can be simulated.
# The expected PATH hints contain a literal $HOME and $PATH.
# shellcheck disable=SC2016
set -eu

version=v9.8.7
tmp=$(mktemp -d "${TMPDIR:-/tmp}/headquarters-installer-test.XXXXXXXX")
trap 'chmod -R u+w "$tmp"; find "$tmp" -depth -delete' 0
installer=$tmp/install.sh
make --no-print-directory installer VERSION="$version" > "$installer"
mock=$tmp/mock
curl=$tmp/curl
wget=$tmp/wget
tools=$tmp/tools
sums=$tmp/sums
assets=$tmp/assets
home=$tmp/home
work=$tmp/work
output=$tmp/output
binary=$home/.local/bin/headquarters
release_url=https://github.com/mmo-con/headquarters/releases/download/$version
mkdir -p "$mock" "$curl" "$wget" "$tools" "$sums" "$assets" "$home" "$work"

shell=$(command -v sh)
esc=$(printf '\033')
real_tar=$(command -v tar)
link_tool() {
    tool_path=$(command -v "$2") || return 0
    ln -s "$tool_path" "$1/$2"
}
for tool in awk cat cp gzip install mkdir mktemp mv rm rmdir sh tar touch; do
    link_tool "$tools" "$tool"
done
link_tool "$sums" sha256sum
link_tool "$sums" shasum
[ -n "$(ls -A "$sums")" ] || { echo 'sha256sum or shasum is required' >&2; exit 1; }
default_path=$mock:$curl:$tools:$sums

cat > "$mock/tar" <<'EOF'
#!/bin/sh
touch "$EXTRACTED"
exec "$REAL_TAR" "$@"
EOF
cat > "$mock/uname" <<'EOF'
#!/bin/sh
case "$1" in
    -s) printf '%s\n' "$TEST_OS" ;;
    -m) printf '%s\n' "$TEST_ARCH" ;;
    *) exit 1 ;;
esac
EOF
# Without TEST_TRANSLATED, the key is unknown, as on older Intel Macs.
cat > "$mock/sysctl" <<'EOF'
#!/bin/sh
[ "$*" = '-n sysctl.proc_translated' ] && [ -n "${TEST_TRANSLATED:-}" ] || exit 1
printf '%s\n' "$TEST_TRANSLATED"
EOF
cat > "$curl/curl" <<'EOF'
#!/bin/sh
printf '%s\n' "$*" >> "$CALLS"
while [ "$#" -gt 2 ]; do shift; done
case "$2" in
    "$RELEASE_URL/"*) cp "$ASSETS/${2#"$RELEASE_URL/"}" "$1" ;;
    *) printf 'Unexpected URL: %s\n' "$2" >&2; exit 1 ;;
esac
EOF
# The simulated wget redirects release downloads to $WGET_REDIRECT, like
# GitHub, and redirects there again if WGET_LOOP is set.
cat > "$wget/wget" <<'EOF'
#!/bin/sh
printf '%s\n' "$*" >> "$CALLS"
while [ "$#" -gt 2 ]; do shift; done
: > "$1"
redirect=${WGET_REDIRECT:-https://assets.example}
case "$2" in
    "$RELEASE_URL/"*)
        printf '  HTTP/1.1 302 Found\r\n  Location: %s/%s\r\n' "$redirect" "${2#"$RELEASE_URL/"}" >&2
        exit 8 ;;
    "$redirect/"*)
        if [ -n "${WGET_LOOP:-}" ]; then
            printf '  HTTP/1.1 302 Found\r\n  Location: %s\r\n' "$2" >&2
            exit 8
        fi
        if [ -f "$ASSETS/${2#"$redirect/"}" ]; then
            printf '  HTTP/1.1 200 OK\r\n' >&2
            cp "$ASSETS/${2#"$redirect/"}" "$1"
        else
            printf '  HTTP/1.1 404 Not Found\r\n' >&2
            exit 8
        fi ;;
    *) printf 'Unexpected URL: %s\n' "$2" >&2; exit 1 ;;
esac
EOF
chmod +x "$mock/uname" "$mock/tar" "$mock/sysctl" "$curl/curl" "$wget/wget"

# run_installer OS ARCH [NAME=VALUE...] runs the script for a simulated
# platform; the assignments override the defaults. The script is the
# installer unless $script names another file; if $piped is set, the shell
# reads the script from standard input, as in curl ... | sh.
script=$installer
piped=
run_installer() {
    run_os=$1
    run_arch=$2
    shift 2
    if [ -n "$piped" ]; then
        set -- "$@" "$shell" -s
        run_input=$script
    else
        set -- "$@" "$shell" "$script"
        run_input=/dev/null
    fi
    env -i TEST_OS="$run_os" TEST_ARCH="$run_arch" PATH="$default_path" \
        HOME="$home" SHELL= TMPDIR="$work" ASSETS="$assets" REAL_TAR="$real_tar" \
        EXTRACTED="$tmp/extracted" RELEASE_URL="$release_url" CALLS="$tmp/calls" \
        "$@" < "$run_input" > "$tmp/stdout" 2> "$output"
}

fail() {
    printf 'Installer test failed: %s\n' "$*" >&2
    cat "$tmp/stdout" "$output" >&2
    exit 1
}

# make_archive PLATFORM [SCRIPT] builds the release archive for PLATFORM; its
# headquarters binary is a script that prints the version.
make_archive() {
    name=headquarters_"$version"_$1
    mkdir -p "$tmp/$name"
    body=${2:-"echo 'headquarters $version'"}
    printf '#!/bin/sh\n# %s\n%s\n' "$1" "$body" > "$tmp/$name/headquarters"
    chmod +x "$tmp/$name/headquarters"
    "$real_tar" -czf "$assets/$name.tar.gz" -C "$tmp" "$name"
    rm -r "${tmp:?}/$name"
}

write_checksums() {
    (
        cd "$assets"
        if command -v sha256sum >/dev/null 2>&1; then
            sha256sum headquarters_*.tar.gz
        else
            shasum -a 256 headquarters_*.tar.gz
        fi
    ) > "$tmp/checksums"
    cp "$tmp/checksums" "$assets/checksums.txt"
}

for platform in linux_amd64 linux_arm64 darwin_amd64 darwin_arm64; do
    make_archive "$platform"
done
write_checksums

# check_clean checks that no temporary files remain and that all messages
# went to standard error.
check_clean() {
    [ -z "$(ls -A "$work")" ] || fail 'temporary files remain'
    [ ! -s "$tmp/stdout" ] || fail 'output on standard output'
    [ -z "$(find "$home/.local/bin" -name '.headquarters.*')" ] || fail 'staged binary remains'
}

# check_output TEXT... checks that the messages contain each TEXT.
check_output() {
    for check_text in "$@"; do
        grep -Fq -e "$check_text" "$output" || fail "missing message: $check_text"
    done
}

# check_binary FILE PLATFORM checks that FILE is the binary for PLATFORM.
check_binary() {
    if [ ! -x "$1" ] || ! grep -Fqx "# $2" "$1"; then fail "wrong or missing binary $1 for $2"; fi
}

# success OS ARCH PLATFORM [NAME=VALUE...]
success() {
    success_os=$1
    success_arch=$2
    success_platform=$3
    shift 3
    run_installer "$success_os" "$success_arch" "$@" || fail "installing $success_os/$success_arch"
    check_binary "$binary" "$success_platform"
    check_clean
    printf 'ok - install %s/%s\n' "$success_os" "$success_arch"
}

success Linux x86_64 linux_amd64
grep -Fqx '    export PATH="$HOME/.local/bin:$PATH"' "$output" || fail 'missing PATH hint'
check_output \
    "Setting up headquarters $version for linux/amd64" \
    "  Downloading headquarters_${version}_linux_amd64.tar.gz" '  Verified SHA-256 checksum' \
    "  Version:  $version" '  Location: ~/.local/bin/headquarters'
if grep -Fq "$esc" "$output"; then fail 'colors without a terminal'; fi
if grep -Fq ': OK' "$output"; then fail 'output of the checksum tool'; fi
success Linux aarch64 linux_arm64
success Darwin x86_64 darwin_amd64
success Darwin x86_64 darwin_amd64 TEST_TRANSLATED=0
success Darwin x86_64 darwin_arm64 TEST_TRANSLATED=1
grep -Fq 'Rosetta' "$output" || fail 'Rosetta not reported'
check_output 'Next: Run ~/.local/bin/headquarters --check to check your setup.'
success Darwin arm64 darwin_arm64 PATH="$default_path:$home/.local/bin"
if grep -Fq 'PATH' "$output"; then fail 'unexpected PATH hint'; fi
check_output 'Next: Run headquarters --check to check your setup.' \
    "https://github.com/mmo-con/headquarters/blob/$version/docs/configuration.md"

# installed DESCRIPTION DIR PLATFORM [NAME=VALUE...] checks an installation
# into DIR that leaves the default installation unchanged.
installed() {
    installed_description=$1
    installed_dir=$2
    installed_platform=$3
    shift 3
    run_installer Linux x86_64 "$@" || fail "$installed_description"
    check_binary "$installed_dir/headquarters" "$installed_platform"
    check_binary "$binary" darwin_arm64
    check_clean
    printf 'ok - %s\n' "$installed_description"
}

custom="$tmp/custom bin"
installed 'install to HEADQUARTERS_BIN_DIR' "$custom" linux_amd64 HEADQUARTERS_BIN_DIR="$custom"
grep -Fqx "    export PATH=\"$custom:\$PATH\"" "$output" || fail 'PATH hint without the configured directory'
installed 'HEADQUARTERS_BIN_DIR without HOME' "$custom" linux_amd64 HEADQUARTERS_BIN_DIR="$custom" HOME=
installed 'HEADQUARTERS_BIN_DIR below HOME' "$home/bin" linux_amd64 HEADQUARTERS_BIN_DIR="$home/bin"
grep -Fqx '    export PATH="$HOME/bin:$PATH"' "$output" || fail 'PATH hint without $HOME'

generic="Add this line to your shell's startup file:"
check_output "$generic"
for case in 'linux bash .bashrc' 'darwin bash .bash_profile' 'linux zsh .zshrc' 'darwin zsh .zshrc'; do
    # shellcheck disable=SC2086 # split the case into its fields
    set -- $case
    case "$1" in linux) case_os=Linux ;; *) case_os=Darwin ;; esac
    installed "PATH hint for $2 on $case_os" "$home/bin" "$1"_amd64 HEADQUARTERS_BIN_DIR="$home/bin" \
        TEST_OS="$case_os" SHELL="/usr/bin/$2"
    check_output "Add this line to ~/$3:"
done
installed 'PATH hint for fish' "$home/bin" linux_amd64 HEADQUARTERS_BIN_DIR="$home/bin" SHELL=/usr/bin/fish
grep -Fqx '    fish_add_path "$HOME/bin"' "$output" || fail 'missing fish PATH hint'
installed 'PATH hint for another shell' "$home/bin" linux_amd64 HEADQUARTERS_BIN_DIR="$home/bin" SHELL=/bin/ksh
check_output "$generic"

other=$tmp/other
shadow=$tmp/shadow
mkdir -p "$other"
cp "$binary" "$other/headquarters"
installed 'warn about a shadowed binary' "$shadow" linux_amd64 HEADQUARTERS_BIN_DIR="$shadow" \
    PATH="$default_path:$other:$shadow"
check_output "Warning: $other/headquarters comes first on PATH" "Next: Run $shadow/headquarters --check"
if grep -Fq 'not on PATH' "$output"; then fail 'unexpected PATH hint'; fi
ln -s "$shadow" "$tmp/link"
installed 'accept a link to the target directory on PATH' "$shadow" linux_amd64 HEADQUARTERS_BIN_DIR="$shadow" \
    PATH="$default_path:$tmp/link:$other"
if grep -Fq -e Warning -e 'not on PATH' "$output"; then fail 'unexpected PATH message'; fi
check_output 'Next: Run headquarters --check to check your setup.'

report=$tmp/report
installed 'report a new installation' "$report" linux_amd64 HEADQUARTERS_BIN_DIR="$report"
check_output "headquarters $version installed" "  Location: $report/headquarters"
installed 'report a reinstallation' "$report" linux_amd64 HEADQUARTERS_BIN_DIR="$report"
check_output "headquarters $version reinstalled"
printf '#!/bin/sh\necho "headquarters v1.0.0"\n' > "$report/headquarters"
installed 'report an update' "$report" linux_amd64 HEADQUARTERS_BIN_DIR="$report"
check_output "headquarters updated from v1.0.0 to $version"
printf '#!/bin/sh\nexit 1\n' > "$report/headquarters"
installed 'report an unknown previous version' "$report" linux_amd64 HEADQUARTERS_BIN_DIR="$report"
check_output "headquarters $version installed, replacing an unknown version"

piped=yes
installed 'install from standard input' "$tmp/piped" linux_amd64 HEADQUARTERS_BIN_DIR="$tmp/piped"
check_output "headquarters $version installed"
piped=

colors=$tmp/colors
installed 'colors with CLICOLOR_FORCE' "$colors" linux_amd64 HEADQUARTERS_BIN_DIR="$colors" CLICOLOR_FORCE=1
check_output "${esc}[32mheadquarters $version installed${esc}[0m" "  ${esc}[2mVerified SHA-256 checksum${esc}[0m"
installed 'no colors with CLICOLOR_FORCE=0' "$colors" linux_amd64 HEADQUARTERS_BIN_DIR="$colors" CLICOLOR_FORCE=0
if grep -Fq "$esc" "$output"; then fail 'colors with CLICOLOR_FORCE=0'; fi
installed 'NO_COLOR overrides CLICOLOR_FORCE' "$colors" linux_amd64 HEADQUARTERS_BIN_DIR="$colors" \
    CLICOLOR_FORCE=1 NO_COLOR=1
if grep -Fq "$esc" "$output"; then fail 'colors with NO_COLOR'; fi

# check_calls COUNT TEXT... checks that COUNT download calls passed each TEXT.
check_calls() {
    check_count=$1
    shift
    for check_text in "$@"; do
        [ "$(grep -Fc -e "$check_text" "$tmp/calls")" -eq "$check_count" ] ||
            fail "not $check_count download calls with $check_text"
    done
}

rm -f "$tmp/calls"
installed 'download with curl' "$tmp/curl-bin" linux_amd64 HEADQUARTERS_BIN_DIR="$tmp/curl-bin"
check_calls 2 '--proto =https' '--proto-redir =https' '--retry 3' '--connect-timeout 10'
rm -f "$tmp/calls"
wget_path=$mock:$wget:$tools:$sums
installed 'download with wget' "$tmp/wget-bin" linux_amd64 HEADQUARTERS_BIN_DIR="$tmp/wget-bin" PATH="$wget_path"
check_calls 4 '--max-redirect=0' '--tries=3' '--connect-timeout=10'
check_calls 2 ' https://github.com/' ' https://assets.example/'

# failure OS ARCH MESSAGE [NAME=VALUE...] checks that the installation fails
# with MESSAGE and leaves the existing installation unchanged.
failure() {
    failure_os=$1
    failure_arch=$2
    failure_message=$3
    shift 3
    rm -f "$tmp/extracted"
    if run_installer "$failure_os" "$failure_arch" "$@"; then fail "unexpected success: $failure_message"; fi
    grep -Fq "$failure_message" "$output" || fail "missing error: $failure_message"
    check_binary "$binary" darwin_arm64
    check_clean
}

# rejected OS ARCH MESSAGE [NAME=VALUE...] is a failure before the archive
# is verified.
rejected() {
    failure "$@"
    [ ! -e "$tmp/extracted" ] || fail 'archive extracted before verification'
    printf 'ok - %s\n' "$3"
}

# failed OS ARCH MESSAGE [NAME=VALUE...] is a failure after the archive is
# verified.
failed() {
    failure "$@"
    printf 'ok - %s\n' "$3"
}

rejected FreeBSD x86_64 'Unsupported operating system'
rejected Linux i686 'Unsupported architecture'
rejected Linux x86_64 'HOME is not set.' HOME=
rejected Linux x86_64 'HEADQUARTERS_BIN_DIR must be an absolute path.' HEADQUARTERS_BIN_DIR=bin
rejected Linux x86_64 'sha256sum or shasum is required.' PATH="$mock:$curl:$tools"
rejected Linux x86_64 'curl or wget is required.' PATH="$mock:$tools:$sums"
rejected Linux x86_64 'Refused a redirect to a non-HTTPS URL' PATH="$wget_path" WGET_REDIRECT=http://assets.example
rejected Linux x86_64 'Too many redirects' PATH="$wget_path" WGET_LOOP=1
archive=headquarters_"$version"_linux_amd64.tar.gz
mv "$assets/$archive" "$tmp/$archive"
rejected Linux x86_64 "Could not download $archive"
rejected Linux x86_64 "Could not download $archive" PATH="$wget_path"
mv "$tmp/$archive" "$assets/$archive"
rm "$assets/checksums.txt"
rejected Linux x86_64 'Could not download checksums.txt'
printf 'invalid  %s.extra\n' "$archive" > "$assets/checksums.txt"
rejected Linux x86_64 'Expected exactly one valid SHA-256 entry'
printf 'invalid  %s\n' "$archive" > "$assets/checksums.txt"
rejected Linux x86_64 'Expected exactly one valid SHA-256 entry'
cat "$tmp/checksums" "$tmp/checksums" > "$assets/checksums.txt"
rejected Linux x86_64 'Expected exactly one valid SHA-256 entry'
printf '%064d  %s\n' 0 "$archive" > "$assets/checksums.txt"
rejected Linux x86_64 'SHA-256 verification failed'
if grep -Fq -e FAILED -e WARNING "$output"; then fail 'output of the checksum tool'; fi
cp "$tmp/checksums" "$assets/checksums.txt"

cp "$installer" "$tmp/installer.published"
cp scripts/install.sh "$installer"
rejected Linux x86_64 'Use install.sh from a published headquarters release.'
cp "$tmp/installer.published" "$installer"

mkdir "$tmp/empty"
"$real_tar" -czf "$assets/$archive" -C "$tmp" empty
write_checksums
failed Linux x86_64 "Could not extract headquarters from $archive"
make_archive linux_amd64
write_checksums

make_archive linux_amd64 'exit 1'
write_checksums
failed Linux x86_64 "The headquarters binary from $archive does not run on this system."
make_archive linux_amd64 "echo 'headquarters v0.0.1'"
write_checksums
failed Linux x86_64 "The headquarters binary from $archive reports 'headquarters v0.0.1'"
make_archive linux_amd64
write_checksums

mkdir -p "$tmp/home-directory/.local/bin/headquarters"
failed Linux x86_64 '.local/bin/headquarters is a directory.' HOME="$tmp/home-directory"

if [ "$(id -u)" -eq 0 ]; then
    printf 'ok - target directory not writable # skip as root\n'
else
    mkdir -p "$tmp/home-readonly/.local/bin"
    chmod a-w "$tmp/home-readonly/.local/bin"
    failed Linux x86_64 'Could not stage the binary in' HOME="$tmp/home-readonly"
    chmod u+w "$tmp/home-readonly/.local/bin"
fi

# A download that breaks off must not run a part of the installer: a shell
# that reads a truncated script from a pipe runs whatever arrived.
lines=$(wc -l < "$installer")
script=$tmp/truncated.sh
piped=yes
count=1
while [ "$count" -lt "$lines" ]; do
    head -n "$count" "$installer" > "$script"
    rm -f "$tmp/calls"
    run_installer Linux x86_64 HEADQUARTERS_BIN_DIR="$tmp/truncated" || true
    if [ -e "$tmp/calls" ] || [ -e "$tmp/truncated" ] ||
        grep -Fq -e 'headquarters installer:' -e 'Setting up' "$output"; then
        fail "the first $count lines of the installer ran"
    fi
    check_clean
    count=$((count + 1))
done
script=$installer
piped=
printf 'ok - truncated installer does nothing\n'
