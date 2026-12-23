package git_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	tu "github.com/mmo-con/headquarters/internal/testutil"
)

func validate(t *testing.T, c *git.Client, path string) domain.Location {
	t.Helper()
	v := c.Validate(context.Background(), path)
	if v.Availability != domain.Available {
		t.Fatalf("validate %s: %v %v", path, v.Availability, v.Err)
	}
	return v.Location
}

func inspect(t *testing.T, c *git.Client, loc domain.Location) domain.Inspection {
	t.Helper()
	in, err := c.Inspect(context.Background(), loc, git.InspectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func TestOpen(t *testing.T) {
	tu.IsolateGit(t)
	if c, _, err := git.Open(context.Background(), "git"); err != nil || c == nil {
		t.Fatalf("Open: client=%v err=%v", c, err)
	}
	if c, _, err := git.Open(context.Background(), filepath.Join(t.TempDir(), "missing")); err == nil || c != nil {
		t.Fatalf("Open of a missing executable: client=%v err=%v", c, err)
	}
}

func TestInspectWorktreeStates(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, "a.txt", "a\n", "add a")
	tu.Commit(t, repo, "b.txt", "b\n", "add b")
	tu.Commit(t, repo, "c.txt", "c\n", "add c")
	loc := validate(t, c, repo)

	in := inspect(t, c, loc)
	if !in.Worktree.Valid || !in.Worktree.Value.Clean() {
		t.Fatalf("expected clean worktree: %+v", in.Worktree)
	}
	if in.LastCommit.Value == nil || in.LastCommit.Value.Subject != "add c" || in.LastCommit.Value.Author != "Test" {
		t.Fatalf("last commit = %+v", in.LastCommit.Value)
	}
	if !in.Remotes.Valid || len(in.Remotes.Value) != 0 {
		t.Fatalf("remotes = %+v", in.Remotes)
	}
	if in.FetchHead.Value != nil || !in.FetchHead.Valid {
		t.Fatalf("fetch head = %+v", in.FetchHead)
	}

	tu.WriteFile(t, filepath.Join(repo, "a.txt"), "changed\n")
	tu.WriteFile(t, filepath.Join(repo, "staged.txt"), "s\n")
	tu.Git(t, repo, "add", "staged.txt")
	os.Remove(filepath.Join(repo, "b.txt"))
	tu.Git(t, repo, "mv", "c.txt", "renamed.txt")
	tu.WriteFile(t, filepath.Join(repo, "untracked.txt"), "u\n")

	w := inspect(t, c, loc).Worktree.Value
	if w.Staged != 2 || w.Modified != 1 || w.Deleted != 1 || w.Renamed != 1 || w.Untracked != 1 || w.Conflicts != 0 {
		t.Fatalf("counts = %+v", w)
	}

	in, err := c.Inspect(context.Background(), loc, git.InspectOptions{Untracked: domain.UntrackedNo})
	if err != nil {
		t.Fatal(err)
	}
	if in.Worktree.Value.Untracked != 0 || in.Worktree.Value.UntrackedChecked {
		t.Fatalf("untracked=no: %+v", in.Worktree.Value)
	}
}

func TestRecentCommits(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, "a.txt", "a\n", "add a")
	tu.Commit(t, repo, "b.txt", "b\n", "add b")
	tu.WriteFile(t, filepath.Join(repo, "c.txt"), "c\n")
	tu.Git(t, repo, "add", "c.txt")
	tu.Git(t, repo, "commit", "-q", "-m", "add c", "-m", "body line\nwith a newline")
	tu.WriteFile(t, filepath.Join(repo, "HEAD"), "a file named like the ref\n")
	loc := validate(t, c, repo)
	head := tu.Git(t, repo, "rev-parse", "HEAD")
	// A commit made after the inspection is not listed for its HEAD.
	tu.Commit(t, repo, "d.txt", "d\n", "add d")

	commits, err := c.RecentCommits(context.Background(), loc, head, 3)
	if err != nil {
		t.Fatal(err)
	}
	var subjects []string
	for _, cm := range commits {
		subjects = append(subjects, cm.Subject)
		if len(cm.ID) < 40 || cm.ShortID == "" || cm.Author != "Test" || cm.Time.IsZero() {
			t.Fatalf("incomplete commit: %+v", cm)
		}
	}
	if got := strings.Join(subjects, "|"); got != "add c|add b|add a" {
		t.Fatalf("subjects = %q, want the newest three without bodies", got)
	}
	if commits[0].ID != head {
		t.Fatal("the history must start at the inspected HEAD")
	}
	if _, err := c.RecentCommits(context.Background(), loc, "HEAD", 3); err == nil {
		t.Fatal("a commit that is not an object ID must be refused")
	}
	if all, err := c.RecentCommits(context.Background(), loc, head, 10); err != nil || len(all) != 4 {
		t.Fatalf("a short history returns every commit: %d %v", len(all), err)
	}
}

// TestCommitsKnowTheirParents checks that every source of commit lines
// tells a merge by its number of parents, without another Git process: the
// commit lists, the latest commit of the inspection, also on a detached
// HEAD, and the latest commit of another branch.
func TestCommitsKnowTheirParents(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Git(t, repo, "switch", "-q", "-c", "topic")
	tu.Commit(t, repo, "t.txt", "t\n", "topic work")
	tu.Git(t, repo, "switch", "-q", "main")
	tu.Commit(t, repo, "m.txt", "m\n", "main work")
	tu.Git(t, repo, "merge", "-q", "--no-ff", "-m", "merge topic", "topic")
	loc := validate(t, c, repo)
	head := tu.Git(t, repo, "rev-parse", "HEAD")

	commits, err := c.RecentCommits(context.Background(), loc, head, 10)
	if err != nil {
		t.Fatal(err)
	}
	parents := map[string]int{}
	for _, cm := range commits {
		parents[cm.Subject] = cm.Parents
	}
	if want := map[string]int{"merge topic": 2, "main work": 1, "topic work": 1, "initial commit": 0}; !maps.Equal(parents, want) {
		t.Errorf("parents = %v, want %v", parents, want)
	}

	in, err := c.Inspect(context.Background(), loc, git.InspectOptions{Branches: true})
	if err != nil {
		t.Fatal(err)
	}
	if in.LastCommit.Value == nil || in.LastCommit.Value.Parents != 2 {
		t.Errorf("latest commit = %+v, want a merge", in.LastCommit.Value)
	}
	tu.Git(t, repo, "switch", "-q", "topic")
	in, err = c.Inspect(context.Background(), loc, git.InspectOptions{Branches: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range in.Branches.Value {
		if want := map[string]int{"main": 2, "topic": 1}[b.Name]; b.Parents != want {
			t.Errorf("branch %s: parents %d, want %d", b.Name, b.Parents, want)
		}
	}
	tu.Git(t, repo, "switch", "-q", "--detach", head)
	if in := inspect(t, c, loc); in.LastCommit.Value == nil || in.LastCommit.Value.Parents != 2 {
		t.Errorf("latest commit on a detached HEAD = %+v, want a merge", in.LastCommit.Value)
	}
}

// TestIncomingCommits lists the upstream commits that HEAD lacks from local
// refs, for a clone that is behind, up to date, diverged, or truncated.
func TestIncomingCommits(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Git(t, base, "clone", "-q", origin, "clone")
	clone := filepath.Join(base, "clone")
	loc := validate(t, c, clone)
	incoming := func(n int) []string {
		t.Helper()
		in := inspect(t, c, loc)
		commits, err := c.IncomingCommits(context.Background(), loc, in.Head.Value.CommitID, in.Upstream.Value.CommitID, n)
		if err != nil {
			t.Fatal(err)
		}
		var subjects []string
		for _, cm := range commits {
			if len(cm.ID) < 40 || cm.ShortID == "" || cm.Author != "Test" || cm.Time.IsZero() {
				t.Fatalf("incomplete commit: %+v", cm)
			}
			subjects = append(subjects, cm.Subject)
		}
		return subjects
	}

	if got := incoming(10); len(got) != 0 {
		t.Fatalf("an up-to-date branch has no incoming commits: %q", got)
	}
	for _, s := range []string{"one", "two", "three"} {
		tu.Commit(t, origin, s+".txt", s+"\n", "upstream "+s)
	}
	if got := incoming(10); len(got) != 0 {
		t.Fatalf("commits that were not fetched must not be listed: %q", got)
	}
	tu.Git(t, clone, "fetch", "-q")
	if got := strings.Join(incoming(10), "|"); got != "upstream three|upstream two|upstream one" {
		t.Fatalf("behind: %q, want every incoming commit, newest first", got)
	}
	if got := strings.Join(incoming(2), "|"); got != "upstream three|upstream two" {
		t.Fatalf("truncated: %q, want the newest two", got)
	}
	tu.Commit(t, clone, "local.txt", "local\n", "local work")
	if got := strings.Join(incoming(10), "|"); got != "upstream three|upstream two|upstream one" {
		t.Fatalf("diverged: %q, want only the upstream commits", got)
	}
}

// TestOutgoingCommits lists the local commits that the upstream lacks from
// local refs, for a clone that is up to date, behind, ahead, truncated, or
// diverged.
func TestOutgoingCommits(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Git(t, base, "clone", "-q", origin, "clone")
	clone := filepath.Join(base, "clone")
	loc := validate(t, c, clone)
	outgoing := func(n int) string {
		t.Helper()
		in := inspect(t, c, loc)
		commits, err := c.OutgoingCommits(context.Background(), loc, in.Head.Value.CommitID, in.Upstream.Value.CommitID, n)
		if err != nil {
			t.Fatal(err)
		}
		var subjects []string
		for _, cm := range commits {
			if len(cm.ID) < 40 || cm.ShortID == "" || cm.Author != "Test" || cm.Time.IsZero() {
				t.Fatalf("incomplete commit: %+v", cm)
			}
			subjects = append(subjects, cm.Subject)
		}
		return strings.Join(subjects, "|")
	}

	if got := outgoing(10); got != "" {
		t.Fatalf("an up-to-date branch has no outgoing commits: %q", got)
	}
	tu.Commit(t, origin, "up.txt", "up\n", "upstream work")
	tu.Git(t, clone, "fetch", "-q")
	if got := outgoing(10); got != "" {
		t.Fatalf("a branch behind its upstream has no outgoing commits: %q", got)
	}
	tu.Git(t, clone, "merge", "-q", "--ff-only", "origin/main")
	for _, s := range []string{"one", "two", "three"} {
		tu.Commit(t, clone, s+".txt", s+"\n", "local "+s)
	}
	if got := outgoing(10); got != "local three|local two|local one" {
		t.Fatalf("ahead: %q, want every outgoing commit, newest first", got)
	}
	if got := outgoing(2); got != "local three|local two" {
		t.Fatalf("truncated: %q, want the newest two", got)
	}
	tu.Commit(t, origin, "more.txt", "more\n", "upstream more")
	tu.Git(t, clone, "fetch", "-q")
	if got := outgoing(10); got != "local three|local two|local one" {
		t.Fatalf("diverged: %q, want only the local commits", got)
	}
}

// TestUnpublishedCommits lists the commits of HEAD that no remote-tracking
// ref has, from local refs: for a branch without upstream, truncated with
// the total, after the commits reached the remote under another name, and
// in a repository whose remote was never fetched.
func TestUnpublishedCommits(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Git(t, base, "clone", "-q", origin, "clone")
	clone := filepath.Join(base, "clone")
	unpublished := func(repo string, n int) (string, int) {
		t.Helper()
		loc := validate(t, c, repo)
		head := tu.Git(t, repo, "rev-parse", "HEAD")
		commits, total, err := c.UnpublishedCommits(context.Background(), loc, head, n)
		if err != nil {
			t.Fatal(err)
		}
		var subjects []string
		for _, cm := range commits {
			if len(cm.ID) < 40 || cm.ShortID == "" || cm.Author != "Test" || cm.Time.IsZero() {
				t.Fatalf("incomplete commit: %+v", cm)
			}
			subjects = append(subjects, cm.Subject)
		}
		return strings.Join(subjects, "|"), total
	}

	tu.Git(t, clone, "switch", "-q", "-c", "feature")
	for _, s := range []string{"one", "two", "three"} {
		tu.Commit(t, clone, s+".txt", s+"\n", "local "+s)
	}
	if got, total := unpublished(clone, 10); got != "local three|local two|local one" || total != 3 {
		t.Fatalf("no upstream: %q, %d; want the local commits, newest first, and 3", got, total)
	}
	if got, total := unpublished(clone, 2); got != "local three|local two" || total != 3 {
		t.Fatalf("truncated: %q, %d; want the newest two and the total 3", got, total)
	}
	if got, total := unpublished(clone, 0); got != "" || total != 3 {
		t.Fatalf("no commits wanted: %q, %d; want none and still the total 3, never 0", got, total)
	}
	tu.Git(t, clone, "push", "-q", "origin", "feature:elsewhere")
	if got, total := unpublished(clone, 10); got != "" || total != 0 {
		t.Fatalf("pushed under another name: %q, %d; want none", got, total)
	}

	never := tu.InitRepo(t, filepath.Join(base, "never"))
	tu.Commit(t, never, "a.txt", "a\n", "add a")
	tu.Git(t, never, "remote", "add", "origin", origin)
	if got, total := unpublished(never, 10); got != "add a|initial commit" || total != 2 {
		t.Fatalf("never fetched: %q, %d; want the whole history", got, total)
	}
}

// TestUnpublishedCommitsKeepTheCommitsWhenCountingFails checks that a
// failed count beyond the limit loses only the total: the commits that
// were read are returned with it, the total as unknown, never as zero.
func TestUnpublishedCommitsKeepTheCommitsWhenCountingFails(t *testing.T) {
	tu.IsolateGit(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, "a.txt", "a\n", "add a")
	exe := filepath.Join(t.TempDir(), "git")
	script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in *\" rev-list \"*) exit 1 ;; esac\nexec '%s' \"$@\"\n", real)
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c := git.New(exe)
	loc := validate(t, c, repo)
	head := tu.Git(t, repo, "rev-parse", "HEAD")

	commits, total, err := c.UnpublishedCommits(context.Background(), loc, head, 1)
	if err == nil || !strings.Contains(err.Error(), "counting unpublished commits failed") {
		t.Fatalf("error = %v; want the failed count", err)
	}
	if len(commits) != 1 || commits[0].Subject != "add a" || total != -1 {
		t.Fatalf("commits = %+v, total %d; want the newest commit and an unknown total", commits, total)
	}
}

// TestUnpublishedCommitsProcesses guards the cost of the unpublished
// commits: one Git process up to the limit, a second one that counts them
// only beyond it, and none for an argument that is not a commit ID.
func TestUnpublishedCommitsProcesses(t *testing.T) {
	tu.IsolateGit(t)
	c, processes := countingGit(t)
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, "a.txt", "a\n", "add a")
	loc := validate(t, c, repo)
	head := tu.Git(t, repo, "rev-parse", "HEAD")
	processes()

	if _, _, err := c.UnpublishedCommits(context.Background(), loc, "HEAD", 10); err == nil {
		t.Fatal("a commit that is not an object ID must be refused")
	}
	if n := processes(); n != 0 {
		t.Errorf("a refused commit started %d processes, want 0", n)
	}
	if _, total, err := c.UnpublishedCommits(context.Background(), loc, head, 2); err != nil || total != 2 {
		t.Fatalf("within the limit: total %d, %v; want 2", total, err)
	}
	if n := processes(); n != 1 {
		t.Errorf("within the limit: %d processes, want 1", n)
	}
	if _, total, err := c.UnpublishedCommits(context.Background(), loc, head, 1); err != nil || total != 2 {
		t.Fatalf("beyond the limit: total %d, %v; want 2", total, err)
	}
	if n := processes(); n != 2 {
		t.Errorf("beyond the limit: %d processes, want 2", n)
	}
}

