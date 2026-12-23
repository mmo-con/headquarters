package git

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mmo-con/headquarters/internal/domain"
)

func TestParseStatusHeadersAndCounts(t *testing.T) {
	out := "# branch.oid 1234567890abcdef\x00" +
		"# branch.head main\x00" +
		"# branch.upstream origin/main\x00" +
		"# branch.ab +2 -3\x00" +
		"# stash 4\x00" +
		"# future.header x\x00" + // unknown header: ignored
		"1 M. N... 100644 100644 100644 aaa bbb staged.txt\x00" +
		"1 .M N... 100644 100644 100644 aaa bbb modified.txt\x00" +
		"1 MM N... 100644 100644 100644 aaa bbb both.txt\x00" +
		"1 .D N... 100644 100644 000000 aaa aaa deleted.txt\x00" +
		"1 D. N... 100644 000000 000000 aaa 000 staged-delete.txt\x00" +
		"1 .T N... 100644 100644 120000 aaa aaa typechange\x00" +
		"2 R. N... 100644 100644 100644 aaa aaa R100 new name.txt\x00old name.txt\x00" +
		"u UU N... 100644 100644 100644 100644 aaa bbb ccc conflict.txt\x00" +
		"? untracked.txt\x00" +
		"! ignored.txt\x00"
	st, err := parseStatus([]byte(out), true)
	if err != nil {
		t.Fatal(err)
	}
	if st.Head.Branch != "main" || st.Head.CommitID != "1234567890abcdef" || st.Head.Detached || st.Head.Unborn {
		t.Errorf("head = %+v", st.Head)
	}
	u := st.Upstream
	if !u.Configured || u.Gone || u.Ref != "origin/main" || u.Ahead != 2 || u.Behind != 3 || !u.Diverged() {
		t.Errorf("upstream = %+v", u)
	}
	w := st.Worktree
	want := struct{ staged, modified, deleted, renamed, conflicts, untracked int }{4, 3, 1, 1, 1, 1}
	got := struct{ staged, modified, deleted, renamed, conflicts, untracked int }{w.Staged, w.Modified, w.Deleted, w.Renamed, w.Conflicts, w.Untracked}
	if got != want {
		t.Errorf("counts = %+v, want %+v", got, want)
	}
	if !w.UntrackedChecked || w.Clean() {
		t.Errorf("worktree = %+v", w)
	}
	if st.Stashes != 4 {
		t.Errorf("stashes = %d, want 4", st.Stashes)
	}
}

func TestParseStatusCountsSubmoduleCommits(t *testing.T) {
	out := "# branch.oid 1234567890abcdef\x00" +
		"# branch.head main\x00" +
		"1 .M SC.. 160000 160000 160000 aaa aaa moved\x00" + // new commit only
		"1 .M SCM. 160000 160000 160000 aaa aaa moved-and-changed\x00" +
		"1 .M S.M. 160000 160000 160000 aaa aaa changed\x00" +
		"1 M. SC.. 160000 160000 160000 aaa bbb staged\x00"
	st, err := parseStatus([]byte(out), true)
	if err != nil {
		t.Fatal(err)
	}
	if w := st.Worktree; w.SubmoduleCommits != 1 || w.Modified != 3 || w.Staged != 1 {
		t.Errorf("worktree = %+v, want 1 submodule commit, 3 modified, 1 staged", w)
	}
}

// TestParseStatusCountsIntentToAdd checks that a file added with git add -N,
// which is in the index without content, counts as modified.
func TestParseStatusCountsIntentToAdd(t *testing.T) {
	out := "# branch.oid 1234567890abcdef\x00" +
		"# branch.head main\x00" +
		"1 .A N... 000000 000000 100644 0000000000000000000000000000000000000000 0000000000000000000000000000000000000000 new\x00"
	st, err := parseStatus([]byte(out), true)
	if err != nil {
		t.Fatal(err)
	}
	if w := st.Worktree; w.Modified != 1 || w.Clean() {
		t.Errorf("worktree = %+v, want 1 modified", w)
	}
}

