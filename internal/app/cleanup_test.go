package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
	tu "github.com/mmo-con/headquarters/internal/testutil"
)

func cleanupRepo() domain.Repository {
	return domain.Repository{
		ID: "/w/r", StoreID: "/w/r/.git", Name: "r", Availability: domain.Available,
		Location:      domain.Location{WorktreeRoot: "/w/r"},
		PrimaryRemote: &domain.Remote{Name: "origin"},
		BranchPolicy:  domain.BranchPolicy{Pinned: []string{"release"}},
	}
}

// cleanupState is a store whose default branch origin/main is at commit d0
// and whose worktree /w/r has main checked out.
func cleanupState(branches ...git.CleanupBranch) git.BranchCleanup {
	main := git.CleanupBranch{Name: "main", CommitID: "d0", Upstream: "origin/main", Worktree: "/w/r", MergedDefault: true, MergedHead: true}
	return git.BranchCleanup{Remote: "origin", Default: "refs/remotes/origin/main", DefaultID: "d0",
		ContainmentChecked: true, Branches: append([]git.CleanupBranch{main}, branches...)}
}

// planned returns branch: reason for every row; "delete" marks rows deleted
// with git branch -d, "delete-ref" rows deleted with the checked update-ref.
func planned(rows []CleanupCandidate) map[string]string {
	out := map[string]string{}
	for _, c := range rows {
		switch {
		case c.Deletable() && c.RefDelete:
			out[c.Branch] = "delete-ref"
		case c.Deletable():
			out[c.Branch] = "delete"
		default:
			out[c.Branch] = c.Reason
		}
	}
	return out
}

func TestPlanCleanup(t *testing.T) {
	merged := func(name string) git.CleanupBranch {
		return git.CleanupBranch{Name: name, CommitID: "c-" + name, MergedDefault: true, MergedHead: true}
	}
	tests := []struct {
		name   string
		branch git.CleanupBranch
		want   string // "delete", "delete-ref", a reason substring, or "" for not listed
	}{
		{"merged without upstream", merged("a"), "delete"},
		{"merged with gone upstream", func() git.CleanupBranch {
			b := merged("a")
			b.Upstream, b.Gone = "origin/a", true
			return b
		}(), "delete"},
		{"merged, upstream still exists", func() git.CleanupBranch {
			b := merged("a")
			b.Upstream = "origin/a"
			return b
		}(), "upstream origin/a still exists"},
		{"at the default commit, upstream still exists", func() git.CleanupBranch {
			b := merged("a")
			b.Upstream, b.CommitID = "origin/a", "d0"
			return b
		}(), "upstream origin/a still exists"},
		{"at the default commit, upstream gone", func() git.CleanupBranch {
			// For example after a fast-forward merge on the server.
			b := merged("a")
			b.Upstream, b.Gone, b.CommitID = "origin/a", true, "d0"
			return b
		}(), "delete"},
		{"checked out here", func() git.CleanupBranch { b := merged("a"); b.Worktree = "/w/r"; return b }(), "checked out"},
		{"checked out in another worktree", func() git.CleanupBranch { b := merged("a"); b.Worktree = "/w/other"; return b }(), "checked out in /w/other"},
		{"pinned", merged("release"), "pinned"},
		{"gone, changes not in the default branch", git.CleanupBranch{Name: "a", CommitID: "x", Upstream: "origin/a", Gone: true},
			"upstream gone, changes not in origin/main"},
		{"gone, squash- or rebase-merged", git.CleanupBranch{Name: "a", CommitID: "x", Upstream: "origin/a", Gone: true, ContainedIn: "m1"},
			"delete-ref"},
		{"gone, merged into the default branch but not into HEAD", func() git.CleanupBranch {
			b := merged("a")
			b.Upstream, b.Gone, b.MergedHead = "origin/a", true, false
			return b
		}(), "delete-ref"},
		{"no upstream, merged into the default branch but not into HEAD", func() git.CleanupBranch {
			b := merged("a")
			b.MergedHead = false
			return b
		}(), "update main first"},
		{"merged but ahead of its upstream", func() git.CleanupBranch {
			b := merged("a")
			b.Upstream, b.Ahead = "origin/a", 2
			return b
		}(), "not pushed to origin/a"},
		{"no commits of its own", func() git.CleanupBranch { b := merged("a"); b.CommitID = "d0"; return b }(), "no commits of its own"},
		{"only created, behind the default branch", func() git.CleanupBranch { b := merged("a"); b.OnlyCreated = true; return b }(),
			"no commits of its own"},
		{"not merged and active", git.CleanupBranch{Name: "a", CommitID: "x", Upstream: "origin/a"}, ""},
		{"not merged without upstream", git.CleanupBranch{Name: "a", CommitID: "x"}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := planned(PlanCleanup(cleanupRepo(), cleanupState(tc.branch)))
			if _, listed := got["main"]; listed {
				t.Fatalf("the default branch must not be listed: %v", got)
			}
			reason, listed := got[tc.branch.Name]
			switch {
			case tc.want == "" && listed:
				t.Fatalf("must not be listed: %q", reason)
			case tc.want != "" && !strings.Contains(reason, tc.want):
				t.Fatalf("got %q, want %q", reason, tc.want)
			}
		})
	}
}

