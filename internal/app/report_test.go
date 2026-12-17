package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
)

// reportStatus returns a Status of repos without operation results.
func reportStatus(repos ...domain.Repository) *Status {
	return &Status{Repositories: repos, ops: NewOperations(nil, nil, time.Now), now: time.Now()}
}

func TestReportAvailabilityValues(t *testing.T) {
	for a, want := range map[domain.Availability]string{
		domain.Available:        "available",
		domain.Missing:          "missing",
		domain.NotARepository:   "not_a_repository",
		domain.NotWorktreeRoot:  "not_worktree_root",
		domain.BareRepository:   "bare",
		domain.UntrustedOwner:   "untrusted_owner",
		domain.ValidationFailed: "validation_failed",
	} {
		r := domain.Repository{Name: "r", Availability: a}
		if got := repositoryReport(reportStatus(r), &r).Availability; got != want {
			t.Errorf("%v: availability = %q, want %q", a, got, want)
		}
	}
}

func TestReportOperationValues(t *testing.T) {
	for op, want := range map[domain.OperationInProgress]string{
		domain.NoOperation:   "none",
		domain.Merging:       "merging",
		domain.Rebasing:      "rebasing",
		domain.CherryPicking: "cherry_picking",
		domain.Reverting:     "reverting",
		domain.Bisecting:     "bisecting",
	} {
		r := domain.Repository{Name: "r"}
		r.Operation = domain.KnownValue(op)
		r.Worktree = domain.KnownValue(domain.WorktreeState{})
		rr := repositoryReport(reportStatus(r), &r)
		if rr.Worktree == nil || rr.Worktree.Operation == nil || *rr.Worktree.Operation != want {
			t.Errorf("%v: worktree = %v, want operation %q", op, rr.Worktree, want)
		}
	}
}

func TestReportStashesWithUnknownWorktree(t *testing.T) {
	r := domain.Repository{Name: "r"}
	r.Stashes = domain.KnownValue(2)
	rr := repositoryReport(reportStatus(r), &r)
	if rr.Worktree != nil || rr.Stashes == nil || *rr.Stashes != 2 {
		t.Errorf("worktree = %v, stashes = %v, want null and 2", rr.Worktree, rr.Stashes)
	}
}

func TestReportStoreOfWorktrees(t *testing.T) {
	main := domain.Repository{Name: "api", StoreID: "/src/api/.git",
		Location: domain.Location{WorktreeRoot: "/src/api", GitDir: "/src/api/.git", CommonDir: "/src/api/.git"}}
	linked := domain.Repository{Name: "api-hotfix", StoreID: "/src/api/.git",
		Location: domain.Location{WorktreeRoot: "/src/api-hotfix", GitDir: "/src/api/.git/worktrees/api-hotfix", CommonDir: "/src/api/.git"}}
	for _, tc := range []struct {
		r      domain.Repository
		linked bool
	}{{main, false}, {linked, true}} {
		rr := repositoryReport(reportStatus(tc.r), &tc.r)
		if rr.Store == nil || *rr.Store != "/src/api/.git" || rr.Linked == nil || *rr.Linked != tc.linked {
			t.Errorf("%s: store = %v, linked = %v; want /src/api/.git and %v", tc.r.Name, rr.Store, rr.Linked, tc.linked)
		}
	}
}

func TestReportStoreOfUnavailableEntry(t *testing.T) {
	r := domain.Repository{Name: "old", Path: "/src/old", Availability: domain.Missing}
	if rr := repositoryReport(reportStatus(r), &r); rr.Store != nil || rr.Linked != nil {
		t.Errorf("store = %v, linked = %v; want null", rr.Store, rr.Linked)
	}
}