// fileChanges formats the changed files of a commit as path+added-deleted,
// with "bin" for a binary file.
func fileChanges(d domain.CommitDetails) string {
	var out []string
	for _, f := range d.Files {
		if f.Binary {
			out = append(out, f.Path+" bin")
			continue
		}
		out = append(out, fmt.Sprintf("%s +%d-%d", f.Path, f.Added, f.Deleted))
	}
	return strings.Join(out, "|")
}

func TestCommitDetails(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, "old name.txt", "one\ntwo\nthree\nfour\nfive\nsix\n", "add a file")
	tu.Commit(t, repo, "b.txt", "b1\nb2\n", "add b")
	tu.Git(t, repo, "mv", "old name.txt", "new name.txt")
	tu.WriteFile(t, filepath.Join(repo, "new name.txt"), "one\ntwo\nthree\nfour\nfive\nsix\nseven\n")
	tu.WriteFile(t, filepath.Join(repo, "b.txt"), "b1\n")
	if err := os.WriteFile(filepath.Join(repo, "image.bin"), []byte{0, 1, 2, 0}, 0o644); err != nil {
		t.Fatal(err)
	}
	tu.Git(t, repo, "add", "-A")
	tu.Git(t, repo, "commit", "-q", "-m", "Rename and trim", "-m", "A body line\nthat continues.")
	tu.Git(t, repo, "tag", "v1.0")
	id := tu.Git(t, repo, "rev-parse", "HEAD")
	loc := validate(t, c, repo)

	d, err := c.CommitDetails(context.Background(), loc, id)
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != id || d.Author != "Test" || len(d.Parents) != 1 {
		t.Errorf("details = %+v, want the commit by Test with one parent", d)
	}
	if want := tu.Git(t, repo, "log", "-1", "--format=%ct"); strconv.FormatInt(d.CommitTime.Unix(), 10) != want {
		t.Errorf("time = %v, want the commit time %s", d.CommitTime, want)
	}
	if d.AuthorEmail != "test@example.com" || d.Committer != "Test" || d.CommitterEmail != "test@example.com" {
		t.Errorf("details = %+v, want the author's email and the committer", d)
	}
	if !strings.Contains(d.Refs, "tag: v1.0") || !strings.Contains(d.Refs, "main") {
		t.Errorf("refs = %q, want the branch and the tag", d.Refs)
	}
	if d.Message != "Rename and trim\n\nA body line\nthat continues." {
		t.Errorf("message = %q, want subject and body without trailing newline", d.Message)
	}
	if got := fileChanges(d); got != "b.txt +0-1|image.bin bin|new name.txt +1-0" {
		t.Errorf("files = %q, want a deletion, a binary file, and a rename to a path with a space", got)
	}
	if d.Added != 1 || d.Deleted != 1 {
		t.Errorf("totals = +%d -%d, want +1 -1", d.Added, d.Deleted)
	}
	var status []string
	for _, f := range d.Files {
		status = append(status, f.Path+" "+f.Status)
	}
	if got := strings.Join(status, "|"); got != "b.txt M|image.bin A|new name.txt R" {
		t.Errorf("status = %q, want modified, added, and renamed", got)
	}
	if _, err := c.CommitDetails(context.Background(), loc, "HEAD"); err == nil {
		t.Error("a commit that is not an object ID must be refused")
	}

	// A commit applied by someone else, as by a rebase or a merge on a
	// forge, has a committer and a commit time of its own.
	t.Setenv("GIT_AUTHOR_DATE", "2026-01-02T03:04:05Z")
	t.Setenv("GIT_COMMITTER_DATE", "2026-02-03T04:05:06Z")
	t.Setenv("GIT_COMMITTER_NAME", "Bot")
	t.Setenv("GIT_COMMITTER_EMAIL", "bot@example.com")
	tu.Commit(t, repo, "c.txt", "c\n", "applied by a bot")
	d, err = c.CommitDetails(context.Background(), loc, tu.Git(t, repo, "rev-parse", "HEAD"))
	if err != nil {
		t.Fatal(err)
	}
	if d.Author != "Test" || d.AuthorEmail != "test@example.com" || d.AuthorTime.UTC().Format(time.RFC3339) != "2026-01-02T03:04:05Z" {
		t.Errorf("author = %q <%q> at %v", d.Author, d.AuthorEmail, d.AuthorTime)
	}
	if d.Committer != "Bot" || d.CommitterEmail != "bot@example.com" || d.CommitTime.UTC().Format(time.RFC3339) != "2026-02-03T04:05:06Z" {
		t.Errorf("committer = %q <%q> at %v", d.Committer, d.CommitterEmail, d.CommitTime)
	}
}

// TestCommitDetailsOfMergeAndRootCommits counts a merge against its first
// parent, which is what it brought into the branch, and a root commit
// against the empty tree.
func TestCommitDetailsOfMergeAndRootCommits(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	root := tu.Git(t, repo, "rev-parse", "HEAD")
	tu.Git(t, repo, "checkout", "-q", "-b", "side")
	tu.Commit(t, repo, "side.txt", "s1\ns2\n", "side work")
	tu.Git(t, repo, "checkout", "-q", "main")
	tu.Commit(t, repo, "main.txt", "m\n", "main work")
	tu.Git(t, repo, "merge", "-q", "--no-edit", "side")
	merge := tu.Git(t, repo, "rev-parse", "HEAD")
	// A merge that changes nothing against its first parent still has
	// details.
	tu.Git(t, repo, "merge", "-q", "--no-edit", "-s", "ours", tu.Git(t, repo, "commit-tree", "-p", root, "-m", "unrelated", tu.Git(t, repo, "rev-parse", "HEAD^{tree}")))
	empty := tu.Git(t, repo, "rev-parse", "HEAD")
	loc := validate(t, c, repo)

	d, err := c.CommitDetails(context.Background(), loc, merge)
	if err != nil {
		t.Fatal(err)
	}
	if got := fileChanges(d); len(d.Parents) != 2 || got != "side.txt +2-0" {
		t.Errorf("merge: parents %q, files %q, want 2 parents and the files of the side branch", d.Parents, got)
	}
	d, err = c.CommitDetails(context.Background(), loc, empty)
	if err != nil || d.ID != empty || len(d.Parents) != 2 || len(d.Files) != 0 || !strings.HasPrefix(d.Message, "Merge") {
		t.Errorf("empty merge: %+v %v, want its details without files", d, err)
	}
	d, err = c.CommitDetails(context.Background(), loc, root)
	if got := fileChanges(d); err != nil || len(d.Parents) != 0 || got != "README +1-0" {
		t.Errorf("root: parents %q, files %q, %v, want all files of the root commit", d.Parents, got, err)
	}
}

// TestCommitDetailsNameTheParents checks that the details name the parents
// by their abbreviated IDs in Git's order, the first parent first.
func TestCommitDetailsNameTheParents(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Git(t, repo, "checkout", "-q", "-b", "side")
	tu.Commit(t, repo, "side.txt", "s\n", "side work")
	tu.Git(t, repo, "checkout", "-q", "main")
	tu.Commit(t, repo, "main.txt", "m\n", "main work")
	tu.Git(t, repo, "merge", "-q", "--no-edit", "side")
	loc := validate(t, c, repo)

	for rev, want := range map[string]string{
		"HEAD":   tu.Git(t, repo, "rev-parse", "--short", "HEAD^1") + " " + tu.Git(t, repo, "rev-parse", "--short", "HEAD^2"),
		"HEAD^1": tu.Git(t, repo, "rev-parse", "--short", "HEAD~2"),
		"HEAD~2": "",
	} {
		d, err := c.CommitDetails(context.Background(), loc, tu.Git(t, repo, "rev-parse", rev))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(d.Parents, " "); got != want {
			t.Errorf("%s: parents %q, want %q", rev, got, want)
		}
	}
}

func TestCommitDetailsIgnoreRepositoryPrograms(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, "a.txt", "a\nb\n", "change a")
	program, marker := markerProgram(t)
	for _, kv := range [][2]string{{"diff.external", program}, {"core.pager", program}, {"pager.diff-tree", program},
		{"diff.conv.textconv", program}, {"diff.conv.command", program}, {"gpg.program", program}, {"log.showSignature", "true"}} {
		tu.Git(t, repo, "config", kv[0], kv[1])
	}
	tu.WriteFile(t, filepath.Join(repo, ".git", "info", "attributes"), "*.txt diff=conv\n")

	d, err := c.CommitDetails(context.Background(), validate(t, c, repo), tu.Git(t, repo, "rev-parse", "HEAD"))
	if err != nil {
		t.Fatal(err)
	}
	assertNotRun(t, marker, "reading the details of a commit")
	if got := fileChanges(d); got != "a.txt +2-0" {
		t.Errorf("files = %q, want the line counts of the stored content", got)
	}
}

// TestCommitDetailsFetchNothingInAPartialClone checks that reading the
// details in a partial clone does not fetch the blobs that the line counts
// need from the promisor remote: the header and message are read, and the
// changes are reported as unread.
func TestCommitDetailsFetchNothingInAPartialClone(t *testing.T) {
	t.Run("Git 2.44", func(t *testing.T) {
		tu.IsolateGit(t)
		c, v, err := git.Open(context.Background(), "git")
		if err != nil {
			t.Fatal(err)
		}
		if !v.AtLeast(git.Version{Major: 2, Minor: 44}) {
			t.Skipf("git %s ignores GIT_NO_LAZY_FETCH", v.Raw)
		}
		testCommitDetailsInPartialClone(t, c)
	})
	t.Run("older Git", func(t *testing.T) {
		tu.IsolateGit(t)
		testCommitDetailsInPartialClone(t, git.New("git")) // assumes Git 2.34
	})
}

func testCommitDetailsInPartialClone(t *testing.T, c *git.Client) {
	dir := tu.Canonical(t, t.TempDir())
	up := filepath.Join(dir, "up.git")
	tu.Git(t, "", "init", "-q", "--bare", up)
	tu.Git(t, up, "config", "uploadpack.allowFilter", "true")
	work := filepath.Join(dir, "work")
	tu.Git(t, "", "clone", "-q", up, work)
	tu.Commit(t, work, "a.txt", "a\n", "init")
	tu.Commit(t, work, "a.txt", "a\nb\n", "change a")
	tu.Git(t, work, "push", "-q", "origin", "main")
	clone := filepath.Join(dir, "clone")
	tu.Git(t, "", "clone", "-q", "--filter=blob:none", "--no-checkout", "file://"+up, clone)
	ssh, marker := markerProgram(t)
	tu.Git(t, clone, "remote", "set-url", "origin", "ssh://example.invalid/up.git")
	tu.Git(t, clone, "config", "core.sshCommand", ssh)

	d, err := c.CommitDetails(context.Background(), validate(t, c, clone), tu.Git(t, clone, "rev-parse", "origin/main"))
	assertNotRun(t, marker, "reading the details of a commit")
	if err != nil {
		t.Fatal(err)
	}
	if d.Message != "change a" || d.Author != "Test" || len(d.Parents) != 1 {
		t.Errorf("details = %+v, want the header and message", d)
	}
	if d.Unread == "" || len(d.Files) != 0 {
		t.Errorf("unread %q, files %+v; want the changes reported as unread", d.Unread, d.Files)
	}
}

// TestShowCommitCommand checks the default commit viewer: the pager comes
// from the caller, because a pager.show of the repository would take
// precedence over core.pager, and no external diff or textconv driver runs.
func TestShowCommitCommand(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, "a.txt", "a\n", "change a")
	id := tu.Git(t, repo, "rev-parse", "HEAD")
	program, marker := markerProgram(t)
	for _, kv := range [][2]string{{"diff.external", program}, {"pager.show", program}, {"diff.conv.textconv", program}} {
		tu.Git(t, repo, "config", kv[0], kv[1])
	}
	tu.WriteFile(t, filepath.Join(repo, ".git", "info", "attributes"), "*.txt diff=conv\n")
	loc := validate(t, c, repo)

	cmd := c.ShowCommitCommand(loc, id, "my-pager")
	args := strings.Join(cmd.Args, " ")
	for _, want := range []string{"-c pager.show=my-pager ", " show ", "--no-ext-diff", "--no-textconv", " " + id} {
		if !strings.Contains(args, want) {
			t.Errorf("args %q lack %q", args, want)
		}
	}
	if cmd.Dir != loc.WorktreeRoot {
		t.Errorf("dir = %q, want the worktree root", cmd.Dir)
	}
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "change a") || !strings.Contains(string(out), "+a") {
		t.Fatalf("show: %v\n%s", err, out)
	}
	assertNotRun(t, marker, "the default commit viewer")

	// A merge shows what it brought into the branch, as the commit box
	// counts it, not the combined diff, which is empty for a clean merge.
	tu.Git(t, repo, "checkout", "-q", "-b", "side")
	tu.Commit(t, repo, "side.txt", "side\n", "side work")
	tu.Git(t, repo, "checkout", "-q", "main")
	tu.Commit(t, repo, "main.txt", "main\n", "main work")
	tu.Git(t, repo, "merge", "-q", "--no-edit", "side")
	out, err = c.ShowCommitCommand(loc, tu.Git(t, repo, "rev-parse", "HEAD"), "cat").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "+side") {
		t.Fatalf("a merge must be shown against its first parent: %v\n%s", err, out)
	}
}

