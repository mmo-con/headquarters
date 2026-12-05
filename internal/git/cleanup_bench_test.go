package git

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mmo-con/headquarters/internal/domain"
	tu "github.com/mmo-con/headquarters/internal/testutil"
)

// cleanupScenario describes a generated store for the branch cleanup
// benchmark: a default branch origin/main with history commits after the
// initial one, files files in its tree, and gone branches.
type cleanupScenario struct {
	name     string
	files    int
	history  int
	branches []benchBranch
}

// benchBranch is a local branch whose upstream is gone. It forks off
// origin/main forkBack commits before its tip, so the containment check has
// forkBack commits to search, and has commits commits of its own. Each
// commit adds a file of the branch; with hot set, it changes a line of
// hot.txt instead, a file that origin/main changes often. With mergedAfter
// above zero, the mergedAfter-th commit of origin/main after the fork takes
// over the changes of the branch, as a squash merge does.
type benchBranch struct {
	name        string
	forkBack    int
	commits     int
	hot         bool
	mergedAfter int
}

// cleanupScenarios are the stores of BenchmarkReadBranchCleanup:
//   - recent: two unmerged branches with 30 and 5 commits to search, as in
//     the measurement of issue 125;
//   - old: six branches forked off long ago, three of them squash-merged,
//     with up to the search limit of 200 commits to search each;
//   - old-large: the same history with a tree of 5,000 files.
var cleanupScenarios = []cleanupScenario{
	{name: "recent", files: 150, history: 400, branches: []benchBranch{
		{name: "wide", forkBack: 30, commits: 25, hot: true},
		{name: "small", forkBack: 5, commits: 3},
	}},
	{name: "old", files: 150, history: 1000, branches: oldBranches},
	{name: "old-large", files: 5000, history: 1000, branches: oldBranches},
}

var oldBranches = []benchBranch{
	{name: "unmerged-a", forkBack: 800, commits: 10},
	{name: "unmerged-b", forkBack: 500, commits: 4},
	{name: "unmerged-hot", forkBack: 300, commits: 2, hot: true},
	{name: "squashed-3", forkBack: 50, commits: 2, mergedAfter: 3},
	{name: "squashed-40", forkBack: 600, commits: 5, mergedAfter: 40},
	{name: "squashed-120", forkBack: 400, commits: 3, mergedAfter: 120},
}

// BenchmarkReadBranchCleanup measures the read of the branch cleanup preview
// of one store whose gone branches are not merged by ancestry: first, when
// it runs the containment check of ADR 0039 for each of them, and repeated,
// when it reuses their results. Store creation is not measured. Run it with
//
//	go test -run '^$' -bench ReadBranchCleanup ./internal/git/
func BenchmarkReadBranchCleanup(b *testing.B) {
	tu.IsolateGit(b)
	c, v, err := Open(context.Background(), "git")
	if err != nil {
		b.Fatal(err)
	}
	if !c.mergeTree {
		b.Skipf("git %s has no merge-tree --write-tree", v.Raw)
	}
	for _, s := range cleanupScenarios {
		loc := s.create(b, filepath.Join(b.TempDir(), s.name))
		s.check(b, c, loc)
		read := func(b *testing.B) {
			if _, err := c.ReadBranchCleanup(context.Background(), loc, "origin", nil); err != nil {
				b.Fatal(err)
			}
		}
		b.Run(s.name+"/first", func(b *testing.B) {
			for b.Loop() {
				c.containment = newContainmentCache()
				read(b)
			}
		})
		b.Run(s.name+"/repeated", func(b *testing.B) {
			read(b)
			for b.Loop() {
				read(b)
			}
		})
	}
}

// check fails if the containment check of the store at loc does not find
// what s describes: the squash merge of a merged branch, and no commit for an
// unmerged one, within the search limit.
func (s cleanupScenario) check(tb testing.TB, c *Client, loc domain.Location) {
	tb.Helper()
	st, err := c.ReadBranchCleanup(context.Background(), loc, "origin", nil)
	if err != nil {
		tb.Fatal(err)
	}
	if !st.ContainmentChecked {
		tb.Fatalf("%s: the containment check did not run", s.name)
	}
	found := map[string]CleanupBranch{}
	for _, b := range st.Branches {
		found[b.Name] = b
	}
	for _, br := range s.branches {
		got, ok := found[br.name]
		switch {
		case !ok || !got.Gone || got.MergedDefault:
			tb.Fatalf("%s: branch %s is %+v, want a gone branch not merged by ancestry", s.name, br.name, got)
		case br.mergedAfter > 0:
			want := strings.TrimSpace(tu.Git(tb, loc.WorktreeRoot, "rev-parse",
				fmt.Sprintf("origin/main~%d", br.forkBack-br.mergedAfter)))
			if got.ContainedIn != want {
				tb.Fatalf("%s: branch %s is contained in %q, want %s", s.name, br.name, got.ContainedIn, want)
			}
		case got.ContainedIn != "" || got.SearchLimited != (br.forkBack > c.containmentLimit):
			tb.Fatalf("%s: branch %s is contained in %q, limited %v", s.name, br.name, got.ContainedIn, got.SearchLimited)
		}
	}
}