func TestReportRemoteURLStaysUsable(t *testing.T) {
	for url, want := range map[string]string{
		"https://user:token@github.com/o/r.git": "https://github.com/o/r.git",
		"https://ghp_token@github.com/o/r.git":  "https://github.com/o/r.git",
		"ssh://git@github.com/o/r.git":          "ssh://git@github.com/o/r.git",
		"ssh://me:secret@host/r.git":            "ssh://me@host/r.git",
		"git@github.com:o/r.git":                "git@github.com:o/r.git",
	} {
		r := domain.Repository{Name: "r", PrimaryRemote: &domain.Remote{Name: "origin", URL: url}}
		if rr := repositoryReport(reportStatus(r), &r); rr.Remote == nil || rr.Remote.URL != want {
			t.Errorf("%s: remote = %+v, want %s", url, rr.Remote, want)
		}
	}
}

func TestReportRemotes(t *testing.T) {
	r := domain.Repository{Name: "r"}
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "https://u:t@host/r.git"}, {Name: "upstream", URL: "git@host:o/r.git"}})
	rr := repositoryReport(reportStatus(r), &r)
	want := []RemoteReport{{Name: "origin", URL: "https://host/r.git"}, {Name: "upstream", URL: "git@host:o/r.git"}}
	if !slices.Equal(rr.Remotes, want) {
		t.Errorf("remotes = %+v, want %+v", rr.Remotes, want)
	}
	r.Remotes = domain.KnownValue([]domain.Remote{})
	if rr := repositoryReport(reportStatus(r), &r); rr.Remotes == nil || len(rr.Remotes) != 0 {
		t.Errorf("remotes without a remote = %#v, want []", rr.Remotes)
	}
	r.Remotes = domain.Known[[]domain.Remote]{}
	if rr := repositoryReport(reportStatus(r), &r); rr.Remotes != nil {
		t.Errorf("unknown remotes = %#v, want null", rr.Remotes)
	}
}

func TestReportExpectedRemote(t *testing.T) {
	url := func(s string) *string { return &s }
	for _, tc := range []struct {
		expected *domain.ExpectedRemote
		want     *ExpectedRemoteReport
	}{
		{&domain.ExpectedRemote{URL: "https://u:t@host/r.git"}, &ExpectedRemoteReport{Name: "origin", URL: url("https://host/r.git")}},
		{&domain.ExpectedRemote{Name: "upstream", URL: "git@host:o/r.git"}, &ExpectedRemoteReport{Name: "upstream", URL: url("git@host:o/r.git")}},
		{&domain.ExpectedRemote{Name: "upstream"}, &ExpectedRemoteReport{Name: "upstream"}},
		{nil, nil},
	} {
		// A missing entry still reports the remote that it should have.
		r := domain.Repository{Name: "r", Availability: domain.Missing, ExpectedRemote: tc.expected}
		rr := repositoryReport(reportStatus(r), &r)
		if !reflect.DeepEqual(rr.ExpectedRemote, tc.want) {
			t.Errorf("%+v: expected_remote = %+v, want %+v", tc.expected, rr.ExpectedRemote, tc.want)
		}
	}
}

func TestReportBranchCommit(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 30, 0, 0, time.UTC)
	r := domain.Repository{Name: "r"}
	r.Branches = domain.KnownValue([]domain.BranchState{
		{Name: "release", CommitID: "abc123def", ShortID: "abc123d", Author: "Jane Doe", Subject: "Prepare release",
			CommitTime: at, Upstream: "origin/release", Behind: 2, Pinned: true},
		{Name: "stable", Pinned: true, Missing: true},
	})
	rr := repositoryReport(reportStatus(r), &r)
	want := CommitReport{Hash: "abc123def", ShortHash: "abc123d", Author: "Jane Doe", Subject: "Prepare release", Time: at}
	if c := rr.Branches[0].Commit; c == nil || *c != want {
		t.Errorf("commit of release = %+v, want %+v", c, want)
	}
	if c := rr.Branches[1].Commit; c != nil {
		t.Errorf("commit of a missing branch = %+v, want null", c)
	}
	data, err := json.Marshal(rr.Branches[0])
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("commit_time")) {
		t.Errorf("a branch must have commit instead of commit_time: %s", data)
	}
}