// TestHandoverCommandsGetTheirDirectoryAsPWD checks that git show and the
// interactive fetch, which start in the worktree root, get it as PWD rather
// than the directory headquarters was started in, which a pager or
// credential helper that trusts PWD would take for its own.
func TestHandoverCommandsGetTheirDirectoryAsPWD(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, "a.txt", "a\n", "change a")
	loc := validate(t, c, repo)
	t.Setenv("PWD", t.TempDir())
	for name, cmd := range map[string]*exec.Cmd{
		"git show": c.ShowCommitCommand(loc, "HEAD", "cat"),
		"fetch":    c.InteractiveFetchCommand(loc, git.FetchOptions{}),
	} {
		var pwd []string
		for _, kv := range cmd.Env {
			if strings.HasPrefix(kv, "PWD=") {
				pwd = append(pwd, kv)
			}
		}
		if want := []string{"PWD=" + loc.WorktreeRoot}; !slices.Equal(pwd, want) {
			t.Errorf("%s: PWD entries = %q, want %q", name, pwd, want)
		}
	}
}

func TestInspectStashes(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	repo := tu.InitRepo(t, filepath.Join(base, "repo"))
	tu.Git(t, repo, "worktree", "add", "-q", "-b", "side", filepath.Join(base, "wt"))

	withHeader := git.New("git")
	if _, err := withHeader.CheckVersion(context.Background()); err != nil {
		t.Fatal(err)
	}
	// A client without a checked version counts with a separate process.
	clients := map[string]*git.Client{"status header": withHeader, "rev-list": git.New("git")}
	check := func(want int) {
		t.Helper()
		for name, c := range clients {
			for _, path := range []string{repo, filepath.Join(base, "wt")} {
				in := inspect(t, c, validate(t, c, path))
				if !in.Stashes.Valid || in.Stashes.Value != want {
					t.Errorf("%s, %s: stashes = %+v, want %d", name, filepath.Base(path), in.Stashes, want)
				}
			}
		}
	}
	check(0)
	for i := range 2 {
		tu.WriteFile(t, filepath.Join(repo, "README"), fmt.Sprintf("change %d\n", i))
		tu.Git(t, repo, "stash", "-q")
	}
	check(2)
}

func TestInspectMergeConflictAndOperations(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Git(t, repo, "checkout", "-q", "-b", "other")
	tu.Commit(t, repo, "README", "other\n", "other")
	tu.Git(t, repo, "checkout", "-q", "main")
	tu.Commit(t, repo, "README", "main\n", "main")
	_, _ = tu.TryGit(repo, "merge", "other")
	loc := validate(t, c, repo)
	in := inspect(t, c, loc)
	if in.Operation.Value != domain.Merging || in.Worktree.Value.Conflicts != 1 {
		t.Fatalf("operation=%v worktree=%+v", in.Operation.Value, in.Worktree.Value)
	}
	tu.Git(t, repo, "merge", "--abort")

	tu.Git(t, repo, "bisect", "start")
	if got := inspect(t, c, loc).Operation.Value; got != domain.Bisecting {
		t.Fatalf("operation = %v, want bisecting", got)
	}
	tu.Git(t, repo, "bisect", "reset")

	_, _ = tu.TryGit(repo, "rebase", "other")
	if got := inspect(t, c, loc).Operation.Value; got != domain.Rebasing {
		t.Fatalf("operation = %v, want rebasing", got)
	}
}

func TestInspectHeadsAndUpstreams(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Git(t, base, "clone", "-q", origin, "clone")
	clone := filepath.Join(base, "clone")
	loc := validate(t, c, clone)

	in := inspect(t, c, loc)
	u := in.Upstream.Value
	if !u.Configured || u.Ref != "origin/main" || u.Ahead != 0 || u.Behind != 0 {
		t.Fatalf("upstream = %+v", u)
	}
	if len(in.Remotes.Value) != 1 || in.Remotes.Value[0].URL != origin {
		t.Fatalf("remotes = %+v", in.Remotes.Value)
	}

	tu.Commit(t, origin, "o.txt", "o\n", "upstream change")
	tu.Git(t, clone, "fetch", "-q")
	u = inspect(t, c, loc).Upstream.Value
	if u.Behind != 1 || u.Ahead != 0 {
		t.Fatalf("behind: %+v", u)
	}
	tu.Commit(t, clone, "l.txt", "l\n", "local change")
	u = inspect(t, c, loc).Upstream.Value
	if !u.Diverged() {
		t.Fatalf("diverged: %+v", u)
	}

	tu.Git(t, clone, "checkout", "-q", "-b", "local-only")
	if in := inspect(t, c, loc); in.Upstream.Value.Configured || in.Head.Value.Branch != "local-only" {
		t.Fatalf("no upstream: %+v %+v", in.Head.Value, in.Upstream.Value)
	}

	tu.Git(t, origin, "branch", "feature")
	tu.Git(t, clone, "fetch", "-q")
	tu.Git(t, clone, "checkout", "-q", "-b", "feature", "--track", "origin/feature")
	tu.Git(t, origin, "branch", "-D", "feature")
	tu.Git(t, clone, "fetch", "-q", "--prune")
	if u := inspect(t, c, loc).Upstream.Value; !u.Gone {
		t.Fatalf("upstream gone: %+v", u)
	}

	tu.Git(t, clone, "checkout", "-q", "--detach", "HEAD")
	if h := inspect(t, c, loc).Head.Value; !h.Detached {
		t.Fatalf("detached: %+v", h)
	}

	tu.Git(t, clone, "remote", "add", "upstream", "https://user:secret@example.com/x.git")
	if r := inspect(t, c, loc).Remotes.Value; len(r) != 2 {
		t.Fatalf("multiple remotes: %+v", r)
	}

	unborn := filepath.Join(base, "unborn")
	tu.Git(t, "", "init", "-q", unborn)
	in = inspect(t, c, validate(t, c, unborn))
	if !in.Head.Value.Unborn || !in.LastCommit.Valid || in.LastCommit.Value != nil {
		t.Fatalf("unborn: %+v %+v", in.Head, in.LastCommit)
	}
}

// TestInspectReadsTheCommitOfTheReportedHead checks that the latest commit
// belongs to the branch that git status reported, also if another program
// switches the branch before for-each-ref runs.
func TestInspectReadsTheCommitOfTheReportedHead(t *testing.T) {
	tu.IsolateGit(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, branches := range []bool{false, true} {
		t.Run(fmt.Sprintf("branches %v", branches), func(t *testing.T) {
			repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
			tu.Git(t, repo, "switch", "-q", "-c", "other")
			tu.Commit(t, repo, "o.txt", "o\n", "on other")
			tu.Git(t, repo, "switch", "-q", "main")
			want := strings.TrimSpace(tu.Git(t, repo, "rev-parse", "main"))

			dir := t.TempDir()
			mark := filepath.Join(dir, "switched")
			exe := filepath.Join(dir, "git")
			script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in *\" for-each-ref \"*)\n"+
				"  [ -e '%s' ] || { : > '%s'; '%s' -C '%s' switch -q other; } ;;\nesac\nexec '%s' \"$@\"\n",
				mark, mark, real, repo, real)
			if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			c := git.New(exe)
			in, err := c.Inspect(context.Background(), validate(t, c, repo), git.InspectOptions{Branches: branches})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(mark); err != nil {
				t.Fatal("the branch was not switched during the inspection")
			}
			if in.Head.Value.Branch != "main" || in.LastCommit.Value == nil || in.LastCommit.Value.ID != want {
				t.Errorf("head %+v, latest commit %+v; want the commit %s of main", in.Head.Value, in.LastCommit.Value, want)
			}
		})
	}
}

// TestInspectKeepsTheFirstError checks that a failed stash count, which
// needs a process of its own before Git 2.35, does not replace an earlier
// error of the inspection.
func TestInspectKeepsTheFirstError(t *testing.T) {
	tu.IsolateGit(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	exe := filepath.Join(t.TempDir(), "git")
	script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in *\" rev-list \"*) exit 1 ;; esac\nexec '%s' \"$@\"\n", real)
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// Without CheckVersion, the client counts stash entries with rev-list.
	c := git.New(exe)
	loc := validate(t, c, repo)
	// A path below a regular file cannot be checked.
	loc.Markers.FetchHead = filepath.Join(repo, "README", "FETCH_HEAD")
	_, err = c.Inspect(context.Background(), loc, git.InspectOptions{})
	if err == nil || !strings.Contains(err.Error(), "reading the fetch time failed") {
		t.Fatalf("error = %v; want the failed fetch time, the first error", err)
	}
}

func TestInspectOtherBranches(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Git(t, origin, "branch", "gone")
	tu.Git(t, base, "clone", "-q", origin, "clone")
	clone := filepath.Join(base, "clone")
	tu.Git(t, clone, "branch", "--track", "gone", "origin/gone")
	tu.Git(t, origin, "branch", "-D", "gone")
	tu.Commit(t, origin, "o.txt", "o\n", "upstream change")
	tu.Git(t, clone, "fetch", "-q", "--prune")
	tu.Git(t, clone, "checkout", "-q", "-b", "feature")
	tu.Commit(t, clone, "f.txt", "f\n", "feature work")
	tu.Git(t, clone, "branch", "local-only")
	tu.Git(t, clone, "worktree", "add", "-q", "-b", "in-worktree", filepath.Join(base, "wt"))
	loc := validate(t, c, clone)

	in, err := c.Inspect(context.Background(), loc, git.InspectOptions{Branches: true})
	if err != nil {
		t.Fatal(err)
	}
	if in.LastCommit.Value == nil || in.LastCommit.Value.Subject != "feature work" || in.LastCommit.Value.Author != "Test" {
		t.Fatalf("last commit = %+v", in.LastCommit.Value)
	}
	got := map[string]domain.BranchState{}
	for _, b := range in.Branches.Value {
		got[b.Name] = b
	}
	if len(got) != 5 || !got["feature"].Current || !got["gone"].Gone || got["local-only"].Upstream != "" ||
		got["main"].Behind != 1 || got["main"].Upstream != "origin/main" || got["in-worktree"].Worktree == "" {
		t.Fatalf("branches = %+v", in.Branches.Value)
	}

	in, err = c.Inspect(context.Background(), loc, git.InspectOptions{})
	if err != nil || in.Branches.Valid || in.LastCommit.Value == nil || in.LastCommit.Value.Subject != "feature work" {
		t.Fatalf("without branches: %+v %+v %v", in.Branches, in.LastCommit, err)
	}

	tu.Git(t, clone, "checkout", "-q", "--detach", "HEAD~1")
	in, err = c.Inspect(context.Background(), loc, git.InspectOptions{Branches: true})
	if err != nil || in.LastCommit.Value == nil || in.LastCommit.Value.Subject != "initial commit" {
		t.Fatalf("detached: %+v %v", in.LastCommit, err)
	}
	if b := in.Branches.Value; len(b) != 5 {
		t.Fatalf("detached branches = %+v", b)
	}
}

func TestValidateClassification(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	base := tu.Canonical(t, t.TempDir())
	repo := tu.InitRepo(t, filepath.Join(base, "repo"))
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	tu.Git(t, "", "init", "-q", "--bare", filepath.Join(base, "bare.git"))
	if err := os.MkdirAll(filepath.Join(base, "plain"), 0o755); err != nil {
		t.Fatal(err)
	}
	tu.Git(t, repo, "config", "--global", "safe.bareRepository", "explicit")

	tests := []struct {
		path string
		want domain.Availability
	}{
		{repo, domain.Available},
		{filepath.Join(repo, "sub"), domain.NotWorktreeRoot},
		{filepath.Join(base, "bare.git"), domain.BareRepository},
		{filepath.Join(base, "plain"), domain.NotARepository},
		{filepath.Join(base, "missing"), domain.Missing},
		// Git, too, takes a path through a file for one that does not exist.
		{filepath.Join(repo, "README", "repo"), domain.Missing},
	}
	for _, tc := range tests {
		v := c.Validate(context.Background(), tc.path)
		if v.Availability != tc.want {
			t.Errorf("%s: got %v (%v), want %v", tc.path, v.Availability, v.Err, tc.want)
		}
	}
	if v := c.Validate(context.Background(), filepath.Join(repo, "sub")); !strings.Contains(v.Err.Error(), repo) {
		t.Errorf("error must name the worktree root: %v", v.Err)
	}
}

// TestValidateWithoutGitResult checks that a Git process that does not finish
// is a failed validation, not proof that the path is no repository.
func TestValidateWithoutGitResult(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, script string
		timeout      time.Duration
		want         domain.Availability
	}{
		{"exit status", "exit 128", 0, domain.NotARepository},
		{"signal", "kill -KILL $$", 0, domain.ValidationFailed},
		{"timeout", "exec sleep 30", 200 * time.Millisecond, domain.ValidationFailed},
	}
	for _, tc := range tests {
		exe := filepath.Join(t.TempDir(), "git")
		if err := os.WriteFile(exe, []byte("#!/bin/sh\n"+tc.script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		if tc.timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, tc.timeout)
			defer cancel()
		}
		v := git.New(exe).Validate(ctx, dir)
		if v.Availability != tc.want || v.Err == nil {
			t.Errorf("%s: got %v (%v), want %v", tc.name, v.Availability, v.Err, tc.want)
		}
	}
}

// TestValidateReportsAnUnreadablePath checks that a path that cannot be
// read is a failed validation with its cause, not a path that is no
// repository (ADR 0006).
func TestValidateReportsAnUnreadablePath(t *testing.T) {
	tu.IsolateGit(t)
	if os.Getuid() == 0 {
		t.Skip("permissions are not enforced for root")
	}
	base := tu.Canonical(t, t.TempDir())
	locked := tu.InitRepo(t, filepath.Join(base, "locked"))
	inside := tu.InitRepo(t, filepath.Join(base, "parent", "repo"))
	for _, dir := range []string{locked, filepath.Dir(inside)} {
		if err := os.Chmod(dir, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(dir, 0o755) })
	}
	c := git.New("git")
	for name, path := range map[string]string{".git entry": locked, "directory": inside} {
		v := c.Validate(context.Background(), path)
		if v.Availability != domain.ValidationFailed || v.Err == nil || !strings.Contains(v.Err.Error(), "permission denied") {
			t.Errorf("%s: got %v (%v), want %v with the cause", name, v.Availability, v.Err, domain.ValidationFailed)
		}
	}
}

