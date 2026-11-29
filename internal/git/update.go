package git

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mmo-con/headquarters/internal/domain"
)

// MergeFastForwardOnly fast-forwards the current branch to target, the full
// object name of the upstream commit that the user confirmed. It never
// contacts the network, never creates a merge commit, never stashes, and never
// overwrites untracked or ignored files.
func (c *Client) MergeFastForwardOnly(ctx context.Context, loc domain.Location, target string) error {
	if !isObjectName(target) {
		return fmt.Errorf("invalid merge target %q", target)
	}
	_, err := c.run.run(ctx, loc.WorktreeRoot, false, "merge", "--ff-only", "--no-autostash", "--no-overwrite-ignore", target)
	return err
}

// isObjectName reports whether s is a full SHA-1 or SHA-256 object name.
func isObjectName(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// ErrNotFastForward reports that a branch is not an ancestor of the commit
// it was to be fast-forwarded to.
var ErrNotFastForward = errors.New("not a fast-forward")

// BranchTip is the state of one local branch and its upstream, read for a
// fast-forward of a branch that is not checked out.
type BranchTip struct {
	// CommitID is the commit of the branch, or "" if it does not exist.
	CommitID string
	// Upstream is the full name of the upstream ref, or "" if none is
	// configured; UpstreamID is its commit, or "" if the ref does not exist
	// or is not a remote-tracking ref.
	Upstream   string
	UpstreamID string
	// Worktree is the path of the worktree that has the branch checked out.
	Worktree string
	// InProgress is a rebase or bisect in any worktree of the store.
	InProgress domain.OperationInProgress
}

// ReadBranchTip reads the branch name, its upstream, and the rebases and
// bisects of the store of loc. It reads local refs only and never fetches.
func (c *Client) ReadBranchTip(ctx context.Context, loc domain.Location, name string) (BranchTip, error) {
	if name == "" || strings.HasPrefix(name, "-") {
		return BranchTip{}, fmt.Errorf("invalid branch name %q", name)
	}
	// One process lists the branch and every remote-tracking ref; the
	// objectname of a ref needs no commit to be read.
	ref := "refs/heads/" + name
	res, err := c.run.run(ctx, loc.WorktreeRoot, true, "for-each-ref",
		"--format=%(refname)%00%(objectname)%00%(upstream)%00%(worktreepath)", ref, "refs/remotes/")
	if err != nil {
		return BranchTip{}, fmt.Errorf("reading the branch failed: %w", err)
	}
	var tip BranchTip
	remotes := map[string]string{}
	for _, line := range strings.Split(string(res.stdout), "\n") {
		if line == "" {
			continue
		}
		f := strings.Split(line, "\x00")
		if len(f) != 4 {
			return BranchTip{}, fmt.Errorf("unexpected git for-each-ref output %q", line)
		}
		switch {
		case f[0] == ref:
			tip.CommitID, tip.Upstream, tip.Worktree = f[1], f[2], f[3]
		case strings.HasPrefix(f[0], "refs/remotes/"):
			remotes[f[0]] = f[1]
		}
	}
	if tip.CommitID == "" {
		return BranchTip{}, nil
	}
	tip.UpstreamID = remotes[tip.Upstream]
	op, err := storeOperation(loc.CommonDir)
	if err != nil {
		return BranchTip{}, fmt.Errorf("reading the worktrees failed: %w", err)
	}
	tip.InProgress = op
	return tip, nil
}

// FastForwardBranch moves the branch name from commit from to commit to if
// from is an ancestor of to and the branch still points to from. It never
// touches a worktree, the index, or HEAD; the caller must have checked that
// no worktree uses the branch.
func (c *Client) FastForwardBranch(ctx context.Context, loc domain.Location, name, from, to string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid branch name %q", name)
	}
	if !isObjectName(from) || !isObjectName(to) {
		return fmt.Errorf("invalid commits %q and %q", from, to)
	}
	_, err := c.run.run(ctx, loc.WorktreeRoot, true, "merge-base", "--is-ancestor", from, to)
	var ce *CommandError
	switch {
	case errors.As(err, &ce) && ce.ExitCode == 1 && ctx.Err() == nil:
		return ErrNotFastForward
	case err != nil:
		return fmt.Errorf("checking the ancestry failed: %w", err)
	}
	// Git moves the ref only if it still points to from.
	_, err = c.run.run(ctx, loc.WorktreeRoot, false, "update-ref", "-m", "headquarters: fast-forward",
		"refs/heads/"+name, to, from)
	return err
}