// create writes the store of s to dir with git fast-import and returns its
// location.
func (s cleanupScenario) create(tb testing.TB, dir string) domain.Location {
	tb.Helper()
	tu.Git(tb, "", "init", "-q", dir)
	tu.Git(tb, dir, "remote", "add", "origin", "https://example.invalid/store.git")

	var in strings.Builder
	mark := 0
	when := 1_700_000_000
	commit := func(ref, from, msg string, files map[string]string) int {
		mark++
		when += 60
		fmt.Fprintf(&in, "commit %s\nmark :%d\ncommitter Test <test@example.com> %d +0000\ndata %d\n%s\n",
			ref, mark, when, len(msg), msg)
		if from != "" {
			fmt.Fprintf(&in, "from %s\n", from)
		}
		for path, content := range files {
			fmt.Fprintf(&in, "M 100644 inline %s\ndata %d\n%s\n", path, len(content), content)
		}
		return mark
	}
	const hotLines = 1000
	hot := make([]string, hotLines)
	for i := range hot {
		hot[i] = fmt.Sprintf("hot line %d", i)
	}
	hotFile := func() string { return strings.Join(hot, "\n") + "\n" }
	fileContent := func(i, rev int) string {
		var b strings.Builder
		for l := 0; l < 20; l++ {
			fmt.Fprintf(&b, "file %d line %d\n", i, l)
		}
		fmt.Fprintf(&b, "revision %d\n", rev)
		return b.String()
	}
	filePath := func(i int) string { return fmt.Sprintf("src/dir%02d/file%04d.txt", i%40, i) }

	initial := map[string]string{"hot.txt": hotFile()}
	for i := 0; i < s.files; i++ {
		initial[filePath(i)] = fileContent(i, 0)
	}
	const mainRef = "refs/remotes/origin/main"
	main := []int{commit(mainRef, "", "initial", initial)}

	// The changes of each branch, kept to replay them in its squash merge.
	changes := map[string]map[string]string{}
	forkAt := map[int][]benchBranch{}
	mergeAt := map[int][]benchBranch{}
	for _, br := range s.branches {
		if br.forkBack > s.history {
			tb.Fatalf("branch %s forks off before the initial commit", br.name)
		}
		forkAt[s.history-br.forkBack] = append(forkAt[s.history-br.forkBack], br)
		if br.mergedAfter > 0 {
			mergeAt[s.history-br.forkBack+br.mergedAfter] = append(mergeAt[s.history-br.forkBack+br.mergedAfter], br)
		}
		changes[br.name] = map[string]string{}
	}
	// origin/main changes the lines of hot.txt below hotLines/2; branches
	// change the lines above it, so their merges are free of conflicts.
	branchHotLine := hotLines / 2
	fork := func(at int) {
		for _, br := range forkAt[at] {
			ref := "refs/heads/" + br.name
			from := fmt.Sprintf(":%d", main[at])
			for k := 0; k < br.commits; k++ {
				files := map[string]string{}
				if br.hot {
					hot[branchHotLine] = fmt.Sprintf("hot line %d of %s commit %d", branchHotLine, br.name, k)
					branchHotLine++
					files["hot.txt"] = hotFile()
				} else {
					files[fmt.Sprintf("features/%s/f%d.txt", br.name, k)] = fmt.Sprintf("%s commit %d\n", br.name, k)
				}
				for p, c := range files {
					changes[br.name][p] = c
				}
				commit(ref, from, br.name+" commit "+fmt.Sprint(k), files)
				from = ""
			}
			if br.hot {
				// Restore the lines, so that origin/main does not take
				// them over.
				for l := hotLines / 2; l < branchHotLine; l++ {
					hot[l] = fmt.Sprintf("hot line %d", l)
				}
			}
		}
	}
	fork(0)
	for i := 1; i <= s.history; i++ {
		files := map[string]string{filePath((i * 37) % s.files): fileContent((i*37)%s.files, i)}
		if i%3 == 0 {
			hot[(i*7)%(hotLines/2)] = fmt.Sprintf("hot line changed by main %d", i)
			files["hot.txt"] = hotFile()
		}
		for _, br := range mergeAt[i] {
			if br.hot {
				tb.Fatalf("branch %s: a squash merge of hot.txt is not supported", br.name)
			}
			for p, c := range changes[br.name] {
				files[p] = c
			}
		}
		main = append(main, commit(mainRef, "", fmt.Sprintf("main %d", i), files))
		fork(i)
	}
	fmt.Fprintf(&in, "reset refs/heads/main\nfrom :%d\n", main[len(main)-1])

	cmd := exec.Command("git", "-C", dir, "fast-import", "--quiet")
	cmd.Stdin = strings.NewReader(in.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		tb.Fatalf("git fast-import: %v\n%s", err, out)
	}
	tu.Git(tb, dir, "symbolic-ref", "refs/remotes/origin/HEAD", mainRef)
	tu.Git(tb, dir, "config", "branch.main.remote", "origin")
	tu.Git(tb, dir, "config", "branch.main.merge", "refs/heads/main")
	for _, br := range s.branches {
		// The upstream is configured but refs/remotes/origin/<name> does
		// not exist: the upstream is gone.
		tu.Git(tb, dir, "config", "branch."+br.name+".remote", "origin")
		tu.Git(tb, dir, "config", "branch."+br.name+".merge", "refs/heads/"+br.name)
	}
	tu.Git(tb, dir, "reset", "-q", "--hard")
	return domain.Location{WorktreeRoot: dir, GitDir: filepath.Join(dir, ".git"), CommonDir: filepath.Join(dir, ".git")}
}
