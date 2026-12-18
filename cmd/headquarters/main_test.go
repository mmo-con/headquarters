package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mmo-con/headquarters/internal/app"
	tu "github.com/mmo-con/headquarters/internal/testutil"
)

func TestMakeReleaseTag(t *testing.T) {
	makePath, err := exec.LookPath("make")
	if err != nil {
		t.Skip("make is not installed")
	}
	makefile, err := filepath.Abs(filepath.Join("..", "..", "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	tu.IsolateGit(t)
	repo := tu.InitRepo(t, t.TempDir())
	makeTag := func(tag string) (string, error) {
		cmd := exec.Command(makePath, "-f", makefile, "tag", "TAG="+tag)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	for _, invalid := range []string{"", "1.0.1", "v1.0", "v1.0.1-rc.1", "v1.0.1\nv1.0.2"} {
		if out, err := makeTag(invalid); err == nil || !strings.Contains(out, "Usage: make tag TAG=vMAJOR.MINOR.PATCH") {
			t.Errorf("make tag TAG=%q: err=%v, output=%s", invalid, err, out)
		}
	}
	if tags := tu.Git(t, repo, "tag", "--list"); tags != "" {
		t.Fatalf("invalid input created tags: %s", tags)
	}

	if out, err := makeTag("v1.0.1"); err != nil {
		t.Fatalf("make tag: %v\n%s", err, out)
	}
	ref := "refs/tags/v1.0.1"
	if got := tu.Git(t, repo, "for-each-ref", "--format=%(objecttype) %(contents:subject)", ref); got != "tag headquarters v1.0.1" {
		t.Errorf("unexpected tag type or message: %q", got)
	}
	head := tu.Git(t, repo, "rev-parse", "HEAD")
	tu.Commit(t, repo, "README", "next\n", "next commit")
	if out, err := makeTag("v1.0.1"); err == nil {
		t.Errorf("make tag unexpectedly accepted a duplicate: %s", out)
	}
	if got := tu.Git(t, repo, "rev-parse", ref+"^{commit}"); got != head {
		t.Errorf("tagged commit = %s, want %s", got, head)
	}
}

func runCLI(t *testing.T, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(args, &out, &errOut, func(k string) string { return env[k] })
	return code, out.String(), errOut.String()
}

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestMissingConfigurationFile checks that a configuration file named
// with --config or HEADQUARTERS_CONFIG that does not exist is an error, so
// that a typing error cannot pass a check with an empty report.
func TestMissingConfigurationFile(t *testing.T) {
	tu.IsolateGit(t)
	missing := filepath.Join(t.TempDir(), "typo.toml")
	for name, c := range map[string]struct {
		env  map[string]string
		args []string
	}{
		"status --config":     {nil, []string{"status", "--config", missing, "--fail-on", "unknown"}},
		"--check --config":    {nil, []string{"--check", "--config", missing}},
		"dashboard --config":  {nil, []string{"--config", missing}},
		"status by variable":  {map[string]string{"HEADQUARTERS_CONFIG": missing}, []string{"status"}},
		"--check by variable": {map[string]string{"HEADQUARTERS_CONFIG": missing}, []string{"--check"}},
		"status with a path":  {nil, []string{"status", "--config", missing, t.TempDir()}},
	} {
		code, out, errOut := runCLI(t, c.env, c.args...)
		if code != 2 || out != "" || !strings.Contains(errOut, missing) {
			t.Errorf("%s: code=%d stdout=%q stderr=%q, want 2 and the path on stderr", name, code, out, errOut)
		}
	}
}

// TestStatusWithoutConfiguration checks that status without a configuration
// file has nothing to check and says so, unless a path names the
// repositories.
func TestStatusWithoutConfiguration(t *testing.T) {
	tu.IsolateGit(t)
	env := map[string]string{"XDG_CONFIG_HOME": t.TempDir()}
	code, out, errOut := runCLI(t, env, "status", "--fail-on", "unknown")
	if code != 2 || out != "" || !strings.Contains(errOut, "headquarters init") {
		t.Errorf("without a path: code=%d stdout=%q stderr=%q, want 2 and a hint to init", code, out, errOut)
	}
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "repo"))
	if code, _, errOut := runCLI(t, env, "status", filepath.Dir(repo)); code != 0 {
		t.Errorf("with a path: code=%d stderr=%q, want 0", code, errOut)
	}
}

// TestStatusReportsAnInterruption checks that an interrupted status exits
// with 1 and says so instead of printing a report of what it had collected.
func TestStatusReportsAnInterruption(t *testing.T) {
	tu.IsolateGit(t)
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "api"))
	cfg := writeConfig(t, "[[repositories]]\npath = \""+repo+"\"\n")
	t.Cleanup(func() { notifyContext = signal.NotifyContext })
	notifyContext = func(parent context.Context, _ ...os.Signal) (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancel(parent)
		cancel()
		return ctx, cancel
	}
	code, out, errOut := runCLI(t, nil, "status", "--config", cfg)
	if code != 1 || out != "" || !strings.Contains(errOut, "headquarters: interrupted") {
		t.Errorf("code=%d stdout=%q stderr=%q, want 1, no report, and the interruption", code, out, errOut)
	}
}

func TestVersionAndUsage(t *testing.T) {
	if code, out, _ := runCLI(t, nil, "--version"); code != 0 || out != "headquarters dev\n" {
		t.Fatalf("--version: code=%d out=%q", code, out)
	}
	if code, _, errOut := runCLI(t, nil, "--unknown"); code != 2 || !strings.Contains(errOut, "flag provided but not defined") {
		t.Fatalf("unknown flag: code=%d stderr=%q", code, errOut)
	}
	if code, _, errOut := runCLI(t, nil, "-h"); code != 0 || !strings.Contains(errOut, "usage: headquarters [options] [path]") {
		t.Fatalf("-h: code=%d stderr=%q", code, errOut)
	}
}