// changeLines renders the listed changes as "XY path", with the original
// path of a rename before an arrow and markers for submodules and
// conflicts.
func changeLines(cl domain.ChangeList) []string {
	var out []string
	for _, c := range cl.Entries {
		l := string([]byte{c.Index, c.Worktree}) + " "
		if c.OrigPath != "" {
			l += c.OrigPath + " -> "
		}
		l += c.Path
		if c.Submodule {
			l += " [submodule]"
		}
		if c.Conflict {
			l += " [conflict]"
		}
		out = append(out, l)
	}
	return out
}

func TestParseStatusListsChanges(t *testing.T) {
	out := "# branch.oid 1234567890abcdef\x00" +
		"# branch.head main\x00" +
		"1 M. N... 100644 100644 100644 aaa bbb staged.txt\x00" +
		"1 MM N... 100644 100644 100644 aaa bbb dir/both.txt\x00" +
		"1 .D N... 100644 100644 000000 aaa aaa deleted.txt\x00" +
		"1 .A N... 000000 000000 100644 000 000 intent to add\x00" +
		"1 .M S.M. 160000 160000 160000 aaa aaa lib\x00" +
		"2 R. N... 100644 100644 100644 aaa aaa R100 new name.txt\x00old name.txt\x00" +
		"u UU N... 100644 100644 100644 100644 aaa bbb ccc conflict.txt\x00" +
		"? untracked dir/\x00" +
		"! ignored.txt\x00"
	st, err := parseStatus([]byte(out), true)
	if err != nil {
		t.Fatal(err)
	}
	cl := st.changeList()
	want := []string{
		"UU conflict.txt [conflict]",
		"M. staged.txt",
		"MM dir/both.txt",
		".D deleted.txt",
		".A intent to add",
		".M lib [submodule]",
		"R. old name.txt -> new name.txt",
		"?? untracked dir/",
	}
	if got := changeLines(cl); !slices.Equal(got, want) || cl.More != 0 {
		t.Errorf("changes = %q, more %d, want %q", got, cl.More, want)
	}
}

// TestChangedSubmoduleKeepsAConflict checks that a conflicted submodule
// whose worktree changed keeps the status letters of its conflict, which
// git status reports without a worktree letter of its own.
func TestChangedSubmoduleKeepsAConflict(t *testing.T) {
	out := "# branch.oid 1234567890abcdef\x00# branch.head main\x00" +
		"u UU S... 160000 160000 160000 160000 aaa bbb ccc lib\x00"
	st, err := parseStatus([]byte(out), true)
	if err != nil {
		t.Fatal(err)
	}
	st.changedSubmodule("lib")
	if got := changeLines(st.changeList()); !slices.Equal(got, []string{"UU lib [submodule] [conflict]"}) {
		t.Errorf("changes = %q", got)
	}
	// git status counts only the conflict (ADR 0082).
	if w := st.Worktree; w.Conflicts != 1 || w.Modified != 0 {
		t.Errorf("conflicts %d, modified %d; want 1 and 0", w.Conflicts, w.Modified)
	}
}

func TestParseStatusListsConflictsFirstAndLimitsTheList(t *testing.T) {
	var b strings.Builder
	b.WriteString("# branch.oid 1234567890abcdef\x00# branch.head main\x00")
	for i := range domain.MaxListedChanges + 9 {
		fmt.Fprintf(&b, "1 .M N... 100644 100644 100644 aaa bbb f%02d\x00", i)
	}
	b.WriteString("u AA N... 000000 100644 100644 100644 000 bbb ccc late-conflict\x00")
	st, err := parseStatus([]byte(b.String()), true)
	if err != nil {
		t.Fatal(err)
	}
	cl := st.changeList()
	got := changeLines(cl)
	if len(got) != domain.MaxListedChanges || cl.More != 10 {
		t.Fatalf("listed %d, more %d, want %d and 10", len(got), cl.More, domain.MaxListedChanges)
	}
	if got[0] != "AA late-conflict [conflict]" || got[1] != ".M f00" || got[len(got)-1] != ".M f48" {
		t.Errorf("order = %q ... %q", got[:2], got[len(got)-1])
	}
	if st.Worktree.Modified != domain.MaxListedChanges+9 || st.Worktree.Conflicts != 1 {
		t.Errorf("counts = %+v, want exact counts beyond the limit", st.Worktree)
	}
}

