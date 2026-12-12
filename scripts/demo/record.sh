#!/bin/sh
# Records the demo GIF and the screenshot of the README with vhs 2
# (https://github.com/charmbracelet/vhs), ffmpeg, and ImageMagick 7.
#
# Usage: [TAPE=screenshot.tape] record.sh [FIXTURES [OUTDIR]]
#
# headquarters is built from the checkout this script belongs to; demo.tape is
# read from the directory of this script.
#
# FIXTURES defaults to HQ_DEMO_FIXTURES. The fixtures are not part of the
# repository. FIXTURES is a directory with the repositories below
# worktrees/<family> and their bare remotes below remotes/. config.toml next
# to this script is the configuration of the demo; its discovery roots name
# the families that are copied. The script works on an anonymized copy, so
# the fixtures stay unchanged and the GIF shows no local paths:
#   - the repositories are copied to $HOME/src of a temporary HOME, so
#     headquarters shows them as ~/src/<family>/<repository>
#   - remote URLs are rewritten to https://github.com/acme/<name>.git; an
#     insteadOf in the temporary .gitconfig maps them back to the copied bare
#     repositories, so fetch and update still work
#   - the last fetches (FETCH_HEAD) are moved forward together, so that the
#     newest is an hour old and the fixtures do not age into stale fetches;
#     the ages relative to each other are kept
# The demo must not open views that show absolute paths, such as the copy
# menu (y). The recording runs in the C locale and in UTC, so that neither
# Git messages nor commit times show the local language or time zone.
#
# Fetches from the local bare repositories finish at once; a git wrapper
# delays each fetch by 0.4 to 1.1 seconds, so that the progress bar of a
# batch can be seen.
#
# VERSION is the version that the help view shows, by default the latest tag.
#
# TAPE is a tape next to this script, by default demo.tape. compress.sh
# saves its frames as OUTDIR/headquarters-demo.gif or its screenshot.png as
# OUTDIR/headquarters-screenshot.png, and fails if the file is larger than
# the limit set there. OUTDIR defaults to docs/images.
set -eu

src=$(cd "${1:-${HQ_DEMO_FIXTURES:?usage: record.sh FIXTURES [OUTDIR], or set HQ_DEMO_FIXTURES}}" && pwd)
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
out=$(cd "${2:-$repo/docs/images}" && pwd)
tape=${TAPE:-demo.tape}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
home=$work/home

mkdir -p "$home/src" "$home/.config/headquarters" "$home/.config/lazygit" "$work/bin"
# Other scenarios of the fixtures would leave local paths in the copy, such
# as linked worktrees outside the roots, and their fetches would move the
# fetch times of the demo.
families=$(sed -n "s#^root = 'worktrees/\([^']*\)'.*#\1#p" "$here/config.toml")
if [ -z "$families" ]; then
	echo "record.sh: no discovery roots in $here/config.toml" >&2
	exit 1
fi
for family in $families; do
	cp -a "$src/worktrees/$family" "$home/src/"
done
cp -a "$src/remotes" "$work/remotes"

# Keep the modification times: FETCH_HEAD dates the last fetch.
grep -rl "$src" "$work" | while IFS= read -r f; do
	cp -p "$f" "$f.mtime"
	sed -i -E \
		-e "s#$src/remotes/([^ /.]+)(\.git)?#https://github.com/acme/\1.git#g" \
		-e "s#$src/worktrees#$home/src#g" "$f"
	touch -r "$f.mtime" "$f"
	rm "$f.mtime"
done
if grep -rlF "$src" "$work"; then
	echo "record.sh: paths of the fixtures left in the copy" >&2
	exit 1
fi
# Paths outside the fixtures are not rewritten above, such as those of a copy
# of the fixtures whose repositories still point to the original.
case $work in
"$HOME"/*) ;;
*)
	if grep -rlF "$HOME/" "$work"; then
		echo "record.sh: paths below $HOME left in the copy" >&2
		exit 1
	fi
	;;
esac

# Move the fetch times forward; the newest fetch becomes an hour old.
newest=$(find "$home/src" -name FETCH_HEAD -exec stat -c %Y {} + | sort -n | tail -1)
if [ -n "$newest" ]; then
	offset=$(($(date +%s) - 3600 - newest))
	find "$home/src" -name FETCH_HEAD | while IFS= read -r f; do
		touch -d "@$(($(stat -c %Y "$f") + offset))" "$f"
	done
fi

cat >"$home/.gitconfig" <<EOF
[user]
	name = Demo User
	email = demo@example.invalid
[url "$work/remotes/"]
	insteadOf = https://github.com/acme/
[protocol "file"]
	allow = always
[init]
	defaultBranch = main
EOF

# Rewritten .gitmodules differ from the committed ones; hide that change so
# the repositories keep their state.
for f in "$home"/src/*/*/.gitmodules; do
	[ -f "$f" ] || continue
	r=$(dirname "$f")
	if ! HOME=$home GIT_CONFIG_NOSYSTEM=1 git -C "$r" diff --quiet -- .gitmodules; then
		HOME=$home GIT_CONFIG_NOSYSTEM=1 git -C "$r" update-index --skip-worktree .gitmodules
	fi
done

printf 'disableStartupPopups: true\n' >"$home/.config/lazygit/config.yml"
sed -e "s#root = 'worktrees/#root = '~/src/#" "$here/config.toml" \
	>"$home/.config/headquarters/config.toml"

(cd "$repo" && go build -trimpath -ldflags "-X main.version=${VERSION:-$(git describe --tags --abbrev=0)}" \
	-o "$work/bin/headquarters" ./cmd/headquarters)

git=$(command -v git)
cat >"$work/bin/git" <<EOF
#!/bin/sh
for a; do
	if [ "\$a" = fetch ]; then
		d=\$((\$(printf '%s' "\$*" | cksum | cut -d' ' -f1) % 8 + 4))
		sleep "\$((d / 10)).\$((d % 10))"
		break
	fi
done
exec "$git" "\$@"
EOF
chmod +x "$work/bin/git"

cat >"$work/env.sh" <<EOF
export HOME=$home XDG_CONFIG_HOME=$home/.config GIT_CONFIG_NOSYSTEM=1
# Truecolor, so that the surfaces keep their colors instead of the nearest
# of 256.
export LC_ALL=C.UTF-8 LANG=C.UTF-8 TZ=UTC
export COLORTERM=truecolor PATH=$work/bin:\$PATH PS1='\$ ' HISTFILE=/dev/null
cd ~
EOF

cp "$here/$tape" "$work/"
(cd "$work" && PATH=$work/bin:$PATH vhs "$tape")
if [ -d "$work/frames" ]; then
	"$here/compress.sh" gif "$work/frames" "$out/headquarters-demo.gif"
fi
if [ -f "$work/screenshot.png" ]; then
	"$here/compress.sh" png "$work/screenshot.png" "$out/headquarters-screenshot.png"
fi
