package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/domain"
)

// filterKinds are the token prefixes the prompt offers besides plain text.
var filterKinds = []string{"branch:", "family:", "is:", "path:"}

// suggestion is a token the prompt offers for the token being typed. A
// complete token is followed by a space when Tab inserts it; a kind such as
// "family:" is not, because its value follows.
type suggestion struct {
	text     string
	complete bool
}

// splitFilter splits the filter text into the finished tokens and the token
// being typed, which follows the last space.
func splitFilter(text string) (head, tok string) {
	i := strings.LastIndexByte(text, ' ')
	return text[:i+1], text[i+1:]
}

// filterSuggestions returns the tokens that the token being typed can
// become: the kinds that start with plain text, or the states, families, and
// checked-out branches whose value contains the typed value.
func (m *Model) filterSuggestions(tok string) []suggestion {
	kind, part, ok := strings.Cut(strings.ToLower(tok), ":")
	if !ok {
		var out []suggestion
		for _, k := range filterKinds {
			if strings.HasPrefix(k, kind) {
				out = append(out, suggestion{text: k})
			}
		}
		return out
	}
	var values []string
	switch kind + ":" {
	case "is:":
		for _, k := range app.StateKeywords {
			values = append(values, strings.TrimPrefix(k, "is:"))
		}
	case "family:":
		for _, f := range m.families {
			// A token ends at a space, so such a family cannot be written.
			if !strings.ContainsAny(string(f), " \t") {
				values = append(values, string(f))
			}
		}
	case "branch:":
		values = m.checkedOutBranches()
	}
	var out []suggestion
	for _, v := range values {
		if strings.Contains(strings.ToLower(v), part) {
			out = append(out, suggestion{text: kind + ":" + v, complete: true})
		}
	}
	return out
}

// checkedOutBranches returns the distinct checked-out branches of the
// repositories, sorted.
func (m *Model) checkedOutBranches() []string {
	var out []string
	for _, r := range m.repos {
		if h := r.Head; h.Valid && h.Value.Branch != "" && !slices.Contains(out, h.Value.Branch) {
			out = append(out, h.Value.Branch)
		}
	}
	slices.Sort(out)
	return out
}

// completeFilter completes the token being typed: a single suggestion
// replaces it, several extend it to their longest common part if that is
// longer and its value still contains the typed value.
func (m *Model) completeFilter() {
	head, tok := splitFilter(m.filter.Text)
	sugg := m.filterSuggestions(tok)
	switch len(sugg) {
	case 0:
		return
	case 1:
		tok = sugg[0].text
		if sugg[0].complete {
			tok += " "
		}
	default:
		common := sugg[0].text
		for _, s := range sugg[1:] {
			common = commonPrefix(common, s.text)
		}
		_, typed, _ := strings.Cut(strings.ToLower(tok), ":")
		_, value, _ := strings.Cut(strings.ToLower(common), ":")
		if len(common) <= len(tok) || !strings.Contains(value, typed) {
			return
		}
		tok = common
	}
	m.filter.Text = head + tok
}

func commonPrefix(a, b string) string {
	ra, rb := []rune(a), []rune(b)
	n := 0
	for n < len(ra) && n < len(rb) && ra[n] == rb[n] {
		n++
	}
	return string(ra[:n])
}

// filterError reports the first finished token that cannot match; the token
// being typed is checked only once a space ends it. The message stops before
// the list of valid states, which the suggestions show.
func filterError(text string) error {
	head, _ := splitFilter(text)
	if err := app.ValidateFilter(head, true); err != nil {
		msg, _, _ := strings.Cut(err.Error(), ";")
		return fmt.Errorf("%s", msg)
	}
	return nil
}

// filterField renders the filter text with its cursor as a field in the
// selection colors, like a keycap, so that the prompt stands apart from
// the key hints. Its minimum width, an eighth of the terminal up to 16
// cells, leaves room for the suggestions beside the key hints.
func (m *Model) filterField() string {
	t := m.theme
	// line makes the text printable as well; the width is measured on the
	// printable text.
	text := domain.Printable(m.filter.Text)
	pad := strings.Repeat(" ", max(min(16, m.width/8)-ansi.StringWidth(text)-1, 0))
	if t.noColor {
		return "[/" + text + "█" + pad + "]"
	}
	on := t.key.Background(t.selectedBg)
	// The caps of an empty keycap round the field if the icon set has
	// them; otherwise one cell of padding takes their place.
	ends := t.rounded(seg{"  ", t.keycap})
	left, right := seg{" ", t.keycap}, seg{" ", t.keycap}
	if len(ends) == 3 {
		left, right = ends[0], ends[2]
	}
	return line(left, seg{"/", on}, seg{text, t.keycap}, seg{"█", on}, seg{pad, t.keycap}, right)
}

// filterPrompt renders the footer of the filter mode: the text in a
// field, then the error of a finished token or the suggestions for the
// token being typed, as many as fit beside the key hints and counted as +N
// otherwise.
func (m *Model) filterPrompt() string {
	prompt := " " + m.filterField() + "  "
	keys := m.hints("Tab", "complete", "Enter", "apply", "Esc", "clear", "Ctrl+U", "erase")
	room := m.width - ansi.StringWidth(prompt) - ansi.StringWidth(keys) - 2
	if err := filterError(m.filter.Text); err != nil {
		return prompt + m.theme.err.Render(ansi.Truncate(err.Error(), max(room, 0), "…")) + "  " + keys
	}
	_, tok := splitFilter(m.filter.Text)
	var words []string
	if tok == "" {
		words = append(words, "name")
	}
	// Once the kind is typed, only the values are shown.
	kind, _, typed := strings.Cut(tok, ":")
	for _, s := range m.filterSuggestions(tok) {
		w := s.text
		if typed {
			w = strings.TrimPrefix(w[len(kind):], ":")
		}
		words = append(words, domain.Printable(w))
	}
	if len(words) == 0 {
		return prompt + keys
	}
	shown, used := 0, 0
	for i, w := range words {
		need := ansi.StringWidth(w) + 1
		if rest := len(words) - i - 1; rest > 0 {
			need += len(fmt.Sprintf("+%d ", rest))
		}
		if used+need > room {
			break
		}
		used += ansi.StringWidth(w) + 1
		shown++
	}
	line := strings.Join(words[:shown], " ")
	if shown < len(words) {
		line = strings.TrimSpace(line + fmt.Sprintf(" +%d", len(words)-shown))
	}
	return prompt + m.theme.dim.Render(line) + "  " + keys
}
