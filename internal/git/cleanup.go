package git

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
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
	// PartialClone reports a store with a promisor remote, from which Git
	// would fetch missing objects on demand. It is read only when it
	// matters: with Git older than 2.44 before the containment check, which
	// then does not run, otherwise after a check failed, and if the cleanup
	// could finish the branch checked out in the worktree that was read,
	// which it then keeps. Otherwise it is unknown, which is not "no": a
	// caller must not switch a branch on it.
	PartialClone domain.Known[bool]
	// SearchLimit is the number of commits of the default branch that the
	// containment check searches for each branch.
	SearchLimit int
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
	// AliasOf is the full name of the ref that a symbolic branch points to,
	// such as refs/heads/main, or "" for an ordinary branch. An operation on
	// a symbolic branch would change that ref, which can be checked out
	// although Worktree is empty.
	AliasOf  string
	Upstream string // short name, empty if no upstream is configured
	Gone     bool
	Ahead    int
	Behind   int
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
	// squash or rebase merge (ADR 0092). It is empty if there is none.
	ContainedIn string
	// SearchLimited reports that ContainedIn is empty because the search
	// reached the search limit of the store.
	SearchLimited bool
	// MissingObjects reports that the containment check needed objects
	// that the partial clone lacks; ContainedIn is unknown.
	MissingObjects bool
	// OnlyCreated reports that the reflog of the branch records only its
	// creation. It is read for a branch without upstream that is merged
	// into the default branch.
	OnlyCreated bool
	// CommitTime and Subject describe the commit the branch points to.
	CommitTime time.Time
	Subject    string
}

// defaultContainmentLimit is the number of commits of the default branch
// since the merge base that the containment check searches (ADR 0092).
const defaultContainmentLimit = 200

// Recheck restricts the containment check of ReadBranchCleanup to Branch at
// CommitID, the commit an earlier read planned, and to the commit
// ContainedIn of the default branch that this read found.
type Recheck struct {
	Branch      string
	CommitID    string
	ContainedIn string
}

// ReadBranchCleanup reads the local branches of the store of loc and whether
// they are merged into the default branch of remote and into HEAD. It reads
// local refs only and never fetches. With recheck nil, it searches the
// containment of every gone branch, for a preview, and reuses the result of
// an earlier preview of c for the same store and commits. With recheck
// set, it checks only recheck.Branch, for the recheck before deleting it,
// and always merges: every other gone branch is left with an empty
// ContainedIn, which is not a result, so only the row of recheck.Branch may
// be planned from it.
func (c *Client) ReadBranchCleanup(ctx context.Context, loc domain.Location, remote string, recheck *Recheck) (BranchCleanup, error) {
	dir := loc.WorktreeRoot
	st, attached, err := c.readCleanupRefs(ctx, dir, remote)
	if err != nil {
		return BranchCleanup{}, err
	}
	if st.InProgress, err = storeOperation(loc.CommonDir); err != nil {
		return BranchCleanup{}, fmt.Errorf("reading the worktrees failed: %w", err)
	}
	if st.Default != "" {
		if err := c.markMerged(ctx, dir, st.Default, st.Branches, func(b *CleanupBranch) { b.MergedDefault = true }); err != nil {
			return BranchCleanup{}, err
		}
	}
	if err := c.markOnlyCreated(ctx, loc, &st); err != nil {
		return BranchCleanup{}, err
	}
	// Without a checked-out branch, HEAD is unborn or detached; no branch
	// counts as merged into it, which keeps the decision conservative.
	if attached {
		if err := c.markMerged(ctx, dir, "HEAD", st.Branches, func(b *CleanupBranch) { b.MergedHead = true }); err != nil {
			return BranchCleanup{}, err
		}
	}
	if err := c.checkContainment(ctx, loc, &st, recheck); err != nil {
		return BranchCleanup{}, err
	}
	// A switch in a partial clone could fetch the objects it lacks from the
	// promisor remote, so the cleanup keeps such a branch (ADR 0094).
	if !st.PartialClone.Valid && canFinish(st, loc) {
		partial, err := c.partialClone(ctx, dir)
		if err != nil {
			return BranchCleanup{}, err
		}
		st.PartialClone = domain.KnownValue(partial)
	}
	return st, nil
}

