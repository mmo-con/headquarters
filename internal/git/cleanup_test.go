package git_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	tu "github.com/mmo-con/headquarters/internal/testutil"
)

// mergedBranchFixture returns a clone whose branch done is merged into
// origin/main on the server, with its upstream deleted, while local main is
// still behind; wip has a commit of its own and side is checked out in a
// linked worktree.
func mergedBranchFixture(t *testing.T) (clone, worktree string) {
	t.Helper()
	tu.IsolateGit(t)
	dir := tu.Canonical(t, t.TempDir())
	up := filepath.Join(dir, "up.git")
	tu.Git(t, "", "init", "-q", "--bare", up)
	clone = filepath.Join(dir, "clone")
	tu.Git(t, "", "clone", "-q", up, clone)
	tu.Commit(t, clone, "a", "a\n", "init")
	tu.Git(t, clone, "push", "-q", "origin", "main")
	tu.Git(t, clone, "remote", "set-head", "origin", "--auto")
	tu.Git(t, clone, "switch", "-q", "-c", "done")
	tu.Commit(t, clone, "b", "b\n", "done work")
	tu.Git(t, clone, "push", "-q", "-u", "origin", "done")
	tu.Git(t, clone, "switch", "-q", "-c", "wip", "main")
	tu.Commit(t, clone, "c", "c\n", "wip work")
	tu.Git(t, clone, "switch", "-q", "main")
	worktree = filepath.Join(dir, "wt")
	tu.Git(t, clone, "worktree", "add", "-q", "-b", "side", worktree)

	other := filepath.Join(dir, "other")
	tu.Git(t, "", "clone", "-q", up, other)
	tu.Git(t, other, "merge", "-q", "--no-ff", "-m", "merge done", "origin/done")
	tu.Git(t, other, "push", "-q", "origin", "main", ":done")
	tu.Git(t, clone, "fetch", "-q", "--prune")
	return clone, worktree
}

