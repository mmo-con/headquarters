package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"

	"github.com/mmo-con/headquarters/internal/domain"
)

// sanitizeFilterLine returns a line of the output of a diff filter with
// nothing but its text and its color sequences (SGR), in at most w cells
// (ADR 0071). Every other escape sequence is dropped with its content:
// hyperlinks and other operating system commands, cursor movement, private
// modes, character sets, and device control strings. The text passes
// through domain.Printable, so no control character of a file reaches the
// terminal through a filter either; tabs become blanks up to the next stop.
//
// A reset stands alone, as "ESC [ 0 m", so that the panel can put its
// surface behind what follows (see theme.paint). bg and fg are the
// parameters that select the background and the foreground of the panel,
// which take the place of the default colors 49 and 39; empty, the
// defaults stay. "Erase to the end of the line", with which a filter such
// as delta gives a line its background up to the edge, becomes blanks up
// to w cells.
func sanitizeFilterLine(l string, w int, bg, fg string) string {
	l = strings.TrimSuffix(l, "\r")
	var b strings.Builder
	width, colored := 0, false
	sgr := func(params []string) {
		if len(params) > 0 {
			b.WriteString("\x1b[" + strings.Join(params, ";") + "m")
			colored = true
		}
	}
	for i := 0; i < len(l) && width < w; {
		if l[i] != 0x1b {
			r, size := utf8.DecodeRuneInString(l[i:])
			i += size
			text := domain.Printable(string(r))
			if r == '\t' {
				text = strings.Repeat(" ", tabWidth-width%tabWidth)
			}
			if rw := runewidth.StringWidth(text); width+rw <= w {
				b.WriteString(text)
				width += rw
			} else {
				// A wide character does not fit before the edge.
				width = w
			}
			continue
		}
		i++
		if i >= len(l) {
			break
		}
		switch c := l[i]; {
		case c == '[':
			// A control sequence: parameters, intermediates, and a final
			// byte.
			j := i + 1
			for j < len(l) && l[j] >= 0x20 && l[j] <= 0x3f {
				j++
			}
			if j >= len(l) || l[j] < 0x40 || l[j] > 0x7e {
				// Cut off or malformed; what follows is read again.
				i = j
				continue
			}
			params, final := l[i+1:j], l[j]
			i = j + 1
			switch {
			case final == 'm' && strings.Trim(params, "0123456789;:") == "":
				var kept []string
				ps := strings.Split(params, ";")
				for n := 0; n < len(ps); n++ {
					switch p := ps[n]; {
					case p == "" || p == "0":
						sgr(kept)
						kept = nil
						b.WriteString("\x1b[0m")
					case p == "49" && bg != "":
						kept = append(kept, bg)
					case p == "39" && fg != "":
						kept = append(kept, fg)
					case p == "38" || p == "48" || p == "58":
						// An extended color takes its parameters along:
						// 5 and an index, or 2 and three components.
						take := 1
						if n+1 < len(ps) && ps[n+1] == "5" {
							take = 3
						} else if n+1 < len(ps) && ps[n+1] == "2" {
							take = 5
						}
						kept = append(kept, ps[n:min(n+take, len(ps))]...)
						n += take - 1
					default:
						kept = append(kept, p)
					}
				}
				sgr(kept)
			case final == 'K' && (params == "" || params == "0"):
				b.WriteString(strings.Repeat(" ", w-width))
				width = w
			}
		case c == ']' || c == 'P' || c == 'X' || c == '^' || c == '_':
			// An operating system command, such as a hyperlink, or
			// another string, which ends with BEL or ESC \.
			end := len(l)
			if j := strings.IndexAny(l[i:], "\x07\x1b"); j >= 0 {
				end = i + j + 1
				if l[end-1] == 0x1b && end < len(l) && l[end] == '\\' {
					end++
				}
			}
			i = end
		default:
			// Another escape sequence: intermediates and a final byte.
			for i < len(l) && l[i] >= 0x20 && l[i] <= 0x2f {
				i++
			}
			if i < len(l) {
				i++
			}
		}
	}
	if colored || strings.Contains(b.String(), "\x1b") {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}