func TestResolveVersion(t *testing.T) {
	module := func(v string) *debug.BuildInfo { return &debug.BuildInfo{Main: debug.Module{Version: v}} }
	for _, tc := range []struct {
		name, ldflag string
		info         *debug.BuildInfo
		ok           bool
		want         string
	}{
		{"linker flag wins over the module version", "v0.7.0-3-gabc1234", module("v0.6.0"), true, "v0.7.0-3-gabc1234"},
		{"module version replaces dev", "dev", module("v0.7.0"), true, "v0.7.0"},
		{"development build stays dev", "dev", module("(devel)"), true, "dev"},
		{"missing build info stays dev", "dev", nil, false, "dev"},
	} {
		if got := resolveVersion(tc.ldflag, tc.info, tc.ok); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestConfigurationErrorsExitWithTwo(t *testing.T) {
	path := writeConfig(t, "[git]\nunknown_key = 1\n")
	code, _, errOut := runCLI(t, nil, "--config", path, "--check")
	if code != 2 || !strings.Contains(errOut, "invalid configuration") || !strings.Contains(errOut, "unknown_key") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestUnusableGitExitsWithOne(t *testing.T) {
	path := writeConfig(t, "[git]\nexecutable = \"/nonexistent/git\"\n")
	if code, _, errOut := runCLI(t, nil, "--config", path, "--check"); code != 1 || errOut == "" {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestCheckPrintsInventoryAndWarnings(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	repo := tu.InitRepo(t, filepath.Join(base, "api"))
	missing := filepath.Join(base, "missing")
	path := writeConfig(t, `
[ui]
expanded_families = ["Work", "Wrok"]

[[repositories]]
path = "`+repo+`"
family = "Work"

[[repositories]]
path = "`+missing+`"

[git_client]
command = ["/nonexistent/lazygit"]

[[launchers]]
name = "Broken"
command = ["/nonexistent/editor"]
`)
	code, out, errOut := runCLI(t, nil, "--config", path, "--check")
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{
		"configuration: " + path,
		"Work",
		"available",
		repo,
		"missing",
		missing,
		"warning: cannot start the Git client",
		"warning: launcher Broken",
		`warning: [ui].expanded_families: no family "Wrok"`,
		"2 repositories",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, `no family "Work"`) {
		t.Errorf("a configured family must not be reported:\n%s", out)
	}
}

// TestCheckReportsAMissingCommitViewer checks that a commit viewer or a diff
// renderer that cannot start is named by --check, not only once a commit or
// a diff is shown (ADR 0106).
func TestCheckReportsAMissingCommitViewer(t *testing.T) {
	for _, tc := range []struct{ name, config, want string }{
		{"commit viewer", "[commit_viewer]\ncommand = [\"nope-viewer\", \"{commit}\"]\n",
			"warning: cannot start the commit viewer: nope-viewer"},
		{"diff renderer", "[diff_renderer]\ncommand = [\"nope-renderer\"]\n",
			"warning: cannot start the diff renderer: nope-renderer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeConfig(t, tc.config)
			code, out, errOut := runCLI(t, nil, "--config", path, "--check")
			if code != 0 || !strings.Contains(out, tc.want) {
				t.Fatalf("code=%d stderr=%q\n%s", code, errOut, out)
			}
		})
	}
}

func TestCheckWithoutConfigurationFile(t *testing.T) {
	tu.IsolateGit(t)
	dir := t.TempDir()
	code, out, _ := runCLI(t, map[string]string{"XDG_CONFIG_HOME": dir}, "--check")
	want := "no configuration file at " + filepath.Join(dir, "headquarters", "config.toml")
	if code != 0 || !strings.Contains(out, want) || !strings.Contains(out, "0 repositories") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestScanPathReplacesConfiguredRepositories(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	configured := tu.InitRepo(t, filepath.Join(base, "configured"))
	scanned := tu.InitRepo(t, filepath.Join(base, "scan", "team", "api"))
	path := writeConfig(t, `
[ui]
expanded_families = ["Work"]

[[repositories]]
path = "`+configured+`"
family = "Work"
`)
	code, out, errOut := runCLI(t, nil, "--config", path, "--check", filepath.Join(base, "scan"))
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{"configuration: " + path, "scan of " + filepath.Join(base, "scan"), scanned, "1 repositories"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, configured) {
		t.Errorf("configured repository must be replaced:\n%s", out)
	}
	if strings.Contains(out, "expanded_families") {
		t.Errorf("the scan must not report the configured families as missing:\n%s", out)
	}

	t.Chdir(scanned)
	if code, out, _ := runCLI(t, map[string]string{"XDG_CONFIG_HOME": base}, "--check", "."); code != 0 || !strings.Contains(out, scanned) {
		t.Fatalf("relative path to a repository: code=%d out=%q", code, out)
	}
}

func TestInvalidScanPathExitsWithTwo(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{filepath.Join(dir, "missing")}, "no such file"},
		{[]string{file}, "is not a directory"},
		{[]string{dir, dir}, "at most one path"},
		{[]string{dir, "--check"}, "options must precede the path"},
		// An unset variable in "$DIR" must not scan the current directory.
		{[]string{""}, "empty path"},
		{[]string{"--check", ""}, "empty path"},
		{[]string{"status", ""}, "empty path"},
	} {
		if code, _, errOut := runCLI(t, nil, tc.args...); code != 2 || !strings.Contains(errOut, tc.want) {
			t.Errorf("%v: code=%d stderr=%q", tc.args, code, errOut)
		}
	}
}

func TestInitPrintsAndWritesConfiguration(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	src := filepath.Join(base, "src")
	api := tu.InitRepo(t, filepath.Join(src, "work", "api"))
	if err := os.Mkdir(filepath.Join(src, "locked"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(src, "locked"), 0o755) })

	code, out, errOut := runCLI(t, nil, "init", src)
	if code != 0 || !strings.HasPrefix(out, "# Generated by: headquarters init "+src+"\n") || !strings.Contains(out, "family = 'work'") {
		t.Fatalf("code=%d stderr=%q\n%s", code, errOut, out)
	}
	if os.Geteuid() != 0 && !strings.Contains(errOut, "warning: discovery:") {
		t.Errorf("warning missing on stderr: %q", errOut)
	}

	path := filepath.Join(base, "config", "config.toml")
	if code, out, errOut := runCLI(t, nil, "init", "-o", path, src); code != 0 || out != "" {
		t.Fatalf("-o: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if code, out, _ := runCLI(t, nil, "--config", path, "--check"); code != 0 || !strings.Contains(out, "work") || !strings.Contains(out, api) {
		t.Fatalf("--check of generated file: code=%d\n%s", code, out)
	}
	if code, _, errOut := runCLI(t, nil, "init", "-o", path, src); code != 1 || !strings.Contains(errOut, "--force") {
		t.Fatalf("existing file: code=%d stderr=%q", code, errOut)
	}
	if code, _, errOut := runCLI(t, nil, "init", "-o", path, "--force", src); code != 0 {
		t.Fatalf("--force: code=%d stderr=%q", code, errOut)
	}
}

func TestInitErrors(t *testing.T) {
	tu.IsolateGit(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.toml")
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"init"}, 2, "./init"},
		{[]string{"init", filepath.Join(dir, "missing")}, 2, "no such file"},
		{[]string{"init", file}, 2, "is not a directory"},
		{[]string{"init", dir, "-o", out}, 2, "options must precede the directories"},
		{[]string{"init", "--max-depth", "0", dir}, 2, "--max-depth must be at least 1"},
		{[]string{"init", "--config", file, dir}, 2, "flag provided but not defined"},
		{[]string{"--check", "init", dir}, 2, "init must be the first argument"},
		{[]string{"init", "-o", out, dir}, 1, "no repositories found"},
		{[]string{"init", ""}, 2, "empty path"},
		{[]string{"init", "-o", "", dir}, 2, "-o: empty value"},
	} {
		if code, _, errOut := runCLI(t, nil, tc.args...); code != tc.code || !strings.Contains(errOut, tc.want) {
			t.Errorf("%v: code=%d stderr=%q", tc.args, code, errOut)
		}
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("file written without repositories: %v", err)
	}
}

func TestDirectoryNamedInitIsStillScanned(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	repo := tu.InitRepo(t, filepath.Join(base, "init", "repo"))
	t.Chdir(base)
	if code, out, _ := runCLI(t, map[string]string{"XDG_CONFIG_HOME": base}, "--check", "./init"); code != 0 || !strings.Contains(out, repo) {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

// statusRepos creates repositories for the status command and returns the
// configuration path and the upstream of the clone named clean:
//
//	Work/clean      clone of upstream, never fetched
//	Work/dirty      modified file
//	Personal/notes  credentials in the remote URL, control characters in the subject,
//	                on branch feature/notes
//	Work/missing    missing directory
func statusRepos(t *testing.T) (config, upstream, clean string) {
	t.Helper()
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	upstream = tu.InitRepo(t, filepath.Join(base, "upstream"))
	clean = filepath.Join(base, "work", "clean")
	tu.Git(t, "", "clone", "-q", upstream, clean)
	dirty := tu.InitRepo(t, filepath.Join(base, "work", "dirty"))
	tu.WriteFile(t, filepath.Join(dirty, "README"), "changed\n")
	notes := tu.InitRepo(t, filepath.Join(base, "personal", "notes"))
	tu.Git(t, notes, "switch", "-q", "-c", "feature/notes")
	tu.Commit(t, notes, "a", "a\n", "evil \x1b]0;pwned\x07 subject")
	tu.Git(t, notes, "remote", "add", "origin", "https://user:secret@example.com/notes.git")
	config = writeConfig(t, `
[[repositories]]
path = "`+clean+`"
family = "Work"

[[repositories]]
path = "`+dirty+`"
family = "Work"

[[repositories]]
path = "`+notes+`"
family = "Personal"

[[repositories]]
path = "`+filepath.Join(base, "work", "missing")+`"
family = "Work"
`)
	return config, upstream, clean
}

type statusDoc struct {
	Schema       int              `json:"schema"`
	GeneratedAt  string           `json:"generated_at"`
	Summary      map[string]any   `json:"summary"`
	Repositories []map[string]any `json:"repositories"`
}

func statusJSON(t *testing.T, wantCode int, args ...string) statusDoc {
	t.Helper()
	code, out, errOut := runCLI(t, nil, append([]string{"status"}, args...)...)
	if code != wantCode {
		t.Fatalf("status %v: code=%d, want %d\nstderr=%s", args, code, wantCode, errOut)
	}
	var doc statusDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, out)
	}
	return doc
}

func names(doc statusDoc) string {
	var out []string
	for _, r := range doc.Repositories {
		out = append(out, r["name"].(string))
	}
	return strings.Join(out, " ")
}

func entry(t *testing.T, doc statusDoc, name string) map[string]any {
	t.Helper()
	for _, r := range doc.Repositories {
		if r["name"] == name {
			return r
		}
	}
	t.Fatalf("no repository %q in %s", name, names(doc))
	return nil
}

// field returns the value at a dotted path, such as "upstream.behind".
func field(r map[string]any, path string) any {
	var v any = r
	for _, k := range strings.Split(path, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

func TestStatusIgnoresExpandedFamilies(t *testing.T) {
	tu.IsolateGit(t)
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "api"))
	config := writeConfig(t, `
[ui]
expanded_families = ["Wrok"]

[[repositories]]
path = "`+repo+`"
family = "Work"
`)
	code, _, errOut := runCLI(t, nil, "status", "--config", config)
	if code != 0 || strings.Contains(errOut, "expanded_families") {
		t.Fatalf("status must ignore the tree setting: code=%d stderr=%q", code, errOut)
	}
}

func TestStatusReportsEveryRepository(t *testing.T) {
	config, _, clean := statusRepos(t)
	doc := statusJSON(t, 0, "--config", config)
	if doc.Schema != 3 || doc.GeneratedAt == "" {
		t.Fatalf("schema=%d generated_at=%q", doc.Schema, doc.GeneratedAt)
	}
	if got := names(doc); got != "clean dirty missing notes" {
		t.Fatalf("repositories: %s", got)
	}
	// missing is unavailable, so its state is unknown.
	if doc.Summary["total"] != 4.0 || field(doc.Summary, "states.dirty") != 1.0 || field(doc.Summary, "states.unknown") != 1.0 {
		t.Errorf("summary: %v", doc.Summary)
	}
	r := entry(t, doc, "clean")
	for path, want := range map[string]any{
		"path": clean, "family": "Work", "availability": "available", "known": true,
		"remote.name": "origin",
		"last_fetch":  nil, "fetch_result": nil, "error": nil,
		// never fetched
		"health": "attention",
	} {
		if got := field(r, path); got != want {
			t.Errorf("clean.%s = %#v, want %#v", path, got, want)
		}
	}
	// branches is the only source of the other branches; a separate count
	// would have to agree with it.
	for _, e := range doc.Repositories {
		if _, ok := e["attention_branches"]; ok {
			t.Errorf("%v: attention_branches must not be reported", e["name"])
		}
	}
	d := entry(t, doc, "dirty")
	if field(d, "worktree.modified") != 1.0 || d["health"] != "dirty" {
		t.Errorf("dirty: %v", d)
	}
}

// wantFields checks the values at dotted paths of r; a nil value must be
// present as null.
func wantFields(t *testing.T, name string, r map[string]any, want map[string]any) {
	t.Helper()
	for path, v := range want {
		got := field(r, path)
		if got == nil && v == nil {
			parent, key := r, path
			if i := strings.LastIndex(path, "."); i >= 0 {
				parent, _ = field(r, path[:i]).(map[string]any)
				key = path[i+1:]
			}
			if _, ok := parent[key]; !ok {
				t.Errorf("%s.%s is absent, want null", name, path)
			}
			continue
		}
		if got != v {
			t.Errorf("%s.%s = %#v, want %#v", name, path, got, v)
		}
	}
}

func wantAbsent(t *testing.T, name string, r map[string]any, keys ...string) {
	t.Helper()
	for _, k := range keys {
		if _, ok := r[k]; ok {
			t.Errorf("%s.%s must not be reported", name, k)
		}
	}
}

func TestStatusGroupsCheckedOutBranchUnderHead(t *testing.T) {
	config, _, _ := statusRepos(t)
	r := entry(t, statusJSON(t, 0, "--config", config), "clean")
	wantFields(t, "clean", r, map[string]any{
		"head.state": "attached", "head.branch": "main",
		"head.commit.subject": "initial commit", "head.commit.author": "Test",
		"head.upstream.name": "origin/main", "head.upstream.gone": false,
		"head.upstream.ahead": 0.0, "head.upstream.behind": 0.0,
	})
	if field(r, "head.commit.hash") == nil || field(r, "head.commit.short_hash") == nil || field(r, "head.commit.time") == nil {
		t.Errorf("head.commit incomplete: %v", field(r, "head.commit"))
	}
	wantAbsent(t, "clean", r, "branch", "upstream", "last_commit")
}

func TestStatusUpstreamWithoutConfiguredUpstream(t *testing.T) {
	config, _, _ := statusRepos(t)
	r := entry(t, statusJSON(t, 0, "--config", config), "dirty")
	u, _ := field(r, "head.upstream").(map[string]any)
	if len(u) != 4 {
		t.Fatalf("head.upstream = %#v, want name, gone, ahead, and behind", field(r, "head.upstream"))
	}
	// Without an upstream, ahead and behind do not apply: null, not zero.
	wantFields(t, "dirty", r, map[string]any{
		"head.upstream.name": nil, "head.upstream.gone": false,
		"head.upstream.ahead": nil, "head.upstream.behind": nil,
	})
}

func TestStatusFlagsBranchWithoutUpstreamOnlyWithRemote(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	upstream := tu.InitRepo(t, filepath.Join(base, "upstream"))
	topic := filepath.Join(base, "topic")
	tu.Git(t, "", "clone", "-q", upstream, topic)
	// A recent fetch, so that the clone is not flagged as stale.
	tu.Git(t, topic, "fetch", "-q")
	tu.Git(t, topic, "switch", "-q", "-c", "topic")
	local := tu.InitRepo(t, filepath.Join(base, "local"))
	// Without a remote, a branch without upstream has nowhere to go.
	tu.Git(t, local, "branch", "wip")
	config := writeConfig(t, `
[[repositories]]
path = "`+topic+`"
family = "Remote"

[[repositories]]
path = "`+local+`"
family = "Local"
`)
	doc := statusJSON(t, 0, "--config", config)
	wantFields(t, "topic", entry(t, doc, "topic"), map[string]any{"health": "attention", "head.upstream.name": nil})
	wantFields(t, "local", entry(t, doc, "local"), map[string]any{"health": "ok", "head.upstream.name": nil})
	if b, ok := entry(t, doc, "local")["branches"].([]any); !ok || len(b) != 0 {
		t.Errorf("local.branches = %#v, want []", entry(t, doc, "local")["branches"])
	}
	if field(doc.Summary, "states.noremote") != 1.0 {
		t.Errorf("summary: %v", doc.Summary)
	}
	statusJSON(t, 3, "--config", config, "--fail-on", "noremote")
	statusJSON(t, 0, "--config", config, "--fail-on", "noremote", "--filter", "family:remote")
}

func TestStatusDetachedHead(t *testing.T) {
	config, _, clean := statusRepos(t)
	tu.Git(t, clean, "switch", "-q", "--detach")
	r := entry(t, statusJSON(t, 0, "--config", config), "clean")
	wantFields(t, "clean", r, map[string]any{"head.state": "detached", "head.branch": nil,
		"head.commit.subject": "initial commit"})
}

func TestStatusUnbornHead(t *testing.T) {
	tu.IsolateGit(t)
	repo := filepath.Join(tu.Canonical(t, t.TempDir()), "empty")
	tu.Git(t, "", "init", "-q", "-b", "main", repo)
	config := writeConfig(t, "[[repositories]]\npath = \""+repo+"\"\n")
	r := entry(t, statusJSON(t, 0, "--config", config), "empty")
	wantFields(t, "empty", r, map[string]any{"head.state": "unborn", "head.branch": "main", "head.commit": nil})
}

func TestStatusGroupsWorktreeState(t *testing.T) {
	config, _, _ := statusRepos(t)
	r := entry(t, statusJSON(t, 0, "--config", config), "dirty")
	wantFields(t, "dirty", r, map[string]any{
		"worktree.operation": "none", "worktree.staged": 0.0, "worktree.modified": 1.0,
		"worktree.submodule_commits": 0.0, "worktree.deleted": 0.0, "worktree.renamed": 0.0, "worktree.conflicts": 0.0,
		"worktree.untracked": 0.0, "worktree.untracked_mode": "normal", "stashes": 0.0,
	})
	wantAbsent(t, "dirty", r, "counts", "operation")
	if w, _ := r["worktree"].(map[string]any); len(w) != 9 {
		t.Errorf("worktree = %v, want only the operation and the counts", w)
	}
}

func TestStatusReportsMissingFamilyAsNull(t *testing.T) {
	tu.IsolateGit(t)
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "loose"))
	config := writeConfig(t, "[[repositories]]\npath = \""+repo+"\"\n")
	wantFields(t, "loose", entry(t, statusJSON(t, 0, "--config", config), "loose"), map[string]any{"family": nil})
}

