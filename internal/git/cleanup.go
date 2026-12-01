package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
)

// BranchCleanup is the state of the local branches of a store that decides
// which merged branches can be deleted.
type BranchCleanup struct {
	// Remote is the remote whose HEAD names the default branch.
	Remote string
	// Default is the full name of the default branch, the target of
	// refs/remotes/<Remote>/HEAD, or "" if it is unknown; DefaultID is its
	// commit.
	Default   string
	DefaultID string
	// ContainmentChecked reports whether ContainedIn was determined; it needs
	// git merge-tree --write-tree of Git 2.38.
	ContainmentChecked bool
	// InProgress is a rebase or bisect in any worktree of the store, or
	// NoOperation. While it runs, a branch can be in use without being
	// checked out, because the worktree's HEAD is detached.
	InProgress domain.OperationInProgress
	Branches   []CleanupBranch
}

// CleanupBranch is one local branch.
type CleanupBranch struct {
	Name     string
	CommitID string
	Upstream string // short name, empty if no upstream is configured
	Gone     bool
	Ahead    int
	// Worktree is the path of the worktree that has the branch checked out.
	Worktree string
	// MergedDefault and MergedHead report whether the branch is reachable
	// from the default branch and from HEAD of the worktree that was read.
	MergedDefault bool
	MergedHead    bool
	// ContainedIn is set for a branch with a gone upstream that is not
	// merged into the default branch: it is the first commit of the
	// first-parent history of the default branch since the merge base into
	// which merging the branch would change nothing, for example after a
	// squash or rebase merge (ADR 0030). It is empty if there is none.
	ContainedIn string
	// SearchLimited reports that ContainedIn is empty because the search
	// reached containmentLimit.
	SearchLimited bool
	// CommitTime and Subject describe the commit the branch points to.
	CommitTime time.Time
	Subject    string
}

// containmentLimit is the number of commits of the default branch since the
// merge base that the containment check searches (ADR 0030).
var containmentLimit = 200

// ContainmentLimit returns the number of commits that the containment check
// searches.
func ContainmentLimit() int { return containmentLimit }

// Recheck restricts the containment check of ReadBranchCleanup to Branch and
// to the commit ContainedIn that an earlier read found; other branches are
// not checked.
type Recheck struct {
	Branch      string
	ContainedIn string
}

// ReadBranchCleanup reads the local branches of the store of loc and whether
// they are merged into the default branch of remote and into HEAD. It reads
// local refs only and never fetches. With recheck nil, it searches the
// containment of every gone branch.
func (c *Client) ReadBranchCleanup(ctx context.Context, loc domain.Location, remote string, recheck *Recheck) (BranchCleanup, error) {
	st := BranchCleanup{Remote: remote}
	dir := loc.WorktreeRoot
	if remote != "" {
		res, err := c.run.run(ctx, dir, true, "symbolic-ref", "-q", "refs/remotes/"+remote+"/HEAD")
		var ce *CommandError
		switch {
		case err == nil:
			if ref := strings.TrimSpace(string(res.stdout)); strings.HasPrefix(ref, "refs/remotes/") {
				st.Default = ref
			}
		case errors.As(err, &ce) && ce.ExitCode == 1:
			// The ref does not exist or is not symbolic.
		default:
			return BranchCleanup{}, fmt.Errorf("reading the default branch failed: %w", err)
		}
	}
	patterns := []string{"refs/heads/"}
	if st.Default != "" {
		patterns = append(patterns, st.Default)
	}
	res, err := c.run.run(ctx, dir, true, append([]string{"for-each-ref", "--format=" + cleanupFormat}, patterns...)...)
	if err != nil {
		return BranchCleanup{}, fmt.Errorf("reading branches failed: %w", err)
	}
	attached := false
	for _, line := range strings.Split(string(res.stdout), "\n") {
		if line == "" {
			continue
		}
		f := strings.Split(line, "\x00")
		if len(f) != 9 {
			return BranchCleanup{}, fmt.Errorf("unexpected git for-each-ref output %q", line)
		}
		name, local := strings.CutPrefix(f[1], "refs/heads/")
		if !local {
			if f[1] == st.Default {
				st.DefaultID = f[2]
			}
			continue
		}
		committed, err := strconv.ParseInt(f[7], 10, 64)
		if err != nil {
			return BranchCleanup{}, fmt.Errorf("unexpected git for-each-ref output %q", line)
		}
		b := CleanupBranch{Name: name, CommitID: f[2], Upstream: f[3], Worktree: f[5],
			CommitTime: time.Unix(committed, 0), Subject: f[8]}
		if b.Upstream != "" {
			var track domain.BranchState
			if err := parseTrack(f[4], &track); err != nil {
				return BranchCleanup{}, err
			}
			b.Gone, b.Ahead = track.Gone, track.Ahead
		}
		attached = attached || f[0] == "*"
		st.Branches = append(st.Branches, b)
	}
	if st.DefaultID == "" {
		st.Default = ""
	}
	op, err := storeOperation(loc.CommonDir)
	if err != nil {
		return BranchCleanup{}, fmt.Errorf("reading the worktrees failed: %w", err)
	}
	st.InProgress = op
	if st.Default != "" {
		if err := c.markMerged(ctx, dir, st.Default, st.Branches, func(b *CleanupBranch) { b.MergedDefault = true }); err != nil {
			return BranchCleanup{}, err
		}
	}
	// Without a checked-out branch, HEAD is unborn or detached; no branch
	// counts as merged into it, which keeps the decision conservative.
	if attached {
		if err := c.markMerged(ctx, dir, "HEAD", st.Branches, func(b *CleanupBranch) { b.MergedHead = true }); err != nil {
			return BranchCleanup{}, err
		}
	}
	if st.Default != "" && c.mergeTree {
		st.ContainmentChecked = true
		for i := range st.Branches {
			b := &st.Branches[i]
			if !b.Gone || b.MergedDefault {
				continue
			}
			at := ""
			if recheck != nil {
				if b.Name != recheck.Branch || recheck.ContainedIn == "" {
					continue
				}
				at = recheck.ContainedIn
			}
			b.ContainedIn, b.SearchLimited, err = c.containedIn(ctx, dir, st.DefaultID, b.CommitID, at)
			if err != nil {
				return BranchCleanup{}, err
			}
		}
	}
	return st, nil
}