func TestLinkedWorktreesShareStore(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	base := tu.Canonical(t, t.TempDir())
	main := tu.InitRepo(t, filepath.Join(base, "main"))
	wt := filepath.Join(base, "wt")
	tu.Git(t, main, "worktree", "add", "-q", wt)

	a, b := validate(t, c, main), validate(t, c, wt)
	if a.CommonDir != b.CommonDir {
		t.Fatalf("common dirs differ: %s vs %s", a.CommonDir, b.CommonDir)
	}
	// The status report marks an entry as linked when its Git directory is
	// not the common one (ADR 0080).
	if a.GitDir != a.CommonDir || b.GitDir == b.CommonDir {
		t.Fatalf("git dirs = %s and %s, common dir = %s; want only the linked worktree apart", a.GitDir, b.GitDir, a.CommonDir)
	}
	if a.Markers.FetchHead == b.Markers.FetchHead {
		t.Fatal("FETCH_HEAD must be resolved per worktree")
	}
	if b.WorktreeRoot != wt {
		t.Fatalf("worktree root = %s", b.WorktreeRoot)
	}
}

func TestInspectionTakesNoOptionalLocks(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	loc := validate(t, c, repo)
	index := filepath.Join(repo, ".git", "index")
	// Make the index stat information stale so that a normal git status would
	// refresh and rewrite it.
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(repo, "README"), future, future); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(index)
	time.Sleep(20 * time.Millisecond)
	inspect(t, c, loc)
	after, _ := os.Stat(index)
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("inspection rewrote the index")
	}
}

func TestInheritedGitDirDoesNotRedirect(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	base := tu.Canonical(t, t.TempDir())
	a := tu.InitRepo(t, filepath.Join(base, "a"))
	b := tu.InitRepo(t, filepath.Join(base, "b"))
	tu.Git(t, b, "checkout", "-q", "-b", "branch-b")
	loc := validate(t, c, a)
	t.Setenv("GIT_DIR", filepath.Join(b, ".git"))
	t.Setenv("GIT_WORK_TREE", b)
	if h := inspect(t, c, loc).Head.Value; h.Branch != "main" {
		t.Fatalf("inspection was redirected to %q", h.Branch)
	}
}