// TestPlanCleanupListsEveryReportedBranch checks that every branch that the
// detail panel reports appears in the preview, also when it is not merged
// (ADR 0042).
func TestPlanCleanupListsEveryReportedBranch(t *testing.T) {
	recent := time.Now().Add(-time.Hour)
	r := cleanupRepo()
	r.BranchPolicy = domain.BranchPolicy{Enabled: true, Pinned: []string{"release"}, Ignore: []string{"archive/**"},
		MaxAge: 30 * 24 * time.Hour}
	b := func(name string, f func(*git.CleanupBranch)) git.CleanupBranch {
		c := git.CleanupBranch{Name: name, CommitID: "c-" + name, CommitTime: recent}
		f(&c)
		return c
	}
	tests := []struct {
		branch git.CleanupBranch
		keep   CleanupKeep
		reason string // "" for not listed
		server CleanupServer
	}{
		{b("wip", func(*git.CleanupBranch) {}), KeepNotMerged,
			"has no upstream and is not merged into origin/main; push it or delete it in the Git client", ServerNone},
		{b("ahead", func(c *git.CleanupBranch) { c.Upstream, c.Ahead = "origin/ahead", 2 }), KeepUnpushed,
			"has commits not pushed to origin/ahead", ServerExists},
		{b("diverged", func(c *git.CleanupBranch) { c.Upstream, c.Ahead, c.Behind = "origin/diverged", 1, 3 }), KeepUnpushed,
			"has commits not pushed to origin/diverged", ServerExists},
		{b("behind", func(c *git.CleanupBranch) { c.Upstream, c.Behind = "origin/behind", 3 }), KeepOnServer,
			"upstream origin/behind still exists", ServerExists},
		{b("release", func(*git.CleanupBranch) {}), KeepPinned, "pinned", ServerNone},
		// Not reported: up to date, too old, or ignored.
		{b("current", func(c *git.CleanupBranch) { c.Upstream = "origin/current" }), KeepNone, "", ServerExists},
		{b("old", func(c *git.CleanupBranch) { c.CommitTime = time.Now().AddDate(0, -3, 0) }), KeepNone, "", ServerNone},
		{b("archive/x", func(*git.CleanupBranch) {}), KeepNone, "", ServerNone},
	}
	for _, tc := range tests {
		rows := PlanCleanup(r, cleanupState(tc.branch))
		i := slices.IndexFunc(rows, func(c CleanupCandidate) bool { return c.Branch == tc.branch.Name })
		switch {
		case tc.reason == "" && i >= 0:
			t.Errorf("%s must not be listed: %q", tc.branch.Name, rows[i].Reason)
		case tc.reason == "":
		case i < 0:
			t.Errorf("%s is not listed", tc.branch.Name)
		case rows[i].Keep != tc.keep || rows[i].Reason != tc.reason || rows[i].Server != tc.server || rows[i].Merge != NotMerged:
			t.Errorf("%s: keep %v %q server %v merge %v, want %v %q %v not merged", tc.branch.Name,
				rows[i].Keep, rows[i].Reason, rows[i].Server, rows[i].Merge, tc.keep, tc.reason, tc.server)
		}
	}
}