// containedIn returns the first commit of the first-parent history of def
// since its merge base with commit, oldest first, into which merging commit
// would change nothing (ADR 0030). It searches at most containmentLimit
// commits and reports limited if it stopped there without a hit. If at is
// set, it checks only at, which must be in that history.
func (c *Client) containedIn(ctx context.Context, dir, def, commit, at string) (found string, limited bool, err error) {
	res, err := c.run.run(ctx, dir, true, "merge-base", def, commit)
	var ce *CommandError
	switch {
	case errors.As(err, &ce) && ce.ExitCode == 1:
		// No merge base, such as for unrelated histories.
		return "", false, nil
	case err != nil:
		return "", false, fmt.Errorf("reading the merge base failed: %w", err)
	}
	base := strings.TrimSpace(string(res.stdout))
	res, err = c.run.run(ctx, dir, true, "rev-list", "--first-parent", "--reverse", "--no-commit-header",
		"--format=%H %T", base+".."+def)
	if err != nil {
		return "", false, fmt.Errorf("reading the default branch failed: %w", err)
	}
	var history []mergePoint
	for _, line := range strings.Split(string(res.stdout), "\n") {
		if line == "" {
			continue
		}
		id, tree, ok := strings.Cut(line, " ")
		if !ok {
			return "", false, fmt.Errorf("unexpected git rev-list output %q", line)
		}
		if at == "" || id == at {
			history = append(history, mergePoint{id, tree})
		}
	}
	if len(history) > containmentLimit {
		history, limited = history[:containmentLimit], true
	}
	if c.mergeTreeStdin {
		found, err = c.firstContainedStdin(ctx, dir, history, commit)
	} else {
		found, err = c.firstContained(ctx, dir, history, commit)
	}
	if err != nil || found != "" {
		return found, false, err
	}
	return "", limited, nil
}

// mergePoint is a commit of the default branch and its tree.
type mergePoint struct{ id, tree string }

// firstContained checks the points with one merge-tree process each.
func (c *Client) firstContained(ctx context.Context, dir string, points []mergePoint, commit string) (string, error) {
	for _, p := range points {
		ok, err := c.contained(ctx, dir, p.id, commit, p.tree)
		switch {
		case err != nil:
			return "", err
		case ok:
			return p.id, nil
		}
	}
	return "", nil
}

// contained reports whether merging commit into base would change nothing:
// the merge is free of conflicts and its tree is the tree of base. The merge
// writes the objects of its result to the object database; if the result is
// base's tree, they already exist.
func (c *Client) contained(ctx context.Context, dir, base, commit, baseTree string) (bool, error) {
	res, err := c.run.run(ctx, dir, true, "merge-tree", "--write-tree", "--no-messages", base, commit)
	var ce *CommandError
	switch {
	case err == nil:
		tree, _, _ := strings.Cut(string(res.stdout), "\n")
		return baseTree != "" && tree == baseTree, nil
	case ctx.Err() != nil:
		return false, err
	case errors.As(err, &ce) && ce.ExitCode > 0:
		// Conflicts (status 1) or a merge Git refuses, such as one of
		// unrelated histories.
		return false, nil
	}
	return false, fmt.Errorf("checking merged changes failed: %w", err)
}