func TestReportSubmoduleCommits(t *testing.T) {
	r := domain.Repository{Name: "r"}
	r.Worktree = domain.KnownValue(domain.WorktreeState{Modified: 3, SubmoduleCommits: 2})
	rr := repositoryReport(reportStatus(r), &r)
	if rr.Worktree == nil || rr.Worktree.SubmoduleCommits != 2 || rr.Worktree.Modified != 3 {
		t.Errorf("worktree = %+v, want 2 submodule commits among 3 modified entries", rr.Worktree)
	}
}

func TestReportUntrackedMode(t *testing.T) {
	for _, tc := range []struct {
		w         domain.WorktreeState
		untracked *int
		mode      string
	}{
		{domain.WorktreeState{Untracked: 4, UntrackedChecked: true}, ptr(4), "normal"},
		{domain.WorktreeState{}, nil, "no"},
	} {
		r := domain.Repository{Name: "r"}
		r.Worktree = domain.KnownValue(tc.w)
		rr := repositoryReport(reportStatus(r), &r)
		if rr.Worktree == nil || !reflect.DeepEqual(rr.Worktree.Untracked, tc.untracked) || rr.Worktree.UntrackedMode != tc.mode {
			t.Errorf("%+v: worktree = %+v, want untracked %v with mode %q", tc.w, rr.Worktree, tc.untracked, tc.mode)
		}
	}
}

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata")

