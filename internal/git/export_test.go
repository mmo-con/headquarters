package git

import "testing"

// SetContainmentLimit sets the number of commits that the containment check
// searches for the duration of the test.
func SetContainmentLimit(t testing.TB, n int) {
	old := containmentLimit
	containmentLimit = n
	t.Cleanup(func() { containmentLimit = old })
}

// MergeTreeStdin reports whether c checks containment with merge-tree --stdin.
func MergeTreeStdin(c *Client) bool { return c.mergeTreeStdin }

// DisableMergeTreeStdin makes c check containment with one merge-tree
// process per commit, as with Git 2.38 and 2.39.
func DisableMergeTreeStdin(c *Client) { c.mergeTreeStdin = false }