// markerProgram returns a program that creates the file marker when it runs
// and fails.
func markerProgram(t *testing.T) (program, marker string) {
	t.Helper()
	dir := t.TempDir()
	marker = filepath.Join(dir, "ran")
	program = filepath.Join(dir, "program")
	if err := os.WriteFile(program, []byte("#!/bin/sh\ntouch '"+marker+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return program, marker
}

func assertNotRun(t *testing.T, marker, what string) {
	t.Helper()
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("%s ran a program from the repository configuration", what)
	}
}

func TestBackgroundGitIgnoresRepositoryFsmonitor(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Git(t, base, "clone", "-q", origin, "clone")
	clone := filepath.Join(base, "clone")
	tu.Commit(t, origin, "b", "b\n", "upstream work")
	hook, marker := markerProgram(t)
	tu.Git(t, clone, "config", "core.fsmonitor", hook)
	loc := validate(t, c, clone)

	if err := c.Fetch(context.Background(), loc, git.FetchOptions{}); err != nil {
		t.Fatal(err)
	}
	in := inspect(t, c, loc)
	assertNotRun(t, marker, "the inspection")
	if err := c.MergeFastForwardOnly(context.Background(), loc, in.Upstream.Value.CommitID); err != nil {
		t.Fatal(err)
	}
	assertNotRun(t, marker, "the fast-forward")
}

// filterProgram returns a clean filter that creates the file marker when it
// runs and passes its input through.
func filterProgram(t *testing.T) (program, marker string) {
	t.Helper()
	dir := t.TempDir()
	marker = filepath.Join(dir, "ran")
	program = filepath.Join(dir, "filter")
	if err := os.WriteFile(program, []byte("#!/bin/sh\ntouch '"+marker+"'\nexec cat\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return program, marker
}

// touchOld gives the files an old modification time, so that their stat
// data no longer matches the index and git status hashes them again.
func touchOld(t *testing.T, paths ...string) {
	t.Helper()
	old := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, p := range paths {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInspectionIgnoresRepositoryFilters(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, "a", "a\n", "a")
	tu.Commit(t, repo, "b", "b\n", "b")
	repoFilter, repoRan := filterProgram(t)
	userFilter, userRan := filterProgram(t)
	tu.Git(t, repo, "config", "filter.repo.clean", repoFilter)
	tu.Git(t, repo, "config", "filter.repo.required", "true")
	tu.Git(t, "", "config", "--global", "filter.user.clean", userFilter)
	tu.WriteFile(t, filepath.Join(repo, ".git", "info", "attributes"), "a filter=repo\nb filter=user\n")
	touchOld(t, filepath.Join(repo, "a"), filepath.Join(repo, "b"))

	in := inspect(t, c, validate(t, c, repo))
	assertNotRun(t, repoRan, "the inspection")
	if _, err := os.Stat(userRan); err != nil {
		t.Error("the inspection did not run the clean filter of the user's configuration")
	}
	if !in.Worktree.Value.Clean() {
		t.Errorf("worktree = %+v, want clean", in.Worktree.Value)
	}
	if !in.Remotes.Valid || len(in.Remotes.Value) != 0 {
		t.Errorf("remotes = %+v, want none", in.Remotes)
	}
}

// TestInspectionIgnoresFiltersWithUnusualNames checks that the inspection
// finds a filter of the repository configuration whatever its name is, also
// in a submodule: Git accepts an empty name and a name that is not valid
// UTF-8, which no regular expression matches in a UTF-8 locale.
func TestInspectionIgnoresFiltersWithUnusualNames(t *testing.T) {
	for _, tc := range []struct{ title, name string }{{"empty", ""}, {"invalid UTF-8", "\xff"}} {
		for _, inSubmodule := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/submodule=%v", tc.title, inSubmodule), func(t *testing.T) {
				repo, sub := submoduleFixture(t)
				t.Setenv("LC_ALL", "C.UTF-8")
				dir, file := repo, "README"
				if inSubmodule {
					dir, file = sub, "l.txt"
				}
				filter, ran := filterProgram(t)
				tu.Git(t, dir, "config", "filter."+tc.name+".clean", filter)
				tu.WriteFile(t, filepath.Join(tu.Git(t, dir, "rev-parse", "--absolute-git-dir"), "info", "attributes"),
					"* filter="+tc.name+"\n")
				touchOld(t, filepath.Join(dir, file))
				c := git.New("git")

				in := inspect(t, c, validate(t, c, repo))
				assertNotRun(t, ran, "the inspection")
				if !in.Worktree.Value.Clean() {
					t.Errorf("worktree = %+v, want clean", in.Worktree.Value)
				}
			})
		}
	}
}

// TestInspectionFindsSubmodulesWithUnusualNames checks that a change in a
// submodule makes the repository dirty whatever the name of the submodule
// is: a name that is not valid UTF-8 matches no regular expression in a
// UTF-8 locale, and git status ignores the worktrees of submodules.
func TestInspectionFindsSubmodulesWithUnusualNames(t *testing.T) {
	repo, sub := submoduleFixture(t)
	t.Setenv("LC_ALL", "C.UTF-8")
	tu.WriteFile(t, filepath.Join(repo, ".gitmodules"), "[submodule \"l\xff\"]\n\tpath = lib\n\turl = ../lib\n")
	tu.Git(t, repo, "commit", "-q", "-am", "rename the submodule")
	tu.WriteFile(t, filepath.Join(sub, "l.txt"), "changed\n")
	c := git.New("git")

	in := inspect(t, c, validate(t, c, repo))
	if w := in.Worktree.Value; w.Modified != 1 {
		t.Errorf("worktree = %+v, want the submodule modified", w)
	}
}

// filteredClone returns a clone with the object filter of a repository whose
// last commit renames and edits a file. A fetch from its promisor remote
// would create marker.
func filteredClone(t *testing.T, filter string, args ...string) (clone, marker string) {
	t.Helper()
	tu.IsolateGit(t)
	dir := tu.Canonical(t, t.TempDir())
	up := tu.InitRepo(t, filepath.Join(dir, "up"))
	tu.Git(t, up, "config", "uploadpack.allowFilter", "true")
	lines := strings.Repeat("a line of the file\n", 50)
	tu.Commit(t, up, "old", lines, "add old")
	tu.Git(t, up, "mv", "old", "new")
	tu.Commit(t, up, "new", lines+"one more\n", "rename and edit")
	clone = filepath.Join(dir, "clone")
	tu.Git(t, "", append(append([]string{"clone", "-q", "--filter=" + filter}, args...), "file://"+up, clone)...)
	ssh, marker := markerProgram(t)
	tu.Git(t, clone, "remote", "set-url", "origin", "ssh://example.invalid/up.git")
	tu.Git(t, clone, "config", "core.sshCommand", ssh)
	return clone, marker
}

// TestInspectionOfARenameFetchesNothingInAPartialClone checks that the
// inspection does not fetch the blob that it needs to recognize a rename:
// it lists the rename as an added and a deleted file instead, with two more
// processes.
func TestInspectionOfARenameFetchesNothingInAPartialClone(t *testing.T) {
	clone, marker := filteredClone(t, "blob:none")
	tu.Git(t, clone, "reset", "-q", "--soft", "HEAD~1")
	c, processes := countingGit(t)
	loc := validate(t, c, clone)
	processes()

	in, err := c.Inspect(context.Background(), loc, git.InspectOptions{Branches: true})
	assertNotRun(t, marker, "the inspection")
	if err != nil {
		t.Fatal(err)
	}
	if n := processes(); n != 4+2 {
		t.Errorf("the inspection started %d processes, want 6", n)
	}
	if got, want := listedChanges(in), []string{"A. new", "D. old"}; !slices.Equal(got, want) {
		t.Errorf("changes = %q, want %q", got, want)
	}
	if w := in.Worktree.Value; w.Staged != 2 || w.Renamed != 0 {
		t.Errorf("worktree = %+v, want two staged changes", w)
	}
}

// TestInspectionReportsMissingObjectsOfAPartialClone checks that an object
// without which git status cannot compare the worktree is an error, neither
// fetched nor taken for a clean worktree.
func TestInspectionReportsMissingObjectsOfAPartialClone(t *testing.T) {
	clone, marker := filteredClone(t, "tree:0", "--no-checkout")
	c := git.New("git")
	in, err := c.Inspect(context.Background(), validate(t, c, clone), git.InspectOptions{Branches: true})
	assertNotRun(t, marker, "the inspection")
	if err == nil || in.Worktree.Valid {
		t.Errorf("worktree = %+v, error %v; want an unknown worktree and an error", in.Worktree, err)
	}
}

func TestDetachedInspectionIgnoresShowSignature(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	// A commit with an OpenPGP signature header, written without a signing
	// program; verifying it would start gpg.program.
	object := "tree " + tu.Git(t, repo, "rev-parse", "HEAD^{tree}") + "\n" +
		"parent " + tu.Git(t, repo, "rev-parse", "HEAD") + "\n" +
		"author Test <test@example.com> 1700000000 +0000\n" +
		"committer Test <test@example.com> 1700000000 +0000\n" +
		"gpgsig -----BEGIN PGP SIGNATURE-----\n \n c2lnbmF0dXJl\n -----END PGP SIGNATURE-----\n" +
		"\nsigned subject\n"
	path := filepath.Join(t.TempDir(), "commit")
	tu.WriteFile(t, path, object)
	id := tu.Git(t, repo, "hash-object", "-t", "commit", "-w", path)
	tu.Git(t, repo, "checkout", "-q", "--detach", id)
	program, marker := markerProgram(t)
	tu.Git(t, repo, "config", "gpg.program", program)
	tu.Git(t, repo, "config", "log.showSignature", "true")

	in := inspect(t, c, validate(t, c, repo))
	if !in.LastCommit.Valid || in.LastCommit.Value == nil || in.LastCommit.Value.ID != id {
		t.Fatalf("latest commit = %+v, want %s", in.LastCommit.Value, id)
	}
	assertNotRun(t, marker, "the inspection of a detached HEAD")
}

func TestFetchAndFastForward(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Git(t, base, "clone", "-q", origin, "clone")
	clone := filepath.Join(base, "clone")
	loc := validate(t, c, clone)

	tu.Commit(t, origin, "o.txt", "o\n", "upstream")
	if err := c.Fetch(context.Background(), loc, git.FetchOptions{Prune: true}); err != nil {
		t.Fatal(err)
	}
	in := inspect(t, c, loc)
	if in.Upstream.Value.Behind != 1 || in.FetchHead.Value == nil {
		t.Fatalf("after fetch: %+v fetch=%v", in.Upstream.Value, in.FetchHead.Value)
	}
	if want := tu.Git(t, clone, "rev-parse", "@{upstream}"); in.Upstream.Value.CommitID != want {
		t.Fatalf("upstream commit = %q, want %q", in.Upstream.Value.CommitID, want)
	}
	if err := c.MergeFastForwardOnly(context.Background(), loc, in.Upstream.Value.CommitID); err != nil {
		t.Fatal(err)
	}
	if u := inspect(t, c, loc).Upstream.Value; u.Behind != 0 || u.Ahead != 0 {
		t.Fatalf("after merge: %+v", u)
	}

	tu.Commit(t, origin, "o2.txt", "o\n", "upstream 2")
	tu.Commit(t, clone, "l.txt", "l\n", "local")
	if err := c.Fetch(context.Background(), loc, git.FetchOptions{}); err != nil {
		t.Fatal(err)
	}
	head := tu.Git(t, clone, "rev-parse", "HEAD")
	target := inspect(t, c, loc).Upstream.Value.CommitID
	if err := c.MergeFastForwardOnly(context.Background(), loc, target); err == nil {
		t.Fatal("divergence must be rejected")
	}
	if tu.Git(t, clone, "rev-parse", "HEAD") != head {
		t.Fatal("HEAD changed although the merge was rejected")
	}
	if code := git.ExitCode(c.MergeFastForwardOnly(context.Background(), loc, target)); code == nil || *code == 0 {
		t.Fatal("expected a non-zero exit code")
	}
	if err := c.MergeFastForwardOnly(context.Background(), loc, "@{upstream}"); err == nil || git.ExitCode(err) != nil {
		t.Fatalf("a merge target that is not an object name must be rejected without running Git: %v", err)
	}
}

// TestFastForwardStopsAtPreviewedCommit verifies that the update applies the
// upstream commit read during inspection, not a later state of the upstream.
func TestFastForwardStopsAtPreviewedCommit(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Git(t, base, "clone", "-q", origin, "clone")
	clone := filepath.Join(base, "clone")
	loc := validate(t, c, clone)

	tu.Commit(t, origin, "a.txt", "a\n", "previewed")
	tu.Git(t, clone, "fetch", "-q")
	previewed := inspect(t, c, loc).Upstream.Value.CommitID
	tu.Commit(t, origin, "b.txt", "b\n", "fetched later")
	tu.Git(t, clone, "fetch", "-q")
	if err := c.MergeFastForwardOnly(context.Background(), loc, previewed); err != nil {
		t.Fatal(err)
	}
	if head := tu.Git(t, clone, "rev-parse", "HEAD"); head != previewed {
		t.Fatalf("HEAD = %s, want the previewed commit %s", head, previewed)
	}
}

func TestInspectReadsLocalUpstreamCommit(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Git(t, repo, "checkout", "-q", "-b", "topic")
	tu.Git(t, repo, "branch", "-q", "--set-upstream-to=main")
	tu.Git(t, repo, "checkout", "-q", "main")
	tu.Commit(t, repo, "m.txt", "m\n", "main moves")
	tu.Git(t, repo, "checkout", "-q", "topic")
	loc := validate(t, c, repo)
	want := tu.Git(t, repo, "rev-parse", "main")
	for _, branches := range []bool{true, false} {
		in, err := c.Inspect(context.Background(), loc, git.InspectOptions{Branches: branches})
		if err != nil {
			t.Fatal(err)
		}
		if u := in.Upstream.Value; u.Ref != "main" || u.Behind != 1 || u.CommitID != want {
			t.Fatalf("branches=%v: upstream = %+v, want commit %s", branches, u, want)
		}
	}
}

func TestFastForwardKeepsIgnoredFiles(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Commit(t, origin, ".gitignore", "local.conf\n", "ignore local.conf")
	tu.Git(t, base, "clone", "-q", origin, "clone")
	clone := filepath.Join(base, "clone")
	loc := validate(t, c, clone)

	tu.WriteFile(t, filepath.Join(origin, "local.conf"), "upstream\n")
	tu.Git(t, origin, "add", "-f", "local.conf")
	tu.Git(t, origin, "commit", "-q", "-m", "track local.conf")
	tu.WriteFile(t, filepath.Join(clone, "local.conf"), "local\n")
	if err := c.Fetch(context.Background(), loc, git.FetchOptions{}); err != nil {
		t.Fatal(err)
	}
	head := tu.Git(t, clone, "rev-parse", "HEAD")
	if err := c.MergeFastForwardOnly(context.Background(), loc, inspect(t, c, loc).Upstream.Value.CommitID); err == nil {
		t.Fatal("a fast-forward that overwrites an ignored file must fail")
	}
	if got, _ := os.ReadFile(filepath.Join(clone, "local.conf")); string(got) != "local\n" {
		t.Fatalf("ignored file was overwritten: %q", got)
	}
	if tu.Git(t, clone, "rev-parse", "HEAD") != head {
		t.Fatal("HEAD changed although the merge was rejected")
	}
}

// TestFastForwardLeavesSubmodulesBehind verifies that a fast-forward that
// moves a submodule leaves it at its old commit and that the inspection
// reports this as a submodule commit, not only as a modified file.
func TestFastForwardLeavesSubmodulesBehind(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	base := tu.Canonical(t, t.TempDir())
	lib := tu.InitRepo(t, filepath.Join(base, "lib"))
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Git(t, origin, "-c", "protocol.file.allow=always", "submodule", "add", "-q", lib, "lib")
	tu.Git(t, origin, "commit", "-q", "-m", "add lib")
	tu.Git(t, base, "-c", "protocol.file.allow=always", "clone", "-q", "--recurse-submodules", origin, "clone")
	clone := filepath.Join(base, "clone")
	loc := validate(t, c, clone)

	tu.Commit(t, lib, "l.txt", "l\n", "lib moves")
	tu.Git(t, filepath.Join(origin, "lib"), "pull", "-q", "origin", "HEAD")
	tu.Git(t, origin, "commit", "-q", "-am", "bump lib")
	if err := c.Fetch(context.Background(), loc, git.FetchOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := c.MergeFastForwardOnly(context.Background(), loc, inspect(t, c, loc).Upstream.Value.CommitID); err != nil {
		t.Fatal(err)
	}
	if w := inspect(t, c, loc).Worktree.Value; w.SubmoduleCommits != 1 || w.Modified != 1 || w.Staged != 0 {
		t.Fatalf("worktree = %+v, want one submodule commit", w)
	}
}

// submoduleFixture returns a repository with the submodule lib, whose
// file l.txt is committed. Its paths, which the configuration of the
// submodule contains, avoid the words of the test names, such as filter.
func submoduleFixture(t *testing.T) (repo, sub string) {
	t.Helper()
	tu.IsolateGit(t)
	base, err := os.MkdirTemp("", "hq")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	base = tu.Canonical(t, base)
	lib := tu.InitRepo(t, filepath.Join(base, "lib"))
	tu.Commit(t, lib, "l.txt", "l\n", "lib")
	repo = tu.InitRepo(t, filepath.Join(base, "repo"))
	tu.Git(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", lib, "lib")
	tu.Git(t, repo, "commit", "-q", "-m", "add lib")
	return repo, filepath.Join(repo, "lib")
}

func TestInspectionRejectsSubmodulesBeyondMaxDepth(t *testing.T) {
	tu.IsolateGit(t)
	// Like submoduleFixture, the paths avoid the words of the test name,
	// such as submodule, which would make the inspection read the
	// configuration of every submodule with Git.
	base, err := os.MkdirTemp("", "hq")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	base = tu.Canonical(t, base)
	child := tu.InitRepo(t, filepath.Join(base, "level-0"))
	tu.Commit(t, child, "f", "leaf\n", "leaf")
	for i := 1; i <= 9; i++ {
		parent := tu.InitRepo(t, filepath.Join(base, fmt.Sprintf("level-%d", i)))
		tu.Git(t, parent, "-c", "protocol.file.allow=always", "submodule", "add", "-q", child, "child")
		tu.Git(t, parent, "commit", "-q", "-m", "add child")
		child = parent
	}
	tu.Git(t, child, "-c", "protocol.file.allow=always", "submodule", "update", "--init", "--recursive")
	c := git.New("git")
	_, err = c.Inspect(context.Background(), validate(t, c, child), git.InspectOptions{})
	if err == nil || !strings.Contains(err.Error(), "nested too deeply") {
		t.Fatalf("inspection error = %v, want max submodule depth", err)
	}
}

// TestInspectionIgnoresSubmoduleFilters checks that git status does not run
// a clean filter that the configuration of a submodule defines, also for a
// submodule that .gitmodules does not list.
func TestInspectionIgnoresSubmoduleFilters(t *testing.T) {
	for _, listed := range []bool{true, false} {
		t.Run(fmt.Sprintf("listed=%v", listed), func(t *testing.T) {
			repo, sub := submoduleFixture(t)
			if !listed {
				tu.Git(t, repo, "rm", "-q", "--cached", ".gitmodules")
				tu.Git(t, repo, "commit", "-q", "-m", "unlist lib")
				if err := os.Remove(filepath.Join(repo, ".gitmodules")); err != nil {
					t.Fatal(err)
				}
			}
			filter, ran := filterProgram(t)
			// The filter is defined in a file that the configuration of the
			// submodule includes; its path contains no word of a filter
			// setting.
			extra, err := os.MkdirTemp("", "hq")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(extra) })
			included := filepath.Join(extra, "extra")
			tu.Git(t, "", "config", "--file", included, "filter.sub.clean", filter)
			tu.Git(t, "", "config", "--file", included, "filter.sub.required", "true")
			tu.Git(t, sub, "config", "include.path", included)
			tu.WriteFile(t, filepath.Join(tu.Git(t, sub, "rev-parse", "--absolute-git-dir"), "info", "attributes"), "* filter=sub\n")
			touchOld(t, filepath.Join(sub, "l.txt"))
			c := git.New("git")

			in := inspect(t, c, validate(t, c, repo))
			assertNotRun(t, ran, "the inspection")
			if !in.Worktree.Value.Clean() {
				t.Errorf("worktree = %+v, want clean", in.Worktree.Value)
			}
		})
	}
}

// TestInspectionReportsChangedSubmodules checks that a submodule with
// changes still counts as modified, as git status reports it, and that the
// ignore settings of the submodule apply.
func TestInspectionReportsChangedSubmodules(t *testing.T) {
	tests := []struct {
		name   string
		change func(t *testing.T, repo, sub string)
		opts   git.InspectOptions
		want   domain.WorktreeState
		// changes are the listed entries, as git status --short shows them.
		changes []string
	}{
		{"modified file", func(t *testing.T, repo, sub string) {
			tu.WriteFile(t, filepath.Join(sub, "l.txt"), "changed\n")
		}, git.InspectOptions{}, domain.WorktreeState{Modified: 1}, []string{".M lib [submodule]"}},
		{"untracked file", func(t *testing.T, repo, sub string) {
			tu.WriteFile(t, filepath.Join(sub, "new"), "new\n")
		}, git.InspectOptions{}, domain.WorktreeState{Modified: 1}, []string{".M lib [submodule]"}},
		{"untracked file, untracked files not read", func(t *testing.T, repo, sub string) {
			tu.WriteFile(t, filepath.Join(sub, "new"), "new\n")
		}, git.InspectOptions{Untracked: domain.UntrackedNo}, domain.WorktreeState{}, nil},
		{"moved and modified", func(t *testing.T, repo, sub string) {
			tu.Commit(t, sub, "m.txt", "m\n", "move")
			tu.WriteFile(t, filepath.Join(sub, "l.txt"), "changed\n")
		}, git.InspectOptions{}, domain.WorktreeState{Modified: 1}, []string{".M lib [submodule]"}},
		{"moved only", func(t *testing.T, repo, sub string) {
			tu.Commit(t, sub, "m.txt", "m\n", "move")
		}, git.InspectOptions{}, domain.WorktreeState{Modified: 1, SubmoduleCommits: 1}, []string{".M lib [submodule]"}},
		{"modified, ignore=dirty in .gitmodules", func(t *testing.T, repo, sub string) {
			tu.Git(t, repo, "config", "--file", ".gitmodules", "submodule.lib.ignore", "dirty")
			tu.Git(t, repo, "commit", "-q", "-am", "ignore dirty")
			tu.WriteFile(t, filepath.Join(sub, "l.txt"), "changed\n")
		}, git.InspectOptions{}, domain.WorktreeState{}, nil},
		{"untracked file, ignore=untracked in the configuration", func(t *testing.T, repo, sub string) {
			tu.Git(t, repo, "config", "submodule.lib.ignore", "untracked")
			tu.WriteFile(t, filepath.Join(sub, "new"), "new\n")
		}, git.InspectOptions{}, domain.WorktreeState{}, nil},
		{"moved and staged, ignore=all", func(t *testing.T, repo, sub string) {
			tu.Git(t, repo, "config", "submodule.lib.ignore", "all")
			tu.Commit(t, sub, "m.txt", "m\n", "move")
			tu.Git(t, repo, "add", "lib")
		}, git.InspectOptions{}, domain.WorktreeState{Staged: 1}, []string{"M. lib [submodule]"}},
		{"moved and modified, ignore=all", func(t *testing.T, repo, sub string) {
			tu.Git(t, repo, "config", "submodule.lib.ignore", "all")
			tu.Commit(t, sub, "m.txt", "m\n", "move")
			tu.WriteFile(t, filepath.Join(sub, "l.txt"), "changed\n")
		}, git.InspectOptions{}, domain.WorktreeState{}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo, sub := submoduleFixture(t)
			tc.change(t, repo, sub)
			c := git.New("git")
			in, err := c.Inspect(context.Background(), validate(t, c, repo), tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			got := in.Worktree.Value
			got.UntrackedChecked = false
			if got != tc.want {
				t.Errorf("worktree = %+v, want %+v (git status: %s)", got, tc.want,
					tu.Git(t, repo, "status", "--porcelain=v2"))
			}
			if changes := listedChanges(in); !slices.Equal(changes, tc.changes) {
				t.Errorf("changes = %q, want %q", changes, tc.changes)
			}
		})
	}
}

// listedChanges renders the listed changes of in as "XY path", marking
// submodules.
func listedChanges(in domain.Inspection) []string {
	var out []string
	for _, c := range in.Changes.Value.Entries {
		l := string([]byte{c.Index, c.Worktree}) + " " + c.Path
		if c.Submodule {
			l += " [submodule]"
		}
		out = append(out, l)
	}
	return out
}

// countingGit returns a client whose Git executable logs one line per process
// and then runs the real Git, and a function that returns and resets the count.
func countingGit(t *testing.T) (*git.Client, func() int) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	exe := filepath.Join(dir, "git")
	script := fmt.Sprintf("#!/bin/sh\necho x >> '%s'\nexec '%s' \"$@\"\n", log, real)
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return git.New(exe), func() int {
		data, _ := os.ReadFile(log)
		os.Remove(log)
		return strings.Count(string(data), "\n")
	}
}

