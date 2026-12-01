package git

// SetContainmentLimit sets the number of commits that the containment check
// of c searches.
func SetContainmentLimit(c *Client, n int) { c.containmentLimit = n }

// MergeTreeStdin reports whether c checks containment with merge-tree --stdin.
func MergeTreeStdin(c *Client) bool { return c.mergeTreeStdin }

// DisableMergeTreeStdin makes c check containment with one merge-tree
// process per commit, as with Git 2.38 and 2.39.
func DisableMergeTreeStdin(c *Client) { c.mergeTreeStdin = false }

// DisableNoLazyFetch makes c behave as with Git older than 2.44, which
// ignores GIT_NO_LAZY_FETCH.
func DisableNoLazyFetch(c *Client) { c.noLazyFetch = false }