func TestStatusSummaryNestsStateCounts(t *testing.T) {
	config, _, _ := statusRepos(t)
	doc := statusJSON(t, 0, "--config", config)
	if len(doc.Summary) != 3 || doc.Summary["total"] != 4.0 {
		t.Fatalf("summary = %v, want only total, states, and health", doc.Summary)
	}
	states, _ := doc.Summary["states"].(map[string]any)
	if len(states) != len(app.StatusStates()) || states["dirty"] != 1.0 || states["unknown"] != 1.0 {
		t.Errorf("summary.states = %v", states)
	}
	if h, _ := doc.Summary["health"].(map[string]any); h["error"] != 1.0 {
		t.Errorf("summary.health = %v", h)
	}
}

func states(r map[string]any) string {
	list, ok := r["states"].([]any)
	if !ok {
		return fmt.Sprintf("%#v", r["states"])
	}
	var out []string
	for _, s := range list {
		out = append(out, s.(string))
	}
	return strings.Join(out, " ")
}

func TestStatusListsStatesOfEachRepository(t *testing.T) {
	config, _, _ := statusRepos(t)
	doc := statusJSON(t, 0, "--config", config)
	for name, want := range map[string]string{
		// in the order of app.StatusStates
		"clean":   "clean stale",
		"dirty":   "dirty noupstream noremote",
		"missing": "error unavailable unknown",
	} {
		if got := states(entry(t, doc, name)); got != want {
			t.Errorf("%s.states = %s, want %s", name, got, want)
		}
	}
}