// cleanupRef is one ref as the branch cleanup reads it.
type cleanupRef struct {
	// head is "*" for the branch checked out in the worktree that was read.
	head, name, commit, upstream, track, worktree, committed, subject, aliasOf string
}

var cleanupRefFields = refReader[cleanupRef]{
	{"HEAD", func(r *cleanupRef, v string) { r.head = v }},
	{"refname", func(r *cleanupRef, v string) { r.name = v }},
	{"objectname", func(r *cleanupRef, v string) { r.commit = v }},
	{"upstream:short", func(r *cleanupRef, v string) { r.upstream = v }},
	{"upstream:track,nobracket", func(r *cleanupRef, v string) { r.track = v }},
	{"worktreepath", func(r *cleanupRef, v string) { r.worktree = v }},
	{"committerdate:unix", func(r *cleanupRef, v string) { r.committed = v }},
	{"contents:subject", func(r *cleanupRef, v string) { r.subject = v }},
	{"symref", func(r *cleanupRef, v string) { r.aliasOf = v }},
}

// readCleanupRefs reads the default branch of remote, which stays unknown
// without the remote, its HEAD, or the ref that the HEAD names, and the
// local branches with their upstreams and worktrees. attached reports that
// the worktree in dir has a branch checked out.
func (c *Client) readCleanupRefs(ctx context.Context, dir, remote string) (st BranchCleanup, attached bool, err error) {
	st.Remote = remote
	if remote != "" {
		if st.Default, err = c.remoteHead(ctx, dir, remote); err != nil {
			return BranchCleanup{}, false, err
		}
	}
	patterns := []string{"refs/heads/"}
	if st.Default != "" {
		patterns = append(patterns, st.Default)
	}
	res, err := c.run.read(ctx, dir, append([]string{"for-each-ref", "--format=" + cleanupRefFields.format()}, patterns...)...)
	if err != nil {
		return BranchCleanup{}, false, fmt.Errorf("reading branches failed: %w", err)
	}
	refs, err := cleanupRefFields.parse(res.stdout)
	if err != nil {
		return BranchCleanup{}, false, err
	}
	for _, ref := range refs {
		name, local := strings.CutPrefix(ref.name, "refs/heads/")
		if !local {
			if ref.name == st.Default {
				st.DefaultID = ref.commit
			}
			continue
		}
		committed, err := strconv.ParseInt(ref.committed, 10, 64)
		if err != nil {
			return BranchCleanup{}, false, fmt.Errorf("unexpected commit timestamp %q", ref.committed)
		}
		b := CleanupBranch{Name: name, CommitID: ref.commit, Upstream: ref.upstream, Worktree: ref.worktree,
			CommitTime: time.Unix(committed, 0), Subject: ref.subject, AliasOf: ref.aliasOf}
		if b.Upstream != "" {
			var track domain.BranchState
			if err := parseTrack(ref.track, &track); err != nil {
				return BranchCleanup{}, false, err
			}
			b.Gone, b.Ahead, b.Behind = track.Gone, track.Ahead, track.Behind
		}
		attached = attached || ref.head == "*"
		st.Branches = append(st.Branches, b)
	}
	if st.DefaultID == "" {
		st.Default = ""
	}
	return st, attached, nil
}

// remoteHead returns the full name of the remote-tracking ref that
// refs/remotes/<remote>/HEAD points to, or "" if that ref does not exist or
// is not symbolic.
func (c *Client) remoteHead(ctx context.Context, dir, remote string) (string, error) {
	res, err := c.run.read(ctx, dir, "symbolic-ref", "-q", "refs/remotes/"+remote+"/HEAD")
	var ce *CommandError
	switch {
	case err == nil:
		if ref := strings.TrimSpace(string(res.stdout)); strings.HasPrefix(ref, "refs/remotes/") {
			return ref, nil
		}
		return "", nil
	case errors.As(err, &ce) && ce.ExitCode == 1:
		return "", nil
	}
	return "", fmt.Errorf("reading the default branch failed: %w", err)
}