// firstContainedStdin checks all points in one merge-tree --stdin process.
// Each merge prints its status, 1 if it is free of conflicts, its tree, and
// one entry per conflicted file, each terminated by NUL, and a NUL after the
// last.
func (c *Client) firstContainedStdin(ctx context.Context, dir string, points []mergePoint, commit string) (string, error) {
	if len(points) == 0 {
		return "", nil
	}
	var in strings.Builder
	for _, p := range points {
		in.WriteString(p.id + " " + commit + "\n")
	}
	res, err := c.run.runInput(ctx, dir, true, []byte(in.String()),
		"merge-tree", "--write-tree", "--stdin", "-z", "--no-messages")
	var ce *CommandError
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return "", err
	case errors.As(err, &ce) && ce.ExitCode > 0:
		// A merge Git refuses ends the whole process; as for a single
		// merge, nothing counts as contained.
		return "", nil
	default:
		return "", fmt.Errorf("checking merged changes failed: %w", err)
	}
	fields := strings.Split(string(res.stdout), "\x00")
	i := 0
	for _, p := range points {
		if i+2 > len(fields) {
			return "", fmt.Errorf("unexpected git merge-tree output %q", res.stdout)
		}
		status, tree := fields[i], fields[i+1]
		for i += 2; i < len(fields) && fields[i] != ""; i++ {
		}
		if i == len(fields) {
			return "", fmt.Errorf("unexpected git merge-tree output %q", res.stdout)
		}
		i++
		if status == "1" && tree == p.tree {
			return p.id, nil
		}
	}
	return "", nil
}

// cleanupFormat lists one ref per line with NUL-separated fields.
const cleanupFormat = "%(HEAD)%00%(refname)%00%(objectname)%00%(upstream:short)%00%(upstream:track,nobracket)%00%(worktreepath)%00%(tree)%00%(committerdate:unix)%00%(contents:subject)"

// storeOperation returns a rebase or bisect in progress in any worktree of
// the store with the common Git directory commonDir, through the file system
// only. The main worktree keeps its state in commonDir, a linked worktree in
// commonDir/worktrees/<id>. A marker that cannot be checked is an error, so
// that an unknown state is never taken for no operation.
func storeOperation(commonDir string) (domain.OperationInProgress, error) {
	if commonDir == "" {
		return domain.NoOperation, errors.New("the common Git directory is unknown")
	}
	dirs := []string{commonDir}
	entries, err := os.ReadDir(filepath.Join(commonDir, "worktrees"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return domain.NoOperation, err
	}
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, filepath.Join(commonDir, "worktrees", e.Name()))
		}
	}
	markers := []struct {
		name string
		op   domain.OperationInProgress
	}{
		{"rebase-merge", domain.Rebasing},
		{"rebase-apply", domain.Rebasing},
		{"BISECT_LOG", domain.Bisecting},
	}
	for _, dir := range dirs {
		for _, m := range markers {
			_, err := os.Lstat(filepath.Join(dir, m.name))
			switch {
			case err == nil:
				return m.op, nil
			case !errors.Is(err, fs.ErrNotExist):
				return domain.NoOperation, err
			}
		}
	}
	return domain.NoOperation, nil
}

// markMerged calls mark for every branch reachable from rev.
func (c *Client) markMerged(ctx context.Context, dir, rev string, branches []CleanupBranch, mark func(*CleanupBranch)) error {
	res, err := c.run.run(ctx, dir, true, "for-each-ref", "--merged="+rev, "--format=%(refname)", "refs/heads/")
	if err != nil {
		return fmt.Errorf("reading merged branches failed: %w", err)
	}
	merged := map[string]bool{}
	for _, line := range strings.Split(string(res.stdout), "\n") {
		if name, ok := strings.CutPrefix(line, "refs/heads/"); ok {
			merged[name] = true
		}
	}
	for i := range branches {
		if merged[branches[i].Name] {
			mark(&branches[i])
		}
	}
	return nil
}

// DeleteBranchRef deletes the branch name only if it still points to commit.
// Unlike git branch -d, it does not check whether the branch is merged; the
// caller must have verified that.
func (c *Client) DeleteBranchRef(ctx context.Context, loc domain.Location, name, commit string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid branch name %q", name)
	}
	if !isObjectName(commit) {
		return fmt.Errorf("invalid commit %q", commit)
	}
	_, err := c.run.run(ctx, loc.WorktreeRoot, false, "update-ref", "-d", "refs/heads/"+name, commit)
	return err
}

// DeleteBranch deletes a merged local branch with git branch -d, which
// refuses branches that are not fully merged.
func (c *Client) DeleteBranch(ctx context.Context, loc domain.Location, name string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid branch name %q", name)
	}
	_, err := c.run.run(ctx, loc.WorktreeRoot, false, "branch", "-d", "--", name)
	return err
}
