package app

import (
	"context"
	"errors"
	"os"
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
			out[c.Branch] = c.Reason.Text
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
			rows := planCleanup(cleanupRepo(), cleanupState(tc.branch))
			for _, c := range rows {
				if !c.Deletable() {
					checkVocabulary(t, c.Reason.Label)
				}
			}
			got := planned(rows)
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

// finishRepo is the repository of finishState, inspected with done checked
// out and a clean worktree.
func finishRepo() domain.Repository {
	r := cleanupRepo()
	r.Head = domain.KnownValue(domain.HeadState{Branch: "done", CommitID: "c-done"})
	r.Worktree = domain.KnownValue(domain.WorktreeState{})
	r.Operation = domain.KnownValue(domain.NoOperation)
	return r
}

// finishState is a store whose worktree /w/r has done checked out: its
// upstream is gone and origin/main, at d0, contains it. The local main is
// behind origin/main at m0 and not checked out.
func finishState() git.BranchCleanup {
	st := cleanupState(git.CleanupBranch{Name: "done", CommitID: "c-done", Upstream: "origin/done", Gone: true,
		Worktree: "/w/r", MergedDefault: true, MergedHead: true})
	st.Branches[0].CommitID, st.Branches[0].Worktree, st.Branches[0].Behind = "m0", "", 2
	st.PartialClone = domain.KnownValue(false)
	return st
}

func TestPlanCleanupFinishesCheckedOutBranch(t *testing.T) {
	tests := []struct {
		name  string
		edit  func(r *domain.Repository, st *git.BranchCleanup)
		want  CleanupSwitch
		ref   bool   // deleted with the checked update-ref
		keep  string // a reason substring if the branch is kept
		label string
	}{
		{name: "merged by ancestry", want: CleanupSwitch{Branch: "main", From: "m0", To: "d0"}},
		{name: "squash-merged", edit: func(_ *domain.Repository, st *git.BranchCleanup) {
			st.Branches[1].MergedDefault, st.Branches[1].ContainedIn = false, "c1"
		}, want: CleanupSwitch{Branch: "main", From: "m0", To: "d0"}, ref: true},
		{name: "local main at the default commit", edit: func(_ *domain.Repository, st *git.BranchCleanup) {
			st.Branches[0].CommitID, st.Branches[0].Behind = "d0", 0
		}, want: CleanupSwitch{Branch: "main", From: "d0", To: "d0"}},
		{name: "untracked files", edit: func(r *domain.Repository, _ *git.BranchCleanup) {
			r.Worktree.Value.Untracked = 3
		}, want: CleanupSwitch{Branch: "main", From: "m0", To: "d0"}},
		{name: "changes to tracked files", edit: func(r *domain.Repository, _ *git.BranchCleanup) {
			r.Worktree.Value.Modified = 1
		}, keep: "checked out with changes to tracked files", label: "checked out"},
		{name: "merge in progress", edit: func(r *domain.Repository, _ *git.BranchCleanup) {
			r.Operation.Value = domain.Merging
		}, keep: "merging in progress", label: "checked out"},
		{name: "worktree state unknown", edit: func(r *domain.Repository, _ *git.BranchCleanup) {
			r.Worktree.Valid = false
		}, keep: "the state of the worktree is unknown; inspect it, then clean up again", label: "checked out"},
		{name: "inspected with another branch", edit: func(r *domain.Repository, _ *git.BranchCleanup) {
			r.Head.Value.Branch = "other"
		}, keep: "the state of the worktree is unknown; inspect it, then clean up again", label: "checked out"},
		{name: "no local main", edit: func(_ *domain.Repository, st *git.BranchCleanup) {
			st.Branches = st.Branches[1:]
		}, keep: "no local branch main", label: "checked out"},
		{name: "local main with commits of its own", edit: func(_ *domain.Repository, st *git.BranchCleanup) {
			st.Branches[0].MergedDefault = false
		}, keep: "main has commits that origin/main lacks", label: "checked out"},
		{name: "local main checked out elsewhere", edit: func(_ *domain.Repository, st *git.BranchCleanup) {
			st.Branches[0].Worktree = "/w/other"
		}, keep: "main is checked out in /w/other", label: "checked out"},
		{name: "local main is an alias", edit: func(_ *domain.Repository, st *git.BranchCleanup) {
			st.Branches[0].AliasOf = "refs/heads/trunk"
		}, keep: "checked out; main is an alias of trunk", label: "checked out"},
		{name: "partial clone", edit: func(_ *domain.Repository, st *git.BranchCleanup) {
			st.PartialClone = domain.KnownValue(true)
		}, keep: "checked out in a partial clone; switch in the Git client", label: "checked out"},
		// Unknown is not "no": a switch in a partial clone could fetch.
		{name: "partial clone not read", edit: func(_ *domain.Repository, st *git.BranchCleanup) {
			st.PartialClone = domain.Known[bool]{}
		}, keep: "checked out; whether this is a partial clone was not read; switch in the Git client", label: "checked out"},
		{name: "rebase in the store", edit: func(_ *domain.Repository, st *git.BranchCleanup) {
			st.InProgress = domain.Rebasing
		}, keep: "rebase in progress", label: "rebasing"},
		{name: "upstream still exists", edit: func(_ *domain.Repository, st *git.BranchCleanup) {
			st.Branches[1].Gone = false
		}, keep: "checked out", label: "checked out"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, st := finishRepo(), finishState()
			if tc.edit != nil {
				tc.edit(&r, &st)
			}
			rows := planCleanup(r, st)
			i := slices.IndexFunc(rows, func(c CleanupCandidate) bool { return c.Branch == "done" })
			if i < 0 {
				t.Fatalf("done is not listed: %v", planned(rows))
			}
			c := rows[i]
			if tc.keep != "" {
				if c.Deletable() || !strings.Contains(c.Reason.Text, tc.keep) || c.Reason.Label != tc.label || c.Finishes() {
					t.Fatalf("got reason %+v, switch %+v; want kept as %q with %q", c.Reason, c.Switch, tc.label, tc.keep)
				}
				return
			}
			if !c.Deletable() || !c.Finishes() || c.Switch != tc.want || c.RefDelete != tc.ref {
				t.Fatalf("got deletable %v, switch %+v, ref %v; want switch %+v, ref %v",
					c.Deletable(), c.Switch, c.RefDelete, tc.want, tc.ref)
			}
		})
	}
}