// TestPlanCleanupChecksSquashMergesOnlyForGoneBranches checks that a reported
// branch whose upstream exists never gets a reason of the squash check,
// which applies only to a gone upstream.
func TestPlanCleanupChecksSquashMergesOnlyForGoneBranches(t *testing.T) {
	r := cleanupRepo()
	r.BranchPolicy.Enabled = true
	ahead := git.CleanupBranch{Name: "a", CommitID: "x", Upstream: "origin/a", Ahead: 1, CommitTime: time.Now()}
	for name, mutate := range map[string]func(*git.BranchCleanup){
		"without the squash check": func(st *git.BranchCleanup) { st.ContainmentChecked = false },
		"in a partial clone":       func(st *git.BranchCleanup) { st.ContainmentChecked, st.PartialClone = false, true },
	} {
		st := cleanupState(ahead)
		mutate(&st)
		rows := PlanCleanup(r, st)
		if len(rows) != 1 || rows[0].Keep != KeepUnpushed || rows[0].Merge != NotMerged {
			t.Errorf("%s: %+v", name, rows)
		}
	}
}

func TestPlanCleanupReportsServerState(t *testing.T) {
	rows := PlanCleanup(cleanupRepo(), cleanupState(
		git.CleanupBranch{Name: "none", CommitID: "n", MergedDefault: true, MergedHead: true},
		git.CleanupBranch{Name: "exists", CommitID: "e", Upstream: "origin/exists", MergedDefault: true, MergedHead: true},
		git.CleanupBranch{Name: "gone", CommitID: "g", Upstream: "origin/gone", Gone: true, MergedDefault: true, MergedHead: true},
	))
	want := map[string]CleanupServer{"none": ServerNone, "exists": ServerExists, "gone": ServerGone}
	for _, c := range rows {
		if c.Server != want[c.Branch] {
			t.Errorf("%s: server = %v, want %v", c.Branch, c.Server, want[c.Branch])
		}
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestPlanCleanupReportsMergeKind(t *testing.T) {
	branches := []git.CleanupBranch{
		{Name: "ancestry", CommitID: "a", MergedDefault: true, MergedHead: true},
		{Name: "content", CommitID: "c", Upstream: "origin/content", Gone: true, ContainedIn: "m1"},
		{Name: "unmerged", CommitID: "u", Upstream: "origin/unmerged", Gone: true},
	}
	want := map[string]CleanupMerge{"ancestry": MergedByAncestry, "content": MergedByContent, "unmerged": NotMerged}
	got := map[string]CleanupMerge{}
	for _, c := range PlanCleanup(cleanupRepo(), cleanupState(branches...)) {
		got[c.Branch] = c.Merge
	}
	if len(got) != len(want) {
		t.Fatalf("merge = %v", got)
	}
	for name, m := range want {
		if got[name] != m {
			t.Errorf("%s: merge = %v, want %v", name, got[name], m)
		}
	}

	st := cleanupState(branches[2])
	st.ContainmentChecked = false
	if rows := PlanCleanup(cleanupRepo(), st); len(rows) != 1 || rows[0].Merge != MergeUnchecked {
		t.Fatalf("without the squash check: %+v", rows)
	}
}

func TestPlanCleanupDescribesTheBranch(t *testing.T) {
	at := time.Unix(1_700_000_000, 0)
	rows := PlanCleanup(cleanupRepo(), cleanupState(git.CleanupBranch{Name: "a", CommitID: "c1",
		Upstream: "origin/a", Gone: true, MergedDefault: true, MergedHead: true, CommitTime: at, Subject: "Add a"}))
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	c := rows[0]
	if c.Upstream != "origin/a" || c.Default != "origin/main" || !c.CommitTime.Equal(at) || c.Subject != "Add a" {
		t.Fatalf("candidate = %+v", c)
	}
}

func TestPlanCleanupNamesTheKindOfReason(t *testing.T) {
	merged := func(name string) git.CleanupBranch {
		return git.CleanupBranch{Name: name, CommitID: "c-" + name, MergedDefault: true, MergedHead: true}
	}
	with := func(b git.CleanupBranch, f func(*git.CleanupBranch)) git.CleanupBranch { f(&b); return b }
	tests := []struct {
		branch git.CleanupBranch
		want   CleanupKeep
	}{
		{merged("deleted"), KeepNone},
		{with(merged("here"), func(b *git.CleanupBranch) { b.Worktree = "/w/r" }), KeepCheckedOut},
		{with(merged("there"), func(b *git.CleanupBranch) { b.Worktree = "/w/other" }), KeepCheckedOut},
		{merged("release"), KeepPinned},
		{git.CleanupBranch{Name: "left", CommitID: "x", Upstream: "origin/left", Gone: true}, KeepChangesLeft},
		{git.CleanupBranch{Name: "far", CommitID: "x", Upstream: "origin/far", Gone: true, SearchLimited: true}, KeepSearchLimit},
		{with(merged("unpushed"), func(b *git.CleanupBranch) { b.Upstream, b.Ahead = "origin/unpushed", 1 }), KeepUnpushed},
		{with(merged("server"), func(b *git.CleanupBranch) { b.Upstream = "origin/server" }), KeepOnServer},
		{with(merged("fresh"), func(b *git.CleanupBranch) { b.CommitID = "d0" }), KeepNoOwnCommits},
		{with(merged("behind"), func(b *git.CleanupBranch) { b.MergedHead = false }), KeepUpdateFirst},
	}
	for _, tc := range tests {
		rows := PlanCleanup(cleanupRepo(), cleanupState(tc.branch))
		i := slices.IndexFunc(rows, func(c CleanupCandidate) bool { return c.Branch == tc.branch.Name })
		if i < 0 {
			t.Fatalf("%s is not listed", tc.branch.Name)
		}
		if rows[i].Keep != tc.want {
			t.Errorf("%s: kind %v (%q), want %v", tc.branch.Name, rows[i].Keep, rows[i].Reason, tc.want)
		}
	}

	st := cleanupState(git.CleanupBranch{Name: "old", CommitID: "x", Upstream: "origin/old", Gone: true})
	st.ContainmentChecked = false
	if rows := PlanCleanup(cleanupRepo(), st); len(rows) != 1 || rows[0].Keep != KeepUnchecked {
		t.Fatalf("without the squash check: %+v", rows)
	}
	for op, want := range map[domain.OperationInProgress]CleanupKeep{domain.Rebasing: KeepRebase, domain.Bisecting: KeepBisect} {
		st := cleanupState(git.CleanupBranch{Name: "s", CommitID: "s1", Upstream: "origin/s", Gone: true, ContainedIn: "m1"})
		st.InProgress = op
		if rows := PlanCleanup(cleanupRepo(), st); len(rows) != 1 || rows[0].Keep != want {
			t.Errorf("%v: %+v", op, rows)
		}
	}
}

func TestPlanCleanupCarriesTheMergePoint(t *testing.T) {
	rows := PlanCleanup(cleanupRepo(), cleanupState(
		git.CleanupBranch{Name: "a", CommitID: "x", Upstream: "origin/a", Gone: true, ContainedIn: "m1"}))
	if len(rows) != 1 || !rows[0].Deletable() || rows[0].Merge != MergedByContent || rows[0].ContainedIn != "m1" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestPlanCleanupNamesTheSearchLimit(t *testing.T) {
	st := cleanupState(git.CleanupBranch{Name: "a", CommitID: "x", Upstream: "origin/a", Gone: true, SearchLimited: true})
	st.SearchLimit = 150
	rows := PlanCleanup(cleanupRepo(), st)
	want := "upstream gone, changes not in the first 150 commits of origin/main since the branch"
	if len(rows) != 1 || rows[0].Reason != want {
		t.Fatalf("rows = %+v, want reason %q", rows, want)
	}
}

func TestPlanCleanupWithoutContainmentCheck(t *testing.T) {
	st := cleanupState(git.CleanupBranch{Name: "a", CommitID: "x", Upstream: "origin/a", Gone: true})
	st.ContainmentChecked = false
	if got := planned(PlanCleanup(cleanupRepo(), st))["a"]; !strings.Contains(got, "Git 2.38") {
		t.Fatalf("a = %q", got)
	}
}

func TestPlanCleanupInAPartialClone(t *testing.T) {
	gone := git.CleanupBranch{Name: "a", CommitID: "x", Upstream: "origin/a", Gone: true}
	st := cleanupState(gone)
	st.ContainmentChecked, st.PartialClone = false, true
	if got := planned(PlanCleanup(cleanupRepo(), st))["a"]; !strings.Contains(got, "partial clone needs Git 2.44") {
		t.Errorf("without the check: a = %q", got)
	}
	gone.MissingObjects = true
	st = cleanupState(gone)
	st.PartialClone = true
	rows := PlanCleanup(cleanupRepo(), st)
	if got := planned(rows)["a"]; !strings.Contains(got, "missing from this partial clone") {
		t.Errorf("with missing objects: a = %q", got)
	}
	for _, c := range rows {
		if c.Branch == "a" && (c.Keep != KeepPartialClone || c.Merge != MergeUnchecked) {
			t.Errorf("with missing objects: keep %v, merge %v", c.Keep, c.Merge)
		}
	}
}

func TestPlanCleanupKeepsCommitAndRepository(t *testing.T) {
	r := cleanupRepo()
	rows := PlanCleanup(r, cleanupState(git.CleanupBranch{Name: "a", CommitID: "c1", MergedDefault: true, MergedHead: true}))
	if len(rows) != 1 || rows[0].CommitID != "c1" || rows[0].Repository.ID != r.ID {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestPlanCleanupWithoutDefaultBranch(t *testing.T) {
	st := cleanupState(git.CleanupBranch{Name: "a", CommitID: "c1"})
	st.Default, st.DefaultID = "", ""
	rows := PlanCleanup(cleanupRepo(), st)
	if len(rows) != 1 || rows[0].Branch != "" || rows[0].Deletable() ||
		!strings.Contains(rows[0].Reason, "git remote set-head origin --auto") {
		t.Fatalf("rows = %+v", rows)
	}

	r := cleanupRepo()
	r.PrimaryRemote = nil
	st.Remote = ""
	if rows := PlanCleanup(r, st); len(rows) != 1 || !strings.Contains(rows[0].Reason, "no remote") {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestPlanCleanupKeepsRefDeletesDuringRebaseOrBisect(t *testing.T) {
	squashed := git.CleanupBranch{Name: "squashed", CommitID: "s1", Upstream: "origin/squashed", Gone: true, ContainedIn: "m1"}
	merged := git.CleanupBranch{Name: "merged", CommitID: "m1", MergedDefault: true, MergedHead: true}
	for op, word := range map[domain.OperationInProgress]string{domain.Rebasing: "rebase", domain.Bisecting: "bisect"} {
		st := cleanupState(squashed, merged)
		st.InProgress = op
		got := planned(PlanCleanup(cleanupRepo(), st))
		if !strings.Contains(got["squashed"], word+" in progress") {
			t.Errorf("%s: squashed = %q", word, got["squashed"])
		}
		// git branch -d refuses a branch in use by a rebase or bisect itself.
		if got["merged"] != "delete" {
			t.Errorf("%s: merged = %q", word, got["merged"])
		}
	}
}

// TestCleanupKeepsBranchOfStoppedRebase reproduces a branch with a gone
// upstream, merged into the default branch but not into HEAD, that is
// being rebased: its worktree's HEAD is detached, so the branch is not
// checked out, but deleting it would break the rebase.
func TestCleanupKeepsBranchOfStoppedRebase(t *testing.T) {
	tu.IsolateGit(t)
	dir := tu.Canonical(t, t.TempDir())
	up := filepath.Join(dir, "up.git")
	tu.Git(t, "", "init", "-q", "--bare", up)
	clone := filepath.Join(dir, "clone")
	tu.Git(t, "", "clone", "-q", up, clone)
	tu.Commit(t, clone, "a", "a\n", "init")
	tu.Git(t, clone, "push", "-q", "origin", "main")
	tu.Git(t, clone, "remote", "set-head", "origin", "--auto")
	tu.Git(t, clone, "switch", "-q", "-c", "done")
	tu.Commit(t, clone, "b", "b\n", "done one")
	tu.Commit(t, clone, "c", "c\n", "done two")
	tu.Git(t, clone, "push", "-q", "-u", "origin", "done")
	other := filepath.Join(dir, "other")
	tu.Git(t, "", "clone", "-q", up, other)
	tu.Git(t, other, "merge", "-q", "--no-ff", "-m", "merge done", "origin/done")
	tu.Git(t, other, "push", "-q", "origin", "main", ":done")
	tu.Git(t, clone, "fetch", "-q", "--prune")
	if out, err := tu.TryGit(clone, "rebase", "-x", "false", "HEAD~1"); err == nil {
		t.Fatalf("the rebase must stop: %s", out)
	}

	c := git.New("git")
	v := c.Validate(context.Background(), clone)
	r := domain.Repository{ID: domain.RepositoryID(clone), StoreID: domain.StoreID(v.Location.CommonDir),
		Availability: v.Availability, Location: v.Location, PrimaryRemote: &domain.Remote{Name: "origin"}}
	st, err := c.ReadBranchCleanup(context.Background(), r.Location, "origin", nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := PlanCleanup(r, st)
	if got := planned(rows)["done"]; !strings.Contains(got, "rebase in progress") {
		t.Fatalf("done = %q", got)
	}
	tu.Git(t, clone, "rev-parse", "--verify", "-q", "refs/heads/done")
}

func TestCleanupTargetsReadEachStoreOnce(t *testing.T) {
	a, linked, b, missing := cleanupRepo(), cleanupRepo(), cleanupRepo(), cleanupRepo()
	linked.ID = "/w/linked"
	b.ID, b.StoreID = "/w/b", "/w/b/.git"
	missing.ID, missing.StoreID, missing.Availability = "/w/m", "/w/m/.git", domain.Missing
	all := []domain.Repository{a, linked, b, missing}
	read, blocked := CleanupTargets(all, all)
	if len(read) != 2 || read[0].ID != a.ID || read[1].ID != b.ID {
		t.Fatalf("read = %+v", read)
	}
	if len(blocked) != 1 || blocked[0].Repository.ID != missing.ID || !strings.Contains(blocked[0].Reason, "missing") {
		t.Fatalf("blocked = %+v", blocked)
	}
}

func TestCleanupJobRechecksBeforeDeleting(t *testing.T) {
	r := cleanupRepo()
	a := git.CleanupBranch{Name: "a", CommitID: "c1", MergedDefault: true, MergedHead: true}
	planned := []CleanupCandidate{{Repository: r, Branch: "a", CommitID: "c1"}}
	tests := []struct {
		name   string
		state  git.BranchCleanup
		err    error
		status domain.OperationStatus
		reason string
	}{
		{"deleted", cleanupState(a), nil, domain.StatusSucceeded, ""},
		{"gone", cleanupState(), nil, domain.StatusSkipped, "branch no longer exists"},
		{"moved", cleanupState(func() git.CleanupBranch { b := a; b.CommitID = "c2"; return b }()), nil, domain.StatusSkipped, "branch moved since the preview"},
		{"checked out meanwhile", cleanupState(func() git.CleanupBranch { b := a; b.Worktree = "/w/other"; return b }()), nil, domain.StatusSkipped, "checked out in /w/other"},
		{"refused by Git", cleanupState(a), errors.New("not fully merged"), domain.StatusFailed, "not fully merged"},
		{"squash-merged", cleanupState(func() git.CleanupBranch {
			b := a
			b.Upstream, b.Gone, b.MergedDefault, b.MergedHead, b.ContainedIn = "origin/a", true, false, false, "m1"
			return b
		}()), nil, domain.StatusSucceeded, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeGit{cleanup: tc.state, deleteErr: tc.err}
			js := CleanupJobs(f, []domain.Repository{r}, planned, time.Second)
			if len(js) != 1 || !js[0].Mutating || js[0].StoreID != r.StoreID || js[0].Operation != domain.OperationCleanup {
				t.Fatalf("jobs = %+v", js)
			}
			ev := runJobs(t, js)[0].Result
			if ev.Status != tc.status || (tc.reason != "" && (ev.Error == nil || !strings.Contains(ev.Error.Error(), tc.reason))) {
				t.Fatalf("result = %v %v", ev.Status, ev.Error)
			}
			// The view shows the status, so a skip reason does not repeat it.
			if tc.status == domain.StatusSkipped && !strings.HasPrefix(ev.Error.Error(), tc.reason) {
				t.Fatalf("reason = %q, want it to start with %q", ev.Error, tc.reason)
			}
			want := "a"
			if tc.name == "squash-merged" {
				want = "a@c1"
			}
			if deleted := len(f.deleted) == 1 && f.deleted[0] == want; deleted != (tc.status == domain.StatusSucceeded) {
				t.Fatalf("deleted = %v", f.deleted)
			}
		})
	}
}

func TestCleanupJobRechecksAtTheMergePoint(t *testing.T) {
	r := cleanupRepo()
	f := &fakeGit{cleanup: cleanupState()}
	planned := []CleanupCandidate{{Repository: r, Branch: "a", CommitID: "c1", ContainedIn: "m1"}}
	runJobs(t, CleanupJobs(f, []domain.Repository{r}, planned, time.Second))
	if want := []git.Recheck{{Branch: "a", CommitID: "c1", ContainedIn: "m1"}}; !slices.Equal(f.rechecks, want) {
		t.Fatalf("rechecks = %+v, want %+v", f.rechecks, want)
	}
}

// TestCleanupDeletesBranchChangedAgainAfterItsMerge deletes a rebase-merged
// branch whose line the default branch changed after the merge, from the
// preview to the job.
func TestCleanupDeletesBranchChangedAgainAfterItsMerge(t *testing.T) {
	tu.IsolateGit(t)
	c, v, err := git.Open(context.Background(), "git")
	if err != nil {
		t.Fatal(err)
	}
	if !v.AtLeast(git.Version{Major: 2, Minor: 38}) {
		t.Skipf("git %s has no merge-tree --write-tree", v.Raw)
	}
	dir := tu.Canonical(t, t.TempDir())
	up := filepath.Join(dir, "up.git")
	tu.Git(t, "", "init", "-q", "--bare", up)
	clone := filepath.Join(dir, "clone")
	tu.Git(t, "", "clone", "-q", up, clone)
	tu.Commit(t, clone, "CHANGELOG.md", "# Changes\n", "init")
	tu.Git(t, clone, "push", "-q", "origin", "main")
	tu.Git(t, clone, "remote", "set-head", "origin", "--auto")
	tu.Git(t, clone, "switch", "-q", "-c", "feature")
	tu.Commit(t, clone, "CHANGELOG.md", "# Changes\n- feature\n", "add feature")
	tu.Git(t, clone, "push", "-q", "-u", "origin", "feature")
	tu.Git(t, clone, "switch", "-q", "main")
	other := filepath.Join(dir, "other")
	tu.Git(t, "", "clone", "-q", up, other)
	tu.Git(t, other, "cherry-pick", "origin/feature")
	tu.Commit(t, other, "CHANGELOG.md", "# Changes\n- feature\n- next\n", "add next")
	tu.Git(t, other, "push", "-q", "origin", "main", ":feature")
	tu.Git(t, clone, "fetch", "-q", "--prune")

	val := c.Validate(context.Background(), clone)
	r := domain.Repository{ID: domain.RepositoryID(clone), StoreID: domain.StoreID(val.Location.CommonDir),
		Availability: val.Availability, Location: val.Location, PrimaryRemote: &domain.Remote{Name: "origin"}}
	st, err := c.ReadBranchCleanup(context.Background(), r.Location, "origin", nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := PlanCleanup(r, st)
	if got := planned(rows)["feature"]; got != "delete-ref" {
		t.Fatalf("feature = %q", got)
	}
	if ev := runJobs(t, CleanupJobs(c, []domain.Repository{r}, rows, 10*time.Second))[0].Result; ev.Status != domain.StatusSucceeded {
		t.Fatalf("result = %v %v", ev.Status, ev.Error)
	}
	if out, _ := tu.TryGit(clone, "rev-parse", "--verify", "-q", "refs/heads/feature"); out != "" {
		t.Fatal("feature must be deleted")
	}
}

// TestCleanupTargetsKeepPinsOfTheWholeStore checks that a branch pinned by
// any entry of a store is kept, also when another entry reads the store.
func TestCleanupTargetsKeepPinsOfTheWholeStore(t *testing.T) {
	a, linked := cleanupRepo(), cleanupRepo()
	a.BranchPolicy.Pinned = []string{"main"}
	linked.ID, linked.BranchPolicy.Pinned = "/w/linked", []string{"keep"}
	read, _ := CleanupTargets([]domain.Repository{a, linked}, []domain.Repository{a})
	if len(read) != 1 {
		t.Fatalf("read = %+v", read)
	}
	rows := PlanCleanup(read[0], cleanupState(git.CleanupBranch{Name: "keep", CommitID: "c1", MergedDefault: true, MergedHead: true}))
	if got := planned(rows)["keep"]; got != "pinned" {
		t.Fatalf("keep = %q", got)
	}
}