func TestParseStatusSpecialHeads(t *testing.T) {
	tests := []struct {
		name  string
		out   string
		check func(t *testing.T, st Status)
	}{
		{"unborn", "# branch.oid (initial)\x00# branch.head main\x00", func(t *testing.T, st Status) {
			if !st.Head.Unborn || st.Head.Branch != "main" || st.Upstream.Configured {
				t.Errorf("%+v", st)
			}
		}},
		{"detached", "# branch.oid abc\x00# branch.head (detached)\x00", func(t *testing.T, st Status) {
			if !st.Head.Detached || st.Head.Branch != "" {
				t.Errorf("%+v", st)
			}
		}},
		{"upstream gone", "# branch.oid abc\x00# branch.head main\x00# branch.upstream origin/main\x00", func(t *testing.T, st Status) {
			if !st.Upstream.Configured || !st.Upstream.Gone {
				t.Errorf("%+v", st.Upstream)
			}
		}},
		{"clean", "# branch.oid abc\x00# branch.head main\x00", func(t *testing.T, st Status) {
			if !st.Worktree.Clean() {
				t.Errorf("%+v", st.Worktree)
			}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			st, err := parseStatus([]byte(tc.out), true)
			if err != nil {
				t.Fatal(err)
			}
			tc.check(t, st)
		})
	}
}

// TestParseStatusUnbornBranchIsNotGone checks that the upstream of a branch
// without commits does not count as gone: Git writes no branch.ab header
// for it, also when the upstream exists.
func TestParseStatusUnbornBranchIsNotGone(t *testing.T) {
	out := "# branch.oid (initial)\x00# branch.head main\x00# branch.upstream origin/main\x00"
	st, err := parseStatus([]byte(out), true)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Head.Unborn || !st.Upstream.Configured || st.Upstream.Gone {
		t.Errorf("head = %+v, upstream = %+v, want unborn with an upstream that is not gone", st.Head, st.Upstream)
	}
}

func TestParseStatusRejectsUnknownEntryType(t *testing.T) {
	if _, err := parseStatus([]byte("# branch.oid abc\x00X something\x00"), true); err == nil {
		t.Fatal("expected a compatibility error")
	}
}

// TestParseStatusRejectsOutputItDoesNotUnderstand checks that output the
// parser does not fully understand is an error, which leaves the state
// unknown, instead of a worktree that looks clean (ADR 0006, ADR 0081).
func TestParseStatusRejectsOutputItDoesNotUnderstand(t *testing.T) {
	const h = "# branch.oid 1234567890abcdef\x00# branch.head main\x00"
	for name, out := range map[string]string{
		"empty output":                 "",
		"no branch.oid header":         "# branch.head main\x00",
		"no branch.head header":        "# branch.oid 1234567890abcdef\x00",
		"malformed status letters":     h + "1 M N... 100644 100644 100644 aaa bbb file\x00",
		"unknown index letter":         h + "1 X. N... 100644 100644 100644 aaa bbb file\x00",
		"unknown worktree letter":      h + "1 .X N... 100644 100644 100644 aaa bbb file\x00",
		"unknown conflict letters":     h + "u MM N... 100644 100644 100644 100644 aaa bbb ccc file\x00",
		"rename without original path": h + "2 R. N... 100644 100644 100644 aaa aaa R100 new\x00",
		"untracked entry without path": h + "?\x00",
		"entry without path":           h + "1 .M N... 100644 100644 100644 aaa bbb \x00",
	} {
		if st, err := parseStatus([]byte(out), true); err == nil {
			t.Errorf("%s: no error, worktree %+v", name, st.Worktree)
		}
	}
}

func TestParseStatusRejectsMalformedStashHeader(t *testing.T) {
	if _, err := parseStatus([]byte("# branch.oid abc\x00# stash many\x00"), true); err == nil {
		t.Fatal("expected an error")
	}
}