func TestReadBranchCleanup(t *testing.T) {
	clone, worktree := mergedBranchFixture(t)
	c := git.New("git")
	loc := validate(t, c, clone)

	st, err := c.ReadBranchCleanup(context.Background(), loc, "origin", nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.Remote != "origin" || st.Default != "refs/remotes/origin/main" ||
		st.DefaultID != tu.Git(t, clone, "rev-parse", "origin/main") {
		t.Fatalf("default = %q %q %q", st.Remote, st.Default, st.DefaultID)
	}
	got := map[string]git.CleanupBranch{}
	for _, b := range st.Branches {
		got[b.Name] = b
	}
	if len(got) != 4 {
		t.Fatalf("branches = %+v", st.Branches)
	}
	done := got["done"]
	if done.CommitID != tu.Git(t, clone, "rev-parse", "done") || done.Upstream != "origin/done" || !done.Gone ||
		!done.MergedDefault || done.MergedHead || done.Worktree != "" {
		t.Fatalf("done = %+v", done)
	}
	if wip := got["wip"]; wip.MergedDefault || wip.Upstream != "" || wip.Gone {
		t.Fatalf("wip = %+v", wip)
	}
	if side := got["side"]; side.Worktree != worktree || !side.MergedDefault || !side.MergedHead {
		t.Fatalf("side = %+v", side)
	}
	if main := got["main"]; main.Worktree != clone || main.Upstream != "origin/main" {
		t.Fatalf("main = %+v", main)
	}
	// main misses the merge of done and done itself.
	if main := got["main"]; main.Behind != 2 || main.Ahead != 0 {
		t.Fatalf("main ahead %d, behind %d, want 0 and 2", main.Ahead, main.Behind)
	}
	committed, err := strconv.ParseInt(tu.Git(t, clone, "log", "-1", "--format=%ct", "done"), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	if !done.CommitTime.Equal(time.Unix(committed, 0)) || done.Subject != "done work" ||
		got["wip"].Subject != "wip work" {
		t.Fatalf("last commit of done = %v %q, wip = %q", done.CommitTime, done.Subject, got["wip"].Subject)
	}

	tu.Git(t, clone, "merge", "-q", "--ff-only", "origin/main")
	st, err = c.ReadBranchCleanup(context.Background(), loc, "origin", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range st.Branches {
		if b.Name == "done" && !b.MergedHead {
			t.Fatalf("done must be merged into HEAD after the update: %+v", b)
		}
	}
}

// TestReadBranchCleanupReportsOnlyCreatedBranches checks that a branch
// without upstream that was created and never moved is told apart from a
// branch that had commits of its own, after the default branch moved past
// both.
func TestReadBranchCleanupReportsOnlyCreatedBranches(t *testing.T) {
	for _, format := range []string{"files", "reftable"} {
		t.Run(format, func(t *testing.T) { testOnlyCreatedBranches(t, format) })
	}
}

func testOnlyCreatedBranches(t *testing.T, format string) {
	tu.IsolateGit(t)
	dir := tu.Canonical(t, t.TempDir())
	up := filepath.Join(dir, "up.git")
	tu.Git(t, "", "init", "-q", "--bare", up)
	clone := filepath.Join(dir, "clone")
	if format != "files" {
		if out, err := tu.TryGit("", "clone", "-q", "--ref-format="+format, up, clone); err != nil {
			t.Skipf("git cannot create a %s repository: %s", format, out)
		}
	} else {
		tu.Git(t, "", "clone", "-q", up, clone)
	}
	tu.Commit(t, clone, "a", "a\n", "init")
	tu.Git(t, clone, "push", "-q", "origin", "main")
	tu.Git(t, clone, "remote", "set-head", "origin", "--auto")
	tu.Git(t, clone, "branch", "fresh")
	tu.Git(t, clone, "switch", "-q", "-c", "worked")
	tu.Commit(t, clone, "b", "b\n", "work")
	tu.Git(t, clone, "switch", "-q", "main")
	tu.Git(t, clone, "merge", "-q", "--ff-only", "worked")
	tu.Commit(t, clone, "c", "c\n", "more")
	tu.Git(t, clone, "push", "-q", "origin", "main")
	c := git.New("git")

	st, err := c.ReadBranchCleanup(context.Background(), validate(t, c, clone), "origin", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, b := range st.Branches {
		if !b.MergedDefault || b.Upstream != "" && b.Name != "main" {
			t.Fatalf("unexpected branch state %+v", b)
		}
		got[b.Name] = b.OnlyCreated
	}
	if !got["fresh"] || got["worked"] {
		t.Fatalf("only created = %v, want fresh only", got)
	}
}

func TestReadBranchCleanupWithoutDefaultBranch(t *testing.T) {
	clone, _ := mergedBranchFixture(t)
	c := git.New("git")
	loc := validate(t, c, clone)
	tu.Git(t, clone, "remote", "set-head", "origin", "--delete")

	for _, remote := range []string{"origin", ""} {
		st, err := c.ReadBranchCleanup(context.Background(), loc, remote, nil)
		if err != nil {
			t.Fatalf("remote %q: %v", remote, err)
		}
		if st.Default != "" || st.Remote != remote {
			t.Fatalf("remote %q: default = %q", remote, st.Default)
		}
		for _, b := range st.Branches {
			if b.MergedDefault {
				t.Fatalf("remote %q: nothing is merged into an unknown default: %+v", remote, b)
			}
		}
	}
}

func TestReadBranchCleanupReportsRebaseAndBisect(t *testing.T) {
	clone, worktree := mergedBranchFixture(t)
	c := git.New("git")
	loc := validate(t, c, clone)
	read := func() domain.OperationInProgress {
		t.Helper()
		st, err := c.ReadBranchCleanup(context.Background(), loc, "origin", nil)
		if err != nil {
			t.Fatal(err)
		}
		return st.InProgress
	}
	if op := read(); op != domain.NoOperation {
		t.Fatalf("in progress = %v, want none", op)
	}

	// A rebase that stops after its first commit, in a linked worktree.
	tu.Commit(t, worktree, "s", "s\n", "side work")
	if out, err := tu.TryGit(worktree, "rebase", "-x", "false", "HEAD~1"); err == nil {
		t.Fatalf("the rebase must stop: %s", out)
	}
	if op := read(); op != domain.Rebasing {
		t.Fatalf("in progress = %v, want rebasing", op)
	}
	tu.Git(t, worktree, "rebase", "--abort")

	tu.Git(t, clone, "bisect", "start")
	if op := read(); op != domain.Bisecting {
		t.Fatalf("in progress = %v, want bisecting", op)
	}
}

func TestDeleteBranch(t *testing.T) {
	clone, _ := mergedBranchFixture(t)
	c := git.New("git")
	loc := validate(t, c, clone)
	ctx := context.Background()

	if err := c.DeleteBranch(ctx, loc, "done"); err == nil || !strings.Contains(err.Error(), "not fully merged") {
		t.Fatalf("git branch -d must refuse a branch not merged into HEAD: %v", err)
	}
	tu.Git(t, clone, "merge", "-q", "--ff-only", "origin/main")
	if err := c.DeleteBranch(ctx, loc, "done"); err != nil {
		t.Fatal(err)
	}
	if out, _ := tu.TryGit(clone, "rev-parse", "--verify", "-q", "refs/heads/done"); out != "" {
		t.Fatalf("done still exists: %s", out)
	}
	if err := c.DeleteBranch(ctx, loc, "wip"); err == nil {
		t.Fatal("an unmerged branch must not be deleted")
	}
	if err := c.DeleteBranch(ctx, loc, "-D"); err == nil {
		t.Fatal("a name that looks like an option must be rejected")
	}
}

// TestBranchNamesThatLookLikeOptionsAreRefused checks that no command that
// takes the name of a branch starts Git with an empty name or one that Git
// would take for an option.
func TestBranchNamesThatLookLikeOptionsAreRefused(t *testing.T) {
	tu.IsolateGit(t)
	c, processes := countingGit(t)
	dir := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, dir, "a", "a\n", "init")
	loc := validate(t, c, dir)
	id := tu.Git(t, dir, "rev-parse", "HEAD")
	processes()
	ctx := context.Background()
	for _, name := range []string{"", "-D", "--force"} {
		calls := map[string]func() error{
			"DeleteBranch":      func() error { return c.DeleteBranch(ctx, loc, name) },
			"DeleteBranchRef":   func() error { return c.DeleteBranchRef(ctx, loc, name, id) },
			"FastForwardBranch": func() error { return c.FastForwardBranch(ctx, loc, name, id, id) },
			"SwitchBranch":      func() error { return c.SwitchBranch(ctx, loc, name) },
			"ReadBranchTip": func() error {
				_, err := c.ReadBranchTip(ctx, loc, name, "")
				return err
			},
		}
		for call, run := range calls {
			if err := run(); err == nil || !strings.Contains(err.Error(), "invalid branch name") {
				t.Errorf("%s(%q) = %v, want it refused as an invalid branch name", call, name, err)
			}
		}
	}
	if n := processes(); n != 0 {
		t.Errorf("refused names started %d processes, want 0", n)
	}
}

func TestDeleteBranchRefRemovesBranchConfig(t *testing.T) {
	tu.IsolateGit(t)
	dir := tu.Canonical(t, t.TempDir())
	tu.Git(t, "", "init", "-q", "-b", "main", dir)
	tu.Commit(t, dir, "a", "a\n", "init")
	c := git.New("git")
	loc := validate(t, c, dir)
	tu.Git(t, dir, "branch", "feat")
	tu.Git(t, dir, "config", "branch.feat.remote", "origin")
	tu.Git(t, dir, "config", "branch.feat.merge", "refs/heads/feat")
	commit := tu.Git(t, dir, "rev-parse", "feat")
	if err := c.DeleteBranchRef(context.Background(), loc, "feat", commit); err != nil {
		t.Fatal(err)
	}
	if out, err := tu.TryGit(dir, "config", "--get-regexp", `^branch\.feat\.`); err == nil {
		t.Fatalf("branch config remains: %s", out)
	}
}

// TestDeleteBranchRefWithoutBranchConfig checks that a branch without a
// section in the configuration is deleted without error. Git reports the
// missing section only in its message, which is read here, the one
// exception of ADR 0093; a translated message must not hide it, where the
// machine has the locale.
func TestDeleteBranchRefWithoutBranchConfig(t *testing.T) {
	tu.IsolateGit(t)
	t.Setenv("LC_ALL", "de_DE.UTF-8")
	t.Setenv("LANGUAGE", "de")
	dir := tu.Canonical(t, t.TempDir())
	tu.Git(t, "", "init", "-q", "-b", "main", dir)
	tu.Commit(t, dir, "a", "a\n", "init")
	c := git.New("git")
	loc := validate(t, c, dir)
	tu.Git(t, dir, "branch", "feat")
	commit := tu.Git(t, dir, "rev-parse", "feat")
	if err := c.DeleteBranchRef(context.Background(), loc, "feat", commit); err != nil {
		t.Fatalf("a branch without configuration must be deleted without error: %v", err)
	}
}

func TestDeleteBranchRefFailsIfBranchConfigStays(t *testing.T) {
	tu.IsolateGit(t)
	dir := tu.Canonical(t, t.TempDir())
	tu.Git(t, "", "init", "-q", "-b", "main", dir)
	tu.Commit(t, dir, "a", "a\n", "init")
	c := git.New("git")
	loc := validate(t, c, dir)
	tu.Git(t, dir, "branch", "feat")
	tu.Git(t, dir, "config", "branch.feat.remote", "origin")
	commit := tu.Git(t, dir, "rev-parse", "feat")
	// Another process holds the lock of the configuration.
	tu.WriteFile(t, filepath.Join(dir, ".git", "config.lock"), "")
	err := c.DeleteBranchRef(context.Background(), loc, "feat", commit)
	if err == nil || !strings.Contains(err.Error(), "git config --remove-section branch.feat") {
		t.Fatalf("error = %v, want a failure naming the remedy", err)
	}
	if _, err := tu.TryGit(dir, "rev-parse", "--verify", "-q", "refs/heads/feat"); err == nil {
		t.Fatal("the ref must be deleted before the configuration")
	}
}

// serverMergedFixture returns a clone with branches whose upstreams were
// deleted after the server merged them in different ways:
//
//   - rebased: rebased onto main and fast-forwarded, so its commits have new IDs;
//   - squashed: squash-merged;
//   - reworked: squash-merged, then the same line was changed again on main;
//   - spaced: applied on main with different whitespace;
//   - dropped: deleted on the server without a merge;
//   - adjacent: rebase-merged, then a line was added next to its line on
//     main, as by the next changelog entry;
//   - reverted: rebase-merged, then reverted on main.
func serverMergedFixture(t *testing.T) string {
	t.Helper()
	tu.IsolateGit(t)
	dir := tu.Canonical(t, t.TempDir())
	up := filepath.Join(dir, "up.git")
	tu.Git(t, "", "init", "-q", "--bare", up)
	clone := filepath.Join(dir, "clone")
	tu.Git(t, "", "clone", "-q", up, clone)
	tu.Commit(t, clone, "base", "base\n", "init")
	tu.Git(t, clone, "push", "-q", "origin", "main")
	tu.Git(t, clone, "remote", "set-head", "origin", "--auto")
	branch := func(name string, files ...string) {
		tu.Git(t, clone, "switch", "-q", "-c", name, "main")
		for _, f := range files {
			tu.Commit(t, clone, f, name+" "+f+"\n", name+" "+f)
		}
		tu.Git(t, clone, "push", "-q", "-u", "origin", name)
	}
	branch("rebased", "r1", "r2")
	branch("squashed", "s1", "s2")
	branch("reworked", "w1")
	tu.Git(t, clone, "switch", "-q", "-c", "spaced", "main")
	tu.Commit(t, clone, "code", "x = 1\n", "spaced")
	tu.Git(t, clone, "push", "-q", "-u", "origin", "spaced")
	branch("dropped", "d1")
	tu.Git(t, clone, "switch", "-q", "-c", "adjacent", "main")
	tu.Commit(t, clone, "base", "base\nadjacent\n", "adjacent")
	tu.Git(t, clone, "push", "-q", "-u", "origin", "adjacent")
	branch("reverted", "v1")
	tu.Git(t, clone, "switch", "-q", "main")

	srv := filepath.Join(dir, "server")
	tu.Git(t, "", "clone", "-q", up, srv)
	tu.Commit(t, srv, "other", "other\n", "unrelated work on main")
	tu.Git(t, srv, "switch", "-q", "-c", "tmp", "origin/rebased")
	tu.Git(t, srv, "rebase", "-q", "main")
	tu.Git(t, srv, "switch", "-q", "main")
	tu.Git(t, srv, "merge", "-q", "--ff-only", "tmp")
	for _, b := range []string{"squashed", "reworked"} {
		tu.Git(t, srv, "merge", "-q", "--squash", "origin/"+b)
		tu.Git(t, srv, "commit", "-q", "-m", "squash "+b)
	}
	tu.Commit(t, srv, "w1", "reworked again\n", "rework w1")
	tu.Commit(t, srv, "code", "x  =  1\n", "spaced differently")
	for _, b := range []string{"adjacent", "reverted"} {
		tu.Git(t, srv, "cherry-pick", "origin/"+b)
	}
	tu.Commit(t, srv, "base", "base\nadjacent\nnext\n", "next entry")
	tu.Git(t, srv, "revert", "--no-edit", "HEAD^")
	tu.Git(t, srv, "push", "-q", "origin", "main", ":rebased", ":squashed", ":reworked", ":spaced", ":dropped",
		":adjacent", ":reverted")
	tu.Git(t, clone, "fetch", "-q", "--prune")
	return clone
}

// openMergeTree opens a client with merge-tree --write-tree or skips the test.
func openMergeTree(t *testing.T) *git.Client {
	t.Helper()
	c, v, err := git.Open(context.Background(), "git")
	if err != nil {
		t.Fatal(err)
	}
	if !v.AtLeast(git.Version{Major: 2, Minor: 38}) {
		t.Skipf("git %s has no merge-tree --write-tree", v.Raw)
	}
	return c
}

// containmentModes runs f with merge-tree --stdin (Git 2.40) and with one
// merge-tree process per commit (Git 2.38 and 2.39).
func containmentModes(t *testing.T, f func(t *testing.T, c *git.Client)) {
	t.Run("stdin", func(t *testing.T) {
		c := openMergeTree(t)
		if !git.MergeTreeStdin(c) {
			t.Skip("git has no merge-tree --stdin")
		}
		f(t, c)
	})
	t.Run("per commit", func(t *testing.T) {
		c := openMergeTree(t)
		git.DisableMergeTreeStdin(c)
		f(t, c)
	})
}

// onMain returns the commit of origin/main with the given subject.
func onMain(t *testing.T, clone, subject string) string {
	t.Helper()
	for _, line := range strings.Split(tu.Git(t, clone, "log", "--format=%H %s", "origin/main"), "\n") {
		if id, s, _ := strings.Cut(line, " "); s == subject {
			return id
		}
	}
	t.Fatalf("no commit %q on origin/main", subject)
	return ""
}

func TestReadBranchCleanupDetectsSquashAndRebaseMerges(t *testing.T) {
	containmentModes(t, func(t *testing.T, c *git.Client) {
		clone := serverMergedFixture(t)
		st, err := c.ReadBranchCleanup(context.Background(), validate(t, c, clone), "origin", nil)
		if err != nil {
			t.Fatal(err)
		}
		if !st.ContainmentChecked {
			t.Fatal("containment must be checked with Git 2.38 or newer")
		}
		want := map[string]string{
			"rebased":  onMain(t, clone, "rebased r2"),
			"squashed": onMain(t, clone, "squash squashed"),
			"reworked": onMain(t, clone, "squash reworked"),
			"adjacent": onMain(t, clone, "adjacent"),
			"reverted": onMain(t, clone, "reverted v1"),
		}
		for _, b := range st.Branches {
			if b.MergedDefault && b.Name != "main" {
				t.Fatalf("%s must not be merged by ancestry: %+v", b.Name, b)
			}
			if b.ContainedIn != want[b.Name] {
				t.Errorf("%s: contained in %q, want %q", b.Name, b.ContainedIn, want[b.Name])
			}
			if b.SearchLimited {
				t.Errorf("%s: the search must not reach the limit", b.Name)
			}
		}
	})
}

// TestReadBranchCleanupInAPathWithAColon checks the containment check of a
// store whose path contains the separator of
// GIT_ALTERNATE_OBJECT_DIRECTORIES.
func TestReadBranchCleanupInAPathWithAColon(t *testing.T) {
	containmentModes(t, func(t *testing.T, c *git.Client) {
		clone := serverMergedFixture(t)
		moved := filepath.Join(filepath.Dir(clone), "a:b", "clone")
		if err := os.MkdirAll(filepath.Dir(moved), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(clone, moved); err != nil {
			t.Fatal(err)
		}
		st, err := c.ReadBranchCleanup(context.Background(), validate(t, c, moved), "origin", nil)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(st.Branches, func(b git.CleanupBranch) bool { return b.Name == "squashed" })
		if i < 0 || st.Branches[i].ContainedIn != onMain(t, moved, "squash squashed") {
			t.Fatalf("squashed was not found merged: %+v", st.Branches)
		}
	})
}

// TestReadBranchCleanupFetchesNothingInAPartialClone checks that the
// containment check of a partial clone does not fetch the blobs it lacks
// from the promisor remote: with Git 2.44 the branch is reported as
// unchecked, with older Git the check does not run.
func TestReadBranchCleanupFetchesNothingInAPartialClone(t *testing.T) {
	t.Run("Git 2.44", func(t *testing.T) {
		c, v := openMergeTree(t), gitVersion(t)
		if !v.AtLeast(git.Version{Major: 2, Minor: 44}) {
			t.Skipf("git %s ignores GIT_NO_LAZY_FETCH", v.Raw)
		}
		testPartialClone(t, c, true)
	})
	t.Run("older Git", func(t *testing.T) {
		c := openMergeTree(t)
		git.DisableNoLazyFetch(c)
		testPartialClone(t, c, false)
	})
}

func gitVersion(t *testing.T) git.Version {
	t.Helper()
	v, err := git.New("git").Version(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func testPartialClone(t *testing.T, c *git.Client, noLazyFetch bool) {
	clone, marker := partialCloneFixture(t)
	st, err := c.ReadBranchCleanup(context.Background(), validate(t, c, clone), "origin", nil)
	assertNotRun(t, marker, "the containment check")
	if err != nil {
		t.Fatal(err)
	}
	if st.PartialClone != domain.KnownValue(true) {
		t.Fatal("the partial clone must be reported")
	}
	i := slices.IndexFunc(st.Branches, func(b git.CleanupBranch) bool { return b.Name == "feat" })
	if i < 0 || !st.Branches[i].Gone {
		t.Fatalf("feat must have a gone upstream: %+v", st.Branches)
	}
	if noLazyFetch {
		if !st.ContainmentChecked || !st.Branches[i].MissingObjects {
			t.Fatalf("feat must be unchecked for missing objects: %+v", st.Branches[i])
		}
	} else if st.ContainmentChecked {
		t.Fatal("without GIT_NO_LAZY_FETCH, the check must not run in a partial clone")
	}
}

// partialCloneFixture returns a blobless clone whose branch feat has a gone
// upstream and was squash-merged into origin/main; the merges of its
// containment check need blobs that the clone lacks. A fetch from the
// promisor remote would create marker.
func partialCloneFixture(t *testing.T) (clone, marker string) {
	t.Helper()
	tu.IsolateGit(t)
	dir := tu.Canonical(t, t.TempDir())
	up := filepath.Join(dir, "up.git")
	tu.Git(t, "", "init", "-q", "--bare", up)
	tu.Git(t, up, "config", "uploadpack.allowFilter", "true")
	work := filepath.Join(dir, "work")
	tu.Git(t, "", "clone", "-q", up, work)
	tu.Commit(t, work, "g", "1\n2\n3\n4\n5\n6\n7\n8\n", "init")
	tu.Git(t, work, "push", "-q", "origin", "main")
	tu.Git(t, work, "switch", "-q", "-c", "feat")
	tu.Commit(t, work, "g", "1\ntwo\n3\n4\n5\n6\n7\n8\n", "feat")
	tu.Git(t, work, "push", "-q", "origin", "feat")
	tu.Git(t, work, "switch", "-q", "main")
	// Merging feat into the first commit after the merge base needs the
	// blobs of g at the base and at feat, which the partial clone lacks.
	tu.Commit(t, work, "g", "1\n2\n3\n4\n5\n6\nseven\n8\n", "m1")
	tu.Commit(t, work, "g", "1\ntwo\n3\n4\n5\n6\nseven\n8\n", "squash feat")
	tu.Commit(t, work, "g", "one\ntwo\n3\n4\n5\n6\nseven\n8\n", "m3")
	tu.Git(t, work, "push", "-q", "origin", "main")

	clone = filepath.Join(dir, "clone")
	tu.Git(t, "", "clone", "-q", "--filter=blob:none", "file://"+up, clone)
	tu.Git(t, clone, "remote", "set-head", "origin", "--auto")
	tu.Git(t, clone, "branch", "-q", "--track", "feat", "origin/feat")
	tu.Git(t, work, "push", "-q", "origin", ":feat")
	tu.Git(t, clone, "fetch", "-q", "--prune")
	// A lazy fetch would write to the temporary object directory, which is
	// removed; a transport that leaves a marker shows it.
	ssh, marker := markerProgram(t)
	tu.Git(t, clone, "remote", "set-url", "origin", "ssh://example.invalid/up.git")
	tu.Git(t, clone, "config", "core.sshCommand", ssh)
	return clone, marker
}

// TestReadBranchCleanupReadsAPartialClone checks that the read reports a
// partial clone without fetching if the cleanup could finish the
// checked-out branch done, which keeps it then (ADR 0094).
func TestReadBranchCleanupReadsAPartialClone(t *testing.T) {
	clone, marker := finishFixture(t, true)
	c := git.New("git")
	st, err := c.ReadBranchCleanup(context.Background(), validate(t, c, clone), "origin", nil)
	assertNotRun(t, marker, "the read")
	if err != nil {
		t.Fatal(err)
	}
	if st.PartialClone != domain.KnownValue(true) {
		t.Fatal("the partial clone must be reported")
	}
}

// TestReadBranchCleanupCostOfAFinishableBranch checks that a branch that the
// cleanup could finish costs one process, which reads whether the store is
// a partial clone, outside a partial clone.
func TestReadBranchCleanupCostOfAFinishableBranch(t *testing.T) {
	clone, _ := finishFixture(t, false)
	c, processes := countingGit(t)
	loc := validate(t, c, clone)
	count := func() int {
		processes()
		st, err := c.ReadBranchCleanup(context.Background(), loc, "origin", nil)
		if err != nil {
			t.Fatal(err)
		}
		if st.PartialClone.Value {
			t.Fatal("a partial clone reported outside a partial clone")
		}
		return processes()
	}
	finishable := count()
	tu.Git(t, clone, "switch", "-q", "main")
	if n := count(); finishable != n+1 {
		t.Fatalf("reading with done checked out started %d processes, with main %d; want one more", finishable, n)
	}
}

// TestReadBranchCleanupKnowsAPartialCloneOnlyIfItReadIt checks that the
// read tells "no partial clone" from "not read": it reads the state for a
// branch that the cleanup could finish, and leaves it unknown otherwise, so
// that no switch is planned from a state that was never read.
func TestReadBranchCleanupKnowsAPartialCloneOnlyIfItReadIt(t *testing.T) {
	clone, _ := finishFixture(t, false)
	c := git.New("git")
	loc := validate(t, c, clone)
	read := func() domain.Known[bool] {
		st, err := c.ReadBranchCleanup(context.Background(), loc, "origin", nil)
		if err != nil {
			t.Fatal(err)
		}
		return st.PartialClone
	}
	if got := read(); got != domain.KnownValue(false) {
		t.Errorf("with done checked out, the partial clone is %+v, want it known as false", got)
	}
	tu.Git(t, clone, "switch", "-q", "main")
	if got := read(); got.Valid {
		t.Errorf("with main checked out, the partial clone is %+v, want it unknown", got)
	}
}

// TestSwitchBranchFetchesNothingInAPartialClone checks the backstop of the
// switch: one that needs objects the partial clone lacks fails instead of
// fetching them.
func TestSwitchBranchFetchesNothingInAPartialClone(t *testing.T) {
	c, v, err := git.Open(context.Background(), "git")
	if err != nil {
		t.Fatal(err)
	}
	if !v.AtLeast(git.Version{Major: 2, Minor: 44}) {
		t.Skipf("git %s ignores GIT_NO_LAZY_FETCH", v.Raw)
	}
	clone, marker := finishFixture(t, true)
	tu.Git(t, clone, "update-ref", "refs/heads/main", "refs/remotes/origin/main")
	if err := c.SwitchBranch(context.Background(), validate(t, c, clone), "main"); err == nil {
		t.Fatal("a switch that needs missing objects must fail")
	}
	assertNotRun(t, marker, "the switch")
	if head := tu.Git(t, clone, "symbolic-ref", "HEAD"); head != "refs/heads/done" {
		t.Fatalf("HEAD = %s", head)
	}
}

// finishFixture returns a clone, blobless if partial, that has done checked
// out after done was merged into origin/main with a merge commit and its
// upstream deleted; local main is behind and not checked out. origin/main
// also changes files after the merge, so that switching to it needs their
// new blobs. In a partial clone, a fetch from the promisor remote would
// create marker.
func finishFixture(t *testing.T, partial bool) (clone, marker string) {
	t.Helper()
	tu.IsolateGit(t)
	dir := tu.Canonical(t, t.TempDir())
	up := filepath.Join(dir, "up.git")
	tu.Git(t, "", "init", "-q", "--bare", up)
	tu.Git(t, up, "config", "uploadpack.allowFilter", "true")
	work := filepath.Join(dir, "work")
	tu.Git(t, "", "clone", "-q", up, work)
	tu.Commit(t, work, "a", "a\n", "init")
	tu.Commit(t, work, "gone", "gone\n", "add gone")
	tu.Git(t, work, "push", "-q", "origin", "main")
	tu.Git(t, work, "switch", "-q", "-c", "done")
	tu.Commit(t, work, "f", "f\n", "done")
	tu.Git(t, work, "push", "-q", "origin", "done")

	clone = filepath.Join(dir, "clone")
	args := []string{"clone", "-q"}
	if partial {
		args = append(args, "--filter=blob:none")
	}
	tu.Git(t, "", append(args, "file://"+up, clone)...)
	tu.Git(t, clone, "switch", "-q", "done")

	tu.Git(t, work, "switch", "-q", "main")
	tu.Git(t, work, "merge", "-q", "--no-ff", "-m", "merge done", "done")
	tu.Git(t, work, "rm", "-q", "gone")
	tu.Git(t, work, "commit", "-q", "-m", "remove gone")
	tu.Commit(t, work, "a", "a2\n", "change a")
	tu.Commit(t, work, "new", "new\n", "add new")
	tu.Git(t, work, "push", "-q", "origin", "main", ":done")
	tu.Git(t, clone, "fetch", "-q", "--prune")
	ssh, marker := markerProgram(t)
	tu.Git(t, clone, "remote", "set-url", "origin", "ssh://example.invalid/up.git")
	tu.Git(t, clone, "config", "core.sshCommand", ssh)
	return clone, marker
}

func TestReadBranchCleanupStopsAtTheLimit(t *testing.T) {
	containmentModes(t, func(t *testing.T, c *git.Client) {
		clone := serverMergedFixture(t)
		// The limit ends right before "rebased r2", the merge point of
		// rebased, wherever the fixture puts it.
		r2 := onMain(t, clone, "rebased r2")
		history := strings.Split(tu.Git(t, clone, "rev-list", "--first-parent", "--reverse", "main..origin/main"), "\n")
		limit := slices.Index(history, r2)
		if limit < 1 {
			t.Fatalf("rebased r2 is not in the history since main: %v", history)
		}
		git.SetContainmentLimit(c, limit)
		st, err := c.ReadBranchCleanup(context.Background(), validate(t, c, clone), "origin", nil)
		if err != nil {
			t.Fatal(err)
		}
		if st.SearchLimit != limit {
			t.Errorf("search limit = %d, want %d", st.SearchLimit, limit)
		}
		for _, b := range st.Branches {
			if b.Name != "rebased" && b.Name != "dropped" {
				continue
			}
			if b.ContainedIn != "" || !b.SearchLimited {
				t.Errorf("%s: contained in %q, limited %v; want not found within the limit", b.Name, b.ContainedIn, b.SearchLimited)
			}
		}
	})
}

func TestReadBranchCleanupReportsTheDefaultSearchLimit(t *testing.T) {
	c := openMergeTree(t)
	clone, _ := mergedBranchFixture(t)
	st, err := c.ReadBranchCleanup(context.Background(), validate(t, c, clone), "origin", nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.SearchLimit != 200 {
		t.Fatalf("search limit = %d, want 200", st.SearchLimit)
	}
}

// TestReadBranchCleanupWritesNoObjects checks that the merges of the
// containment check leave neither objects in the repository nor temporary
// directories behind.
func TestReadBranchCleanupWritesNoObjects(t *testing.T) {
	containmentModes(t, func(t *testing.T, c *git.Client) {
		clone := serverMergedFixture(t)
		tmp := t.TempDir()
		t.Setenv("TMPDIR", tmp)
		objects := func() string { return tu.Git(t, clone, "count-objects", "-v") }
		before := objects()
		st, err := c.ReadBranchCleanup(context.Background(), validate(t, c, clone), "origin", nil)
		if err != nil {
			t.Fatal(err)
		}
		if i := slices.IndexFunc(st.Branches, func(b git.CleanupBranch) bool { return b.Name == "reworked" }); i < 0 || st.Branches[i].ContainedIn == "" {
			t.Fatal("reworked must be found contained with the objects of the repository")
		}
		if after := objects(); after != before {
			t.Errorf("objects before:\n%s\nafter:\n%s", before, after)
		}
		if left, _ := os.ReadDir(tmp); len(left) != 0 {
			t.Errorf("temporary files left: %v", left)
		}
	})
}

func TestReadBranchCleanupRechecksOneBranchAtItsCommit(t *testing.T) {
	containmentModes(t, func(t *testing.T, c *git.Client) {
		clone := serverMergedFixture(t)
		loc := validate(t, c, clone)
		squash := onMain(t, clone, "squash reworked")
		for _, tc := range []struct {
			name, at, want string
		}{
			{"commit of the preview", squash, squash},
			{"tip of the default branch, where merging changes something", tu.Git(t, clone, "rev-parse", "origin/main"), ""},
			{"commit outside the default branch", tu.Git(t, clone, "rev-parse", "reworked"), ""},
		} {
			st, err := c.ReadBranchCleanup(context.Background(), loc, "origin",
				&git.Recheck{Branch: "reworked", CommitID: tu.Git(t, clone, "rev-parse", "reworked"), ContainedIn: tc.at})
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range st.Branches {
				want := ""
				if b.Name == "reworked" {
					want = tc.want
				}
				if b.ContainedIn != want {
					t.Errorf("%s: %s: contained in %q, want %q", tc.name, b.Name, b.ContainedIn, want)
				}
			}
		}
	})
}

func TestReadBranchCleanupRecheckSkipsAMovedBranch(t *testing.T) {
	containmentModes(t, func(t *testing.T, c *git.Client) {
		clone := serverMergedFixture(t)
		recheck := &git.Recheck{Branch: "reworked", CommitID: tu.Git(t, clone, "rev-parse", "main"),
			ContainedIn: onMain(t, clone, "squash reworked")}
		st, err := c.ReadBranchCleanup(context.Background(), validate(t, c, clone), "origin", recheck)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range st.Branches {
			if b.ContainedIn != "" {
				t.Errorf("%s: contained in %q; a branch that moved since the preview is not checked", b.Name, b.ContainedIn)
			}
		}
	})
}

func TestReadBranchCleanupWithoutMergeTree(t *testing.T) {
	clone := serverMergedFixture(t)
	c := git.New("git") // assumes the minimum version, Git 2.34
	st, err := c.ReadBranchCleanup(context.Background(), validate(t, c, clone), "origin", nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.ContainmentChecked {
		t.Fatal("containment needs Git 2.38")
	}
	for _, b := range st.Branches {
		if b.ContainedIn != "" {
			t.Fatalf("%s must not be contained without a check", b.Name)
		}
	}
}

// mergeTreeCounting opens a client with the features of the installed Git
// whose executable counts the merge-tree processes it starts, and returns a
// function that returns and resets the count. It needs merge-tree --stdin
// (Git 2.40), with which the check of one branch is one process.
func mergeTreeCounting(t *testing.T) (*git.Client, func() int) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	exe := filepath.Join(dir, "git")
	script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in *\" merge-tree \"*) echo x >> '%s' ;; esac\nexec '%s' \"$@\"\n", log, real)
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c, v, err := git.Open(context.Background(), exe)
	if err != nil {
		t.Fatal(err)
	}
	if !git.MergeTreeStdin(c) {
		t.Skipf("git %s has no merge-tree --stdin", v.Raw)
	}
	return c, func() int {
		data, _ := os.ReadFile(log)
		os.Remove(log)
		return strings.Count(string(data), "\n")
	}
}

func readCleanup(t *testing.T, c *git.Client, loc domain.Location, recheck *git.Recheck) git.BranchCleanup {
	t.Helper()
	st, err := c.ReadBranchCleanup(context.Background(), loc, "origin", recheck)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// containment returns the containment result of every branch of st.
func containment(st git.BranchCleanup) map[string]string {
	out := map[string]string{}
	for _, b := range st.Branches {
		out[b.Name] = fmt.Sprintf("%q limited=%v missing=%v", b.ContainedIn, b.SearchLimited, b.MissingObjects)
	}
	return out
}

func TestReadBranchCleanupReusesContainmentResults(t *testing.T) {
	clone := serverMergedFixture(t)
	c, merges := mergeTreeCounting(t)
	loc := validate(t, c, clone)
	first := readCleanup(t, c, loc, nil)
	if merges() == 0 {
		t.Fatal("the first preview must check the containment")
	}
	second := readCleanup(t, c, loc, nil)
	if n := merges(); n != 0 {
		t.Errorf("the second preview started %d merge-tree processes, want 0", n)
	}
	if !reflect.DeepEqual(second, first) {
		t.Errorf("second preview:\n%+v\nfirst:\n%+v", second, first)
	}
}

func TestReadBranchCleanupChecksAMovedBranchAgain(t *testing.T) {
	clone := serverMergedFixture(t)
	c, merges := mergeTreeCounting(t)
	loc := validate(t, c, clone)
	before := containment(readCleanup(t, c, loc, nil))
	merges()
	tu.Git(t, clone, "switch", "-q", "reworked")
	tu.Commit(t, clone, "w2", "more rework\n", "more rework")
	tu.Git(t, clone, "switch", "-q", "main")

	after := containment(readCleanup(t, c, loc, nil))
	if n := merges(); n != 1 {
		t.Errorf("the preview started %d merge-tree processes, want 1 for the moved branch", n)
	}
	if want := fmt.Sprintf("%q limited=false missing=false", ""); after["reworked"] != want {
		t.Errorf("reworked: %s, want %s", after["reworked"], want)
	}
	delete(before, "reworked")
	delete(after, "reworked")
	if !reflect.DeepEqual(after, before) {
		t.Errorf("unchanged branches: %v, want %v", after, before)
	}
}

func TestReadBranchCleanupChecksAgainWhenTheDefaultBranchMoved(t *testing.T) {
	clone := serverMergedFixture(t)
	c := openMergeTree(t)
	loc := validate(t, c, clone)
	if got := containment(readCleanup(t, c, loc, nil))["dropped"]; !strings.HasPrefix(got, `""`) {
		t.Fatalf("dropped must not be contained before its squash merge: %s", got)
	}
	tree := tu.Git(t, clone, "merge-tree", "--write-tree", "origin/main", "dropped")
	squash := tu.Git(t, clone, "commit-tree", tree, "-p", "origin/main", "-m", "squash dropped")
	tu.Git(t, clone, "update-ref", "refs/remotes/origin/main", squash)

	st := readCleanup(t, c, loc, nil)
	i := slices.IndexFunc(st.Branches, func(b git.CleanupBranch) bool { return b.Name == "dropped" })
	if i < 0 || st.Branches[i].ContainedIn != squash {
		t.Fatalf("dropped must be contained in its squash merge %s: %+v", squash, st.Branches)
	}
}

func TestReadBranchCleanupRecheckMergesDespiteAnEarlierPreview(t *testing.T) {
	clone := serverMergedFixture(t)
	c, merges := mergeTreeCounting(t)
	loc := validate(t, c, clone)
	readCleanup(t, c, loc, nil)
	merges()
	squash := onMain(t, clone, "squash reworked")
	st := readCleanup(t, c, loc, &git.Recheck{Branch: "reworked",
		CommitID: tu.Git(t, clone, "rev-parse", "reworked"), ContainedIn: squash})
	if n := merges(); n != 1 {
		t.Errorf("the recheck started %d merge-tree processes, want 1", n)
	}
	if got := containment(st)["reworked"]; !strings.HasPrefix(got, strconv.Quote(squash)) {
		t.Errorf("reworked: %s, want contained in %s", got, squash)
	}
}

func TestReadBranchCleanupChecksAFailedCheckAgain(t *testing.T) {
	clone, marker := partialCloneFixture(t)
	c, merges := mergeTreeCounting(t)
	if !gitVersion(t).AtLeast(git.Version{Major: 2, Minor: 44}) {
		t.Skip("older Git does not check containment in a partial clone")
	}
	loc := validate(t, c, clone)
	for _, read := range []string{"first", "second"} {
		st := readCleanup(t, c, loc, nil)
		assertNotRun(t, marker, "the containment check")
		if n := merges(); n != 1 {
			t.Errorf("the %s preview started %d merge-tree processes, want 1", read, n)
		}
		if got := containment(st)["feat"]; !strings.HasSuffix(got, "missing=true") {
			t.Errorf("the %s preview: feat: %s, want missing objects", read, got)
		}
	}
}

func TestReadBranchCleanupConcurrently(t *testing.T) {
	clone := serverMergedFixture(t)
	c := openMergeTree(t)
	loc := validate(t, c, clone)
	const reads = 4
	results := make([]git.BranchCleanup, reads)
	errs := make([]error, reads)
	var wg sync.WaitGroup
	for i := range reads {
		wg.Go(func() { results[i], errs[i] = c.ReadBranchCleanup(context.Background(), loc, "origin", nil) })
	}
	wg.Wait()
	for i := range reads {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if !reflect.DeepEqual(results[i], results[0]) {
			t.Errorf("read %d:\n%+v\nread 0:\n%+v", i, results[i], results[0])
		}
	}
	if again := readCleanup(t, c, loc, nil); !reflect.DeepEqual(again, results[0]) {
		t.Errorf("read after the concurrent reads:\n%+v\nwant:\n%+v", again, results[0])
	}
}

// TestReadBranchCleanupReportsAliases checks that a symbolic branch is read
// with the ref it points to, since its worktree is empty even if that branch
// is checked out.
func TestReadBranchCleanupReportsAliases(t *testing.T) {
	clone, _ := mergedBranchFixture(t)
	tu.Git(t, clone, "symbolic-ref", "refs/heads/alias", "refs/heads/main")
	c := git.New("git")
	st, err := c.ReadBranchCleanup(context.Background(), validate(t, c, clone), "origin", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, b := range st.Branches {
		got[b.Name] = b.AliasOf
	}
	if alias, ok := got["alias"]; !ok || alias != "refs/heads/main" || got["main"] != "" {
		t.Errorf("aliases = %q, want alias to point to refs/heads/main", got)
	}
}

// TestDeleteBranchRefKeepsTheTargetOfAnAlias checks the backstop of the
// deletion: a branch that became an alias after it was checked is deleted
// without the branch it points to.
func TestDeleteBranchRefKeepsTheTargetOfAnAlias(t *testing.T) {
	clone := serverMergedFixture(t)
	tu.Git(t, clone, "symbolic-ref", "refs/heads/alias", "refs/heads/squashed")
	c := git.New("git")
	tip := tu.Git(t, clone, "rev-parse", "squashed")
	if err := c.DeleteBranchRef(context.Background(), validate(t, c, clone), "alias", tip); err != nil {
		t.Fatal(err)
	}
	if got := tu.Git(t, clone, "for-each-ref", "--format=%(refname:short)", "refs/heads/alias", "refs/heads/squashed"); got != "squashed" {
		t.Errorf("branches = %q, want only squashed", got)
	}
}

func TestDeleteBranchRefChecksTheCommit(t *testing.T) {
	clone := serverMergedFixture(t)
	c := git.New("git")
	loc := validate(t, c, clone)
	ctx := context.Background()
	tip := tu.Git(t, clone, "rev-parse", "squashed")
	if err := c.DeleteBranchRef(ctx, loc, "squashed", tu.Git(t, clone, "rev-parse", "main")); err == nil {
		t.Fatal("a branch that moved must not be deleted")
	}
	tu.Git(t, clone, "rev-parse", "--verify", "-q", "refs/heads/squashed")
	if err := c.DeleteBranchRef(ctx, loc, "squashed", tip); err != nil {
		t.Fatal(err)
	}
	if out, _ := tu.TryGit(clone, "rev-parse", "--verify", "-q", "refs/heads/squashed"); out != "" {
		t.Fatal("squashed must be deleted")
	}
	if err := c.DeleteBranchRef(ctx, loc, "-d", tip); err == nil {
		t.Fatal("a name that looks like an option must be rejected")
	}
	if err := c.DeleteBranchRef(ctx, loc, "rebased", "HEAD"); err == nil {
		t.Fatal("only a full commit ID is accepted")
	}
}
