package git

import (
	"strings"
	"testing"
)

func TestFirstContainedMergeParsesTheOutput(t *testing.T) {
	points := []mergePoint{{"c1", "t1"}, {"c2", "t2"}, {"c3", "t3"}}
	out := func(fields ...string) []byte { return []byte(strings.Join(fields, "\x00")) }
	tests := []struct {
		name    string
		out     []byte
		want    string
		wantErr bool
	}{
		{"hit after a conflict", out("0", "x1", "100644 a 1\tf", "100644 b 2\tf", "", "1", "t2", "", "1", "t3", "", ""), "c2", false},
		{"clean merge with another tree", out("1", "x1", "", "1", "x2", "", "1", "x3", "", ""), "", false},
		{"conflict with the tree of the point", out("0", "t1", "100644 a 1\tf", "", "1", "x2", "", "1", "x3", "", ""), "", false},
		{"truncated before a hit", out("0", "x1", "100644 a 1\tf"), "", true},
		{"truncated after a hit", out("1", "x1", "", "1", "t2", "", "1"), "c2", false},
		{"empty", nil, "", true},
	}
	for _, tc := range tests {
		got, err := firstContainedMerge(tc.out, points)
		if got != tc.want || (err != nil) != tc.wantErr {
			t.Errorf("%s: got %q, %v; want %q, error %v", tc.name, got, err, tc.want, tc.wantErr)
		}
	}
}