// markOnlyCreated sets OnlyCreated for the branches of st that have no
// upstream and are merged into the default branch.
func (c *Client) markOnlyCreated(ctx context.Context, loc domain.Location, st *BranchCleanup) error {
	for i := range st.Branches {
		b := &st.Branches[i]
		// A branch at the commit of the default branch has no commits of
		// its own anyway.
		if b.Upstream != "" || !b.MergedDefault || b.CommitID == st.DefaultID {
			continue
		}
		var err error
		if b.OnlyCreated, err = c.onlyCreated(ctx, loc.WorktreeRoot, loc.CommonDir, b.Name); err != nil {
			return err
		}
	}
	return nil
}

// checkContainment searches, for every gone branch of st that is not merged
// into the default branch, the commit of the default branch that contains
// its changes (ADR 0092), or checks only the branch and commit of recheck.
// It needs git merge-tree --write-tree and leaves ContainmentChecked unset
// without it, and in a partial clone whose objects Git older than 2.44
// would fetch; then it sets PartialClone, as it does after a merge that
// failed for missing objects.
func (c *Client) checkContainment(ctx context.Context, loc domain.Location, st *BranchCleanup, recheck *Recheck) error {
	if st.Default == "" || !c.mergeTree {
		return nil
	}
	dir := loc.WorktreeRoot
	st.ContainmentChecked, st.SearchLimit = true, c.containmentLimit
	var scratch *scratchObjects
	defer func() { scratch.remove() }()
	var err error
	for i := range st.Branches {
		b := &st.Branches[i]
		if !b.Gone || b.MergedDefault {
			continue
		}
		at := ""
		if recheck != nil {
			// A branch that moved since the preview is skipped by the
			// caller, so it is not checked.
			if b.Name != recheck.Branch || b.CommitID != recheck.CommitID || recheck.ContainedIn == "" {
				continue
			}
			at = recheck.ContainedIn
		}
		// A preview reuses an earlier result; the recheck before a
		// deletion always merges.
		key := containmentKey{loc.CommonDir, st.DefaultID, b.CommitID, c.containmentLimit}
		if recheck == nil {
			if r, ok := c.containment.get(key); ok {
				b.ContainedIn, b.SearchLimited = r.found, r.limited
				continue
			}
		}
		if scratch == nil {
			// Without GIT_NO_LAZY_FETCH, the merges would fetch the
			// objects that a partial clone lacks.
			if !c.noLazyFetch {
				var partial bool
				if partial, err = c.partialClone(ctx, dir); err != nil {
					return err
				}
				st.PartialClone = domain.KnownValue(partial)
				if partial {
					st.ContainmentChecked, st.SearchLimit = false, 0
					return nil
				}
			}
			if scratch, err = newScratchObjects(loc.CommonDir); err != nil {
				return err
			}
		}
		b.ContainedIn, b.SearchLimited, err = c.containedIn(ctx, dir, scratch, st.DefaultID, b.CommitID, at)
		if err != nil && ctx.Err() == nil && c.noLazyFetch {
			// A merge that needs an object the partial clone lacks
			// fails instead of fetching it.
			if !st.PartialClone.Valid {
				// If the configuration cannot be read either, the error
				// of the merge stands.
				if partial, readErr := c.partialClone(ctx, dir); readErr == nil {
					st.PartialClone = domain.KnownValue(partial)
				}
			}
			if !st.PartialClone.Value {
				return err
			}
			b.ContainedIn, b.SearchLimited, b.MissingObjects = "", false, true
			continue
		}
		if err != nil {
			return err
		}
		if recheck == nil {
			c.containment.put(key, containmentResult{b.ContainedIn, b.SearchLimited})
		}
	}
	return nil
}

// canFinish reports whether the cleanup could finish the branch checked out
// in the worktree of loc, that is, switch the worktree to the local default
// branch and delete it (ADR 0094): it is not that branch, and it is merged
// into the default branch or its upstream is gone.
func canFinish(st BranchCleanup, loc domain.Location) bool {
	if st.Default == "" {
		return false
	}
	local := strings.TrimPrefix(st.Default, "refs/remotes/"+st.Remote+"/")
	return slices.ContainsFunc(st.Branches, func(b CleanupBranch) bool {
		return b.Worktree == loc.WorktreeRoot && b.Name != local && (b.MergedDefault || (b.Upstream != "" && b.Gone))
	})
}