// TestPlanCleanupKeepsAnAlias checks that a symbolic branch is never
// deleted: Git would delete the branch it points to, which the preview does
// not name.
func TestPlanCleanupKeepsAnAlias(t *testing.T) {
	rows := planCleanup(cleanupRepo(), cleanupState(
		git.CleanupBranch{Name: "merged", CommitID: "x", AliasOf: "refs/heads/main", MergedDefault: true, MergedHead: true},
		git.CleanupBranch{Name: "gone", CommitID: "x", AliasOf: "refs/heads/team/a", Upstream: "origin/gone", Gone: true, MergedDefault: true},
		git.CleanupBranch{Name: "squashed", CommitID: "x", AliasOf: "refs/remotes/origin/x", Upstream: "origin/squashed", Gone: true, ContainedIn: "m1"},
	))
	got := planned(rows)
	for name, want := range map[string]string{"merged": "alias of main", "gone": "alias of team/a", "squashed": "alias of refs/remotes/origin/x"} {
		if got[name] != want {
			t.Errorf("%s = %q, want %q", name, got[name], want)
		}
	}
}

// TestPlanCleanupFinishesOnlyInTheReadingWorktree checks that a branch
// checked out in another worktree of the store is kept: the preview does
// not know the state of that worktree.
func TestPlanCleanupFinishesOnlyInTheReadingWorktree(t *testing.T) {
	st := finishState()
	st.Branches[1].Worktree = "/w/other"
	rows := planCleanup(finishRepo(), st)
	if got := planned(rows)["done"]; got != "checked out in /w/other" {
		t.Fatalf("done = %q", got)
	}
}