// TestProcessBudget guards the cost model in
// docs/adr/0008-compatibility-performance-and-testing.md: one validation
// process per candidate, and three processes per inspection, four
// for a detached HEAD, and one more for the stash count if the Git version is
// older than 2.35 or unknown; a submodule adds the costs of ADR 0082. Startup time grows with the number of
// processes, so this replaces a wall-clock measurement that depends on the
// machine.
func TestProcessBudget(t *testing.T) {
	tu.IsolateGit(t)
	c, processes := countingGit(t)
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Git(t, base, "clone", "-q", origin, "clone")
	clone := filepath.Join(base, "clone")
	tu.Git(t, clone, "branch", "feature")

	loc := validate(t, c, clone)
	if n := processes(); n != 1 {
		t.Fatalf("validation started %d processes, want 1", n)
	}
	if _, err := c.Inspect(context.Background(), loc, git.InspectOptions{Branches: true}); err != nil {
		t.Fatal(err)
	}
	if n := processes(); n != 4 {
		t.Fatalf("inspection without a known Git version started %d processes, want 4", n)
	}
	version, err := c.CheckVersion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	processes()
	want := 3
	if !version.AtLeast(git.Version{Major: 2, Minor: 35}) {
		want++
	}
	for _, branches := range []bool{true, false} {
		if _, err := c.Inspect(context.Background(), loc, git.InspectOptions{Branches: branches}); err != nil {
			t.Fatal(err)
		}
		if n := processes(); n != want {
			t.Fatalf("inspection with Git %s (branches=%v) started %d processes, want %d", version, branches, n, want)
		}
	}
	tu.Git(t, clone, "checkout", "-q", "--detach")
	if _, err := c.Inspect(context.Background(), loc, git.InspectOptions{Branches: true}); err != nil {
		t.Fatal(err)
	}
	if n := processes(); n != want+1 {
		t.Fatalf("inspection of a detached HEAD with Git %s started %d processes, want %d", version, n, want+1)
	}

	// A submodule costs one process for .gitmodules and one for its status;
	// its configuration is read with Git only if it can define a filter.
	repo, sub := submoduleFixture(t)
	loc = validate(t, c, repo)
	processes()
	if _, err := c.Inspect(context.Background(), loc, git.InspectOptions{}); err != nil {
		t.Fatal(err)
	}
	if n := processes(); n != want+2 {
		t.Fatalf("inspection of a repository with a submodule with Git %s started %d processes, want %d", version, n, want+2)
	}
	tu.Git(t, sub, "config", "filter.sub.clean", "cat")
	if _, err := c.Inspect(context.Background(), loc, git.InspectOptions{}); err != nil {
		t.Fatal(err)
	}
	if n := processes(); n != want+3 {
		t.Fatalf("inspection of a repository with a submodule with a filter with Git %s started %d processes, want %d", version, n, want+3)
	}
}

func TestFetchFailureCapturesStderr(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Git(t, repo, "remote", "add", "origin", filepath.Join(t.TempDir(), "does-not-exist"))
	err := c.Fetch(context.Background(), validate(t, c, repo), git.FetchOptions{})
	if err == nil || git.Stderr(err) == "" || git.ExitCode(err) == nil {
		t.Fatalf("err=%v stderr=%q", err, git.Stderr(err))
	}
}

// sshScript installs a fake ssh command and returns the remote URL that uses it.
func sshScript(t *testing.T, repo, body string) {
	t.Helper()
	script := filepath.Join(t.TempDir(), "fake-ssh")
	tu.WriteFile(t, script, "#!/bin/sh\n"+body)
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSH_COMMAND", script)
	tu.Git(t, repo, "remote", "add", "origin", "ssh://example.invalid/repo.git")
}

func TestFetchCannotPromptOnTerminal(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	marker := filepath.Join(t.TempDir(), "opened-tty")
	sshScript(t, repo, "if exec 3<>/dev/tty; then echo yes > "+marker+"; read answer <&3; fi\necho 'cannot prompt' >&2\nexit 255\n")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := time.Now()
	err := c.Fetch(ctx, validate(t, c, repo), git.FetchOptions{})
	if err == nil {
		t.Fatal("fetch must fail")
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("fetch waited for a prompt")
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("the child process could open /dev/tty")
	}
	if strings.TrimSpace(git.Stderr(err)) == "" {
		t.Fatal("stderr must be captured")
	}
}

func TestTimeoutTerminatesProcessGroup(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	pidFile := filepath.Join(t.TempDir(), "pid")
	sshScript(t, repo, "sleep 60 &\necho $! > "+pidFile+"\nwait\n")

	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := c.Fetch(ctx, validate(t, c, repo), git.FetchOptions{}); err == nil {
		t.Fatal("fetch must fail on timeout")
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("timeout was not enforced")
	}
	if pid := tu.ReadPID(t, pidFile); !tu.Gone(pid, 5*time.Second) {
		t.Fatalf("grandchild process %d survived the timeout", pid)
	}
}

// pinnedBehindFixture returns a clone that has feature checked out while
// main is behind origin/main because a second clone pushed to the server.
func pinnedBehindFixture(t *testing.T) string {
	t.Helper()
	tu.IsolateGit(t)
	dir := tu.Canonical(t, t.TempDir())
	up := filepath.Join(dir, "up.git")
	tu.Git(t, "", "init", "-q", "--bare", up)
	clone := filepath.Join(dir, "clone")
	tu.Git(t, "", "clone", "-q", up, clone)
	tu.Commit(t, clone, "a", "a\n", "init")
	tu.Git(t, clone, "push", "-q", "-u", "origin", "main")
	tu.Git(t, clone, "switch", "-q", "-c", "feature")
	other := filepath.Join(dir, "other")
	tu.Git(t, "", "clone", "-q", up, other)
	tu.Commit(t, other, "b", "b\n", "upstream change")
	tu.Git(t, other, "push", "-q", "origin", "main")
	tu.Git(t, clone, "fetch", "-q")
	return clone
}

func TestReadBranchTip(t *testing.T) {
	clone := pinnedBehindFixture(t)
	c := git.New("git")
	loc := validate(t, c, clone)
	ctx := context.Background()

	tip, err := c.ReadBranchTip(ctx, loc, "main", "refs/remotes/origin/main")
	if err != nil {
		t.Fatal(err)
	}
	want := git.BranchTip{CommitID: tu.Git(t, clone, "rev-parse", "main"), Upstream: "refs/remotes/origin/main",
		UpstreamID: tu.Git(t, clone, "rev-parse", "origin/main")}
	if tip != want {
		t.Fatalf("main = %+v, want %+v", tip, want)
	}
	// Only the planned upstream is read; another one is reported without
	// its commit, so that the caller notices the change.
	tu.Git(t, clone, "update-ref", "refs/remotes/origin/other", "origin/main")
	if tip, err := c.ReadBranchTip(ctx, loc, "main", "refs/remotes/origin/other"); err != nil ||
		tip.Upstream != "refs/remotes/origin/main" || tip.UpstreamID != "" {
		t.Fatalf("another planned upstream = %+v %v", tip, err)
	}
	if tip, err := c.ReadBranchTip(ctx, loc, "feature", ""); err != nil || tip.Worktree != clone || tip.Upstream != "" {
		t.Fatalf("feature = %+v %v", tip, err)
	}
	if tip, err := c.ReadBranchTip(ctx, loc, "missing", "refs/remotes/origin/main"); err != nil || tip != (git.BranchTip{}) {
		t.Fatalf("missing = %+v %v", tip, err)
	}
	tu.Git(t, clone, "branch", "--track", "old", "origin/main")
	tu.Git(t, clone, "update-ref", "-d", "refs/remotes/origin/main")
	if tip, err := c.ReadBranchTip(ctx, loc, "old", "refs/remotes/origin/main"); err != nil || tip.Upstream != "refs/remotes/origin/main" || tip.UpstreamID != "" {
		t.Fatalf("gone upstream = %+v %v", tip, err)
	}
	tu.Git(t, clone, "branch", "--track", "local", "main")
	if tip, err := c.ReadBranchTip(ctx, loc, "local", "refs/heads/main"); err != nil || tip.Upstream != "refs/heads/main" || tip.UpstreamID != "" {
		t.Fatalf("local upstream = %+v %v", tip, err)
	}
}

// TestReadsReportAliases checks that the inspection and the recheck of a
// fast-forward name the ref that a symbolic branch points to: its worktree
// is empty even if that branch is checked out.
func TestReadsReportAliases(t *testing.T) {
	clone := pinnedBehindFixture(t)
	tu.Git(t, clone, "symbolic-ref", "refs/heads/alias", "refs/heads/feature")
	c := git.New("git")
	loc := validate(t, c, clone)
	ctx := context.Background()
	in, err := c.Inspect(ctx, loc, git.InspectOptions{Branches: true})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, b := range in.Branches.Value {
		got[b.Name] = b.AliasOf
	}
	want := map[string]string{"alias": "refs/heads/feature", "feature": "", "main": ""}
	if !maps.Equal(got, want) {
		t.Errorf("inspected aliases = %q, want %q", got, want)
	}
	for name, target := range want {
		if tip, err := c.ReadBranchTip(ctx, loc, name, ""); err != nil || tip.AliasOf != target {
			t.Errorf("tip of %s = %+v %v, want the alias target %q", name, tip, err, target)
		}
	}
}

func TestReadBranchTipReportsRebaseInLinkedWorktree(t *testing.T) {
	clone := pinnedBehindFixture(t)
	c := git.New("git")
	loc := validate(t, c, clone)
	wt := filepath.Join(filepath.Dir(clone), "wt")
	tu.Git(t, clone, "worktree", "add", "-q", "-b", "side", wt, "main")
	tu.Commit(t, wt, "s", "s\n", "side one")
	if out, err := tu.TryGit(wt, "rebase", "-x", "false", "HEAD~1"); err == nil {
		t.Fatalf("the rebase must stop: %s", out)
	}
	tip, err := c.ReadBranchTip(context.Background(), loc, "main", "refs/remotes/origin/main")
	if err != nil || tip.InProgress != domain.Rebasing {
		t.Fatalf("tip = %+v %v", tip, err)
	}
}

func TestFastForwardBranchLeavesWorktreeAlone(t *testing.T) {
	clone := pinnedBehindFixture(t)
	c := git.New("git")
	loc := validate(t, c, clone)
	tu.WriteFile(t, filepath.Join(clone, "a"), "changed\n")
	tu.WriteFile(t, filepath.Join(clone, "staged"), "s\n")
	tu.Git(t, clone, "add", "staged")
	before := tu.Git(t, clone, "status", "--porcelain=v2", "--branch")
	from, to := tu.Git(t, clone, "rev-parse", "main"), tu.Git(t, clone, "rev-parse", "origin/main")

	if err := c.FastForwardBranch(context.Background(), loc, "main", from, to); err != nil {
		t.Fatal(err)
	}
	if got := tu.Git(t, clone, "rev-parse", "main"); got != to {
		t.Fatalf("main = %s, want %s", got, to)
	}
	if after := tu.Git(t, clone, "status", "--porcelain=v2", "--branch"); after != before {
		t.Fatalf("status changed:\n%s\n---\n%s", before, after)
	}
	if head := tu.Git(t, clone, "symbolic-ref", "HEAD"); head != "refs/heads/feature" {
		t.Fatalf("HEAD = %s", head)
	}
	if msg := tu.Git(t, clone, "reflog", "-1", "--format=%gs", "main"); msg != "headquarters: fast-forward" {
		t.Fatalf("reflog = %q", msg)
	}
}

func TestFastForwardBranchRefusesDivergedBranch(t *testing.T) {
	clone := pinnedBehindFixture(t)
	c := git.New("git")
	loc := validate(t, c, clone)
	tu.Git(t, clone, "switch", "-q", "main")
	tu.Commit(t, clone, "local", "l\n", "local work")
	tu.Git(t, clone, "switch", "-q", "feature")
	from, to := tu.Git(t, clone, "rev-parse", "main"), tu.Git(t, clone, "rev-parse", "origin/main")

	err := c.FastForwardBranch(context.Background(), loc, "main", from, to)
	if !errors.Is(err, git.ErrNotFastForward) {
		t.Fatalf("err = %v", err)
	}
	if got := tu.Git(t, clone, "rev-parse", "main"); got != from {
		t.Fatal("a diverged branch must not move")
	}
}

func TestFastForwardBranchChecksTheCommit(t *testing.T) {
	clone := pinnedBehindFixture(t)
	c := git.New("git")
	loc := validate(t, c, clone)
	from, to := tu.Git(t, clone, "rev-parse", "main"), tu.Git(t, clone, "rev-parse", "origin/main")
	// Another tool moves main after it was read.
	tu.Git(t, clone, "branch", "-f", "main", to)

	if err := c.FastForwardBranch(context.Background(), loc, "main", from, to); err == nil {
		t.Fatal("a branch that moved since it was read must not be updated")
	}
	if got := tu.Git(t, clone, "rev-parse", "main"); got != to {
		t.Fatalf("main = %s", got)
	}
}

func TestFastForwardBranchRejectsInvalidArguments(t *testing.T) {
	clone := pinnedBehindFixture(t)
	c := git.New("git")
	loc := validate(t, c, clone)
	from, to := tu.Git(t, clone, "rev-parse", "main"), tu.Git(t, clone, "rev-parse", "origin/main")
	for _, args := range [][3]string{{"", from, to}, {"-f", from, to}, {"main", "main", to}, {"main", from, "origin/main"}} {
		if err := c.FastForwardBranch(context.Background(), loc, args[0], args[1], args[2]); err == nil {
			t.Errorf("FastForwardBranch%q must be rejected", args)
		}
	}
	if got := tu.Git(t, clone, "rev-parse", "main"); got != from {
		t.Fatal("main must not move")
	}
}

// TestInspectReportsUnreadableFetchTime checks that a fetch time that
// cannot be read, unlike a missing FETCH_HEAD, fails the inspection instead
// of looking like a repository that was never fetched (ADR 0080).
func TestInspectReportsUnreadableFetchTime(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	loc := validate(t, c, repo)
	if in := inspect(t, c, loc); !in.FetchHead.Valid || in.FetchHead.Value != nil {
		t.Fatalf("never fetched: fetch head = %+v, want known and nil", in.FetchHead)
	}
	// A path below a regular file cannot be checked: stat fails with ENOTDIR.
	loc.Markers.FetchHead = filepath.Join(repo, "README", "FETCH_HEAD")
	in, err := c.Inspect(context.Background(), loc, git.InspectOptions{})
	if err == nil || !strings.Contains(err.Error(), "fetch time") {
		t.Fatalf("err = %v, want a failed read of the fetch time", err)
	}
	if in.FetchHead.Valid || !in.Head.Valid || !in.Worktree.Valid {
		t.Fatalf("fetch head = %+v, head valid %v, worktree valid %v; want only the fetch time unknown",
			in.FetchHead, in.Head.Valid, in.Worktree.Valid)
	}
}