// goldenStatus returns a fixed status that fills every field of the report
// at least once: a dirty repository with other branches, a detached one
// without a family whose fetch failed, and a missing one.
func goldenStatus() *Status {
	at := func(s string) time.Time {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			panic(err)
		}
		return t
	}
	inspected := domain.InspectionInfo{Generation: 1, FinishedAt: at("2026-11-23T16:59:00Z")}
	remotes := func(url string) domain.Known[[]domain.Remote] {
		return domain.KnownValue([]domain.Remote{{Name: "origin", URL: url}})
	}

	hq := domain.Repository{ID: "/home/me/src/headquarters", Name: "headquarters",
		Path: "/home/me/src/headquarters", Family: "mmo-con", Inspected: inspected,
		StoreID: "/home/me/src/headquarters/.git", Location: domain.Location{WorktreeRoot: "/home/me/src/headquarters",
			GitDir: "/home/me/src/headquarters/.git", CommonDir: "/home/me/src/headquarters/.git"}}
	hq.Head = domain.KnownValue(domain.HeadState{Branch: "main", CommitID: "3077302d"})
	hq.Operation = domain.KnownValue(domain.NoOperation)
	hq.Worktree = domain.KnownValue(domain.WorktreeState{Modified: 2, Untracked: 1, UntrackedChecked: true})
	hq.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main", Behind: 3})
	hq.Stashes = domain.KnownValue(1)
	hq.Remotes = remotes("https://user:token@github.com/mmo-con/headquarters.git")
	hq.PrimaryRemote = &hq.Remotes.Value[0]
	hq.ExpectedRemote = &domain.ExpectedRemote{Name: "origin"}
	hq.LastFetch = domain.KnownValue(ptr(at("2026-10-01T08:12:00Z")))
	hq.LastCommit = domain.KnownValue(&domain.CommitSummary{ID: "3077302d4c1e0b6f1a2b3c4d5e6f708192a3b4c5",
		ShortID: "3077302", Author: "Jane Doe", Subject: "docs: streamline README", Time: at("2026-11-22T20:41:00Z")})
	hq.Branches = domain.KnownValue([]domain.BranchState{
		{Name: "release", Upstream: "origin/release", Behind: 2, Pinned: true, CommitID: "5c1a0e2b7d3f4a6c8e9b0d1f2a3c4e5f60718293",
			ShortID: "5c1a0e2", Author: "Jane Doe", Subject: "Prepare 2.1", CommitTime: at("2026-11-20T09:30:00Z")},
		{Name: "stable", Pinned: true, Missing: true},
		{Name: "feature/x", Upstream: "origin/feature/x", Gone: true, CommitID: "7e2f1a0c9b8d7e6f5a4b3c2d1e0f9a8b7c6d5e4f",
			ShortID: "7e2f1a0", Author: "Sam Roe", Subject: "Add the x feature", CommitTime: at("2026-11-19T10:00:00Z")},
		{Name: "spike", CommitID: "0a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d", ShortID: "0a1b2c3", Author: "Jane Doe",
			Subject: "Try a new parser", CommitTime: at("2026-11-18T11:00:00Z")},
	})

	notes := domain.Repository{ID: "/home/me/notes", Name: "notes", Path: "/home/me/notes",
		Family: domain.UngroupedFamily, Inspected: inspected,
		StoreID: "/home/me/notes/.git", Location: domain.Location{WorktreeRoot: "/home/me/notes",
			GitDir: "/home/me/notes/.git", CommonDir: "/home/me/notes/.git"}}
	notes.Head = domain.KnownValue(domain.HeadState{CommitID: "9ebb42d0", Detached: true})
	notes.Operation = domain.KnownValue(domain.Rebasing)
	notes.Worktree = domain.KnownValue(domain.WorktreeState{Conflicts: 1})
	notes.Upstream = domain.KnownValue(domain.UpstreamState{})
	notes.Stashes = domain.KnownValue(0)
	notes.Remotes = remotes("https://example.com/notes.git")
	notes.PrimaryRemote = &notes.Remotes.Value[0]
	notes.LastFetch = domain.KnownValue[*time.Time](nil)
	notes.LastCommit = domain.KnownValue(&domain.CommitSummary{ID: "9ebb42d0a1b2c3d4e5f60718293a4b5c6d7e8f90",
		ShortID: "9ebb42d", Author: "Jane Doe", Subject: "wip", Time: at("2026-11-21T12:00:00Z")})
	notes.Branches = domain.KnownValue([]domain.BranchState{})

	// A clone of an empty remote: its branch has no commits yet.
	scratch := domain.Repository{ID: "/home/me/scratch", Name: "scratch", Path: "/home/me/scratch",
		Family: domain.UngroupedFamily, Inspected: inspected,
		StoreID: "/home/me/scratch/.git", Location: domain.Location{WorktreeRoot: "/home/me/scratch",
			GitDir: "/home/me/scratch/.git", CommonDir: "/home/me/scratch/.git"}}
	scratch.Head = domain.KnownValue(domain.HeadState{Branch: "main", Unborn: true})
	scratch.Operation = domain.KnownValue(domain.NoOperation)
	scratch.Worktree = domain.KnownValue(domain.WorktreeState{UntrackedChecked: true})
	scratch.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main"})
	scratch.Stashes = domain.KnownValue(0)
	scratch.Remotes = remotes("https://example.com/scratch.git")
	scratch.PrimaryRemote = &scratch.Remotes.Value[0]
	scratch.LastFetch = domain.KnownValue(ptr(at("2026-11-23T16:58:00Z")))
	scratch.LastCommit = domain.KnownValue[*domain.CommitSummary](nil)
	scratch.Branches = domain.KnownValue([]domain.BranchState{})

	missing := domain.Repository{ID: "/home/me/old", Name: "old", Path: "/home/me/old", Family: "archive",
		Availability: domain.Missing, ExpectedRemote: &domain.ExpectedRemote{URL: "git@github.com:me/old.git"}, EntryError: errors.New("stat /home/me/old: no such file or directory")}

	s := &Status{Repositories: []domain.Repository{hq, notes, scratch, missing},
		ops: NewOperations(nil, nil, time.Now), now: at("2026-11-23T17:00:00Z")}
	s.ops.last[notes.ID] = domain.OperationResult{RepositoryID: notes.ID, Operation: domain.OperationFetch,
		Status: domain.StatusFailed, Error: errors.New("git exited with status 128: fatal: repository not found")}
	return s
}

