package git

import "github.com/mmo-con/headquarters/internal/domain"

// Client is the typed wrapper around the official Git CLI.
type Client struct {
	run runner
	// stashHeader is set by CheckVersion if status reports the stash count in
	// porcelain v2 (Git 2.35); otherwise a separate process counts it.
	stashHeader bool
	// mergeTree is set by CheckVersion if merge-tree --write-tree (Git 2.38)
	// is available.
	mergeTree bool
	// mergeTreeStdin is set by CheckVersion if merge-tree --stdin (Git 2.40)
	// is available.
	mergeTreeStdin bool
	// noLazyFetch is set by CheckVersion if Git honors GIT_NO_LAZY_FETCH
	// (Git 2.44).
	noLazyFetch bool
	// containmentLimit is the number of commits that the containment check
	// searches.
	containmentLimit int
	// containment keeps the results of the containment checks of previews
	// for the lifetime of the client.
	containment *containmentCache
}

// New returns a client that runs the given Git executable without checking
// its version; use Open outside of tests.
func New(executable string) *Client {
	if executable == "" {
		executable = "git"
	}
	return &Client{run: runner{executable: executable}, containmentLimit: defaultContainmentLimit,
		containment: newContainmentCache()}
}

// Executable returns the configured Git executable.
func (c *Client) Executable() string { return c.run.executable }

type InspectOptions struct {
	Untracked domain.UntrackedMode
	// Branches reads all local branches instead of only the checked-out one.
	Branches bool
}

type FetchOptions struct {
	Prune bool
}