func TestStatusStatesIncludeFailedFetch(t *testing.T) {
	config, _, _ := statusRepos(t)
	doc := statusJSON(t, 0, "--config", config, "--fetch", "--filter", "family:personal")
	if got := states(entry(t, doc, "notes")); !slices.Contains(strings.Fields(got), "error") {
		t.Errorf("notes.states = %s, want error after a failed fetch", got)
	}
}

func TestStatusSummaryCountsListedStates(t *testing.T) {
	config, _, _ := statusRepos(t)
	doc := statusJSON(t, 0, "--config", config)
	count := map[string]float64{}
	for _, r := range doc.Repositories {
		for _, s := range strings.Fields(states(r)) {
			count[s]++
		}
	}
	for s, n := range doc.Summary["states"].(map[string]any) {
		if n != count[s] {
			t.Errorf("summary.states.%s = %v, but %v entries list it", s, n, count[s])
		}
	}
}

func TestStatusNeverReportsUnknownStateAsClean(t *testing.T) {
	config, _, _ := statusRepos(t)
	r := entry(t, statusJSON(t, 0, "--config", config), "missing")
	if r["known"] != false || r["health"] != "error" || r["availability"] != "missing" || r["error"] == nil {
		t.Errorf("missing: %v", r)
	}
	for _, k := range []string{"head", "worktree", "stashes", "branches"} {
		if v, ok := r[k]; !ok || v != nil {
			t.Errorf("missing.%s = %#v, want null", k, v)
		}
	}
}