func TestParseStatusFixture(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "git-output", "status-merge-conflict.bin"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := parseStatus(data, true)
	if err != nil {
		t.Fatal(err)
	}
	if st.Worktree.Conflicts != 1 || st.Worktree.Untracked != 1 || st.Head.Branch != "main" {
		t.Errorf("%+v", st)
	}
}

func TestParseVersion(t *testing.T) {
	tests := map[string]Version{
		"git version 2.34.1\n":               {Major: 2, Minor: 34, Patch: 1},
		"git version 2.39.2 (Apple Git-143)": {Major: 2, Minor: 39, Patch: 2},
		"git version 2.45.0.windows.1":       {Major: 2, Minor: 45},
		"git version 2.50.0-rc1":             {Major: 2, Minor: 50},
		"git version 2.33.8.gabcdef.dirty\n": {Major: 2, Minor: 33, Patch: 8},
	}
	for in, want := range tests {
		got, err := parseVersion(in)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if got.Major != want.Major || got.Minor != want.Minor || got.Patch != want.Patch {
			t.Errorf("%q: got %v, want %v", in, got, want)
		}
	}
	if v, _ := parseVersion("git version 2.33.8"); v.AtLeast(minimumVersion) {
		t.Error("2.33.8 must be rejected")
	}
	if v, _ := parseVersion("git version 2.34.0"); !v.AtLeast(minimumVersion) {
		t.Error("2.34.0 must be accepted")
	}
	if _, err := parseVersion("hello"); err == nil {
		t.Error("expected error")
	}
}

