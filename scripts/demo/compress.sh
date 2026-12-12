#!/bin/sh
# Compresses a recording of record.sh for the README and checks its size.
#
# Usage: compress.sh gif FRAMES OUT.gif
#        compress.sh png IN.png OUT.png
#
# FRAMES is the directory that vhs writes for "Output frames/". Needs ffmpeg
# and ImageMagick 7.
#
# The images stay in the history of the repository for good, so each has a
# limit in bytes. OUT is written only if the result is within it. If it is
# not, shorten the tape or make its terminal smaller rather than raising the
# limit: the colors and the frame rate below have little effect on the size.
set -eu

max_gif=500000
max_png=100000

usage() {
	echo "usage: compress.sh gif FRAMES OUT.gif | compress.sh png IN.png OUT.png" >&2
	exit 2
}

[ $# -eq 3 ] || usage
kind=$1 in=$2 out=$3

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# palette prints a palette of the images in $work/frames as a 16x16 PPM image. The
# usual quantizers average the colors, which tints the background and turns
# the few cyan and purple pixels of a terminal gray. This takes the most
# frequent colors as they are, saturated ones first, and leaves out those too
# close to one already taken. Dark colors may be closer to each other, since
# the backgrounds of the panels and badges differ only a little.
palette() {
	magick "$work"/frames/*.png -append -format %c histogram:info:- |
		sed -nE 's/^ *([0-9]+):.*#([0-9A-F]{2})([0-9A-F]{2})([0-9A-F]{2}).*/\1 \2 \3 \4/p' |
		awk '
			function hex(s) {
				return 16 * (index(d, substr(s, 1, 1)) - 1) + index(d, substr(s, 2, 1)) - 1
			}
			BEGIN { d = "0123456789ABCDEF" }
			{
				r = hex($2); g = hex($3); b = hex($4)
				max = r > g ? r : g; max = max > b ? max : b
				min = r < g ? r : g; min = min < b ? min : b
				printf "%.0f %d %d %d\n", $1 * (1 + 300 * ((max - min) / 255) ^ 3), r, g, b
			}' |
		sort -rn |
		awk -v colors=72 '
			BEGIN { n = 0 }
			n < colors {
				near = $2 + $3 + $4 < 260 ? 12 : 30
				for (i = 0; i < n; i++)
					if (($2 - r[i]) ^ 2 + ($3 - g[i]) ^ 2 + ($4 - b[i]) ^ 2 < near ^ 2) next
				r[n] = $2; g[n] = $3; b[n] = $4; n++
			}
			END {
				print "P3 16 16 255"
				for (i = 0; i < 256; i++) { j = i < n ? i : 0; print r[j], g[j], b[j] }
			}'
}

case $kind in
gif)
	max=$max_gif
	# vhs records 50 frames per second; 5 show the spinner and the progress
	# bar well enough. The cursor, a layer of its own, is hidden.
	mkdir "$work/frames"
	ffmpeg -v error -framerate 50 -i "$in/frame-text-%05d.png" -vf fps=5 "$work/frames/%05d.png"
	palette | magick ppm:- "$work/palette.png"
	# Dithering would add noise to the flat backgrounds, which costs size.
	ffmpeg -v error -framerate 5 -i "$work/frames/%05d.png" -i "$work/palette.png" \
		-filter_complex paletteuse=dither=none:diff_mode=rectangle "$work/out.gif"
	;;
png)
	max=$max_png
	# Text on flat backgrounds compresses best without a PNG filter.
	magick "$in" -alpha off +dither -colors 128 -strip \
		-define png:compression-level=9 -define png:compression-filter=0 "PNG8:$work/out.png"
	;;
*) usage ;;
esac

size=$(wc -c <"$work/out.$kind")
if [ "$size" -gt "$max" ]; then
	echo "compress.sh: $out would have $size bytes, the limit is $max" >&2
	exit 1
fi
cp "$work/out.$kind" "$out"
echo "$out: $size bytes of at most $max"