func TestStatusFilter(t *testing.T) {
	config, _, _ := statusRepos(t)
	for filter, want := range map[string]string{
		"is:dirty family:work": "dirty",
		"family:personal":      "notes",
		"is:unavailable":       "missing",
		"is:unknown":           "missing",
		"branch:FEATURE/":      "notes",
		"path:Personal/":       "notes",
		"personal":             "",
	} {
		doc := statusJSON(t, 0, "--config", config, "--filter", filter)
		if got := names(doc); got != want {
			t.Errorf("%q: got %q, want %q", filter, got, want)
		}
		if doc.Summary["total"] != float64(len(strings.Fields(want))) {
			t.Errorf("%q: summary counts unselected repositories: %v", filter, doc.Summary)
		}
	}
	for _, filter := range []string{"is:bogus", "is:marked", "family:", "branch:", "path:"} {
		code, out, errOut := runCLI(t, nil, "status", "--config", config, "--filter", filter)
		if code != 2 || out != "" || !strings.Contains(errOut, "filter") {
			t.Errorf("%q: code=%d out=%q stderr=%q", filter, code, out, errOut)
		}
	}
}

// TestStatusRejectsAFamilyWithoutRepositories checks that a family token
// that no repository matches, such as the first word of a family name with
// a space, fails the command instead of reporting nothing with success.
func TestStatusRejectsAFamilyWithoutRepositories(t *testing.T) {
	tu.IsolateGit(t)
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "tool"))
	config := writeConfig(t, "[[repositories]]\npath = \""+repo+"\"\nfamily = \"My Work\"\n")
	code, out, errOut := runCLI(t, nil, "status", "--config", config, "--fetch", "--filter", "family:My Work")
	if code != 2 || out != "" || !strings.Contains(errOut, "invalid filter") || !strings.Contains(errOut, `"My Work"`) {
		t.Errorf("code=%d out=%q stderr=%q", code, out, errOut)
	}
}

// TestStatusShowsWarningsWithAnUnknownFamily checks that the warnings, which
// can explain why a family has no repositories, precede the filter error.
func TestStatusShowsWarningsWithAnUnknownFamily(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	repo := tu.InitRepo(t, filepath.Join(base, "notes"))
	config := writeConfig(t, "[[repositories]]\npath = \""+repo+"\"\nfamily = \"Personal\"\n\n"+
		"[[discovery]]\nroot = \""+filepath.Join(base, "missing")+"\"\nfamily = \"Work\"\n")
	code, out, errOut := runCLI(t, nil, "status", "--config", config, "--filter", "family:work")
	warning, filterErr := strings.Index(errOut, "discovery root"), strings.Index(errOut, "invalid filter")
	if code != 2 || out != "" || warning < 0 || filterErr < warning {
		t.Errorf("code=%d out=%q stderr=%q", code, out, errOut)
	}
}

func TestStatusNDJSON(t *testing.T) {
	config, _, _ := statusRepos(t)
	code, out, errOut := runCLI(t, nil, "status", "--config", config, "--format", "ndjson")
	if code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("want one line per repository:\n%s", out)
	}
	for _, line := range lines {
		var r map[string]any
		if err := json.Unmarshal([]byte(line), &r); err != nil || r["schema"] != 3.0 || r["name"] == nil {
			t.Errorf("line %q: %v %v", line, err, r)
		}
		if _, ok := r["branches"]; !ok {
			t.Errorf("line without branches: %q", line)
		}
	}
	if code, _, _ := runCLI(t, nil, "status", "--config", config, "--format", "xml"); code != 2 {
		t.Errorf("--format xml: code=%d", code)
	}
}

func TestStatusFailOn(t *testing.T) {
	config, _, _ := statusRepos(t)
	statusJSON(t, 3, "--config", config, "--fail-on", "dirty")
	statusJSON(t, 3, "--config", config, "--fail-on", "behind,unavailable")
	statusJSON(t, 0, "--config", config, "--fail-on", "dirty,unknown", "--filter", "family:personal")
	if code, _, errOut := runCLI(t, nil, "status", "--config", config, "--fail-on", "dirty,bogus"); code != 2 || !strings.Contains(errOut, "bogus") {
		t.Errorf("invalid state: code=%d stderr=%q", code, errOut)
	}
	// An unset variable in --fail-on "$STATES" must not check nothing.
	if code, _, errOut := runCLI(t, nil, "status", "--config", config, "--fail-on", ""); code != 2 || !strings.Contains(errOut, "--fail-on: empty value") {
		t.Errorf("empty --fail-on: code=%d stderr=%q", code, errOut)
	}
}