// containmentKey identifies a containment check. Its result depends only on
// the objects of the two commits, which never change, and on the search
// limit; the store is part of the key because replace refs and the
// configuration of merge-tree belong to it.
type containmentKey struct {
	commonDir, defaultID, commitID string
	limit                          int
}

type containmentResult struct {
	found   string
	limited bool
}

// containmentCache keeps the results of complete containment checks in
// memory (ADR 0012). Concurrent preview jobs share it.
type containmentCache struct {
	mu      sync.Mutex
	results map[containmentKey]containmentResult
}

func newContainmentCache() *containmentCache {
	return &containmentCache{results: map[containmentKey]containmentResult{}}
}

// get returns the result for k; a nil cache has none.
func (cc *containmentCache) get(k containmentKey) (containmentResult, bool) {
	if cc == nil {
		return containmentResult{}, false
	}
	cc.mu.Lock()
	defer cc.mu.Unlock()
	r, ok := cc.results[k]
	return r, ok
}

// put stores the result for k; a nil cache keeps nothing.
func (cc *containmentCache) put(k containmentKey, r containmentResult) {
	if cc == nil {
		return
	}
	cc.mu.Lock()
	defer cc.mu.Unlock()
	cc.results[k] = r
}

// partialClone reports whether the repository has a promisor remote, from
// which Git fetches missing objects on demand.
func (c *Client) partialClone(ctx context.Context, dir string) (bool, error) {
	res, err := c.run.read(ctx, dir, "config", "-z", "--get-regexp", `^(extensions\.partialclone|remote\..+\.promisor)$`)
	switch {
	case err == nil:
	case res.exitCode == 1:
		return false, nil
	default:
		return false, fmt.Errorf("reading the configuration failed: %w", err)
	}
	for _, entry := range strings.Split(string(res.stdout), "\x00") {
		key, value, _ := strings.Cut(entry, "\n")
		if key == "extensions.partialclone" {
			return true, nil
		}
		if key != "" {
			switch strings.ToLower(value) {
			case "false", "no", "off", "0":
			default:
				return true, nil
			}
		}
	}
	return false, nil
}

// scratchObjects is a temporary object directory for the merges of the
// containment check. The objects of the store are its alternate, so the
// merges read them, but write the objects of their results, which are
// mostly new, only to the temporary directory instead of the store
// (ADR 0092).
type scratchObjects struct {
	dir string
	env map[string]string
}

func newScratchObjects(commonDir string) (*scratchObjects, error) {
	if commonDir == "" {
		return nil, errors.New("the common Git directory is unknown")
	}
	dir, err := os.MkdirTemp("", "headquarters-merge-")
	if err != nil {
		return nil, fmt.Errorf("creating a temporary object directory failed: %w", err)
	}
	return &scratchObjects{dir: dir, env: map[string]string{
		"GIT_OBJECT_DIRECTORY":             dir,
		"GIT_ALTERNATE_OBJECT_DIRECTORIES": quoteAlternate(filepath.Join(commonDir, "objects")),
	}}, nil
}

