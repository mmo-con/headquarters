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
	if !isObjectID(target) {
		return fmt.Errorf("invalid merge target %q", target)
	}
	_, err := c.run.change(ctx, loc.WorktreeRoot, nil, "merge", "--ff-only", "--no-autostash", "--no-overwrite-ignore", target)
	return err
}

// ErrNotFastForward reports that a branch is not an ancestor of the commit
// it was to be fast-forwarded to.
var ErrNotFastForward = errors.New("not a fast-forward")

// BranchTip is the state of one local branch and its upstream, read for a
// fast-forward of a branch that is not checked out.
type BranchTip struct {
	// CommitID is the commit of the branch, or "" if it does not exist.
	CommitID string
	// AliasOf is the full name of the ref that a symbolic branch points to,
	// or "" for an ordinary branch. A fast-forward would move that ref,
	// which can be checked out although Worktree is empty.
	AliasOf string
	// Upstream is the full name of the upstream ref, or "" if none is
	// configured; UpstreamID is its commit, or "" if the ref does not exist,
	// is not a remote-tracking ref, or is not the upstream that was asked
	// for.
	Upstream   string
	UpstreamID string
	// Worktree is the path of the worktree that has the branch checked out.
	Worktree string
	// InProgress is a rebase or bisect in any worktree of the store.
	InProgress domain.OperationInProgress
}

// tipRef is one ref as ReadBranchTip reads it.
type tipRef struct {
	name, commit, upstream, worktree, aliasOf string
}

var tipRefFields = refReader[tipRef]{
	{"refname", func(r *tipRef, v string) { r.name = v }},
	{"objectname", func(r *tipRef, v string) { r.commit = v }},
	{"upstream", func(r *tipRef, v string) { r.upstream = v }},
	{"worktreepath", func(r *tipRef, v string) { r.worktree = v }},
	{"symref", func(r *tipRef, v string) { r.aliasOf = v }},
}

// ReadBranchTip reads the branch name, its upstream, and the rebases and
// bisects of the store of loc. Only the remote-tracking ref upstream, the
// upstream the caller planned with, is read, so the output does not grow
// with the number of remote refs; the commit of another upstream stays "".
// It reads local refs only and never fetches.
func (c *Client) ReadBranchTip(ctx context.Context, loc domain.Location, name, upstream string) (BranchTip, error) {
	if err := checkBranchName(name); err != nil {
		return BranchTip{}, err
	}
	ref := "refs/heads/" + name
	args := []string{"for-each-ref", "--format=" + tipRefFields.format(), ref}
	// Refnames contain no glob characters, so the pattern matches the ref
	// itself; a ref below it cannot exist next to it.
	if strings.HasPrefix(upstream, "refs/remotes/") {
		args = append(args, upstream)
	}
	res, err := c.run.read(ctx, loc.WorktreeRoot, args...)
	if err != nil {
		return BranchTip{}, fmt.Errorf("reading the branch failed: %w", err)
	}
	refs, err := tipRefFields.parse(res.stdout)
	if err != nil {
		return BranchTip{}, err
	}
	var tip BranchTip
	var upstreamID string
	for _, r := range refs {
		switch r.name {
		case ref:
			tip.CommitID, tip.Upstream, tip.Worktree, tip.AliasOf = r.commit, r.upstream, r.worktree, r.aliasOf
		case upstream:
			upstreamID = r.commit
		}
	}
	if tip.CommitID == "" {
		return BranchTip{}, nil
	}
	if tip.Upstream == upstream {
		tip.UpstreamID = upstreamID
	}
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
// no worktree uses the branch and that it is no alias: Git would move the
// branch that the alias points to.
func (c *Client) FastForwardBranch(ctx context.Context, loc domain.Location, name, from, to string) error {
	if err := checkBranchName(name); err != nil {
		return err
	}
	if !isObjectID(from) || !isObjectID(to) {
		return fmt.Errorf("invalid commits %q and %q", from, to)
	}
	_, err := c.run.read(ctx, loc.WorktreeRoot, "merge-base", "--is-ancestor", from, to)
	var ce *CommandError
	switch {
	case errors.As(err, &ce) && ce.ExitCode == 1 && ctx.Err() == nil:
		return ErrNotFastForward
	case err != nil:
		return fmt.Errorf("checking the ancestry failed: %w", err)
	}
	// Git moves the ref only if it still points to from.
	_, err = c.run.change(ctx, loc.WorktreeRoot, nil, "update-ref", "-m", "headquarters: fast-forward",
		"refs/heads/"+name, to, from)
	return err
}

// SwitchBranch switches the worktree of loc to the local branch name. It
// never creates a branch from a remote-tracking branch, leaves submodules at
// their commits whatever submodule.recurse says, and fails instead of
// overwriting untracked or ignored files. With Git 2.44 or newer, it fails
// instead of fetching an object that a partial clone lacks, but possibly
// after changing files; the branch cleanup therefore does not switch in a
// partial clone (ADR 0094).
func (c *Client) SwitchBranch(ctx context.Context, loc domain.Location, name string) error {
	if err := checkBranchName(name); err != nil {
		return err
	}
	_, err := c.run.change(ctx, loc.WorktreeRoot, map[string]string{"GIT_NO_LAZY_FETCH": "1"},
		"switch", "--no-guess", "--no-recurse-submodules", "--no-overwrite-ignore", name)
	return err
}