// TestEmptyConfigOptionExitsWithTwo checks that --config with an empty
// value, as an unset variable in --config "$FILE" gives, is an error
// instead of the default location.
func TestEmptyConfigOptionExitsWithTwo(t *testing.T) {
	env := map[string]string{"HOME": t.TempDir()}
	for _, args := range [][]string{{"--check", "--config", ""}, {"status", "--config", "", t.TempDir()}} {
		if code, _, errOut := runCLI(t, env, args...); code != 2 || !strings.Contains(errOut, "--config: empty value") {
			t.Errorf("%q: code=%d stderr=%q", args, code, errOut)
		}
	}
}

func TestStatusFailOnUnknownMatchesUnreadableRepositories(t *testing.T) {
	tu.IsolateGit(t)
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "broken"))
	tu.WriteFile(t, filepath.Join(repo, "README"), "changed\n")
	// git status cannot read a corrupt index, so the worktree state stays
	// unknown although the file was modified.
	tu.WriteFile(t, filepath.Join(repo, ".git", "index"), "garbage")
	config := writeConfig(t, "[[repositories]]\npath = \""+repo+"\"\n")
	doc := statusJSON(t, 3, "--config", config, "--fail-on", "dirty,unknown")
	if r := entry(t, doc, "broken"); r["known"] != false || field(doc.Summary, "states.unknown") != 1.0 {
		t.Errorf("known=%v summary=%v", r["known"], doc.Summary)
	}
}

// TestStatusFailOnOperationWithACleanWorktree checks that a forgotten bisect
// does not pass a check, although the worktree is clean.
func TestStatusFailOnOperationWithACleanWorktree(t *testing.T) {
	tu.IsolateGit(t)
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "bisected"))
	tu.Git(t, repo, "bisect", "start")
	config := writeConfig(t, "[[repositories]]\npath = \""+repo+"\"\n")
	doc := statusJSON(t, 3, "--config", config, "--fail-on", "operation")
	if got, want := states(entry(t, doc, "bisected")), "clean noupstream noremote operation"; got != want {
		t.Errorf("states = %s, want %s", got, want)
	}
	if got := field(doc.Summary, "states.operation"); got != 1.0 {
		t.Errorf("summary.states.operation = %v, want 1", got)
	}
}

// TestStatusFailOnUnpublishedCheckedOutBranch checks that a checked-out
// branch with a commit that was never pushed matches unpublished.
func TestStatusFailOnUnpublishedCheckedOutBranch(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	upstream := tu.InitRepo(t, filepath.Join(base, "upstream"))
	clone := filepath.Join(base, "work")
	tu.Git(t, "", "clone", "-q", upstream, clone)
	config := writeConfig(t, "[[repositories]]\npath = \""+clone+"\"\n")
	statusJSON(t, 0, "--config", config, "--fail-on", "unpublished")

	// The only branch with local work is the checked-out one; main is up
	// to date with its upstream.
	tu.Git(t, clone, "switch", "-q", "-c", "new-work")
	tu.Commit(t, clone, "work.txt", "work\n", "local work")
	doc := statusJSON(t, 3, "--config", config, "--fail-on", "unpublished")
	if got := states(entry(t, doc, "work")); !slices.Contains(strings.Fields(got), "unpublished") {
		t.Errorf("states = %s, want unpublished", got)
	}
}

// failOnLines runs status with args, which must exit with status 3, and
// returns the lines on standard error.
func failOnLines(t *testing.T, args ...string) []string {
	t.Helper()
	code, _, errOut := runCLI(t, nil, append([]string{"status"}, args...)...)
	if code != 3 {
		t.Fatalf("status %v: code=%d, want 3\nstderr=%s", args, code, errOut)
	}
	return strings.Split(strings.TrimSuffix(errOut, "\n"), "\n")
}

func TestStatusFailOnNamesEachRepositoryOnce(t *testing.T) {
	config, _, clean := statusRepos(t)
	dirty := filepath.Join(filepath.Dir(clean), "dirty")
	got := failOnLines(t, "--config", config, "--fail-on", "noremote,dirty,behind")
	if want := "headquarters: " + dirty + ": dirty, noremote"; len(got) != 1 || got[0] != want {
		t.Errorf("stderr = %q, want only %q", got, want)
	}
}

func TestStatusFailOnNamesTheReasonOfAFailedFetch(t *testing.T) {
	config, upstream, clean := statusRepos(t)
	if err := os.Rename(upstream, upstream+"-moved"); err != nil {
		t.Fatal(err)
	}
	args := []string{"--config", config, "--fetch", "--filter", "path:" + clean}
	got := failOnLines(t, append(args, "--fail-on", "error")...)
	if prefix := "headquarters: " + clean + ": error: fetch failed: "; len(got) != 1 || !strings.HasPrefix(got[0], prefix) || !strings.Contains(got[0], upstream) {
		t.Errorf("stderr = %q, want one line that starts with %q and has the error of Git", got, prefix)
	}
	// A failed fetch does not explain a state other than error.
	got = failOnLines(t, append(args, "--fail-on", "clean")...)
	if want := "headquarters: " + clean + ": clean"; len(got) != 1 || got[0] != want {
		t.Errorf("stderr = %q, want only %q", got, want)
	}
}

func TestStatusFailOnNamesTheReasonOfUnknownState(t *testing.T) {
	config, _, clean := statusRepos(t)
	missing := filepath.Join(filepath.Dir(clean), "missing")
	tu.WriteFile(t, filepath.Join(clean, ".git", "index"), "garbage")
	got := failOnLines(t, "--config", config, "--fail-on", "error,unknown")
	if len(got) != 2 {
		t.Fatalf("stderr = %q, want one line each for clean and missing", got)
	}
	if prefix := "headquarters: " + clean + ": error, unknown: inspection failed: "; !strings.HasPrefix(got[0], prefix) {
		t.Errorf("stderr = %q, want %q first", got[0], prefix)
	}
	want := "headquarters: " + missing + ": error, unknown: configured repository is missing"
	if got[1] != want {
		t.Errorf("stderr = %q, want %q", got[1], want)
	}
	got = failOnLines(t, "--config", config, "--fail-on", "unavailable")
	if want := "headquarters: " + missing + ": unavailable: configured repository is missing"; len(got) != 1 || got[0] != want {
		t.Errorf("stderr = %q, want only %q", got, want)
	}
}