func TestParseInspectConfig(t *testing.T) {
	out := "local\x00remote.origin.url\ngit@github.com:example/api.git\x00" +
		"local\x00filter.Repo.x.clean\nprogram\x00" +
		"global\x00filter.lfs.process\ngit-lfs filter-process\x00" +
		"worktree\x00filter.tree.process\nprogram\x00" +
		"local\x00remote.my.fork.url\nhttps://example.com/fork.git\x00" +
		"local\x00filter.Repo.x.process\nprogram\x00" +
		"local\x00remote.origin.url\nsecond-url\x00"
	cfg, err := parseInspectConfig([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.filters, []string{"Repo.x", "tree"}) {
		t.Errorf("filters = %q", cfg.filters)
	}
	got := cfg.remotes
	if len(got) != 2 || got[0].Name != "origin" || got[0].URL != "git@github.com:example/api.git" ||
		got[1].Name != "my.fork" || got[1].URL != "https://example.com/fork.git" {
		t.Errorf("%+v", got)
	}
}

// TestParseInspectConfigSelectsItsKeys checks that the whole configuration
// can be read: only a clean command or a process makes a filter driver, and
// keys that resemble the others are skipped.
func TestParseInspectConfigSelectsItsKeys(t *testing.T) {
	out := "local\x00filter..clean\nprogram\x00" +
		"local\x00filter.smudge-only.smudge\nprogram\x00" +
		"local\x00filter.clean\nno driver\x00" +
		"local\x00filter.\xff.process\nprogram\x00" +
		"local\x00core.bare\nfalse\x00" +
		"local\x00core.novalue\x00" +
		"local\x00submodule.recurse\ntrue\x00" +
		"local\x00submodule.lib.url\n../lib\x00" +
		"local\x00submodule.lib.ignore\nall\x00" +
		"local\x00remote.pushdefault\norigin\x00" +
		"local\x00diff.ignoresubmodules\ndirty\x00"
	cfg, err := parseInspectConfig([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"", "\xff"}; !slices.Equal(cfg.filters, want) {
		t.Errorf("filters = %q, want %q", cfg.filters, want)
	}
	if len(cfg.remotes) != 0 {
		t.Errorf("remotes = %+v, want none", cfg.remotes)
	}
	if want := map[string]string{"lib": "all"}; !maps.Equal(cfg.ignore, want) || cfg.ignoreDefault != "dirty" {
		t.Errorf("ignore = %q, default %q; want %q and dirty", cfg.ignore, cfg.ignoreDefault, want)
	}
}

func TestEnvironmentSanitization(t *testing.T) {
	env := sanitize([]string{"GIT_DIR=/x", "GIT_WORK_TREE=/y", "GIT_INDEX_FILE=i", "GIT_COMMON_DIR=c",
		"GIT_OBJECT_DIRECTORY=o", "GIT_NAMESPACE=n", "GIT_DIRECTORY=keep", "SSH_AUTH_SOCK=s", "HOME=/h"})
	want := []string{"GIT_DIRECTORY=keep", "SSH_AUTH_SOCK=s", "HOME=/h"}
	if len(env) != len(want) {
		t.Fatalf("got %v", env)
	}
	for i := range want {
		if env[i] != want[i] {
			t.Fatalf("got %v", env)
		}
	}

	t.Setenv("GIT_TERMINAL_PROMPT", "1")
	t.Setenv("GIT_OPTIONAL_LOCKS", "1")
	bg := envMap(backgroundEnvironment(reads))
	for k, v := range map[string]string{"GIT_TERMINAL_PROMPT": "0", "GIT_OPTIONAL_LOCKS": "0", "GIT_PAGER": "cat", "GIT_EDITOR": "true"} {
		if bg[k] != v {
			t.Errorf("%s = %q, want %q", k, bg[k], v)
		}
	}
	for _, a := range []access{fetches, changes} {
		if envMap(backgroundEnvironment(a))["GIT_OPTIONAL_LOCKS"] != "1" {
			t.Error("the fetch and local changes must not override GIT_OPTIONAL_LOCKS")
		}
	}
}

// TestReadOnlyCommandsCannotContactAServer checks that a read-only command
// can neither fetch missing objects nor use any transport, while a fetch and
// a local change keep the setting of the user.
func TestReadOnlyCommandsCannotContactAServer(t *testing.T) {
	t.Setenv("GIT_ALLOW_PROTOCOL", "ssh")
	t.Setenv("GIT_NO_LAZY_FETCH", "0")
	ro := envMap(backgroundEnvironment(reads))
	if v, ok := ro["GIT_ALLOW_PROTOCOL"]; !ok || v != "" {
		t.Errorf("read-only: GIT_ALLOW_PROTOCOL = %q, set %v; want it set and empty", v, ok)
	}
	if v := ro["GIT_NO_LAZY_FETCH"]; v != "1" {
		t.Errorf("read-only: GIT_NO_LAZY_FETCH = %q, want 1", v)
	}
	for _, a := range []access{fetches, changes} {
		rw := envMap(backgroundEnvironment(a))
		if rw["GIT_ALLOW_PROTOCOL"] != "ssh" || rw["GIT_NO_LAZY_FETCH"] != "0" {
			t.Errorf("other commands: GIT_ALLOW_PROTOCOL = %q, GIT_NO_LAZY_FETCH = %q; want them inherited",
				rw["GIT_ALLOW_PROTOCOL"], rw["GIT_NO_LAZY_FETCH"])
		}
	}
}

// TestEnvironmentIn checks that a child process that starts in a directory
// gets it as PWD: Go updates PWD only for a child that inherits the whole
// environment, and a program that trusts PWD, such as yazi, would otherwise
// start in the directory headquarters was started in.
func TestEnvironmentIn(t *testing.T) {
	t.Setenv("PWD", "/started/here")
	t.Setenv("GIT_DIR", "/x")
	env := SanitizedEnvironmentIn("/repo")
	var pwd []string
	for _, kv := range env {
		if strings.HasPrefix(kv, "PWD=") {
			pwd = append(pwd, kv)
		}
	}
	if !slices.Equal(pwd, []string{"PWD=/repo"}) {
		t.Errorf("PWD entries = %q, want only the directory of the child", pwd)
	}
	if _, ok := envMap(env)["GIT_DIR"]; ok {
		t.Error("the environment must still lack GIT_DIR")
	}
}

func envMap(env []string) map[string]string {
	m := map[string]string{}
	for _, kv := range env {
		for i := 0; i < len(kv); i++ {
			if kv[i] == '=' {
				m[kv[:i]] = kv[i+1:]
				break
			}
		}
	}
	return m
}

// testRef is a record of testRefs, a reader with two fields.
type testRef struct{ name, worktree string }

var testRefs = refReader[testRef]{
	{"refname", func(r *testRef, v string) { r.name = v }},
	{"worktreepath", func(r *testRef, v string) { r.worktree = v }},
}

// TestRefReaderKeepsANewlineInAValue checks that the records are read in
// groups of fields and not by lines: the path of a worktree may contain a
// newline, which must not end the record.
func TestRefReaderKeepsANewlineInAValue(t *testing.T) {
	if got, want := testRefs.format(), "%(refname)%00%(worktreepath)%00"; got != want {
		t.Fatalf("format = %q, want %q", got, want)
	}
	refs, err := testRefs.parse([]byte("refs/heads/a\x00/w\nt\x00\nrefs/heads/b\x00\x00\nrefs/heads/c\x00\n/x\x00\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []testRef{{"refs/heads/a", "/w\nt"}, {"refs/heads/b", ""}, {"refs/heads/c", "\n/x"}}
	if !slices.Equal(refs, want) {
		t.Errorf("refs = %q, want %q", refs, want)
	}
	if refs, err := testRefs.parse(nil); err != nil || len(refs) != 0 {
		t.Errorf("no output gave %q and %v, want no refs", refs, err)
	}
}

// TestRefReaderRejectsOutputOutsideItsGroups checks that output that does
// not consist of complete records is an error instead of fewer or other
// refs.
func TestRefReaderRejectsOutputOutsideItsGroups(t *testing.T) {
	for name, out := range map[string]string{
		"a field is missing":            "refs/heads/a\x00\n",
		"a field too many":              "refs/heads/a\x00/w\x00x\x00\n",
		"the last record does not end":  "refs/heads/a\x00/w\x00\nrefs/heads/b\x00/v\x00",
		"the output ends within a ref":  "refs/heads/a\x00/w\x00\nrefs/heads/b\x00/v",
		"a record follows without line": "refs/heads/a\x00/w\x00refs/heads/b\x00/v\x00\n",
		"only a newline":                "\n",
	} {
		if refs, err := testRefs.parse([]byte(out)); err == nil {
			t.Errorf("%s: %q was read as %q", name, out, refs)
		}
	}
}

func TestParseBranches(t *testing.T) {
	out := " \x00refs/heads/wip\x00\x00\x00\x00\x00aaa\x00a\x00Ann\x00100\x00s1\x00\x00\x00\n" +
		"*\x00refs/heads/main\x00origin/main\x00refs/remotes/origin/main\x00ahead 1, behind 2\x00/wt\x00bbb\x00b\x00Bob\x00200\x00current subject\x00\x00\x00\n" +
		" \x00refs/heads/old\x00origin/old\x00refs/remotes/origin/old\x00gone\x00\x00ccc\x00c\x00Cy\x00300\x00s3\x00\x00\x00\n" +
		" \x00refs/heads/other\x00origin/other\x00refs/remotes/origin/other\x00behind 4\x00/elsewhere\x00ddd\x00d\x00Di\x00400\x00s4\x00\x00\x00\n" +
		" \x00refs/remotes/origin/main\x00\x00\x00\x00\x00eee\x00e\x00Ed\x00500\x00upstream subject\x00\x00\x00\n"
	refs, err := parseBranches([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	bs, current := refs.branches, refs.current
	if len(bs) != 4 || bs[0].Name != "wip" || bs[0].Upstream != "" || bs[0].Worktree != "" {
		t.Fatalf("branches = %+v", bs)
	}
	if b := bs[1]; !b.Current || b.Worktree != "" || b.Ahead != 1 || b.Behind != 2 {
		t.Errorf("current branch = %+v", b)
	}
	if !bs[2].Gone || bs[3].Behind != 4 || bs[3].Worktree != "/elsewhere" {
		t.Errorf("tracking = %+v", bs[2:])
	}
	if b := bs[3]; b.CommitID != "ddd" || b.UpstreamRef != "refs/remotes/origin/other" || bs[0].UpstreamRef != "" {
		t.Errorf("commit and upstream ref = %+v", b)
	}
	if current == nil || current.ID != "bbb" || current.Subject != "current subject" || current.Time.Unix() != 200 {
		t.Errorf("current commit = %+v", current)
	}
	if refs.currentName != "main" || refs.currentUpstream != "origin/main" || refs.upstreamID != "eee" {
		t.Errorf("current upstream = %q %q %q", refs.currentName, refs.currentUpstream, refs.upstreamID)
	}
	// Too few fields, and a tracking state that Git does not print.
	for _, bad := range []string{"too\x00few\x00\n", " \x00refs/heads/x\x00o/x\x00refs/remotes/o/x\x00sideways 1\x00\x00a\x00a\x00A\x001\x00s\x00\x00\x00\n"} {
		if _, err := parseBranches([]byte(bad)); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestParseBranchesKeepsTheLatestCommit(t *testing.T) {
	out := " \x00refs/heads/wip\x00\x00\x00\x00\x00aaa\x00a\x00Ann\x00100\x00work in progress\x00\x00\x00\n"
	refs, err := parseBranches([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	b := refs.branches[0]
	if b.CommitID != "aaa" || b.ShortID != "a" || b.Author != "Ann" || b.Subject != "work in progress" || b.CommitTime.Unix() != 100 {
		t.Errorf("branch = %+v", b)
	}
}

func TestQuoteAlternate(t *testing.T) {
	if got, want := quoteAlternate(`/a:b/"q"\x`+"\n"), `"/a:b/\"q\"\\x\012"`; got != want {
		t.Errorf("quoteAlternate = %s, want %s", got, want)
	}
}

func TestSubmoduleWorktreeStaysBelowTheRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	for _, dir := range []string{filepath.Join(root, "sub", ".git"), filepath.Join(outside, ".git"), filepath.Join(root, ".git")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if dir, ok := submoduleWorktree(root, "sub"); !ok || dir != filepath.Join(root, "sub") {
		t.Errorf("sub = %q %v", dir, ok)
	}
	for _, path := range []string{"", ".", "..", "../x", outside, "link", "missing"} {
		if dir, ok := submoduleWorktree(root, path); ok {
			t.Errorf("%q must not be followed, got %q", path, dir)
		}
	}
}

// TestParseCommitDetailsReadsAuthorAndCommitter checks that the name,
// email, and time of the author and of the committer are read separately.
func TestParseCommitDetailsReadsAuthorAndCommitter(t *testing.T) {
	header := "c0ffee\x00p1 p2\x00Ann\x00ann@example.com\x001700000000\x00Bot\x00bot@example.com\x001700000600\x00tag: v1\x00subject\n\x00"
	d, err := parseCommitDetails([]byte(header + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != "c0ffee" || strings.Join(d.Parents, " ") != "p1 p2" || d.Refs != "tag: v1" || d.Message != "subject" {
		t.Errorf("details = %+v", d)
	}
	if d.Author != "Ann" || d.AuthorEmail != "ann@example.com" || d.AuthorTime.Unix() != 1700000000 {
		t.Errorf("author = %q <%q> at %v", d.Author, d.AuthorEmail, d.AuthorTime)
	}
	if d.Committer != "Bot" || d.CommitterEmail != "bot@example.com" || d.CommitTime.Unix() != 1700000600 {
		t.Errorf("committer = %q <%q> at %v", d.Committer, d.CommitterEmail, d.CommitTime)
	}
	for _, bad := range []string{"1700000000x", ""} {
		h := strings.Replace(header, "1700000600", bad, 1)
		if _, err := parseCommitDetails([]byte(h + "\n")); err == nil {
			t.Errorf("commit time %q must be refused", bad)
		}
		h = strings.Replace(header, "1700000000", bad, 1)
		if _, err := parseCommitDetails([]byte(h + "\n")); err == nil {
			t.Errorf("author time %q must be refused", bad)
		}
	}
}

// TestParseCommitDetailsReadsCRLFLines checks that the lines of a message
// written with CRLF end like those of any other.
func TestParseCommitDetailsReadsCRLFLines(t *testing.T) {
	d, err := parseCommitDetails([]byte("c0ffee\x00\x00Ann\x00ann@example.com\x001700000000\x00Ann\x00ann@example.com\x001700000000\x00\x00" +
		"subject\r\n\r\nfirst\r\nsecond\r\n\x00\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "subject\n\nfirst\nsecond"; d.Message != want {
		t.Errorf("message = %q, want %q", d.Message, want)
	}
}

// TestParseCommitDetailsReadsTheStatus checks that the status letters of
// the raw records go to the files of the numstat records in their order,
// also for renames, whose raw and numstat records name both paths.
func TestParseCommitDetailsReadsTheStatus(t *testing.T) {
	header := "c0ffee\x00\x00Ann\x00ann@example.com\x001700000000\x00Ann\x00ann@example.com\x001700000000\x00\x00subject\n\x00"
	raw := ":000000 100644 0000 1111 A\x00add.txt\x00:100644 000000 2222 0000 D\x00del.txt\x00" +
		":100644 100644 3333 3333 R100\x00old\tname\tx.txt\x00new.txt\x00"
	numstat := "1\t0\tadd.txt\x000\t1\tdel.txt\x000\t0\t\x00old\tname\tx.txt\x00new.txt\x00"
	d, err := parseCommitDetails([]byte(header + "\n" + raw + numstat))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range d.Files {
		got = append(got, f.Path+" "+f.Status)
	}
	if strings.Join(got, "|") != "add.txt A|del.txt D|new.txt R" {
		t.Errorf("files = %q", got)
	}
}

// TestParseCommitDetailsKeepsPathsStartingWithAColon checks that a renamed
// path that starts with ":" in the numstat records is not taken for a raw
// record.
func TestParseCommitDetailsKeepsPathsStartingWithAColon(t *testing.T) {
	header := "c0ffee\x00\x00Ann\x00ann@example.com\x001700000000\x00Ann\x00ann@example.com\x001700000000\x00\x00subject\n\x00"
	raw := ":100644 100644 3333 3333 R100\x00:old\x00:new\x00"
	numstat := "0\t0\t\x00:old\x00:new\x00"
	d, err := parseCommitDetails([]byte(header + "\n" + raw + numstat))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Files) != 1 || d.Files[0].Path != ":new" || d.Files[0].Status != "R" {
		t.Errorf("files = %+v, want :new renamed", d.Files)
	}
}

func TestParseCommitDetailsRejectsInvalidCounts(t *testing.T) {
	header := "c0ffee\x00\x00Ann\x00ann@example.com\x001700000000\x00Ann\x00ann@example.com\x001700000000\x00\x00subject\n\x00"
	if _, err := parseCommitDetails([]byte(header + "\n3\t1\ta.txt\x00")); err != nil {
		t.Fatalf("valid counts: %v", err)
	}
	for _, record := range []string{"x\t1\ta.txt", "1\ty\ta.txt", "\t\ta.txt"} {
		if _, err := parseCommitDetails([]byte(header + "\n" + record + "\x00")); err == nil {
			t.Errorf("%q must be refused", record)
		}
	}
}

// TestCommandErrorText checks that the error of a failed Git process is its
// message, and the exit status only without one.
func TestCommandErrorText(t *testing.T) {
	for _, tc := range []struct {
		err  CommandError
		want string
	}{
		{CommandError{ExitCode: 128, Stderr: "fatal: no\n"}, "fatal: no"},
		{CommandError{ExitCode: 1}, "git exited with status 1"},
		{CommandError{ExitCode: -1, Err: errors.New("not found")}, "git: not found"},
	} {
		if got := tc.err.Error(); got != tc.want {
			t.Errorf("text = %q, want %q", got, tc.want)
		}
	}
}

// TestOperationOfAnUnreadableMarker checks that a marker that cannot be
// checked makes the operation unknown instead of none (ADR 0006).
func TestOperationOfAnUnreadableMarker(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	op, err := operationInProgress(domain.Markers{MergeHead: filepath.Join(file, "MERGE_HEAD")})
	if op.Valid || err == nil {
		t.Fatalf("operation = %+v, error %v; want unknown with an error", op, err)
	}
	op, err = operationInProgress(domain.Markers{MergeHead: filepath.Join(t.TempDir(), "MERGE_HEAD")})
	if !op.Valid || op.Value != domain.NoOperation || err != nil {
		t.Fatalf("missing marker: operation = %+v, error %v; want none", op, err)
	}
}