// TestInspectTellsAnIncompleteFetch checks with real fetches that a failed
// one is told from a successful one, also from one without news, and that a
// repository without commits is not taken for failed, since the fetch of a
// remote without commits looks the same.
func TestInspectTellsAnIncompleteFetch(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	base := tu.Canonical(t, t.TempDir())
	origin := tu.InitRepo(t, filepath.Join(base, "origin"))
	tu.Git(t, base, "clone", "-q", origin, "clone")
	clone := filepath.Join(base, "clone")
	incomplete := func(dir string) bool {
		t.Helper()
		r := domain.Repository{Inspection: inspect(t, c, validate(t, c, dir))}
		r.LastFetch, r.LastFetchEmpty = r.FetchHead, r.FetchHeadEmpty
		return r.FetchIncomplete()
	}
	if incomplete(clone) {
		t.Error("a clone that was never fetched has no incomplete fetch")
	}
	for _, name := range []string{"first", "without news"} {
		tu.Git(t, clone, "fetch", "-q", "--all")
		if incomplete(clone) {
			t.Errorf("fetch %s: a successful fetch must be complete", name)
		}
	}
	tu.Git(t, clone, "remote", "set-url", "origin", filepath.Join(base, "missing"))
	if err := c.Fetch(context.Background(), validate(t, c, clone), git.FetchOptions{}); err == nil {
		t.Fatal("the fetch of a missing remote must fail")
	}
	if !incomplete(clone) {
		t.Error("a failed fetch must be incomplete")
	}

	tu.Git(t, base, "init", "-q", "--bare", "empty.git")
	tu.Git(t, base, "clone", "-q", "empty.git", "unborn")
	unborn := filepath.Join(base, "unborn")
	tu.Git(t, unborn, "fetch", "-q", "--all")
	if incomplete(unborn) {
		t.Error("the fetch of a remote without commits must not look failed")
	}
}

// TestInspectionOfAnUnbornBranchWhoseUpstreamExists checks a clone of an
// empty remote to which someone else pushed: its branch has no commits, and
// its upstream exists after the fetch, so it is not gone.
func TestInspectionOfAnUnbornBranchWhoseUpstreamExists(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	tu.Git(t, base, "init", "-q", "--bare", "-b", "main", "up.git")
	tu.Git(t, base, "clone", "-q", "up.git", "unborn")
	tu.Git(t, base, "clone", "-q", "up.git", "other")
	tu.Commit(t, filepath.Join(base, "other"), "a", "a\n", "first")
	tu.Git(t, filepath.Join(base, "other"), "push", "-q", "origin", "HEAD:main")
	unborn := filepath.Join(base, "unborn")
	tu.Git(t, unborn, "fetch", "-q")
	c := git.New("git")

	in := inspect(t, c, validate(t, c, unborn))
	if h, u := in.Head.Value, in.Upstream.Value; !h.Unborn || !u.Configured || u.Gone {
		t.Errorf("head = %+v, upstream = %+v, want unborn with an upstream that is not gone", h, u)
	}
}

func TestSwitchBranch(t *testing.T) {
	clone := pinnedBehindFixture(t)
	c := git.New("git")
	hook, marker := markerProgram(t)
	tu.Git(t, clone, "config", "core.fsmonitor", hook)
	loc := validate(t, c, clone)
	tu.WriteFile(t, filepath.Join(clone, "untracked"), "u\n")

	if err := c.SwitchBranch(context.Background(), loc, "main"); err != nil {
		t.Fatal(err)
	}
	if head := tu.Git(t, clone, "symbolic-ref", "HEAD"); head != "refs/heads/main" {
		t.Fatalf("HEAD = %s", head)
	}
	if got, _ := os.ReadFile(filepath.Join(clone, "untracked")); string(got) != "u\n" {
		t.Fatalf("untracked file = %q", got)
	}
	assertNotRun(t, marker, "the switch")
}

func TestSwitchBranchKeepsIgnoredFiles(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, ".gitignore", "local.conf\n", "ignore local.conf")
	tu.Git(t, repo, "branch", "feature")
	tu.WriteFile(t, filepath.Join(repo, "local.conf"), "tracked\n")
	tu.Git(t, repo, "add", "-f", "local.conf")
	tu.Git(t, repo, "commit", "-q", "-m", "track local.conf")
	tu.Git(t, repo, "switch", "-q", "feature")
	tu.WriteFile(t, filepath.Join(repo, "local.conf"), "local\n")
	loc := validate(t, c, repo)

	if err := c.SwitchBranch(context.Background(), loc, "main"); err == nil {
		t.Fatal("a switch that overwrites an ignored file must fail")
	}
	if got, _ := os.ReadFile(filepath.Join(repo, "local.conf")); string(got) != "local\n" {
		t.Fatalf("ignored file was overwritten: %q", got)
	}
	if head := tu.Git(t, repo, "symbolic-ref", "HEAD"); head != "refs/heads/feature" {
		t.Fatalf("HEAD = %s", head)
	}
}

func TestSwitchBranchLeavesSubmodulesBehind(t *testing.T) {
	repo, sub := submoduleFixture(t)
	c := git.New("git")
	tu.Git(t, repo, "branch", "feature")
	before := tu.Git(t, sub, "rev-parse", "HEAD")
	tu.Commit(t, sub, "m.txt", "m\n", "lib moves")
	tu.Git(t, repo, "commit", "-q", "-am", "bump lib")
	tu.Git(t, repo, "-c", "protocol.file.allow=always", "switch", "-q", "--recurse-submodules", "feature")
	tu.Git(t, repo, "config", "submodule.recurse", "true")
	loc := validate(t, c, repo)

	if err := c.SwitchBranch(context.Background(), loc, "main"); err != nil {
		t.Fatal(err)
	}
	if head := tu.Git(t, repo, "symbolic-ref", "HEAD"); head != "refs/heads/main" {
		t.Fatalf("HEAD = %s", head)
	}
	if got := tu.Git(t, sub, "rev-parse", "HEAD"); got != before {
		t.Fatalf("submodule moved to %s, want %s", got, before)
	}
}

func TestSwitchBranchDoesNotCreateBranches(t *testing.T) {
	clone := pinnedBehindFixture(t)
	c := git.New("git")
	loc := validate(t, c, clone)
	tu.Git(t, clone, "update-ref", "refs/remotes/origin/remote-only", "origin/main")

	if err := c.SwitchBranch(context.Background(), loc, "remote-only"); err == nil {
		t.Fatal("a switch to a branch that exists only on the remote must fail")
	}
	if out, err := tu.TryGit(clone, "rev-parse", "--verify", "-q", "refs/heads/remote-only"); err == nil {
		t.Fatalf("the switch created a branch: %s", out)
	}
	for _, name := range []string{"", "-f", "--detach"} {
		if err := c.SwitchBranch(context.Background(), loc, name); err == nil {
			t.Errorf("SwitchBranch(%q) must be rejected", name)
		}
	}
	if head := tu.Git(t, clone, "symbolic-ref", "HEAD"); head != "refs/heads/feature" {
		t.Fatalf("HEAD = %s", head)
	}
}

// diffText reads the diff of the entry for path in the status of repo.
func diffText(t *testing.T, c *git.Client, repo, path string) domain.Diff {
	t.Helper()
	loc := validate(t, c, repo)
	in, err := c.Inspect(context.Background(), loc, git.InspectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range in.Changes.Value.Entries {
		if ch.Path == path {
			d, err := c.FileDiff(context.Background(), loc, ch, in.Head.Value.Unborn)
			if err != nil {
				t.Fatalf("diff of %q: %v", path, err)
			}
			return d
		}
	}
	t.Fatalf("no change for %q in %+v", path, in.Changes.Value.Entries)
	return domain.Diff{}
}

// TestFileDiff checks the diff of every kind of changed entry against HEAD,
// also for paths with spaces, a leading dash, and pathspec magic.
func TestFileDiff(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	names := []string{"a.txt", "with space.txt", "-dash.txt", ":(top)x", "old.txt"}
	for _, name := range names {
		tu.WriteFile(t, filepath.Join(repo, name), "line one\n")
	}
	tu.WriteFile(t, filepath.Join(repo, "bin.dat"), "\x00\x01\x02")
	tu.Git(t, repo, append([]string{"--literal-pathspecs", "add", "--", "bin.dat"}, names...)...)
	tu.Git(t, repo, "commit", "-q", "-m", "add files")
	for _, name := range []string{"a.txt", "with space.txt", "-dash.txt", ":(top)x"} {
		tu.WriteFile(t, filepath.Join(repo, name), "line one\nline two\n")
	}
	tu.WriteFile(t, filepath.Join(repo, "bin.dat"), "\x00\x01\x03")
	tu.Git(t, repo, "mv", "old.txt", "new.txt")
	tu.WriteFile(t, filepath.Join(repo, "untracked.txt"), "fresh\n")
	tu.WriteFile(t, filepath.Join(repo, "dir", "inner.txt"), "inner\n")
	index, err := os.Stat(filepath.Join(repo, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"a.txt", "with space.txt", "-dash.txt", ":(top)x"} {
		if d := diffText(t, c, repo, name); !slices.Contains(d.Lines, "+line two") || d.Unread != "" {
			t.Errorf("%q: diff %q, unread %q", name, d.Lines, d.Unread)
		}
	}
	if d := diffText(t, c, repo, "new.txt"); !slices.Contains(d.Lines, "rename from old.txt") || !slices.Contains(d.Lines, "rename to new.txt") {
		t.Errorf("a rename must be shown as one: %q", d.Lines)
	}
	if d := diffText(t, c, repo, "untracked.txt"); !slices.Contains(d.Lines, "+fresh") {
		t.Errorf("an untracked file must be shown as added: %q", d.Lines)
	}
	if d := diffText(t, c, repo, "dir/"); d.Unread == "" || len(d.Lines) != 0 {
		t.Errorf("an untracked directory has no diff: %q, unread %q", d.Lines, d.Unread)
	}
	if d := diffText(t, c, repo, "bin.dat"); !d.Binary {
		t.Errorf("a binary file must be named as such: %+v", d)
	}
	if after, err := os.Stat(filepath.Join(repo, ".git", "index")); err != nil || !after.ModTime().Equal(index.ModTime()) {
		t.Errorf("reading diffs must not write the index: %v", err)
	}

	unborn := filepath.Join(tu.Canonical(t, t.TempDir()), "unborn")
	tu.Git(t, "", "init", "-q", unborn)
	tu.WriteFile(t, filepath.Join(unborn, "first.txt"), "first\n")
	tu.Git(t, unborn, "add", "first.txt")
	if d := diffText(t, c, unborn, "first.txt"); !slices.Contains(d.Lines, "+first") {
		t.Errorf("a file of an unborn HEAD must be shown as added: %q", d.Lines)
	}
}

// TestFileDiffIsLimited checks that a long diff is cut at
// domain.MaxDiffLines and says so.
func TestFileDiffIsLimited(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, "long.txt", "start\n", "add long")
	tu.WriteFile(t, filepath.Join(repo, "long.txt"), strings.Repeat("added line\n", domain.MaxDiffLines+100))
	if d := diffText(t, c, repo, "long.txt"); len(d.Lines) != domain.MaxDiffLines || !d.Truncated {
		t.Errorf("lines %d, truncated %v; want %d and truncated", len(d.Lines), d.Truncated, domain.MaxDiffLines)
	}
	// Few, long lines reach the size limit first; the line cut off at the
	// limit is dropped.
	line := strings.Repeat("x", 4095)
	tu.WriteFile(t, filepath.Join(repo, "wide.txt"), strings.Repeat(line+"\n", 300))
	d := diffText(t, c, repo, "wide.txt")
	size := 0
	for _, l := range d.Lines {
		size += len(l) + 1
	}
	if !d.Truncated || size > domain.MaxDiffBytes || d.Lines[len(d.Lines)-1] != "+"+line {
		t.Errorf("truncated %v, %d bytes, last line of %d bytes; want at most %d bytes of whole lines",
			d.Truncated, size, len(d.Lines[len(d.Lines)-1]), domain.MaxDiffBytes)
	}
}

// TestFileDiffIgnoresRepositoryPrograms checks that the diff runs no
// external diff, textconv driver, or pager of the repository
// configuration.
func TestFileDiffIgnoresRepositoryPrograms(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, "a.txt", "a\n", "add a")
	program, marker := markerProgram(t)
	for _, kv := range [][2]string{{"diff.external", program}, {"core.pager", program}, {"pager.diff", program},
		{"diff.conv.textconv", program}, {"diff.conv.command", program}} {
		tu.Git(t, repo, "config", kv[0], kv[1])
	}
	tu.WriteFile(t, filepath.Join(repo, ".git", "info", "attributes"), "*.txt diff=conv\n")
	tu.WriteFile(t, filepath.Join(repo, "a.txt"), "a\nb\n")
	tu.WriteFile(t, filepath.Join(repo, "u.txt"), "u\n")
	if d := diffText(t, c, repo, "a.txt"); !slices.Contains(d.Lines, "+b") {
		t.Errorf("diff = %q, want the stored content", d.Lines)
	}
	diffText(t, c, repo, "u.txt")
	assertNotRun(t, marker, "reading the diff of a file")
}

// TestFileDiffOfASubmoduleNamesItsCommits checks that the diff of a
// submodule names its commits whatever diff.submodule says: with the value
// diff, Git would run git diff in the submodule, with the external diff of
// its configuration.
func TestFileDiffOfASubmoduleNamesItsCommits(t *testing.T) {
	repo, sub := submoduleFixture(t)
	before := tu.Git(t, sub, "rev-parse", "HEAD")
	tu.Commit(t, sub, "l.txt", "changed\n", "change lib")
	program, marker := markerProgram(t)
	tu.Git(t, repo, "config", "diff.submodule", "diff")
	tu.Git(t, sub, "config", "diff.external", program)

	d := diffText(t, git.New("git"), repo, "lib")
	assertNotRun(t, marker, "reading the diff of a submodule")
	for _, want := range []string{"-Subproject commit " + before, "+Subproject commit " + tu.Git(t, sub, "rev-parse", "HEAD")} {
		if !slices.Contains(d.Lines, want) {
			t.Errorf("diff = %q, want the line %q", d.Lines, want)
		}
	}
}