// TestPlanCleanupListsEveryReportedBranch checks that every branch that the
// detail panel reports appears in the preview, also when it is not merged
// (ADR 0091).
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
		label  string
		reason string // "" for not listed
		server CleanupServer
	}{
		{b("wip", func(*git.CleanupBranch) {}), "not merged",
			"has no upstream and is not merged into origin/main; push it or delete it in the Git client", ServerNone},
		{b("ahead", func(c *git.CleanupBranch) { c.Upstream, c.Ahead = "origin/ahead", 2 }), "unpushed",
			"has commits not pushed to origin/ahead", ServerExists},
		{b("diverged", func(c *git.CleanupBranch) { c.Upstream, c.Ahead, c.Behind = "origin/diverged", 1, 3 }), "unpushed",
			"has commits not pushed to origin/diverged", ServerExists},
		{b("behind", func(c *git.CleanupBranch) { c.Upstream, c.Behind = "origin/behind", 3 }), "on server",
			"upstream origin/behind still exists", ServerExists},
		{b("release", func(*git.CleanupBranch) {}), "pinned", "pinned", ServerNone},
		// Not reported: up to date, too old, or ignored.
		{b("current", func(c *git.CleanupBranch) { c.Upstream = "origin/current" }), "", "", ServerExists},
		{b("old", func(c *git.CleanupBranch) { c.CommitTime = time.Now().AddDate(0, -3, 0) }), "", "", ServerNone},
		{b("archive/x", func(*git.CleanupBranch) {}), "", "", ServerNone},
	}
	for _, tc := range tests {
		rows := planCleanup(r, cleanupState(tc.branch))
		i := slices.IndexFunc(rows, func(c CleanupCandidate) bool { return c.Branch == tc.branch.Name })
		switch {
		case tc.reason == "" && i >= 0:
			t.Errorf("%s must not be listed: %q", tc.branch.Name, rows[i].Reason)
		case tc.reason == "":
		case i < 0:
			t.Errorf("%s is not listed", tc.branch.Name)
		case rows[i].Reason != (Reason{tc.label, tc.reason}) || rows[i].Server != tc.server || rows[i].Merge != NotMerged:
			t.Errorf("%s: reason %+v server %v merge %v, want %q %q %v not merged", tc.branch.Name,
				rows[i].Reason, rows[i].Server, rows[i].Merge, tc.label, tc.reason, tc.server)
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
		"in a partial clone":       func(st *git.BranchCleanup) { st.ContainmentChecked, st.PartialClone = false, domain.KnownValue(true) },
	} {
		st := cleanupState(ahead)
		mutate(&st)
		rows := planCleanup(r, st)
		if len(rows) != 1 || rows[0].Reason.Label != "unpushed" || rows[0].Merge != NotMerged {
			t.Errorf("%s: %+v", name, rows)
		}
	}
}