func TestStatusFailOnIsSilentWithoutAMatch(t *testing.T) {
	config, _, _ := statusRepos(t)
	for _, args := range [][]string{
		{"--config", config},
		{"--config", config, "--fail-on", "dirty", "--filter", "family:personal"},
	} {
		if code, _, errOut := runCLI(t, nil, append([]string{"status"}, args...)...); code != 0 || errOut != "" {
			t.Errorf("status %v: code=%d stderr=%q, want 0 and nothing", args, code, errOut)
		}
	}
}

func TestStatusFailOnKeepsTheReport(t *testing.T) {
	config, _, _ := statusRepos(t)
	generated := regexp.MustCompile(`"generated_at": "[^"]*"`)
	for _, format := range []string{"json", "ndjson"} {
		_, want, _ := runCLI(t, nil, "status", "--config", config, "--format", format)
		code, got, _ := runCLI(t, nil, "status", "--config", config, "--format", format, "--fail-on", "dirty,error")
		if code != 3 || want == "" || generated.ReplaceAllString(got, "") != generated.ReplaceAllString(want, "") {
			t.Errorf("%s: code=%d, report with --fail-on:\n%s\nwithout:\n%s", format, code, got, want)
		}
	}
}

func TestStatusFetchesOnlyWhenAsked(t *testing.T) {
	config, upstream, clean := statusRepos(t)
	fetchHead := filepath.Join(clean, ".git", "FETCH_HEAD")
	tu.Commit(t, upstream, "new", "new\n", "upstream commit")

	r := entry(t, statusJSON(t, 0, "--config", config), "clean")
	if _, err := os.Stat(fetchHead); !os.IsNotExist(err) || field(r, "head.upstream.behind") != 0.0 {
		t.Fatalf("status without --fetch fetched: %v, %v", err, r["head"])
	}
	statusJSON(t, 0, "--config", config, "--fetch", "--filter", "family:personal")
	if _, err := os.Stat(fetchHead); !os.IsNotExist(err) {
		t.Fatal("--fetch fetched a repository outside the filter")
	}

	doc := statusJSON(t, 3, "--config", config, "--fetch", "--fail-on", "error")
	r = entry(t, doc, "clean")
	if field(r, "head.upstream.behind") != 1.0 || field(r, "fetch_result.status") != "succeeded" || r["last_fetch"] == nil || r["health"] != "behind" {
		t.Errorf("clean after fetch: %v", r)
	}
	n := entry(t, doc, "notes")
	// The fetch error is reported once, in fetch_result.
	wantFields(t, "notes", n, map[string]any{"fetch_result.status": "failed", "health": "error", "error": nil})
	if field(n, "fetch_result.error") == nil {
		t.Errorf("notes.fetch_result = %v, want the error", n["fetch_result"])
	}
	wantAbsent(t, "notes", n, "fetch")
}

func TestStatusSanitizesRepositoryText(t *testing.T) {
	config, _, _ := statusRepos(t)
	code, out, _ := runCLI(t, nil, "status", "--config", config, "--filter", "family:personal")
	if code != 0 || strings.Contains(out, "secret") || strings.Contains(out, `\u001b`) || strings.Contains(out, `\u0007`) {
		t.Fatalf("code=%d out=%s", code, out)
	}
	var doc statusDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	r := entry(t, doc, "notes")
	// The token is left out, not redacted, so the URL stays usable (ADR 0080).
	if got := field(r, "remote.url"); got != "https://example.com/notes.git" {
		t.Errorf("remote.url = %v", got)
	}
}

// commitAt commits like tu.Commit with a fixed commit time, so that the
// order of branches by latest commit is deterministic.
func commitAt(t *testing.T, repo, file, message string, at time.Time) {
	t.Helper()
	date := at.Format(time.RFC3339)
	t.Setenv("GIT_COMMITTER_DATE", date)
	t.Setenv("GIT_AUTHOR_DATE", date)
	tu.Commit(t, repo, file, file+"\n", message)
	os.Unsetenv("GIT_COMMITTER_DATE")
	os.Unsetenv("GIT_AUTHOR_DATE")
}

// branchRepo creates a clone on branch work with one other branch per
// reason, plus branches that are not reported, and returns a configuration
// for it:
//
//	main      pinned, behind origin/main
//	release   pinned, missing
//	gone      upstream gone
//	local     no upstream
//	div       diverged from origin/d, latest commit two days ago
//	ahead     ahead of origin/a, latest commit three days ago
//	wt        checked out in a linked worktree, not reported
//	tmp/x     ignored, not reported
func branchRepo(t *testing.T, extra string) string {
	t.Helper()
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	now := time.Now()
	upstream := tu.InitRepo(t, filepath.Join(base, "upstream"))
	for _, b := range []string{"a", "d", "g"} {
		tu.Git(t, upstream, "branch", b)
	}
	repo := filepath.Join(base, "branches")
	tu.Git(t, "", "clone", "-q", upstream, repo)
	tu.Git(t, repo, "switch", "-q", "-c", "work")
	for _, b := range []string{"local", "tmp/x"} {
		tu.Git(t, repo, "branch", b)
	}
	tu.Git(t, repo, "worktree", "add", "-q", "-b", "wt", filepath.Join(base, "wt"))
	for b, up := range map[string]string{"ahead": "origin/a", "div": "origin/d", "gone": "origin/g"} {
		tu.Git(t, repo, "branch", "-q", "--track", b, up)
	}
	tu.Git(t, repo, "switch", "-q", "ahead")
	commitAt(t, repo, "ahead", "ahead commit", now.Add(-72*time.Hour))
	tu.Git(t, repo, "switch", "-q", "div")
	commitAt(t, repo, "div", "local div commit", now.Add(-48*time.Hour))
	tu.Git(t, repo, "switch", "-q", "work")
	tu.Git(t, upstream, "switch", "-q", "d")
	tu.Commit(t, upstream, "d", "d\n", "upstream d commit")
	tu.Git(t, upstream, "switch", "-q", "main")
	tu.Commit(t, upstream, "m", "m\n", "upstream main commit")
	tu.Git(t, upstream, "branch", "-q", "-D", "g")
	tu.Git(t, repo, "fetch", "-q", "--prune")
	return writeConfig(t, `
[branches]
ignore = ["tmp/**"]
`+extra+`

[[repositories]]
path = "`+repo+`"
pinned_branches = ["main", "release"]
`)
}

func branchEntries(t *testing.T, r map[string]any) []map[string]any {
	t.Helper()
	list, ok := r["branches"].([]any)
	if !ok {
		t.Fatalf("branches = %#v, want a list", r["branches"])
	}
	var out []map[string]any
	for _, v := range list {
		out = append(out, v.(map[string]any))
	}
	return out
}

