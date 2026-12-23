package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
)

// maxWordTokens is the number of tokens of a line beyond which its words
// are not compared: the comparison costs the product of the tokens of both
// lines, and a line that long, such as of a minified file, is not read
// word by word anyway.
const maxWordTokens = 400

// maxWordCells is the size of the table of a comparison, the product of
// the tokens of both lines between their common start and end, beyond
// which the lines are not compared. Lines that are related differ in a
// small part; a diff of a thousand rewritten rows of generated data would
// otherwise fill a table of this size a thousand times before its first
// frame.
const maxWordCells = 20000

// pairedLines pairs the removed and added lines of a diff: within a hunk,
// the removed lines of a run are paired, one by one, with the added lines
// that follow them. Each pair holds the indexes of a removed and an added
// line; a line without a partner is in none. The changed words and a
// changed line end are both marked within these pairs.
func pairedLines(lines []string) [][2]int {
	var pairs [][2]int
	// The note "\ No newline at end of file" follows the last line of a
	// file and may stand between a removed line and the added one.
	note := func(i int) bool { return i < len(lines) && strings.HasPrefix(lines[i], `\`) }
	hunk := false
	for i := 0; i < len(lines); {
		switch l := lines[i]; {
		case strings.HasPrefix(l, "diff --git "):
			// The header of a file has lines that start with - and +.
			hunk = false
		case hunkPattern.MatchString(l):
			hunk = true
		case hunk && strings.HasPrefix(l, "-"):
			var minus, plus []int
			for ; i < len(lines) && (strings.HasPrefix(lines[i], "-") || note(i)); i++ {
				if !note(i) {
					minus = append(minus, i)
				}
			}
			for ; i < len(lines) && (strings.HasPrefix(lines[i], "+") || note(i)); i++ {
				if !note(i) {
					plus = append(plus, i)
				}
			}
			for k := 0; k < len(minus) && k < len(plus); k++ {
				pairs = append(pairs, [2]int{minus[k], plus[k]})
			}
			continue
		}
		i++
	}
	return pairs
}

// wordChanges marks the changed words of the lines of a diff: for the
// index of a removed or added line, which runes of its text, without the
// marker and a carriage return at its end, belong to words that its
// partner of pairedLines lacks. A line without a partner, and a pair that
// changedWords does not compare, has no entry.
func wordChanges(lines []string) map[int][]bool {
	marks := map[int][]bool{}
	text := func(l string) string { return strings.TrimSuffix(l[1:], "\r") }
	var table []int
	for _, p := range pairedLines(lines) {
		if a, b, ok := changedWords(text(lines[p[0]]), text(lines[p[1]]), &table); ok {
			marks[p[0]], marks[p[1]] = a, b
		}
	}
	return marks
}

// Kinds of the characters of a line: a word character, a blank, and any
// other character, which is a token of its own.
const (
	charOther = iota
	charWord
	charBlank
)

// isWord reports whether the token t is a word.
func isWord(t string) bool {
	r, _ := utf8.DecodeRuneInString(t)
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

// wordTokens splits s into the tokens that changedWords compares: words of
// letters, digits, and underscores, runs of blanks, and every other
// character alone, so that a changed argument does not mark the brackets
// around it. A combining mark, a joiner, and a variation selector stay
// with the character before them, so that no style changes within what
// the terminal draws as one character.
func wordTokens(s string) []string {
	var out []string
	start, last := 0, charOther
	for i, r := range s {
		k := charOther
		switch {
		case i > 0 && (unicode.IsMark(r) || r == '\u200d'):
			continue
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
			k = charWord
		case r == ' ' || r == '\t':
			k = charBlank
		}
		if i > start && (k == charOther || k != last) {
			out = append(out, s[start:i])
			start = i
		}
		last = k
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// changedWords compares two lines token by token and marks, per rune, the
// tokens of each that are not part of their longest common subsequence. It
// reports false, and the lines stay unmarked, if they are equal, if one has
// more than maxWordTokens tokens or their differing parts need more than
// maxWordCells cells, or if they share less than half of their words: the
// lines are then unrelated, and nearly all of them would be marked.
// Brackets and other punctuation do not count as words, since unrelated
// lines of code share them. table is the memory of the comparison, reused
// from pair to pair.
func changedWords(a, b string, table *[]int) (ma, mb []bool, ok bool) {
	if a == b {
		return nil, nil, false
	}
	ta, tb := wordTokens(a), wordTokens(b)
	if len(ta) > maxWordTokens || len(tb) > maxWordTokens {
		return nil, nil, false
	}
	// The common start and end, usually most of the lines, need no table.
	pre := 0
	for pre < len(ta) && pre < len(tb) && ta[pre] == tb[pre] {
		pre++
	}
	suf := 0
	for suf < len(ta)-pre && suf < len(tb)-pre && ta[len(ta)-1-suf] == tb[len(tb)-1-suf] {
		suf++
	}
	x, y := ta[pre:len(ta)-suf], tb[pre:len(tb)-suf]
	if len(x)*len(y) > maxWordCells {
		return nil, nil, false
	}
	// lcs(i, j) is the length of the longest common subsequence of x[i:]
	// and y[j:]; the last row and column are 0.
	cols := len(y) + 1
	if n := (len(x) + 1) * cols; cap(*table) < n {
		*table = make([]int, n)
	}
	cells := (*table)[:(len(x)+1)*cols]
	clear(cells)
	lcs := func(i, j int) int { return cells[i*cols+j] }
	for i := len(x) - 1; i >= 0; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			if x[i] == y[j] {
				cells[i*cols+j] = lcs(i+1, j+1) + 1
			} else {
				cells[i*cols+j] = max(lcs(i+1, j), lcs(i, j+1))
			}
		}
	}
	changedA, changedB := make([]bool, len(ta)), make([]bool, len(tb))
	for i, j := 0, 0; i < len(x) || j < len(y); {
		switch {
		case i < len(x) && j < len(y) && x[i] == y[j]:
			i, j = i+1, j+1
		case j == len(y) || i < len(x) && lcs(i+1, j) >= lcs(i, j+1):
			changedA[pre+i] = true
			i++
		default:
			changedB[pre+j] = true
			j++
		}
	}
	words := func(tokens []string, changed []bool) (all, same int) {
		for i, t := range tokens {
			if !isWord(t) {
				continue
			}
			all++
			if !changed[i] {
				same++
			}
		}
		return all, same
	}
	allA, same := words(ta, changedA)
	allB, _ := words(tb, changedB)
	if 2*same < max(allA, allB) {
		return nil, nil, false
	}
	runes := func(tokens []string, changed []bool) []bool {
		// The blanks between two changed tokens belong to the change, so
		// that a changed phrase is one mark.
		for i := 1; i+1 < len(tokens); i++ {
			if !changed[i] && changed[i-1] && changed[i+1] && strings.TrimLeft(tokens[i], " \t") == "" {
				changed[i] = true
			}
		}
		var out []bool
		for i, t := range tokens {
			for range t {
				out = append(out, changed[i])
			}
		}
		return out
	}
	return runes(ta, changedA), runes(tb, changedB), true
}

// markedSegs renders the text of a diff line in at most w cells: tabs
// expanded, through domain.Printable (see nextCell), and cut at the edge
// with an ellipsis. The characters that mask marks, which counts the runes
// from the rune offset of text, are in the style word, the others in
// style; fill pads the line to w cells in style.
func markedSegs(text string, mask []bool, offset int, style, word lipgloss.Style, w int, fill bool) []seg {
	type cell struct {
		text   string
		width  int
		marked bool
	}
	// A character has at least one byte, so the text bounds their number.
	cells := make([]cell, 0, len(text))
	width, n := 0, 0
	for rest := text; rest != ""; {
		shown, cw, size := nextCell(rest, width)
		// A character of several runes is marked as a whole if one of them
		// is: a change of the style within it would split what the terminal
		// draws, and the panel measures, as one character.
		marked := false
		for range rest[:size] {
			marked = marked || n >= offset && n-offset < len(mask) && mask[n-offset]
			n++
		}
		cells = append(cells, cell{shown, cw, marked})
		width += cw
		rest = rest[size:]
	}
	if width > w {
		keep, used := 0, 0
		for keep < len(cells) && used+cells[keep].width <= w-1 {
			used += cells[keep].width
			keep++
		}
		cells, width = append(cells[:keep], cell{"…", 1, false}), used+1
	}
	var out []seg
	var b strings.Builder
	flush := func(marked bool) {
		if b.Len() == 0 {
			return
		}
		s := style
		if marked {
			s = word
		}
		out = append(out, seg{b.String(), s})
		b.Reset()
	}
	for i, c := range cells {
		if i > 0 && c.marked != cells[i-1].marked {
			flush(cells[i-1].marked)
		}
		b.WriteString(c.text)
	}
	if len(cells) > 0 {
		flush(cells[len(cells)-1].marked)
	}
	if fill && width < w {
		out = append(out, seg{strings.Repeat(" ", w-width), style})
	}
	return out
}