func TestPlanCleanupReportsServerState(t *testing.T) {
	rows := planCleanup(cleanupRepo(), cleanupState(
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
	for _, c := range planCleanup(cleanupRepo(), cleanupState(branches...)) {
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
	if rows := planCleanup(cleanupRepo(), st); len(rows) != 1 || rows[0].Merge != MergeUnchecked {
		t.Fatalf("without the squash check: %+v", rows)
	}
}

func TestPlanCleanupDescribesTheBranch(t *testing.T) {
	at := time.Unix(1_700_000_000, 0)
	rows := planCleanup(cleanupRepo(), cleanupState(git.CleanupBranch{Name: "a", CommitID: "c1",
		Upstream: "origin/a", Gone: true, MergedDefault: true, MergedHead: true, CommitTime: at, Subject: "Add a"}))
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	c := rows[0]
	if c.Upstream != "origin/a" || c.Default != "origin/main" || !c.CommitTime.Equal(at) || c.Subject != "Add a" {
		t.Fatalf("candidate = %+v", c)
	}
}

// TestPlanCleanupLabelsEveryReason checks the label of each reason to keep a
// branch; a deleted branch has none.
func TestPlanCleanupLabelsEveryReason(t *testing.T) {
	merged := func(name string) git.CleanupBranch {
		return git.CleanupBranch{Name: name, CommitID: "c-" + name, MergedDefault: true, MergedHead: true}
	}
	with := func(b git.CleanupBranch, f func(*git.CleanupBranch)) git.CleanupBranch { f(&b); return b }
	tests := []struct {
		branch git.CleanupBranch
		want   string
	}{
		{merged("deleted"), ""},
		{with(merged("here"), func(b *git.CleanupBranch) { b.Worktree = "/w/r" }), "checked out"},
		{with(merged("there"), func(b *git.CleanupBranch) { b.Worktree = "/w/other" }), "checked out"},
		{merged("release"), "pinned"},
		{git.CleanupBranch{Name: "left", CommitID: "x", Upstream: "origin/left", Gone: true}, "changes left"},
		{git.CleanupBranch{Name: "far", CommitID: "x", Upstream: "origin/far", Gone: true, SearchLimited: true}, "search limit"},
		{with(merged("unpushed"), func(b *git.CleanupBranch) { b.Upstream, b.Ahead = "origin/unpushed", 1 }), "unpushed"},
		{with(merged("server"), func(b *git.CleanupBranch) { b.Upstream = "origin/server" }), "on server"},
		{with(merged("fresh"), func(b *git.CleanupBranch) { b.CommitID = "d0" }), "no own commits"},
		{with(merged("behind"), func(b *git.CleanupBranch) { b.MergedHead = false }), "update first"},
		{with(merged("alias"), func(b *git.CleanupBranch) { b.AliasOf = "refs/heads/main" }), "alias"},
	}
	for _, tc := range tests {
		rows := planCleanup(cleanupRepo(), cleanupState(tc.branch))
		i := slices.IndexFunc(rows, func(c CleanupCandidate) bool { return c.Branch == tc.branch.Name })
		if i < 0 {
			t.Fatalf("%s is not listed", tc.branch.Name)
		}
		if rows[i].Reason.Label != tc.want {
			t.Errorf("%s: label %q (%q), want %q", tc.branch.Name, rows[i].Reason.Label, rows[i].Reason.Text, tc.want)
		}
	}

	st := cleanupState(git.CleanupBranch{Name: "old", CommitID: "x", Upstream: "origin/old", Gone: true})
	st.ContainmentChecked = false
	if rows := planCleanup(cleanupRepo(), st); len(rows) != 1 || rows[0].Reason.Label != "needs Git 2.38" {
		t.Fatalf("without the squash check: %+v", rows)
	}
	// An operation in progress is labeled with its name, as in the update.
	for op, want := range map[domain.OperationInProgress]string{domain.Rebasing: "rebasing", domain.Bisecting: "bisecting"} {
		st := cleanupState(git.CleanupBranch{Name: "s", CommitID: "s1", Upstream: "origin/s", Gone: true, ContainedIn: "m1"})
		st.InProgress = op
		if rows := planCleanup(cleanupRepo(), st); len(rows) != 1 || rows[0].Reason.Label != want {
			t.Errorf("%v: %+v", op, rows)
		}
	}
}

func TestPlanCleanupCarriesTheMergePoint(t *testing.T) {
	rows := planCleanup(cleanupRepo(), cleanupState(
		git.CleanupBranch{Name: "a", CommitID: "x", Upstream: "origin/a", Gone: true, ContainedIn: "m1"}))
	if len(rows) != 1 || !rows[0].Deletable() || rows[0].Merge != MergedByContent || rows[0].ContainedIn != "m1" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestPlanCleanupNamesTheSearchLimit(t *testing.T) {
	st := cleanupState(git.CleanupBranch{Name: "a", CommitID: "x", Upstream: "origin/a", Gone: true, SearchLimited: true})
	st.SearchLimit = 150
	rows := planCleanup(cleanupRepo(), st)
	want := "upstream gone, changes not in the first 150 commits of origin/main since the branch"
	if len(rows) != 1 || rows[0].Reason != (Reason{"search limit", want}) {
		t.Fatalf("rows = %+v, want reason %q", rows, want)
	}
}

func TestPlanCleanupWithoutContainmentCheck(t *testing.T) {
	st := cleanupState(git.CleanupBranch{Name: "a", CommitID: "x", Upstream: "origin/a", Gone: true})
	st.ContainmentChecked = false
	if got := planned(planCleanup(cleanupRepo(), st))["a"]; !strings.Contains(got, "Git 2.38") {
		t.Fatalf("a = %q", got)
	}
}

func TestPlanCleanupInAPartialClone(t *testing.T) {
	gone := git.CleanupBranch{Name: "a", CommitID: "x", Upstream: "origin/a", Gone: true}
	st := cleanupState(gone)
	st.ContainmentChecked, st.PartialClone = false, domain.KnownValue(true)
	if got := planned(planCleanup(cleanupRepo(), st))["a"]; !strings.Contains(got, "partial clone needs Git 2.44") {
		t.Errorf("without the check: a = %q", got)
	}
	gone.MissingObjects = true
	st = cleanupState(gone)
	st.PartialClone = domain.KnownValue(true)
	rows := planCleanup(cleanupRepo(), st)
	if got := planned(rows)["a"]; !strings.Contains(got, "missing from this partial clone") {
		t.Errorf("with missing objects: a = %q", got)
	}
	for _, c := range rows {
		if c.Branch == "a" && (c.Reason.Label != "partial clone" || !c.UncheckedInPartialClone() || c.Merge != MergeUnchecked) {
			t.Errorf("with missing objects: label %q, merge %v", c.Reason.Label, c.Merge)
		}
	}
}

func TestPlanCleanupKeepsCommitAndRepository(t *testing.T) {
	r := cleanupRepo()
	rows := planCleanup(r, cleanupState(git.CleanupBranch{Name: "a", CommitID: "c1", MergedDefault: true, MergedHead: true}))
	if len(rows) != 1 || rows[0].CommitID != "c1" || rows[0].Repository.ID != r.ID {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestPlanCleanupWithoutDefaultBranch(t *testing.T) {
	st := cleanupState(git.CleanupBranch{Name: "a", CommitID: "c1"})
	st.Default, st.DefaultID = "", ""
	rows := planCleanup(cleanupRepo(), st)
	if len(rows) != 1 || rows[0].Branch != "" || rows[0].Deletable() ||
		rows[0].Reason.Label != "default unknown" || !strings.Contains(rows[0].Reason.Text, "git remote set-head origin --auto") {
		t.Fatalf("rows = %+v", rows)
	}

	r := cleanupRepo()
	r.PrimaryRemote = nil
	st.Remote = ""
	if rows := planCleanup(r, st); len(rows) != 1 || rows[0].Reason != (Reason{"no remote", "no remote; the default branch is unknown"}) {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestPlanCleanupKeepsRefDeletesDuringRebaseOrBisect(t *testing.T) {
	squashed := git.CleanupBranch{Name: "squashed", CommitID: "s1", Upstream: "origin/squashed", Gone: true, ContainedIn: "m1"}
	merged := git.CleanupBranch{Name: "merged", CommitID: "m1", MergedDefault: true, MergedHead: true}
	for op, word := range map[domain.OperationInProgress]string{domain.Rebasing: "rebase", domain.Bisecting: "bisect"} {
		st := cleanupState(squashed, merged)
		st.InProgress = op
		got := planned(planCleanup(cleanupRepo(), st))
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
	rows := planCleanup(r, st)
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
	if len(blocked) != 1 || blocked[0].Repository.ID != missing.ID ||
		blocked[0].Reason != (Reason{"unavailable", "repository is missing"}) {
		t.Fatalf("blocked = %+v", blocked)
	}
}

// TestCleanupReadFailureKeepsTheErrorInFull checks the row of a repository
// whose branches could not be read: the view shortens its text.
func TestCleanupReadFailureKeepsTheErrorInFull(t *testing.T) {
	r := cleanupRepo()
	c := CleanupReadFailure(r, errors.New("timed out after 30s\nfatal: bad object"))
	want := Reason{"read failed", "reading branches failed: timed out after 30s\nfatal: bad object"}
	if c.Repository.ID != r.ID || c.Branch != "" || c.Deletable() || c.Reason != want {
		t.Fatalf("candidate = %+v", c)
	}
	checkVocabulary(t, c.Reason.Label)
	if c := CleanupReadFailure(r, nil); c.Reason != (Reason{"read failed", "reading branches failed"}) {
		t.Fatalf("without an error: %+v", c.Reason)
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
		label  string // of a skipped job
	}{
		{"deleted", cleanupState(a), nil, domain.StatusSucceeded, "", ""},
		{"gone", cleanupState(), nil, domain.StatusSkipped, "branch no longer exists", "branch deleted"},
		{"moved", cleanupState(func() git.CleanupBranch { b := a; b.CommitID = "c2"; return b }()), nil, domain.StatusSkipped,
			"branch moved since the preview; clean up again", "branch moved"},
		{"checked out meanwhile", cleanupState(func() git.CleanupBranch { b := a; b.Worktree = "/w/other"; return b }()), nil,
			domain.StatusSkipped, "checked out in /w/other", "checked out"},
		{"no longer merged", cleanupState(func() git.CleanupBranch { b := a; b.MergedDefault, b.MergedHead = false, false; return b }()), nil,
			domain.StatusSkipped, "branch is no longer merged", "not merged"},
		{"refused by Git", cleanupState(a), errors.New("not fully merged"), domain.StatusFailed, "not fully merged", ""},
		{"squash-merged", cleanupState(func() git.CleanupBranch {
			b := a
			b.Upstream, b.Gone, b.MergedDefault, b.MergedHead, b.ContainedIn = "origin/a", true, false, false, "m1"
			return b
		}()), nil, domain.StatusSucceeded, "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeGit{cleanup: tc.state, deleteErr: tc.err}
			js := jobsOf(cleanupJob, f, r, planned, time.Second)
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
			// The operations view shows the label of a skipped row.
			if got := skipLabel(ev.Error); got != tc.label {
				t.Fatalf("label = %q, want %q", got, tc.label)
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

func TestCleanupJobFinishesCheckedOutBranch(t *testing.T) {
	r := finishRepo()
	clean := domain.Inspection{Head: r.Head, Operation: r.Operation, Worktree: r.Worktree}
	dirty := clean
	dirty.Worktree.Value.Modified = 1
	switchedAway := clean
	switchedAway.Head.Value.Branch = "main"
	atDefault := finishState()
	atDefault.Branches[0].CommitID = "d0"
	notCheckedOut := finishState()
	notCheckedOut.Branches[0].Worktree, notCheckedOut.Branches[1].Worktree = "/w/r", ""
	tests := []struct {
		name      string
		in        domain.Inspection
		state     git.BranchCleanup
		ffErr     error
		switchErr error
		status    domain.OperationStatus
		reason    string
		label     string // of a skipped job
		ff        []string
		switched  []string
		deleted   []string
	}{
		{name: "finished", in: clean, state: finishState(), status: domain.StatusSucceeded,
			ff: []string{"main:m0..d0"}, switched: []string{"main"}, deleted: []string{"done"}},
		{name: "local main at the default commit", in: clean, state: atDefault, status: domain.StatusSucceeded,
			switched: []string{"main"}, deleted: []string{"done"}},
		{name: "changed since the preview", in: dirty, state: finishState(), status: domain.StatusSkipped,
			reason: "checked out with changes to tracked files", label: "checked out"},
		{name: "switched away meanwhile", in: switchedAway, state: notCheckedOut, status: domain.StatusSucceeded,
			deleted: []string{"done"}},
		{name: "fast-forward fails", in: clean, state: finishState(), ffErr: errors.New("cannot lock ref"),
			status: domain.StatusFailed, reason: "cannot lock ref", ff: []string{"main:m0..d0"}},
		{name: "switch fails", in: clean, state: finishState(), switchErr: errors.New("would be overwritten"),
			status: domain.StatusFailed, reason: "would be overwritten", ff: []string{"main:m0..d0"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeGit{inspection: tc.in, cleanup: tc.state, ffErr: tc.ffErr, switchErr: tc.switchErr}
			planned := planCleanup(r, finishState())
			if !planned[0].Finishes() {
				t.Fatalf("the preview must finish done: %+v", planned[0])
			}
			ev := runJobs(t, jobsOf(cleanupJob, f, r, planned[:1], time.Second))[0].Result
			if ev.Status != tc.status || (tc.reason != "" && (ev.Error == nil || !strings.Contains(ev.Error.Error(), tc.reason))) {
				t.Fatalf("result = %v %v", ev.Status, ev.Error)
			}
			if got := skipLabel(ev.Error); got != tc.label {
				t.Fatalf("label = %q, want %q", got, tc.label)
			}
			if !slices.Equal(f.ff, tc.ff) || !slices.Equal(f.switched, tc.switched) || !slices.Equal(f.deleted, tc.deleted) {
				t.Fatalf("fast-forwarded %v, switched %v, deleted %v; want %v, %v, %v",
					f.ff, f.switched, f.deleted, tc.ff, tc.switched, tc.deleted)
			}
		})
	}
}

// TestCleanupJobFinishesSquashMergedBranch checks that a squash-merged
// branch is deleted with the compare-and-delete after the switch, because
// git branch -d would refuse it.
func TestCleanupJobFinishesSquashMergedBranch(t *testing.T) {
	r := finishRepo()
	st := finishState()
	st.Branches[1].MergedDefault, st.Branches[1].ContainedIn = false, "c1"
	planned := planCleanup(r, st)
	if !planned[0].Finishes() || !planned[0].RefDelete {
		t.Fatalf("the preview must finish done with a compare-and-delete: %+v", planned[0])
	}
	f := &fakeGit{inspection: domain.Inspection{Head: r.Head, Operation: r.Operation, Worktree: r.Worktree}, cleanup: st}
	if ev := runJobs(t, jobsOf(cleanupJob, f, r, planned[:1], time.Second))[0].Result; ev.Status != domain.StatusSucceeded {
		t.Fatalf("result = %v %v", ev.Status, ev.Error)
	}
	if !slices.Equal(f.ff, []string{"main:m0..d0"}) || !slices.Equal(f.switched, []string{"main"}) ||
		!slices.Equal(f.deleted, []string{"done@c-done"}) {
		t.Fatalf("fast-forwarded %v, switched %v, deleted %v", f.ff, f.switched, f.deleted)
	}
}

// TestCleanupJobSkipsBranchCheckedOutSinceThePreview checks that a branch
// planned for an ordinary deletion is neither switched away from nor
// deleted when the recheck finds it checked out: the job did not inspect
// the worktree again, so it cannot finish the branch.
func TestCleanupJobSkipsBranchCheckedOutSinceThePreview(t *testing.T) {
	r := finishRepo()
	st := finishState()
	st.Branches[1].Worktree = ""
	planned := planCleanup(r, st)
	if !planned[0].Deletable() || planned[0].Finishes() {
		t.Fatalf("the preview must delete done without a switch: %+v", planned[0])
	}
	f := &fakeGit{inspection: domain.Inspection{Head: r.Head, Operation: r.Operation, Worktree: r.Worktree}, cleanup: finishState()}
	ev := runJobs(t, jobsOf(cleanupJob, f, r, planned[:1], time.Second))[0].Result
	if ev.Status != domain.StatusSkipped || ev.Error == nil || skipLabel(ev.Error) != "checked out" ||
		!strings.HasPrefix(ev.Error.Error(), "checked out since the preview; clean up again") {
		t.Fatalf("result = %v %v", ev.Status, ev.Error)
	}
	if len(f.ff) != 0 || len(f.switched) != 0 || len(f.deleted) != 0 {
		t.Fatalf("fast-forwarded %v, switched %v, deleted %v", f.ff, f.switched, f.deleted)
	}
}

// TestCleanupFinishesMergedCheckedOutBranch finishes a branch that is
// checked out after its pull request was merged and deleted on the server,
// while the local main is behind: the worktree ends on main at the commit
// of origin/main, clean, and the branch is deleted. A merge commit keeps the
// test independent of the squash check of Git 2.38.
func TestCleanupFinishesMergedCheckedOutBranch(t *testing.T) {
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
	tu.Git(t, other, "merge", "-q", "--no-ff", "-m", "merge done (#1)", "origin/done")
	tu.Commit(t, other, "d", "d\n", "after done")
	tu.Git(t, other, "push", "-q", "origin", "main", ":done")
	tu.Git(t, clone, "fetch", "-q", "--prune")
	tu.WriteFile(t, filepath.Join(clone, "notes"), "untracked\n")

	c := git.New("git")
	ctx := context.Background()
	v := c.Validate(ctx, clone)
	r := domain.Repository{ID: domain.RepositoryID(clone), StoreID: domain.StoreID(v.Location.CommonDir),
		Availability: v.Availability, Location: v.Location, PrimaryRemote: &domain.Remote{Name: "origin"}}
	in, err := c.Inspect(ctx, r.Location, git.InspectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r.ApplyInspection(1, in, nil, time.Now())
	st, err := c.ReadBranchCleanup(ctx, r.Location, "origin", nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := planCleanup(r, st)
	if len(rows) != 1 || rows[0].Branch != "done" || !rows[0].Finishes() {
		t.Fatalf("rows = %v", planned(rows))
	}
	if ev := runJobs(t, jobsOf(cleanupJob, c, r, rows, 10*time.Second))[0].Result; ev.Status != domain.StatusSucceeded {
		t.Fatalf("result = %v %v", ev.Status, ev.Error)
	}
	if head := tu.Git(t, clone, "symbolic-ref", "HEAD"); head != "refs/heads/main" {
		t.Fatalf("HEAD = %s", head)
	}
	if main, def := tu.Git(t, clone, "rev-parse", "main"), tu.Git(t, clone, "rev-parse", "origin/main"); main != def {
		t.Fatalf("main = %s, want origin/main %s", main, def)
	}
	if status := tu.Git(t, clone, "status", "--porcelain", "--untracked-files=no"); status != "" {
		t.Fatalf("worktree not clean:\n%s", status)
	}
	if out, err := tu.TryGit(clone, "rev-parse", "--verify", "-q", "refs/heads/done"); err == nil {
		t.Fatalf("done still exists: %s", out)
	}
	if got, _ := os.ReadFile(filepath.Join(clone, "notes")); string(got) != "untracked\n" {
		t.Fatalf("untracked file = %q", got)
	}
}

func TestCleanupJobRechecksAtTheMergePoint(t *testing.T) {
	r := cleanupRepo()
	f := &fakeGit{cleanup: cleanupState()}
	planned := []CleanupCandidate{{Repository: r, Branch: "a", CommitID: "c1", ContainedIn: "m1"}}
	runJobs(t, jobsOf(cleanupJob, f, r, planned, time.Second))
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
	rows := planCleanup(r, st)
	if got := planned(rows)["feature"]; got != "delete-ref" {
		t.Fatalf("feature = %q", got)
	}
	if ev := runJobs(t, jobsOf(cleanupJob, c, r, rows, 10*time.Second))[0].Result; ev.Status != domain.StatusSucceeded {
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
	rows := planCleanup(read[0], cleanupState(git.CleanupBranch{Name: "keep", CommitID: "c1", MergedDefault: true, MergedHead: true}))
	if got := planned(rows)["keep"]; got != "pinned" {
		t.Fatalf("keep = %q", got)
	}
}