func TestReportGolden(t *testing.T) {
	s := goldenStatus()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(NewReport(s, s.now)); err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "status.golden.json")
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v; run go test ./internal/app -run TestReportGolden -update", err)
	}
	if !bytes.Equal(buf.Bytes(), want) {
		t.Errorf("report differs from %s; review the change and run with -update:\n%s", golden, buf.String())
	}
}

func TestReportTimesHaveWholeSeconds(t *testing.T) {
	// The modification time of FETCH_HEAD has nanoseconds; commit times do
	// not, but the report must not depend on that.
	at := time.Date(2026, 11, 23, 8, 12, 0, 564312713, time.FixedZone("CET", 3600))
	want := time.Date(2026, 11, 23, 7, 12, 0, 0, time.UTC)
	r := domain.Repository{Name: "r"}
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.LastFetch = domain.KnownValue(&at)
	r.LastCommit = domain.KnownValue(&domain.CommitSummary{Time: at})
	r.Branches = domain.KnownValue([]domain.BranchState{{Name: "b", CommitTime: at}})
	s := reportStatus(r)
	rep := NewReport(s, at)
	rr := rep.Repositories[0]
	for name, got := range map[string]*time.Time{
		"generated_at": &rep.GeneratedAt, "last_fetch": rr.LastFetch,
		"head.commit.time": &rr.Head.Commit.Time, "branches[0].commit.time": &rr.Branches[0].Commit.Time,
	} {
		if got == nil || !got.Equal(want) || got.Location() != time.UTC {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
}

func TestReportStatesAndHealthUseTheSameTime(t *testing.T) {
	// Five days before the time of the status, so its fetch is not stale
	// then, but long before the time the test runs.
	now := time.Date(2020, 1, 10, 12, 0, 0, 0, time.UTC)
	fetched := now.Add(-5 * 24 * time.Hour)
	r := domain.Repository{Name: "r", Inspected: domain.InspectionInfo{Generation: 1, FinishedAt: now}}
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Operation = domain.KnownValue(domain.NoOperation)
	r.Worktree = domain.KnownValue(domain.WorktreeState{UntrackedChecked: true})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main"})
	r.Stashes = domain.KnownValue(0)
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "https://example.com/r.git"}})
	r.LastFetch = domain.KnownValue(&fetched)
	s := reportStatus(r)
	s.now = now
	rr := NewReport(s, now).Repositories[0]
	if rr.Health != "ok" || slices.Contains(rr.States, "stale") {
		t.Errorf("health = %s, states = %v, want ok and not stale", rr.Health, rr.States)
	}
}

