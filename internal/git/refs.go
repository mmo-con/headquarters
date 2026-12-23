package git

import (
	"fmt"
	"strings"
)

// refField is one atom of a for-each-ref format, such as upstream:short, and
// where its value goes in a record of type T.
type refField[T any] struct {
	atom string
	set  func(*T, string)
}

// refReader lists the fields that one for-each-ref call reads. The format
// and the parser both come from the list, so they cannot disagree in the
// number or the order of the fields, and a field is added in one place.
type refReader[T any] []refField[T]

// format returns the value of --format: every atom followed by NUL. Git
// ends each ref with a newline, so a record is its values, each terminated
// by NUL, and a newline.
func (r refReader[T]) format() string {
	var b strings.Builder
	for _, f := range r {
		b.WriteString("%(" + f.atom + ")%00")
	}
	return b.String()
}

// parse reads the output of for-each-ref in the format of r. It reads the
// values in groups of len(r) instead of splitting lines, because a value
// may contain a newline: Git prints the path of a worktree as it is. Output
// that does not consist of complete records is an error, so that it is
// never read as fewer or other refs.
func (r refReader[T]) parse(out []byte) ([]T, error) {
	if len(out) == 0 {
		return nil, nil
	}
	// The start of the output is enough to tell what Git printed.
	malformed := func() error { return fmt.Errorf("unexpected git for-each-ref output %.200q", out) }
	values := strings.Split(string(out), "\x00")
	// What follows the last NUL is the newline that ends the last record.
	n := len(values) - 1
	if n == 0 || n%len(r) != 0 || values[n] != "\n" {
		return nil, malformed()
	}
	records := make([]T, 0, n/len(r))
	for i := 0; i < n; i += len(r) {
		var rec T
		for j, f := range r {
			v := values[i+j]
			if i > 0 && j == 0 {
				// The newline that ends the record before.
				var ok bool
				if v, ok = strings.CutPrefix(v, "\n"); !ok {
					return nil, malformed()
				}
			}
			f.set(&rec, v)
		}
		records = append(records, rec)
	}
	return records, nil
}