// quoteAlternate quotes path as one entry of GIT_ALTERNATE_OBJECT_DIRECTORIES,
// which separates entries with a colon and unquotes an entry that starts
// with a double quote like a C string.
func quoteAlternate(path string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(path); i++ {
		switch c := path[i]; {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c == 0x7f:
			fmt.Fprintf(&b, "\\%03o", c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// remove deletes the directory; s may be nil.
func (s *scratchObjects) remove() {
	if s != nil {
		_ = os.RemoveAll(s.dir)
	}
}

// containedIn returns the first commit of the first-parent history of def
// since its merge base with commit, oldest first, into which merging commit
// would change nothing (ADR 0092). It searches at most c.containmentLimit
// commits and reports limited if it stopped there without a hit. If at is
// set, it checks only at, which must be in that history. The merges write
// to scratch.
func (c *Client) containedIn(ctx context.Context, dir string, scratch *scratchObjects, def, commit, at string) (found string, limited bool, err error) {
	res, err := c.run.read(ctx, dir, "merge-base", def, commit)
	var ce *CommandError
	switch {
	case errors.As(err, &ce) && ce.ExitCode == 1:
		// No merge base, such as for unrelated histories.
		return "", false, nil
	case err != nil:
		return "", false, fmt.Errorf("reading the merge base failed: %w", err)
	}
	base := strings.TrimSpace(string(res.stdout))
	res, err = c.run.read(ctx, dir, "rev-list", "--first-parent", "--reverse", "--no-commit-header",
		"--format=%H %T", base+".."+def)
	if err != nil {
		return "", false, fmt.Errorf("reading the default branch failed: %w", err)
	}
	var history []mergePoint
	for _, line := range strings.Split(string(res.stdout), "\n") {
		if line == "" {
			continue
		}
		if len(history) == c.containmentLimit {
			limited = true
			break
		}
		id, tree, ok := strings.Cut(line, " ")
		if !ok {
			return "", false, fmt.Errorf("unexpected git rev-list output %q", line)
		}
		if at == "" || id == at {
			history = append(history, mergePoint{id, tree})
		}
	}
	if c.mergeTreeStdin {
		found, err = c.firstContainedStdin(ctx, dir, scratch, history, commit)
	} else {
		found, err = c.firstContained(ctx, dir, scratch, history, commit)
	}
	if err != nil || found != "" {
		return found, false, err
	}
	return "", limited, nil
}

// mergePoint is a commit of the default branch and its tree.
type mergePoint struct{ id, tree string }

// firstContained checks the points with one merge-tree process each.
func (c *Client) firstContained(ctx context.Context, dir string, scratch *scratchObjects, points []mergePoint, commit string) (string, error) {
	for _, p := range points {
		ok, err := c.contained(ctx, dir, scratch, p.id, commit, p.tree)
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
// the merge is free of conflicts and its tree is the tree of base.
func (c *Client) contained(ctx context.Context, dir string, scratch *scratchObjects, base, commit, baseTree string) (bool, error) {
	res, err := c.run.readWith(ctx, dir, runOptions{env: scratch.env},
		"merge-tree", "--write-tree", "--no-messages", base, commit)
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
// Conflicts do not fail the process; a merge Git refuses ends it, which
// cannot happen for points with a common merge base and is an error unless
// the output already has a hit.
func (c *Client) firstContainedStdin(ctx context.Context, dir string, scratch *scratchObjects, points []mergePoint, commit string) (string, error) {
	if len(points) == 0 {
		return "", nil
	}
	var in strings.Builder
	for _, p := range points {
		in.WriteString(p.id + " " + commit + "\n")
	}
	res, err := c.run.readWith(ctx, dir, runOptions{input: []byte(in.String()), env: scratch.env},
		"merge-tree", "--write-tree", "--stdin", "-z", "--no-messages")
	found, parseErr := firstContainedMerge(res.stdout, points)
	switch {
	case found != "" && ctx.Err() == nil:
		return found, nil
	case err != nil:
		return "", fmt.Errorf("checking merged changes failed: %w", err)
	}
	return "", parseErr
}

// firstContainedMerge returns the first point whose merge in the output of
// merge-tree --stdin -z --no-messages is free of conflicts and has the tree
// of the point. Each merge prints its status, 1 if it is free of conflicts,
// its tree, and one entry per conflicted file, each terminated by NUL, and a
// NUL after the last. Output that ends before a hit is an error.
func firstContainedMerge(out []byte, points []mergePoint) (string, error) {
	fields := strings.Split(string(out), "\x00")
	i := 0
	for _, p := range points {
		if i+2 > len(fields) {
			return "", fmt.Errorf("unexpected git merge-tree output %q", out)
		}
		status, tree := fields[i], fields[i+1]
		i += 2
		for i < len(fields) && fields[i] != "" {
			i++
		}
		if i == len(fields) {
			return "", fmt.Errorf("unexpected git merge-tree output %q", out)
		}
		i++
		if status == "1" && tree == p.tree {
			return p.id, nil
		}
	}
	return "", nil
}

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

// createdPrefix starts the reflog message of every command that creates a
// branch: git branch, git switch -c, git checkout -b, and git worktree add
// -b.
const createdPrefix = "branch: Created from "

// onlyCreated reports whether the reflog of the branch name records only
// its creation (ADR 0090). The files backend keeps the reflog in a file of
// the common Git directory, which is read without a process; the reftable
// backend needs git reflog. A branch without reflog, for example with
// core.logAllRefUpdates=false, is not reported.
func (c *Client) onlyCreated(ctx context.Context, dir, commonDir, name string) (bool, error) {
	if fi, err := os.Stat(filepath.Join(commonDir, "reftable")); err == nil && fi.IsDir() {
		res, err := c.run.read(ctx, dir, "reflog", "show", "-n", "2", "--format=%gs", "refs/heads/"+name, "--")
		if err != nil {
			return false, fmt.Errorf("reading the reflog of %s failed: %w", name, err)
		}
		lines := strings.Split(strings.TrimSuffix(string(res.stdout), "\n"), "\n")
		return len(lines) == 1 && strings.HasPrefix(lines[0], createdPrefix), nil
	}
	f, err := os.Open(filepath.Join(commonDir, "logs", "refs", "heads", filepath.FromSlash(name)))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading the reflog of %s failed: %w", name, err)
	}
	defer f.Close()
	// Each entry is "<old> <new> <identity> <time> <zone>\t<message>\n".
	r := bufio.NewReader(f)
	first, err := r.ReadString('\n')
	if err != nil {
		return false, nil
	}
	if next, _ := r.ReadString('\n'); next != "" {
		return false, nil
	}
	_, message, _ := strings.Cut(strings.TrimSuffix(first, "\n"), "\t")
	return strings.HasPrefix(message, createdPrefix), nil
}

// markMerged calls mark for every branch reachable from rev.
func (c *Client) markMerged(ctx context.Context, dir, rev string, branches []CleanupBranch, mark func(*CleanupBranch)) error {
	res, err := c.run.read(ctx, dir, "for-each-ref", "--merged="+rev, "--format=%(refname)", "refs/heads/")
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
// caller must have verified that. Like git branch -d, it then removes the
// section branch.<name> of the repository configuration, so that a branch
// of the same name created later does not inherit the upstream; a missing
// section is no error. The caller keeps symbolic branches; with --no-deref,
// one created since its check is deleted itself, not the branch it points to.
func (c *Client) DeleteBranchRef(ctx context.Context, loc domain.Location, name, commit string) error {
	if err := checkBranchName(name); err != nil {
		return err
	}
	if !isObjectID(commit) {
		return fmt.Errorf("invalid commit %q", commit)
	}
	_, err := c.run.change(ctx, loc.WorktreeRoot, nil, "update-ref", "--no-deref", "-d", "refs/heads/"+name, commit)
	if err != nil {
		return err
	}
	// LC_ALL=C keeps the message that names a missing section untranslated.
	_, err = c.run.change(ctx, loc.WorktreeRoot, map[string]string{"LC_ALL": "C"},
		"config", "--remove-section", "branch."+name)
	if err == nil || missingSection(err) {
		return nil
	}
	return fmt.Errorf("branch deleted, but its configuration was kept; remove it with git config --remove-section branch.%s: %w", name, err)
}

// missingSection reports whether git config --remove-section failed
// because the section does not exist: status 128 and "no such section".
// Git tells this failure from other fatal errors only in its message, so
// this is the one place that evaluates stderr, an exception that ADR 0093
// records; the caller keeps the message untranslated with LC_ALL=C.
func missingSection(err error) bool {
	var ce *CommandError
	return errors.As(err, &ce) && ce.ExitCode == 128 && strings.Contains(ce.Stderr, "no such section")
}

// DeleteBranch deletes a merged local branch with git branch -d, which
// refuses branches that are not fully merged.
func (c *Client) DeleteBranch(ctx context.Context, loc domain.Location, name string) error {
	if err := checkBranchName(name); err != nil {
		return err
	}
	_, err := c.run.change(ctx, loc.WorktreeRoot, nil, "branch", "-d", "--", name)
	return err
}