func TestStatusReportsBranchReasons(t *testing.T) {
	config := branchRepo(t, "")
	r := entry(t, statusJSON(t, 0, "--config", config), "branches")
	byName := map[string]map[string]any{}
	for _, b := range branchEntries(t, r) {
		byName[b["name"].(string)] = b
	}
	for name, want := range map[string]map[string]any{
		"main": {"state": "behind", "pinned": true, "upstream.name": "origin/main", "upstream.gone": false,
			"upstream.ahead": 0.0, "upstream.behind": 1.0},
		"release": {"state": "missing", "pinned": true, "upstream": nil, "commit": nil},
		"gone": {"state": "gone", "pinned": false, "upstream.name": "origin/g", "upstream.gone": true,
			"upstream.ahead": nil, "upstream.behind": nil},
		"local": {"state": "noupstream", "pinned": false, "upstream.name": nil, "upstream.gone": false,
			"upstream.ahead": nil, "upstream.behind": nil},
		"div":   {"state": "diverged", "pinned": false, "upstream.name": "origin/d", "upstream.ahead": 1.0, "upstream.behind": 1.0},
		"ahead": {"state": "ahead", "pinned": false, "upstream.name": "origin/a", "upstream.ahead": 1.0, "upstream.behind": 0.0},
	} {
		b, ok := byName[name]
		if !ok {
			t.Errorf("branch %s not reported: %v", name, r["branches"])
			continue
		}
		wantFields(t, name, b, want)
		wantAbsent(t, name, b, "ahead", "behind")
		wantAbsent(t, name, b, "commit_time")
		if _, missing := want["commit"]; !missing {
			// The latest commit has the fields of head.commit.
			for _, f := range []string{"commit.hash", "commit.short_hash", "commit.author", "commit.subject"} {
				if v, _ := field(b, f).(string); v == "" {
					t.Errorf("%s.%s = %#v, want a value", name, f, field(b, f))
				}
			}
			if ts, _ := field(b, "commit.time").(string); ts == "" {
				t.Errorf("%s.commit.time = %#v, want a time", name, field(b, "commit.time"))
			} else if _, err := time.Parse(time.RFC3339, ts); err != nil {
				t.Errorf("%s.commit.time: %v", name, err)
			}
		}
	}
}

func TestStatusBranchesFollowDetailPanelOrder(t *testing.T) {
	config := branchRepo(t, "")
	r := entry(t, statusJSON(t, 0, "--config", config), "branches")
	var got []string
	for _, b := range branchEntries(t, r) {
		got = append(got, b["name"].(string))
	}
	// Pinned branches in configuration order, then the others by latest
	// commit, newest first, ties by name.
	if want := "main release gone local div ahead"; strings.Join(got, " ") != want {
		t.Errorf("order = %v, want %s", got, want)
	}
}

func TestStatusBranchesExcludeWorktreeAndIgnoredBranches(t *testing.T) {
	config := branchRepo(t, "")
	r := entry(t, statusJSON(t, 0, "--config", config), "branches")
	for _, b := range branchEntries(t, r) {
		switch b["name"] {
		case "work", "wt", "tmp/x":
			t.Errorf("branch %v must not be reported", b["name"])
		}
	}
}

func TestStatusReportsEmptyBranchList(t *testing.T) {
	config, _, _ := statusRepos(t)
	r := entry(t, statusJSON(t, 0, "--config", config), "clean")
	if list, ok := r["branches"].([]any); !ok || len(list) != 0 {
		t.Errorf("branches = %#v, want []", r["branches"])
	}
}

func TestStatusBranchesNullWhenBranchesDisabled(t *testing.T) {
	config := branchRepo(t, "enabled = false")
	r := entry(t, statusJSON(t, 0, "--config", config), "branches")
	if v, ok := r["branches"]; !ok || v != nil {
		t.Errorf("branches = %#v, want null", v)
	}
}

func TestStatusGoneUpstreamHasNoCounts(t *testing.T) {
	tu.IsolateGit(t)
	base := tu.Canonical(t, t.TempDir())
	upstream := tu.InitRepo(t, filepath.Join(base, "upstream"))
	tu.Git(t, upstream, "branch", "g")
	repo := filepath.Join(base, "gone")
	tu.Git(t, "", "clone", "-q", upstream, repo)
	tu.Git(t, repo, "switch", "-q", "--track", "-c", "g", "origin/g")
	tu.Git(t, upstream, "branch", "-q", "-D", "g")
	tu.Git(t, repo, "fetch", "-q", "--prune")
	config := writeConfig(t, "[[repositories]]\npath = \""+repo+"\"\n")
	r := entry(t, statusJSON(t, 0, "--config", config), "gone")
	wantFields(t, "gone", r, map[string]any{"head.upstream.name": "origin/g", "head.upstream.gone": true,
		"head.upstream.ahead": nil, "head.upstream.behind": nil})
}

// TestCloseExplainsAWait checks that closing says why it waits when running
// Git processes take long to finish, and says nothing otherwise.
func TestCloseExplainsAWait(t *testing.T) {
	old := closeNotice
	closeNotice = 10 * time.Millisecond
	t.Cleanup(func() { closeNotice = old })

	var quick bytes.Buffer
	closeWithNotice(func() {}, &quick)
	if quick.Len() != 0 {
		t.Errorf("quick close printed %q", quick.String())
	}
	var slow bytes.Buffer
	closeWithNotice(func() { time.Sleep(100 * time.Millisecond) }, &slow)
	if !strings.Contains(slow.String(), "waiting for running Git processes") {
		t.Errorf("slow close printed %q", slow.String())
	}
}

// failingWriter fails every write, as standard output on a full disk does.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("no space left on device") }

// TestFailedWriteToStandardOutputIsReported checks that a command whose
// output cannot be written fails with a message.
func TestFailedWriteToStandardOutputIsReported(t *testing.T) {
	tu.IsolateGit(t)
	repo := tu.InitRepo(t, filepath.Join(tu.Canonical(t, t.TempDir()), "api"))
	cfg := writeConfig(t, "[[repositories]]\npath = \""+repo+"\"\nfamily = \"Work\"\n")
	for name, args := range map[string][]string{
		"version": {"--version"},
		"check":   {"--config", cfg, "--check"},
		"init":    {"init", filepath.Dir(repo)},
		"status":  {"status", "--config", cfg},
	} {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			code := run(args, failingWriter{}, &stderr, func(string) string { return "" })
			if code != 1 || !strings.Contains(stderr.String(), "no space left on device") {
				t.Fatalf("code = %d, stderr = %q", code, stderr.String())
			}
		})
	}
}