// TestUnbornBranchWithUpstream checks a branch without commits whose
// upstream is configured: Git compares no commits for it, so it is neither
// without upstream nor in need of attention for that reason, the report
// leaves gone, ahead, and behind null, and it sorts with the repositories
// without an upstream rather than with those that are up to date.
func TestUnbornBranchWithUpstream(t *testing.T) {
	now := time.Now()
	r := domain.Repository{Name: "new", Availability: domain.Available, Inspected: domain.InspectionInfo{Generation: 1, FinishedAt: now}}
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main", Unborn: true})
	r.Operation = domain.KnownValue(domain.NoOperation)
	r.Worktree = domain.KnownValue(domain.WorktreeState{UntrackedChecked: true})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main"})
	r.Stashes = domain.KnownValue(0)
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "https://example.com/r.git"}})
	r.LastFetch = domain.KnownValue(&now)
	s := reportStatus(r)
	if s.Is(&r, "noupstream") || s.Health(&r) != HealthOK {
		t.Errorf("noupstream %v, health %s, want neither noupstream nor attention", s.Is(&r, "noupstream"), s.Health(&r))
	}
	data, err := json.Marshal(repositoryReport(s, &r).Head.Upstream)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"name":"origin/main","gone":null,"ahead":null,"behind":null}`; string(data) != want {
		t.Errorf("upstream = %s, want %s", data, want)
	}
	without := r
	without.Upstream = domain.KnownValue(domain.UpstreamState{})
	if got, want := upstreamRank(&r), upstreamRank(&without); got != want {
		t.Errorf("upstream rank %d, want %d as without an upstream", got, want)
	}
}

// nullExplanations maps every field that can be null in an entry with known
// true, with array indices written as [], to the check that the entry
// explains the null (ADR 0080). up holds the enclosing objects, the nearest
// first; the last one is the entry.
var nullExplanations = map[string]func(up []map[string]any) bool{
	// No family: the dashboard shows it as Ungrouped.
	"family":                     func([]map[string]any) bool { return true },
	"head.branch":                func(up []map[string]any) bool { return up[0]["state"] == "detached" },
	"head.commit":                func(up []map[string]any) bool { return up[0]["state"] == "unborn" },
	"head.upstream.name":         func([]map[string]any) bool { return true },
	"head.upstream.gone":         func(up []map[string]any) bool { return up[1]["state"] == "unborn" },
	"head.upstream.ahead":        upstreamMissing,
	"head.upstream.behind":       upstreamMissing,
	"worktree.untracked":         func(up []map[string]any) bool { return up[0]["untracked_mode"] == "no" },
	"branches[].upstream":        func(up []map[string]any) bool { return up[0]["state"] == "missing" },
	"branches[].commit":          func(up []map[string]any) bool { return up[0]["state"] == "missing" },
	"branches[].upstream.name":   func(up []map[string]any) bool { return up[1]["state"] == "noupstream" },
	"branches[].upstream.ahead":  upstreamMissing,
	"branches[].upstream.behind": upstreamMissing,
	// [branches].enabled = false, the one null that only the configuration
	// explains.
	"branches":        func([]map[string]any) bool { return true },
	"remote":          func(up []map[string]any) bool { r, ok := up[0]["remotes"].([]any); return ok && len(r) == 0 },
	"expected_remote": func([]map[string]any) bool { return true },
	// The entry names a remote without a URL, which only the configuration
	// tells.
	"expected_remote.url": func([]map[string]any) bool { return true },
	// With known true, never fetched.
	"last_fetch":         func([]map[string]any) bool { return true },
	"fetch_result":       func([]map[string]any) bool { return true },
	"fetch_result.error": func(up []map[string]any) bool { return up[0]["status"] != "failed" },
	"error":              func([]map[string]any) bool { return true },
}

// upstreamMissing explains a null ahead or behind: the upstream has no name
// or is gone, or the branch has no commits.
func upstreamMissing(up []map[string]any) bool {
	return up[0]["name"] == nil || up[0]["gone"] == true || len(up) > 1 && up[1]["state"] == "unborn"
}

// TestReportExplainsEveryNull checks the rule of ADR 0080 on the golden
// report: in an entry with known true, every null is listed in
// nullExplanations, and the entry explains it.
func TestReportExplainsEveryNull(t *testing.T) {
	s := goldenStatus()
	data, err := json.Marshal(NewReport(s, s.now))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct{ Repositories []map[string]any }
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	var walk func(name, path string, v any, up []map[string]any)
	walk = func(name, path string, v any, up []map[string]any) {
		switch v := v.(type) {
		case nil:
			explained, listed := nullExplanations[path]
			switch {
			case !listed:
				t.Errorf("%s: %s is null without an explanation in ADR 0080", name, path)
			case !explained(up):
				t.Errorf("%s: %s is null, but the entry does not explain it", name, path)
			}
		case map[string]any:
			for k, f := range v {
				p := k
				if path != "" {
					p = path + "." + k
				}
				walk(name, p, f, append([]map[string]any{v}, up...))
			}
		case []any:
			for _, e := range v {
				walk(name, path+"[]", e, up)
			}
		}
	}
	for _, r := range doc.Repositories {
		if r["known"] == true {
			walk(r["name"].(string), "", r, nil)
		}
	}
}

// The reason of a --fail-on match is a single safe line, so that each line on
// standard error stands for one repository.
func TestReportMatchReasonIsOneSafeLine(t *testing.T) {
	r := domain.Repository{ID: "a", Name: "a", Path: "/a", Availability: domain.ValidationFailed,
		EntryError: errors.New("first line\nsecond \x1b[31mline https://user:secret@example.com/a.git")}
	rep := NewReport(reportStatus(r), time.Now())
	matched, reason := rep.Repositories[0].Match([]string{"unknown", "error"})
	if got := strings.Join(matched, " "); got != "error unknown" {
		t.Errorf("matched = %q", got)
	}
	if want := "first line second \ufffd[31mline https://***@example.com/a.git"; reason != want {
		t.Errorf("reason = %q, want %q", reason, want)
	}
}

// TestReportCountsAnIncompleteFetchAsStale checks that a repository whose
// last fetch brought nothing is stale, whatever its age, in the report and
// in the filter, while the report keeps the time of that fetch.
// TestReportOfAnUnknownFetchTimeIsUnknown checks that a fetch time that
// could not be determined, such as that of a store whose linked worktree
// cannot be read, is not reported as never fetched (ADR 0080).
func TestReportOfAnUnknownFetchTimeIsUnknown(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	r := domain.Repository{Name: "r", Availability: domain.Available, Inspected: domain.InspectionInfo{Generation: 1, FinishedAt: now}}
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Operation = domain.KnownValue(domain.NoOperation)
	r.Worktree = domain.KnownValue(domain.WorktreeState{UntrackedChecked: true})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main"})
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "https://example.com/r.git"}})
	s := reportStatus(r)
	s.now = now
	rr := NewReport(s, now).Repositories[0]
	if rr.Known || !slices.Contains(rr.States, "unknown") || rr.Health != "unknown" {
		t.Errorf("known %v, states %v, health %s; want unknown", rr.Known, rr.States, rr.Health)
	}
}

func TestReportCountsAnIncompleteFetchAsStale(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	fetched := now.Add(-time.Minute)
	r := domain.Repository{Name: "r", Inspected: domain.InspectionInfo{Generation: 1, FinishedAt: now}}
	r.Head = domain.KnownValue(domain.HeadState{Branch: "main"})
	r.Operation = domain.KnownValue(domain.NoOperation)
	r.Worktree = domain.KnownValue(domain.WorktreeState{UntrackedChecked: true})
	r.Upstream = domain.KnownValue(domain.UpstreamState{Configured: true, Ref: "origin/main"})
	r.Remotes = domain.KnownValue([]domain.Remote{{Name: "origin", URL: "https://example.com/r.git"}})
	r.LastFetch = domain.KnownValue(&fetched)
	for _, empty := range []bool{false, true} {
		r.LastFetchEmpty = empty
		s := reportStatus(r)
		s.now = now
		rr := NewReport(s, now).Repositories[0]
		if got := slices.Contains(rr.States, "stale"); got != empty {
			t.Errorf("empty %v: states = %v", empty, rr.States)
		}
		if (rr.Health == "attention") != empty {
			t.Errorf("empty %v: health = %s", empty, rr.Health)
		}
		if rr.LastFetch == nil || !time.Time(*rr.LastFetch).Equal(fetched) {
			t.Errorf("empty %v: last_fetch = %v, want %v", empty, rr.LastFetch, fetched)
		}
	}
}