// TestFileDiffFetchesNothingInAPartialClone checks that the diff never
// fetches objects from the promisor remote: with Git 2.44 it reads what the
// clone has, and older Git does not read the diff of a partial clone.
func TestFileDiffFetchesNothingInAPartialClone(t *testing.T) {
	fixture := func(t *testing.T) (repo, marker string) {
		dir := tu.Canonical(t, t.TempDir())
		up := filepath.Join(dir, "up.git")
		tu.Git(t, "", "init", "-q", "--bare", up)
		tu.Git(t, up, "config", "uploadpack.allowFilter", "true")
		work := filepath.Join(dir, "work")
		tu.Git(t, "", "clone", "-q", up, work)
		tu.Commit(t, work, "a.txt", "a\n", "init")
		tu.Git(t, work, "push", "-q", "origin", "main")
		repo = filepath.Join(dir, "clone")
		tu.Git(t, "", "clone", "-q", "--filter=blob:none", "file://"+up, repo)
		ssh, marker := markerProgram(t)
		tu.Git(t, repo, "remote", "set-url", "origin", "ssh://example.invalid/up.git")
		tu.Git(t, repo, "config", "core.sshCommand", ssh)
		tu.WriteFile(t, filepath.Join(repo, "a.txt"), "a\nb\n")
		return repo, marker
	}
	t.Run("Git 2.44", func(t *testing.T) {
		tu.IsolateGit(t)
		c, v, err := git.Open(context.Background(), "git")
		if err != nil {
			t.Fatal(err)
		}
		if !v.AtLeast(git.Version{Major: 2, Minor: 44}) {
			t.Skipf("git %s ignores GIT_NO_LAZY_FETCH", v.Raw)
		}
		repo, marker := fixture(t)
		d := diffText(t, c, repo, "a.txt")
		assertNotRun(t, marker, "reading the diff of a file")
		if !slices.Contains(d.Lines, "+b") {
			t.Errorf("diff = %q, unread %q", d.Lines, d.Unread)
		}
	})
	t.Run("older Git", func(t *testing.T) {
		tu.IsolateGit(t)
		repo, marker := fixture(t)
		d := diffText(t, git.New("git"), repo, "a.txt") // assumes Git 2.34
		assertNotRun(t, marker, "reading the diff of a file")
		if d.Unread == "" || len(d.Lines) != 0 {
			t.Errorf("diff = %q, unread %q; want it unread", d.Lines, d.Unread)
		}
	})
}

// TestFileDiffReportsFailures checks that a diff that fails is an error,
// not an empty diff, also with --no-index, whose exit status 1 also means
// "differs", and that a file of an unborn HEAD deleted from the worktree
// shows its staged content.
func TestFileDiffReportsFailures(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	loc := validate(t, c, repo)
	if d, err := c.FileDiff(context.Background(), loc, domain.Change{Index: '?', Worktree: '?', Path: "gone.txt"}, false); err == nil {
		t.Errorf("the diff of a file that is gone must fail: %+v", d)
	}
	unborn := filepath.Join(tu.Canonical(t, t.TempDir()), "unborn")
	tu.Git(t, "", "init", "-q", unborn)
	tu.WriteFile(t, filepath.Join(unborn, "staged.txt"), "staged\n")
	tu.Git(t, unborn, "add", "staged.txt")
	if err := os.Remove(filepath.Join(unborn, "staged.txt")); err != nil {
		t.Fatal(err)
	}
	if d := diffText(t, c, unborn, "staged.txt"); !slices.Contains(d.Lines, "+staged") {
		t.Errorf("a staged file of an unborn HEAD deleted from the worktree: %q, unread %q", d.Lines, d.Unread)
	}
}

// TestFileDiffOfUntrackedSpecialFiles checks an untracked symbolic link to a
// directory, which git diff --no-index cannot read, and an untracked file
// named -, which it would read as standard input.
func TestFileDiffOfUntrackedSpecialFiles(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.WriteFile(t, filepath.Join(repo, "realdir", "f"), "f\n")
	if err := os.Symlink("realdir", filepath.Join(repo, "linkdir")); err != nil {
		t.Fatal(err)
	}
	tu.WriteFile(t, filepath.Join(repo, "-"), "dash\n")
	if d := diffText(t, c, repo, "linkdir"); d.Unread != "symbolic link to realdir" || len(d.Lines) != 0 {
		t.Errorf("a symbolic link to a directory: diff %q, unread %q", d.Lines, d.Unread)
	}
	if d := diffText(t, c, repo, "-"); !slices.Contains(d.Lines, "+dash") {
		t.Errorf("a file named - must show its content: %q", d.Lines)
	}
}

// TestFileDiffKeepsBlankContextLines checks that a blank context line keeps
// its leading space, which diff.suppressBlankEmpty of the repository would
// drop, so that the lines are counted right.
func TestFileDiffKeepsBlankContextLines(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.WriteFile(t, filepath.Join(repo, "a.txt"), "x\n\ny\n")
	tu.Git(t, repo, "add", "a.txt")
	tu.Git(t, repo, "commit", "-q", "-m", "add")
	tu.Git(t, repo, "config", "diff.suppressBlankEmpty", "true")
	tu.WriteFile(t, filepath.Join(repo, "a.txt"), "x\n\nz\n")
	if d := diffText(t, c, repo, "a.txt"); !slices.Contains(d.Lines, " ") || slices.Contains(d.Lines, "") {
		t.Errorf("the blank context line must be %q: %q", " ", d.Lines)
	}
}

// commitDiff reads the diff of the commit rev of repo.
func commitDiff(t *testing.T, c *git.Client, repo, rev string) domain.Diff {
	t.Helper()
	d, err := c.CommitDiff(context.Background(), validate(t, c, repo), tu.Git(t, repo, "rev-parse", rev))
	if err != nil {
		t.Fatalf("diff of %s: %v", rev, err)
	}
	return d
}

// TestCommitDiff checks that the diff of a commit holds the diffs of all
// its files, without color and with the bytes of a file name as they are.
func TestCommitDiff(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, "a.txt", "a\n", "add a")
	tu.Git(t, repo, "config", "color.ui", "always")
	tu.Git(t, repo, "config", "core.quotePath", "true")
	tu.WriteFile(t, filepath.Join(repo, "a.txt"), "a\nb\n")
	tu.WriteFile(t, filepath.Join(repo, "größe.txt"), "g\n")
	tu.Git(t, repo, "add", "-A")
	tu.Git(t, repo, "commit", "-q", "-m", "change two files")

	d := commitDiff(t, c, repo, "HEAD")
	text := strings.Join(d.Lines, "\n")
	for _, want := range []string{"diff --git a/a.txt b/a.txt", "+b", "+g", "+++ b/gr"} {
		if !strings.Contains(text, want) {
			t.Errorf("the diff lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "\x1b") || strings.Contains(text, `\303`) {
		t.Errorf("the diff must be without color and without quoted bytes:\n%q", text)
	}
	if !strings.HasPrefix(d.Lines[0], "diff --git ") || d.Truncated || d.Binary || d.Unread != "" {
		t.Errorf("the diff must start with its first file and be complete: %+v", d)
	}
}

// TestCommitDiffOfMergeAndRootCommits reads a merge against its first
// parent and a root commit against the empty tree, as the details count
// them; a commit without changes has an empty diff.
func TestCommitDiffOfMergeAndRootCommits(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Git(t, repo, "checkout", "-q", "-b", "side")
	tu.Commit(t, repo, "side.txt", "s1\ns2\n", "side work")
	tu.Git(t, repo, "checkout", "-q", "main")
	tu.Commit(t, repo, "main.txt", "m\n", "main work")
	tu.Git(t, repo, "merge", "-q", "--no-edit", "side")
	tu.Git(t, repo, "commit", "-q", "--allow-empty", "-m", "nothing")

	merge := strings.Join(commitDiff(t, c, repo, "HEAD~1").Lines, "\n")
	if !strings.Contains(merge, "+++ b/side.txt") || !strings.Contains(merge, "+s2") || strings.Contains(merge, "main.txt") {
		t.Errorf("a merge must be read against its first parent:\n%s", merge)
	}
	root := strings.Join(commitDiff(t, c, repo, "HEAD~2^").Lines, "\n")
	if !strings.Contains(root, "+++ b/README") {
		t.Errorf("a root commit must be read against the empty tree:\n%s", root)
	}
	if d := commitDiff(t, c, repo, "HEAD"); len(d.Lines) != 0 || d.Unread != "" {
		t.Errorf("a commit without changes must have an empty diff: %+v", d)
	}
}

// TestCommitDiffIgnoresRepositoryPrograms checks that the diff of a commit
// runs no external diff, textconv driver, or pager of the repository
// configuration.
func TestCommitDiffIgnoresRepositoryPrograms(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, "a.txt", "a\nb\n", "change a")
	program, marker := markerProgram(t)
	for _, kv := range [][2]string{{"diff.external", program}, {"core.pager", program}, {"pager.diff-tree", program},
		{"diff.conv.textconv", program}, {"diff.conv.command", program}, {"gpg.program", program}, {"log.showSignature", "true"}} {
		tu.Git(t, repo, "config", kv[0], kv[1])
	}
	tu.WriteFile(t, filepath.Join(repo, ".git", "info", "attributes"), "*.txt diff=conv\n")
	if d := commitDiff(t, c, repo, "HEAD"); !slices.Contains(d.Lines, "+b") {
		t.Errorf("diff = %q, want the stored content", d.Lines)
	}
	assertNotRun(t, marker, "reading the diff of a commit")
}

// TestCommitDiffIsLimited checks that a long diff of a commit is cut at
// domain.MaxDiffLines and says so.
func TestCommitDiffIsLimited(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, "long.txt", strings.Repeat("added line\n", domain.MaxDiffLines+100), "add long")
	if d := commitDiff(t, c, repo, "HEAD"); len(d.Lines) != domain.MaxDiffLines || !d.Truncated {
		t.Errorf("lines %d, truncated %v; want %d and truncated", len(d.Lines), d.Truncated, domain.MaxDiffLines)
	}
}

// TestCommitDiffFetchesNothingInAPartialClone checks that the diff of a
// commit never fetches the blobs it needs from the promisor remote and
// names the reason instead.
func TestCommitDiffFetchesNothingInAPartialClone(t *testing.T) {
	fixture := func(t *testing.T) (clone, marker string) {
		dir := tu.Canonical(t, t.TempDir())
		up := filepath.Join(dir, "up.git")
		tu.Git(t, "", "init", "-q", "--bare", up)
		tu.Git(t, up, "config", "uploadpack.allowFilter", "true")
		work := filepath.Join(dir, "work")
		tu.Git(t, "", "clone", "-q", up, work)
		tu.Commit(t, work, "a.txt", "a\n", "init")
		tu.Commit(t, work, "a.txt", "a\nb\n", "change a")
		tu.Git(t, work, "push", "-q", "origin", "main")
		clone = filepath.Join(dir, "clone")
		tu.Git(t, "", "clone", "-q", "--filter=blob:none", "--no-checkout", "file://"+up, clone)
		ssh, marker := markerProgram(t)
		tu.Git(t, clone, "remote", "set-url", "origin", "ssh://example.invalid/up.git")
		tu.Git(t, clone, "config", "core.sshCommand", ssh)
		return clone, marker
	}
	check := func(t *testing.T, c *git.Client) {
		clone, marker := fixture(t)
		d := commitDiff(t, c, clone, "origin/main")
		assertNotRun(t, marker, "reading the diff of a commit")
		if d.Unread == "" || len(d.Lines) != 0 {
			t.Errorf("diff = %q, unread %q; want it unread with the reason", d.Lines, d.Unread)
		}
	}
	t.Run("Git 2.44", func(t *testing.T) {
		tu.IsolateGit(t)
		c, v, err := git.Open(context.Background(), "git")
		if err != nil {
			t.Fatal(err)
		}
		if !v.AtLeast(git.Version{Major: 2, Minor: 44}) {
			t.Skipf("git %s ignores GIT_NO_LAZY_FETCH", v.Raw)
		}
		check(t, c)
	})
	t.Run("older Git", func(t *testing.T) {
		tu.IsolateGit(t)
		check(t, git.New("git")) // assumes Git 2.34
	})
}

// TestCommitDiffRejectsWhatIsNoObjectID checks that only a full object ID
// is passed to Git, never a name or an option.
func TestCommitDiffRejectsWhatIsNoObjectID(t *testing.T) {
	tu.IsolateGit(t)
	c := git.New("git")
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	loc := validate(t, c, repo)
	for _, rev := range []string{"HEAD", "--output=x", ""} {
		if _, err := c.CommitDiff(context.Background(), loc, rev); err == nil {
			t.Errorf("%q must be rejected", rev)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, "x")); err == nil {
		t.Error("an option must not reach Git")
	}
}

// TestCommitDiffProcesses guards the cost of the diff of a focused commit:
// one Git process, and one more for the check of a partial clone if the
// Git version is older than 2.44 or unknown, as for the details.
func TestCommitDiffProcesses(t *testing.T) {
	tu.IsolateGit(t)
	c, processes := countingGit(t)
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	tu.Commit(t, repo, "a.txt", "a\n", "add a")
	loc := validate(t, c, repo)
	id := tu.Git(t, repo, "rev-parse", "HEAD")
	processes()
	if _, err := c.CommitDiff(context.Background(), loc, id); err != nil {
		t.Fatal(err)
	}
	if n := processes(); n != 2 {
		t.Errorf("the diff of a commit started %d processes, want 2 with an unknown Git version", n)
	}
}

// TestWorktreePathWithANewline checks that the path of another worktree
// that contains a newline does not fail the reads that list it: Git prints
// it as it is, and nothing else in their output can contain a newline
// (#316).
func TestWorktreePathWithANewline(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	repo := tu.InitRepo(t, filepath.Join(base, "repo"))
	wt := filepath.Join(base, "work\ntree")
	tu.Git(t, repo, "worktree", "add", "-q", "-b", "side", wt)
	c := git.New("git")
	loc := validate(t, c, repo)
	ctx := context.Background()

	t.Run("inspection", func(t *testing.T) {
		in, err := c.Inspect(ctx, loc, git.InspectOptions{Branches: true})
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(in.Branches.Value, func(b domain.BranchState) bool { return b.Name == "side" })
		if !in.Branches.Valid || i < 0 || in.Branches.Value[i].Worktree != wt {
			t.Errorf("branches = %+v, want side in %q", in.Branches, wt)
		}
	})
	t.Run("branch cleanup", func(t *testing.T) {
		st, err := c.ReadBranchCleanup(ctx, loc, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(st.Branches, func(b git.CleanupBranch) bool { return b.Name == "side" })
		if i < 0 || st.Branches[i].Worktree != wt {
			t.Errorf("branches = %+v, want side in %q", st.Branches, wt)
		}
	})
	t.Run("branch tip", func(t *testing.T) {
		tip, err := c.ReadBranchTip(ctx, loc, "side", "")
		if err != nil {
			t.Fatal(err)
		}
		if tip.CommitID == "" || tip.Worktree != wt {
			t.Errorf("tip = %+v, want side in %q", tip, wt)
		}
	})
}
