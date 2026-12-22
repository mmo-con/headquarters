package config

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestParseExample(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "examples", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(data, "/etc/gd", env(map[string]string{"HOME": "/home/u"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Repositories) != 4 || len(cfg.Discovery) != 2 || len(cfg.Launchers) != 5 {
		t.Fatalf("unexpected counts: %+v", cfg)
	}
	if cfg.Repositories[0].Path != "/home/u/devrepos/dotfiles" || !cfg.Repositories[0].Enabled {
		t.Errorf("repository 0: %+v", cfg.Repositories[0])
	}
	if r := cfg.Repositories[1]; r.PrimaryRemote != "origin" || r.ExpectedURL != "git@github.com:example/api.git" {
		t.Errorf("repository 1: %+v", r)
	}
	if cfg.Repositories[2].Enabled {
		t.Error("repository 2 must be disabled")
	}
	if cfg.Repositories[3].Untracked != "no" {
		t.Error("untracked override lost")
	}
	if cfg.Discovery[1].MaxDepth != 3 || cfg.Discovery[1].Include[0] != "**" {
		t.Errorf("discovery 1: %+v", cfg.Discovery[1])
	}
	if cfg.Git.FetchTimeout != 120*time.Second || cfg.Git.InspectionTimeout != 10*time.Second || !cfg.Git.FetchPrune {
		t.Errorf("git: %+v", cfg.Git)
	}
}

func TestDefaultsWhenEmpty(t *testing.T) {
	cfg, err := Parse(nil, "/x", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Git.Executable != "git" || cfg.Git.InspectionParallelism != 8 || cfg.Git.FetchParallelism != 4 ||
		!cfg.Git.FetchPrune || !slices.Equal(cfg.GitClient.Command, []string{"lazygit"}) || cfg.Git.Untracked != "normal" {
		t.Fatalf("%+v", cfg)
	}
}

// TestRejectsInvalidConfiguration checks that each invalid configuration
// fails with the error that names its own mistake, not with another one.
func TestRejectsInvalidConfiguration(t *testing.T) {
	tests := []struct {
		name, data string
		want       []string
	}{
		{"unknown field", "[[repositories]]\npath = \"/a\"\nfamliy = \"x\"\n", []string{"unknown configuration field", "famliy"}},
		{"wrong type", "[git]\nfetch_parallelism = \"four\"\n", []string{"[git].fetch_parallelism must be an integer, not a string"}},
		{"format version", "version = 1\n", []string{"unknown configuration field", "version = 1"}},
		{"missing path", "[[repositories]]\nfamily = \"x\"\n", []string{"repositories[0]: path is required"}},
		{"bad untracked", "[git]\nuntracked = \"all\"\n", []string{`[git].untracked must be one of normal, no, not "all"`}},
		{"bad duration", "[git]\nfetch_timeout = \"soon\"\n", []string{`[git].fetch_timeout must be a positive duration such as "10s", not "soon"`}},
		{"bad parallelism", "[git]\ninspection_parallelism = 0\n", []string{"[git].inspection_parallelism must be at least 1"}},
		{"undefined variable", "[[repositories]]\npath = \"${NOPE}/x\"\n", []string{`repositories[0].path: "${NOPE}/x": undefined environment variable NOPE`}},
		{"plain variable", "[[repositories]]\npath = \"$HOME/x\"\n", []string{`repositories[0].path: "$HOME/x": only ${NAME} variable references are supported`}},
		{"nameless variable", "[[discovery]]\nroot = \"${}/src\"\n", []string{`discovery[0].root: "${}/src": only ${NAME} variable references are supported`}},
		{"partial {path}", "[[launchers]]\nname = \"x\"\ncommand = [\"x\", \"--dir={path}\"]\n", []string{`launchers[0].command: {path} must be a complete argument, not part of "--dir={path}"`}},
		{"partial {workspace}", "[[launchers]]\nname = \"x\"\ncommand = [\"x\", \"--dir={workspace}\"]\n", []string{`launchers[0].command: {workspace} must be a complete argument, not part of "--dir={workspace}"`}},
		{"empty launcher", "[[launchers]]\nname = \"x\"\ncommand = []\n", []string{"launchers[0].command must be a non-empty argument array"}},
		{"partial {web_url}", "[[launchers]]\nname = \"x\"\ncommand = [\"x\", \"--url={web_url}\"]\n", []string{`launchers[0].command: {web_url} must be a complete argument, not part of "--url={web_url}"`}},
		{"partial {commit} in a launcher", "[[launchers]]\nname = \"x\"\ncommand = [\"tig\", \"show\", \"{commit}^!\"]\n", []string{`launchers[0].command: {commit} must be a complete argument, not part of "{commit}^!"`}},
		{"partial commit URL", "[[launchers]]\nname = \"x\"\ncommand = [\"x\", \"--url={commit_url}\"]\n", []string{`launchers[0].command: {commit_url} must be a complete argument, not part of "--url={commit_url}"`}},
		{"partial {branch}", "[[launchers]]\nname = \"x\"\ncommand = [\"x\", \"--head={branch}\"]\n", []string{`launchers[0].command: {branch} must be a complete argument, not part of "--head={branch}"`}},
		{"partial {remote}", "[[launchers]]\nname = \"x\"\ncommand = [\"x\", \"{remote}/main\"]\n", []string{`launchers[0].command: {remote} must be a complete argument, not part of "{remote}/main"`}},
		{"partial {upstream}", "[[launchers]]\nname = \"x\"\ncommand = [\"x\", \"{upstream}..\"]\n", []string{`launchers[0].command: {upstream} must be a complete argument, not part of "{upstream}.."`}},
		{"partial {file}", "[[launchers]]\nname = \"x\"\ncommand = [\"x\", \"--goto={file}\"]\n", []string{`launchers[0].command: {file} must be a complete argument, not part of "--goto={file}"`}},
		{"file and commit", "[[launchers]]\nname = \"x\"\ncommand = [\"x\", \"{file}\", \"{commit}\"]\n", []string{`launchers[0] "x": {file} and a commit placeholder are never offered together`}},
		{"file and commit URL", "[[launchers]]\nname = \"x\"\ncommand = [\"x\", \"{commit_url}\", \"{file}\"]\n", []string{`launchers[0] "x": {file} and a commit placeholder are never offered together`}},
		{"partial {commit}", "[commit_viewer]\ncommand = [\"tig\", \"show\", \"{commit}^!\"]\n", []string{`[commit_viewer].command: {commit} must be a complete argument, not part of "{commit}^!"`}},
		{"empty client", "[git_client]\ncommand = []\n", []string{"[git_client].command must be a non-empty argument array"}},
		{"empty viewer", "[commit_viewer]\ncommand = []\n", []string{"[commit_viewer].command must be a non-empty argument array"}},
		{"bad pattern", "[[discovery]]\nroot = \"/r\"\nexclude = [\"[\"]\n", []string{`discovery[0]: invalid pattern "["`}},
		{"bad depth", "[[discovery]]\nroot = \"/r\"\nmax_depth = 0\n", []string{"discovery[0].max_depth must be at least 1"}},
		{"bad icons", "[ui]\nicons = \"emoji\"\n", []string{`[ui].icons must be one of unicode, nerd, ascii, not "emoji"`}},
		{"bad view", "[ui]\nview = \"grid\"\n", []string{`[ui].view must be one of list, tree, not "grid"`}},
		{"empty family", "[ui]\nexpanded_families = [\"Work\", \"\"]\n", []string{"[ui].expanded_families must not contain an empty family name"}},
		{"negative recent", "[ui]\nrecent_commits = -1\n", []string{"[ui].recent_commits must be between 0 and 50, not -1"}},
		{"many recent", "[ui]\nrecent_commits = 51\n", []string{"[ui].recent_commits must be between 0 and 50, not 51"}},
		{"negative incoming", "[ui]\nincoming_commits = -1\n", []string{"[ui].incoming_commits must be between 0 and 50, not -1"}},
		{"many incoming", "[ui]\nincoming_commits = 51\n", []string{"[ui].incoming_commits must be between 0 and 50, not 51"}},
		{"negative outgoing", "[ui]\noutgoing_commits = -1\n", []string{"[ui].outgoing_commits must be between 0 and 50, not -1"}},
		{"many outgoing", "[ui]\noutgoing_commits = 51\n", []string{"[ui].outgoing_commits must be between 0 and 50, not 51"}},
		{"bad color", "[ui.theme]\nfocus = \"greenish\"\n", []string{`[ui.theme].focus: invalid color "greenish"`}},
		{"bad band color", "[ui.theme]\nband = \"#12345\"\n", []string{`[ui.theme].band: invalid color "#12345"`}},
		{"color out of range", "[ui.theme]\ndim = \"256\"\n", []string{"[ui.theme].dim: color number 256 is outside 0-255"}},
		{"unknown preset", "[ui.theme]\npreset = \"solarized\"\n", []string{"[ui.theme].preset must be one of", `not "solarized"`}},
		{"preset default", "[ui.theme]\npreset = \"default\"\n", []string{"[ui.theme].preset must be one of", `not "default"`}},
		{"bad branch age", "[branches]\nmax_age = \"a month\"\n", []string{`[branches].max_age must be an age such as "30d" or "36h", or "0", not "a month"`}},
		{"negative age", "[branches]\nmax_age = \"-3d\"\n", []string{`[branches].max_age must be an age such as "30d" or "36h", or "0", not "-3d"`}},
		{"bad branch ignore", "[branches]\nignore = [\"[\"]\n", []string{`[branches].ignore: invalid pattern "["`}},
		{"full ref pinned", "[[repositories]]\npath = \"/a\"\npinned_branches = [\"refs/heads/main\"]\n", []string{`repositories[0].pinned_branches: invalid branch name "refs/heads/main"; use a short name such as "main"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.data), "/x", env(map[string]string{"HOME": "/h"}))
			if err == nil {
				t.Fatal("expected an error")
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error = %v; want it to contain %q", err, w)
				}
			}
		})
	}
}

func TestLauncherKeyAndDetach(t *testing.T) {
	cfg, err := Parse([]byte(`
[[launchers]]
name = "Browser"
key = "b"
command = ["xdg-open", "{web_url}"]
detach = true

[[launchers]]
name = "Commit"
key = "7"
command = ["xdg-open", "{commit_url}"]

[[launchers]]
name = "Shell"
command = ["bash"]
`), "/x", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	got := make([]struct {
		key    string
		detach bool
	}, len(cfg.Launchers))
	for i, l := range cfg.Launchers {
		got[i].key, got[i].detach = l.Key, l.Detach
	}
	want := []struct {
		key    string
		detach bool
	}{{"b", true}, {"7", false}, {"", false}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("keys and detach = %+v; want %+v", got, want)
	}
}

// TestLauncherWait checks that wait is read, and that it cannot be
// combined with detach, which starts the program without the terminal.
func TestLauncherWait(t *testing.T) {
	cfg, err := Parse([]byte("[[launchers]]\nname = \"Checks\"\ncommand = [\"gh\"]\nwait = true\n"), "/x", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Launchers[0].Wait {
		t.Errorf("launcher = %+v; want wait", cfg.Launchers[0])
	}
	_, err = Parse([]byte("[[launchers]]\nname = \"Browser\"\ncommand = [\"xdg-open\"]\nwait = true\ndetach = true\n"), "/x", env(nil))
	if want := `launchers[0] "Browser": wait needs the terminal and cannot be combined with detach`; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v; want it to contain %q", err, want)
	}
}

// TestLauncherHosts checks that hosts are read in lower case and that
// launchers for different hosts may share a key.
func TestLauncherHosts(t *testing.T) {
	cfg, err := Parse([]byte(`
[[launchers]]
name = "Pull request"
key = "p"
command = ["gh"]
hosts = ["GitHub.com", "github-work"]

[[launchers]]
name = "Merge request"
key = "p"
command = ["glab"]
hosts = ["gitlab.com"]
`), "/x", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Launchers[0].Hosts; !reflect.DeepEqual(got, []string{"github.com", "github-work"}) {
		t.Errorf("hosts = %q", got)
	}
}

// TestRejectsInvalidLauncherHosts checks that an empty host and a key that
// two launchers could offer for the same repository are configuration
// errors.
func TestRejectsInvalidLauncherHosts(t *testing.T) {
	launcher := func(name, hosts string) string {
		l := "[[launchers]]\nname = \"" + name + "\"\nkey = \"p\"\ncommand = [\"x\"]\n"
		if hosts != "" {
			l += "hosts = " + hosts + "\n"
		}
		return l
	}
	tests := []struct{ name, data, want string }{
		{"no host", launcher("PR", `[]`), `launchers[0] "PR": hosts must not be empty; leave it out to offer the launcher for every repository`},
		{"empty host", launcher("PR", `[""]`), `launchers[0] "PR": hosts must not contain an empty name`},
		// The host of a web address is compared, so these never match.
		{"scheme", launcher("PR", `["https://github.com"]`), `launchers[0] "PR": hosts must be host names such as "github.com", not "https://github.com"`},
		{"space", launcher("PR", `[" gitlab.com"]`), `launchers[0] "PR": hosts must be host names such as "github.com", not " gitlab.com"`},
		{"port", launcher("PR", `["github.com:443"]`), `launchers[0] "PR": hosts must be host names such as "github.com", not "github.com:443"`},
		{"path", launcher("PR", `["github.com/o"]`), `launchers[0] "PR": hosts must be host names such as "github.com", not "github.com/o"`},
		{"user", launcher("PR", `["git@github.com"]`), `launchers[0] "PR": hosts must be host names such as "github.com", not "git@github.com"`},
		{"overlapping hosts", launcher("PR", `["github.com"]`) + launcher("Other", `["GitHub.com", "gitlab.com"]`),
			`launchers[1] "Other": key "p" is already used by launchers[0] "PR" for host "github.com"`},
		{"one without hosts", launcher("PR", `["github.com"]`) + launcher("Shell", ""),
			`launchers[1] "Shell": key "p" is already used by launchers[0] "PR"`},
		// Hosts are compared as they are matched, in lower case.
		{"same host in lower case", launcher("PR", `["İ.com"]`) + launcher("Other", `["i.com"]`),
			`launchers[1] "Other": key "p" is already used by launchers[0] "PR" for host "i.com"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.data), "/x", env(nil))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v; want it to contain %q", err, tt.want)
			}
		})
	}
}

// TestRejectsInvalidLauncherKeys checks that a launcher key that the menu
// cannot use is a configuration error that names the launcher.
func TestRejectsInvalidLauncherKeys(t *testing.T) {
	launcher := func(name, key string) string {
		return "[[launchers]]\nname = \"" + name + "\"\nkey = \"" + key + "\"\ncommand = [\"x\"]\n"
	}
	tests := []struct {
		name, data string
		want       []string
	}{
		{"upper case", launcher("Files", "F"), []string{`launchers[0] "Files": key "F" must be a letter a-z or a digit 0-9`}},
		{"two characters", launcher("Files", "ab"), []string{`launchers[0] "Files": key "ab" must be`}},
		{"punctuation", launcher("Files", "?"), []string{`launchers[0] "Files": key "?" must be`}},
		{"non-ASCII letter", launcher("Files", "é"), []string{`launchers[0] "Files": key "é" must be`}},
		{"empty", "[[launchers]]\nname = \"Files\"\nkey = \"\"\ncommand = [\"x\"]\n", []string{`launchers[0] "Files": key "" must be`}},
		{"j", launcher("Shell", "j"), []string{`launchers[0] "Shell": key "j" is reserved for the menu`}},
		{"k", launcher("Shell", "k"), []string{`launchers[0] "Shell": key "k" is reserved for the menu`}},
		{"o", launcher("Shell", "o"), []string{`launchers[0] "Shell": key "o" is reserved for the menu`}},
		{"q", launcher("Shell", "q"), []string{`launchers[0] "Shell": key "q" is reserved for the menu`}},
		{"duplicate", launcher("VS Code", "w") + launcher("Shell", "s") + launcher("Watch checks", "w"),
			[]string{`launchers[2] "Watch checks": key "w" is already used by launchers[0] "VS Code"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.data), "/x", env(nil))
			if err == nil {
				t.Fatal("expected error")
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error = %v; want it to contain %q", err, w)
				}
			}
		})
	}
}

func TestGitClient(t *testing.T) {
	cfg, err := Parse([]byte("[git_client]\ncommand = [\"~/bin/tig\", \"--all\"]\n"), "/x", env(map[string]string{"HOME": "/h"}))
	if err != nil {
		t.Fatal(err)
	}
	if want := (GitClient{Command: []string{"/h/bin/tig", "--all"}}); !reflect.DeepEqual(cfg.GitClient, want) {
		t.Errorf("git client = %+v; want %+v", cfg.GitClient, want)
	}
}

// TestGitClientContextArgs checks that a missing context key keeps the
// preset of the client, while an empty array turns it off.
func TestGitClientContextArgs(t *testing.T) {
	cfg, err := Parse([]byte("[git_client]\nfile_args = [\"status\"]\nbranch_args = []\n"), "/x", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{ContextFile: {"status"}, ContextBranch: {}}
	if !reflect.DeepEqual(cfg.GitClient.ContextArgs, want) {
		t.Errorf("context args = %q; want %q", cfg.GitClient.ContextArgs, want)
	}
	cfg, err = Parse([]byte("[git_client]\nbranch_args = [\"log\"]\n"), "/x", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string][]string{ContextBranch: {"log"}}; !reflect.DeepEqual(cfg.GitClient.ContextArgs, want) {
		t.Errorf("context args = %q; want only the configured %q", cfg.GitClient.ContextArgs, want)
	}
}

func TestCommitViewer(t *testing.T) {
	cfg, err := Parse([]byte(""), "/x", env(nil))
	if err != nil || cfg.CommitViewer != nil {
		t.Fatalf("without [commit_viewer], the default viewer applies: %q %v", cfg.CommitViewer, err)
	}
	cfg, err = Parse([]byte("[commit_viewer]\ncommand = [\"~/bin/viewer\", \"show\", \"{commit}\"]\n"), "/x", env(map[string]string{"HOME": "/h"}))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/h/bin/viewer", "show", "{commit}"}; !slices.Equal(cfg.CommitViewer, want) {
		t.Errorf("commit viewer = %q, want %q", cfg.CommitViewer, want)
	}
}

func TestGitClientErrorNamesTheBlock(t *testing.T) {
	_, err := Parse([]byte("[git_client]\ncommand = [\"${NOPE}/tig\"]\n"), "/x", env(nil))
	if err == nil || !strings.Contains(err.Error(), "[git_client].command") {
		t.Errorf("error for [git_client] must name the block: %v", err)
	}
}

// TestAcceptsEveryLauncherPlaceholder checks that a launcher can use every
// placeholder of LauncherPlaceholders as a complete argument, and that the
// error for an unknown one names them all.
func TestAcceptsEveryLauncherPlaceholder(t *testing.T) {
	for _, ph := range LauncherPlaceholders {
		cfg, err := Parse([]byte("[[launchers]]\nname = \"x\"\ncommand = [\"x\", \""+ph+"\"]\n"), "/x", env(nil))
		if err != nil || len(cfg.Launchers) != 1 || !slices.Contains(cfg.Launchers[0].Command, ph) {
			t.Errorf("%s: %v", ph, err)
		}
	}
	_, err := Parse([]byte("[[launchers]]\nname = \"x\"\ncommand = [\"x\", \"{nope}\"]\n"), "/x", env(nil))
	if err == nil || !strings.Contains(err.Error(), "known are "+strings.Join(LauncherPlaceholders, ", ")) {
		t.Errorf("error = %v; want one that names every placeholder", err)
	}
}

// TestRejectsUnknownPlaceholders checks that a misspelled placeholder is
// named instead of reaching the program as text.
func TestRejectsUnknownPlaceholders(t *testing.T) {
	tests := map[string]struct{ data, want string }{
		"launcher":               {"[[launchers]]\nname = \"x\"\ncommand = [\"x\", \"{brnach}\"]\n", "{brnach}"},
		"hyphen":                 {"[[launchers]]\nname = \"x\"\ncommand = [\"x\", \"{web-url}\"]\n", "{web-url}"},
		"upper case":             {"[[launchers]]\nname = \"x\"\ncommand = [\"x\", \"{Branch}\"]\n", "{Branch}"},
		"viewer":                 {"[commit_viewer]\ncommand = [\"x\", \"{commit}\", \"{comit}\"]\n", "{comit}"},
		"viewer, for a launcher": {"[commit_viewer]\ncommand = [\"x\", \"{commit}\", \"{path}\"]\n", "{path}"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(tt.data), "/x", env(nil))
			if err == nil || !strings.Contains(err.Error(), "unknown placeholder \""+tt.want+"\"") {
				t.Fatalf("error = %v; want one that names %s", err, tt.want)
			}
		})
	}
}

// TestKeepsBracesOfPrograms checks that braces that cannot be a misspelled
// placeholder reach the program, such as those of fzf, awk, and Go templates.
func TestKeepsBracesOfPrograms(t *testing.T) {
	want := []string{"x", "{}", "{1}", "{print $1}", "{{.name}}", "{ name }", "{name: .name}", "--format={nm}"}
	cfg, err := Parse([]byte("[[launchers]]\nname = \"x\"\ncommand = [\""+strings.Join(want, "\", \"")+"\"]\n"), "/x", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Launchers[0].Command; !slices.Equal(got, want) {
		t.Errorf("command = %q, want %q", got, want)
	}
}

func TestRejectsCommitViewerWithoutCommit(t *testing.T) {
	_, err := Parse([]byte("[commit_viewer]\ncommand = [\"tig\", \"show\"]\n"), "/x", env(nil))
	if err == nil || !strings.Contains(err.Error(), "[commit_viewer].command must contain {commit}") {
		t.Fatalf("error = %v; want one that asks for {commit}", err)
	}
}

// TestDiscoveryInclude checks that an empty list is not read as "everything",
// which only a missing key means.
func TestDiscoveryInclude(t *testing.T) {
	cfg, err := Parse([]byte("[[discovery]]\nroot = \"/r\"\n"), "/x", env(nil))
	if err != nil || !slices.Equal(cfg.Discovery[0].Include, []string{"**"}) {
		t.Fatalf("without include, everything is included: %+v, %v", cfg, err)
	}
	_, err = Parse([]byte("[[discovery]]\nroot = \"/r\"\ninclude = []\n"), "/x", env(nil))
	if err == nil || !strings.Contains(err.Error(), "discovery[0].include must not be empty") {
		t.Fatalf("error = %v; want one that rejects the empty list", err)
	}
}

func TestUISort(t *testing.T) {
	if cfg, err := Parse([]byte(""), "/x", env(nil)); err != nil || cfg.UI.Sort != "name" {
		t.Fatalf("default sort = %q, %v; want name", cfg.UI.Sort, err)
	}
	for _, name := range SortOrders {
		cfg, err := Parse([]byte("[ui]\nsort = \""+name+"\"\n"), "/x", env(nil))
		if err != nil || cfg.UI.Sort != name {
			t.Errorf("sort = %q: got %q, %v", name, cfg.UI.Sort, err)
		}
	}
	_, err := Parse([]byte("[ui]\nsort = \"size\"\n"), "/x", env(nil))
	if err == nil || !strings.Contains(err.Error(), "[ui].sort") || !strings.Contains(err.Error(), "size") {
		t.Fatalf("an unknown sort order must name the key and value: %v", err)
	}
}

// TestUIIconsAndViewTakeEveryNamedValue checks that the loader accepts
// exactly the values that IconSets and Views name, of which the first is
// the default.
func TestUIIconsAndViewTakeEveryNamedValue(t *testing.T) {
	def, err := Parse([]byte(""), "/x", env(nil))
	if err != nil || def.UI.Icons != IconSets[0] || def.UI.View != Views[0] {
		t.Fatalf("defaults = %q and %q, %v; want %q and %q", def.UI.Icons, def.UI.View, err, IconSets[0], Views[0])
	}
	for _, name := range IconSets {
		cfg, err := Parse([]byte("[ui]\nicons = \""+name+"\"\n"), "/x", env(nil))
		if err != nil || cfg.UI.Icons != name {
			t.Errorf("icons = %q: got %q, %v", name, cfg.UI.Icons, err)
		}
	}
	for _, name := range Views {
		cfg, err := Parse([]byte("[ui]\nview = \""+name+"\"\n"), "/x", env(nil))
		if err != nil || cfg.UI.View != name {
			t.Errorf("view = %q: got %q, %v", name, cfg.UI.View, err)
		}
	}
}

// TestTypeErrorsNameTheKey checks that a value of the wrong type is reported
// with its key and the expected type as the documentation names them, not
// with the Go types of the loader.
func TestTypeErrorsNameTheKey(t *testing.T) {
	tests := map[string]struct{ data, want string }{
		"array":           {"[git_client]\ncommand = \"lazygit\"\n", "line 2, column 11: [git_client].command must be an array of strings, not a string"},
		"element":         {"[ui]\nexpanded_families = [1]\n", "[ui].expanded_families must be an array of strings, not an integer"},
		"integer":         {"[git]\nfetch_parallelism = \"four\"\n", "[git].fetch_parallelism must be an integer, not a string"},
		"boolean":         {"[git]\nfetch_prune = \"yes\"\n", "[git].fetch_prune must be a boolean, not a string"},
		"string":          {"[ui.theme]\ndim = 8\n", "[ui.theme].dim must be a string, not an integer"},
		"duration":        {"[git]\nfetch_timeout = [1]\n", "[git].fetch_timeout must be a string, not an array"},
		"array of tables": {"[[launchers]]\nname = \"x\"\ncommand = \"vi\"\n", "[[launchers]].command must be an array of strings, not a string"},
		"table":           {"git = \"x\"\n", "git must be a table, not a string"},
		"tables":          {"launchers = \"x\"\n", "launchers must be an array of tables, not a string"},
		"inline table":    {"git_client = {command = \"x\"}\n", "[git_client].command must be an array of strings, not a string"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(tt.data), "/x", env(nil))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v; want %s", err, tt.want)
			}
		})
	}
}

func TestUnknownFieldIsNamed(t *testing.T) {
	_, err := Parse([]byte("[git]\nexecutabel = \"git\"\n"), "/x", env(nil))
	if err == nil || !strings.Contains(err.Error(), "executabel") {
		t.Fatalf("error must name the field: %v", err)
	}
}

func TestPathExpansion(t *testing.T) {
	e := env(map[string]string{"HOME": "/home/u", "DEV": "/srv/dev"})
	tests := map[string]string{
		"~":                "/home/u",
		"~/repos":          "/home/u/repos",
		"${DEV}/api":       "/srv/dev/api",
		"${HOME}/a/../b":   "/home/u/b",
		"relative/repo":    "/cfg/relative/repo",
		"/abs/olute":       "/abs/olute",
		"~user-is-literal": "/cfg/~user-is-literal",
	}
	for in, want := range tests {
		got, err := expandPath(in, "/cfg", e)
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
	if got, _ := expandCommand("lazygit", "/cfg", e); got != "lazygit" {
		t.Errorf("bare command must stay a PATH lookup: %q", got)
	}
	if got, _ := expandCommand("~/bin/lazygit", "/cfg", e); got != "/home/u/bin/lazygit" {
		t.Errorf("command path: %q", got)
	}
}

// TestCommandVariables checks the variables in the executable of a command:
// $NAME without braces is rejected as in paths, and ${NAME} that names a
// program without a slash is looked up in PATH, while one with a slash is a
// path.
func TestCommandVariables(t *testing.T) {
	e := env(map[string]string{"HOME": "/home/u", "EDITOR": "nvim", "TOOLS": "bin/tools"})
	for in, want := range map[string]string{
		"${EDITOR}":       "nvim",
		"${TOOLS}/x":      "/cfg/bin/tools/x",
		"${HOME}/bin/tig": "/home/u/bin/tig",
	} {
		if got, err := expandCommand(in, "/cfg", e); err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"$EDITOR", "$GIT", "x$Y"} {
		if _, err := expandCommand(in, "/cfg", e); err == nil || !strings.Contains(err.Error(), "${NAME}") {
			t.Errorf("%q must be rejected with a hint to ${NAME}: %v", in, err)
		}
	}
	for name, cfg := range map[string]string{
		"git executable": "[git]\nexecutable = \"$GIT\"\n",
		"launcher":       "[[launchers]]\nname = \"x\"\ncommand = [\"$EDITOR\", \"{path}\"]\n",
	} {
		if _, err := Parse([]byte(cfg), "/x", e); err == nil {
			t.Errorf("%s: $NAME without braces must be a configuration error", name)
		}
	}
}

// TestGitClientHasNoPlaceholders checks that an argument of the Git client
// that looks like a placeholder is a configuration error, as for launchers,
// since the client has none and would get it as text.
func TestGitClientHasNoPlaceholders(t *testing.T) {
	for name, cfg := range map[string]string{
		"command":     "[git_client]\ncommand = [\"lazygit\", \"{path}\"]\n",
		"file_args":   "[git_client]\ncommand = [\"lazygit\"]\nfile_args = [\"{file}\"]\n",
		"branch_args": "[git_client]\ncommand = [\"lazygit\"]\nbranch_args = [\"{branch}\"]\n",
	} {
		_, err := Parse([]byte(cfg), "/x", env(nil))
		if err == nil || !strings.Contains(err.Error(), "no placeholders") {
			t.Errorf("%s: err = %v, want an error that the Git client has no placeholders", name, err)
		}
	}
	if _, err := Parse([]byte("[git_client]\ncommand = [\"tig\", \"{ name }\", \"status\"]\n"), "/x", env(nil)); err != nil {
		t.Errorf("an argument that is no placeholder must pass: %v", err)
	}
}

func TestLocate(t *testing.T) {
	e := map[string]string{"HOME": "/home/u"}
	if p, _ := Locate("", env(e)); p != "/home/u/.config/headquarters/config.toml" {
		t.Errorf("default: %s", p)
	}
	e["XDG_CONFIG_HOME"] = "/xdg"
	if p, _ := Locate("", env(e)); p != "/xdg/headquarters/config.toml" {
		t.Errorf("xdg: %s", p)
	}
	e["HEADQUARTERS_CONFIG"] = "~/gd.toml"
	if p, _ := Locate("", env(e)); p != "/home/u/gd.toml" {
		t.Errorf("env: %s", p)
	}
	if p, _ := Locate("/flag.toml", env(e)); p != "/flag.toml" {
		t.Errorf("flag: %s", p)
	}
}

func TestExpandedFamilies(t *testing.T) {
	cfg, err := Parse([]byte(""), "/x", env(nil))
	if err != nil || len(cfg.UI.ExpandedFamilies) != 0 {
		t.Fatalf("default expanded families = %q, %v; want none", cfg.UI.ExpandedFamilies, err)
	}
	cfg, err = Parse([]byte("[ui]\nexpanded_families = [\"Work\", \"Ungrouped\"]\n"), "/x", env(nil))
	if err != nil || !slices.Equal(cfg.UI.ExpandedFamilies, []string{"Work", "Ungrouped"}) {
		t.Fatalf("expanded families = %q, %v", cfg.UI.ExpandedFamilies, err)
	}
}

func TestLoadMissingFile(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "none.toml"), env(nil))
	if err != nil || cfg.File != "" {
		t.Fatalf("cfg=%+v err=%v", cfg, err)
	}
}

func TestRecentCommitsRange(t *testing.T) {
	for _, n := range []int{0, 50} {
		cfg, err := Parse(fmt.Appendf(nil, "[ui]\nrecent_commits = %d\n", n), "/x", env(nil))
		if err != nil || cfg.UI.RecentCommits != n {
			t.Errorf("recent_commits = %d: got %+v, %v", n, cfg, err)
		}
	}
}

func TestUISettings(t *testing.T) {
	cfg, err := Parse([]byte("[ui]\nicons = \"nerd\"\nview = \"tree\"\ndetail_panel = false\nrecent_commits = 5\nincoming_commits = 0\noutgoing_commits = 50\n[ui.theme]\nfocus = \"#ff8800\"\nselected_background = \"236\"\nselected_accent = \"#ff8800\"\nbranch = \"bright-blue\"\nheader_background = \"magenta\"\nheader_foreground = \"black\"\n"), "/x", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	th := cfg.UI.Theme
	if cfg.UI.Icons != "nerd" || cfg.UI.View != "tree" || cfg.UI.DetailPanel || cfg.UI.RecentCommits != 5 || cfg.UI.IncomingCommits != 0 || cfg.UI.OutgoingCommits != 50 || th.Focus != "#ff8800" || th.SelectedBackground != "236" || th.SelectedAccent != "#ff8800" || th.Branch != "bright-blue" ||
		th.HeaderBackground != "magenta" || th.HeaderForeground != "black" {
		t.Fatalf("%+v", cfg.UI)
	}
	if th.Dirty != DefaultTheme().Dirty {
		t.Error("unset colors must keep their defaults")
	}
	if !Default().UI.DetailPanel {
		t.Error("the detail panel must be shown at startup by default")
	}
	if n := Default().UI.OutgoingCommits; n != 10 {
		t.Errorf("default outgoing commits = %d, want 10", n)
	}
	if ResolveColor("bright-blue") != "12" || ResolveColor("#ff8800") != "#ff8800" || ResolveColor("Gray") != "8" {
		t.Error("color resolution")
	}
}

// TestSurfaceColors checks that the surface, band, and foreground colors
// come from the preset and can be overridden like the other colors.
func TestSurfaceColors(t *testing.T) {
	cfg, err := Parse([]byte("[ui.theme]\npreset = \"dracula\"\nsurface = \"#101010\"\nband = \"236\"\nforeground = \"#eeeeee\"\n"), "/x", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if th := cfg.UI.Theme; th.Surface != "#101010" || th.Band != "236" || th.Foreground != "#eeeeee" {
		t.Fatalf("surface, band, and foreground must be overridable: %+v", th)
	}
	for name, p := range ThemePresets {
		if p.Surface == "" || p.Band == "" || p.Foreground == "" {
			t.Errorf("preset %s must define surface, band, and foreground: %+v", name, p)
		}
	}
}

// TestAnsiPresetsKeepTheTerminalColors checks that the ANSI-based presets
// set neither surface, band, nor foreground, so that they suit light and
// dark backgrounds.
func TestAnsiPresetsKeepTheTerminalColors(t *testing.T) {
	for _, name := range []string{"ansi", "high-contrast", "low-color", "monochrome"} {
		if p := ThemePresets[name]; p.Surface != "default" || p.Band != "default" || p.Foreground != "default" {
			t.Errorf("preset %s must keep the terminal colors: %+v", name, p)
		}
	}
}

// TestFixedPresetsSetTheForeground checks that every preset with a surface
// color also sets the text color, so that its text stays readable on any
// terminal background.
func TestFixedPresetsSetTheForeground(t *testing.T) {
	for name, p := range ThemePresets {
		if p.Surface != "default" && p.Foreground == "default" {
			t.Errorf("preset %s has a surface but no foreground: %+v", name, p)
		}
	}
}

// hexRGB returns the channels of a #rrggbb color.
func hexRGB(t *testing.T, c string) [3]float64 {
	t.Helper()
	n, err := strconv.ParseUint(strings.TrimPrefix(c, "#"), 16, 32)
	if err != nil || len(c) != 7 {
		t.Fatalf("not a #rrggbb color: %q", c)
	}
	return [3]float64{float64(n >> 16 & 0xff), float64(n >> 8 & 0xff), float64(n & 0xff)}
}

// contrast returns the contrast ratio of two #rrggbb colors as defined by
// WCAG 2.
func contrast(t *testing.T, a, b string) float64 {
	t.Helper()
	lum := func(c string) float64 {
		var l [3]float64
		for i, v := range hexRGB(t, c) {
			v /= 255
			if v <= 0.03928 {
				l[i] = v / 12.92
			} else {
				l[i] = math.Pow((v+0.055)/1.055, 2.4)
			}
		}
		return 0.2126*l[0] + 0.7152*l[1] + 0.0722*l[2]
	}
	la, lb := lum(a), lum(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

// tint mixes a quarter of color c into the band b, as the background of a
// soft badge does.
func tint(t *testing.T, c, b string) string {
	t.Helper()
	ca, cb := hexRGB(t, c), hexRGB(t, b)
	var out [3]int
	for i := range out {
		out[i] = int(ca[i]*0.25 + cb[i]*0.75 + 0.5)
	}
	return fmt.Sprintf("#%02x%02x%02x", out[0], out[1], out[2])
}

// fixedPresets returns the presets with #rrggbb colors, whose contrast is
// known.
func fixedPresets() map[string]Theme {
	out := map[string]Theme{}
	for name, p := range ThemePresets {
		if strings.HasPrefix(p.Surface, "#") {
			out[name] = p
		}
	}
	return out
}

// TestFixedPresetsAreReadable checks the contrast of the colors that the
// view puts on each other: text on the panels and bands, state colors as
// text, as solid badges, as soft badges on their tint, and in the selected
// row, and the application name.
func TestFixedPresetsAreReadable(t *testing.T) {
	for name, p := range fixedPresets() {
		v, fixed := reflect.ValueOf(p), true
		for i := range v.NumField() {
			if c := v.Field(i).String(); !strings.HasPrefix(c, "#") {
				t.Errorf("preset %s: %s must be a #rrggbb color like the surface: %q", name, v.Type().Field(i).Name, c)
				fixed = false
			}
		}
		if !fixed {
			continue
		}
		check := func(what, fg, bg string, least float64) {
			if c := contrast(t, fg, bg); c < least {
				t.Errorf("preset %s: %s %s on %s has a contrast of %.2f, less than %.1f", name, what, fg, bg, c, least)
			}
		}
		check("foreground", p.Foreground, p.Surface, 4.5)
		check("foreground", p.Foreground, p.Band, 4.5)
		check("selected foreground", p.SelectedForeground, p.SelectedBackground, 4.5)
		check("selected foreground", p.SelectedForeground, p.Band, 4.5)
		check("header foreground", p.HeaderForeground, p.HeaderBackground, 4.5)
		check("dim", p.Dim, p.Surface, 3.5)
		check("dim", p.Dim, p.Band, 3)
		check("family", p.Family, p.Band, 4.5)
		for _, s := range []struct{ what, color string }{
			{"clean", p.Clean}, {"dirty", p.Dirty}, {"ahead", p.Ahead}, {"behind", p.Behind},
			{"success", p.Success}, {"error", p.Error}, {"warning", p.Warning}, {"key", p.Key},
			{"branch", p.Branch}, {"family", p.Family}, {"selected accent", p.SelectedAccent},
			{"focus", p.Focus},
		} {
			check(s.what, s.color, p.Surface, 4.5)
			check(s.what+" in a soft badge", s.color, tint(t, s.color, p.Band), 3)
			check(s.what+" in the selected row", s.color, p.SelectedBackground, 3)
		}
	}
}

// TestFixedPresetsShareTheAccent checks that the cursor, the marks, the
// active panel title, and the application name have one color, as in the
// headquarters theme.
func TestFixedPresetsShareTheAccent(t *testing.T) {
	for name, p := range fixedPresets() {
		if p.Focus != p.SelectedAccent || p.HeaderBackground != p.SelectedAccent {
			t.Errorf("preset %s: selected accent %s, active border %s, and header background %s must be one color",
				name, p.SelectedAccent, p.Focus, p.HeaderBackground)
		}
	}
}

// TestFixedPresetsTellStatesApart checks that the states of the health and
// the relation have colors of their own, as in the headquarters theme: clean
// is not dim, ahead is not success, and the accent of the cursor, the marks,
// and the filter badge is none of the states that a filter or badge names.
func TestFixedPresetsTellStatesApart(t *testing.T) {
	apart := func(t *testing.T, a, b string) bool {
		ca, cb := hexRGB(t, a), hexRGB(t, b)
		return math.Hypot(math.Hypot(ca[0]-cb[0], ca[1]-cb[1]), ca[2]-cb[2]) >= 40
	}
	for name, p := range fixedPresets() {
		states := []struct{ what, color string }{
			{"clean", p.Clean}, {"dirty", p.Dirty}, {"ahead", p.Ahead}, {"behind", p.Behind}, {"error", p.Error},
		}
		for i, a := range states {
			for _, b := range states[i+1:] {
				if !apart(t, a.color, b.color) {
					t.Errorf("preset %s: %s %s and %s %s are too alike", name, a.what, a.color, b.what, b.color)
				}
			}
		}
		for _, s := range []struct{ what, a, b string }{
			{"clean and dim", p.Clean, p.Dim},
			{"ahead and success", p.Ahead, p.Success},
			{"accent and clean", p.SelectedAccent, p.Clean},
			{"accent and dirty", p.SelectedAccent, p.Dirty},
			{"accent and error", p.SelectedAccent, p.Error},
			{"accent and warning", p.SelectedAccent, p.Warning},
		} {
			if !apart(t, s.a, s.b) {
				t.Errorf("preset %s: %s are too alike: %s, %s", name, s.what, s.a, s.b)
			}
		}
	}
}

func TestThemePresets(t *testing.T) {
	cfg, err := Parse([]byte("[ui.theme]\npreset = \"dracula\"\nerror = \"red\"\n"), "/x", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if th := cfg.UI.Theme; th.Focus != ThemePresets["dracula"].Focus || th.Error != "red" {
		t.Fatalf("a preset must apply and single colors must override it: %+v", th)
	}
	for name, p := range ThemePresets {
		v := reflect.ValueOf(p)
		for i := range v.NumField() {
			if err := validateColor(v.Field(i).String()); err != nil {
				t.Errorf("preset %s, %s: %v", name, v.Type().Field(i).Name, err)
			}
		}
	}
}

func TestOneAndMonokaiPresets(t *testing.T) {
	for _, name := range []string{"one", "one-dark", "one-light", "monokai"} {
		cfg, err := Parse([]byte("[ui.theme]\npreset = \""+name+"\"\n"), "/x", env(nil))
		if err != nil {
			t.Errorf("preset %s: %v", name, err)
			continue
		}
		if cfg.UI.Theme == DefaultTheme() {
			t.Errorf("preset %s must not be the default theme", name)
		}
	}
}

func TestTokyoNightPresets(t *testing.T) {
	for _, name := range []string{"tokyonight", "tokyonight-night", "tokyonight-moon", "tokyonight-day"} {
		cfg, err := Parse([]byte("[ui.theme]\npreset = \""+name+"\"\n"), "/x", env(nil))
		if err != nil {
			t.Errorf("preset %s: %v", name, err)
			continue
		}
		if cfg.UI.Theme == DefaultTheme() {
			t.Errorf("preset %s must not be the default theme", name)
		}
	}
}

func TestGruvboxMaterialNightfoxAndPosterpolePresets(t *testing.T) {
	for _, name := range []string{"gruvbox-material", "gruvbox-material-dark", "gruvbox-material-light",
		"nightfox", "carbonfox", "dayfox", "posterpole"} {
		cfg, err := Parse([]byte("[ui.theme]\npreset = \""+name+"\"\n"), "/x", env(nil))
		if err != nil {
			t.Errorf("preset %s: %v", name, err)
			continue
		}
		if cfg.UI.Theme == DefaultTheme() {
			t.Errorf("preset %s must not be the default theme", name)
		}
	}
}

func TestThemeFamilyFollowsBackground(t *testing.T) {
	for family, v := range themeFamilies {
		cfg, err := Parse([]byte("[ui.theme]\npreset = \""+family+"\"\n"), "/x", env(nil))
		if err != nil {
			t.Errorf("family %s: %v", family, err)
			continue
		}
		if cfg.UI.ThemeFor(true) != ThemePresets[v.Dark] || cfg.UI.ThemeFor(false) != ThemePresets[v.Light] {
			t.Errorf("family %s must use %s on dark and %s on light backgrounds", family, v.Dark, v.Light)
		}
	}
	if len(themeFamilies) == 0 {
		t.Error("no theme families")
	}
}

func TestThemeFamilyVariantsArePresets(t *testing.T) {
	for family, v := range themeFamilies {
		for _, name := range []string{v.Dark, v.Light} {
			if _, ok := ThemePresets[name]; !ok {
				t.Errorf("family %s: no preset %q", family, name)
			}
		}
		if _, ok := ThemePresets[family]; ok {
			t.Errorf("family %s shadows a preset of the same name", family)
		}
	}
}

func TestThemeFamilyOverridesApplyToBothVariants(t *testing.T) {
	cfg, err := Parse([]byte("[ui.theme]\npreset = \"gruvbox\"\nerror = \"red\"\n"), "/x", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{true, false} {
		th := cfg.UI.ThemeFor(dark)
		want := ThemePresets["gruvbox-light"]
		if dark {
			want = ThemePresets["gruvbox-dark"]
		}
		want.Error = "red"
		if th != want {
			t.Errorf("dark=%v: %+v, want %+v", dark, th, want)
		}
	}
}

func TestFixedThemeIgnoresBackground(t *testing.T) {
	for _, data := range []string{"[ui.theme]\npreset = \"ansi\"\n", "[ui.theme]\npreset = \"dracula\"\n"} {
		cfg, err := Parse([]byte(data), "/x", env(nil))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.UI.ThemeFor(false) != cfg.UI.Theme || cfg.UI.ThemeFor(true) != cfg.UI.Theme {
			t.Errorf("%q: a fixed theme must not depend on the background", data)
		}
	}
}

func TestUnknownPresetNamesFamilies(t *testing.T) {
	_, err := Parse([]byte("[ui.theme]\npreset = \"solarized\"\n"), "/x", env(nil))
	if err == nil || !strings.Contains(err.Error(), "catppuccin,") || !strings.Contains(err.Error(), "gruvbox,") {
		t.Fatalf("the error must list the families: %v", err)
	}
}

func TestBranchesSettings(t *testing.T) {
	cfg, err := Parse([]byte("[[repositories]]\npath = \"/a\"\n"), "/x", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	b := cfg.Branches
	if !b.Enabled || b.MaxAge != 30*24*time.Hour || strings.Join(b.Pinned, ",") != "main,master" ||
		cfg.Repositories[0].PinnedBranches != nil {
		t.Fatalf("defaults: %+v %+v", b, cfg.Repositories[0])
	}

	data := "[branches]\nenabled = false\npinned = []\nignore = [\"archive/**\"]\nmax_age = \"0\"\n" +
		"[[repositories]]\npath = \"/a\"\npinned_branches = [\"main\", \"develop\"]\n" +
		"[[repositories]]\npath = \"/b\"\npinned_branches = []\n"
	cfg, err = Parse([]byte(data), "/x", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	b = cfg.Branches
	if b.Enabled || b.MaxAge != 0 || len(b.Pinned) != 0 || b.Ignore[0] != "archive/**" {
		t.Fatalf("branches: %+v", b)
	}
	if r := cfg.Repositories; len(r[0].PinnedBranches) != 2 || r[1].PinnedBranches == nil {
		t.Fatalf("per-repository pinned branches: %+v", r)
	}

	cfg, err = Parse([]byte("[branches]\nmax_age = \"36h\"\n"), "/x", env(nil))
	if err != nil || cfg.Branches.MaxAge != 36*time.Hour {
		t.Fatalf("duration age: %+v %v", cfg, err)
	}
}

func TestDurationAndAgeErrorsNameTheOption(t *testing.T) {
	tests := map[string]struct{ data, want string }{
		"fetch timeout":      {"[git]\nfetch_timeout = \"10\"\n", `[git].fetch_timeout must be a positive duration such as "10s", not "10"`},
		"inspection timeout": {"[git]\ninspection_timeout = \"0s\"\n", `[git].inspection_timeout must be a positive duration such as "10s", not "0s"`},
		"age":                {"[branches]\nmax_age = \"a month\"\n", `[branches].max_age must be an age such as "30d" or "36h", or "0", not "a month"`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(tt.data), "/x", env(nil))
			if err == nil || err.Error() != tt.want {
				t.Fatalf("error = %v; want %s", err, tt.want)
			}
		})
	}
}

func TestDurationErrorsAreCollected(t *testing.T) {
	data := "[git]\nfetch_timeout = \"soon\"\n[branches]\nmax_age = \"-3d\"\n[ui]\nview = \"grid\"\n"
	_, err := Parse([]byte(data), "/x", env(nil))
	for _, w := range []string{"[git].fetch_timeout", "[branches].max_age", "[ui].view"} {
		if err == nil || !strings.Contains(err.Error(), w) {
			t.Errorf("error = %v; want it to contain %s", err, w)
		}
	}
}

func TestRejectsEmptyValuesOfFixedValueOptions(t *testing.T) {
	tests := map[string]struct{ data, want string }{
		"icons":                {"[ui]\nicons = \"\"\n", `[ui].icons must be one of unicode, nerd, ascii, not ""`},
		"view":                 {"[ui]\nview = \"\"\n", `[ui].view must be one of list, tree, not ""`},
		"sort":                 {"[ui]\nsort = \"\"\n", `[ui].sort must be one of name, family, commit, worktree, upstream, health, not ""`},
		"untracked":            {"[git]\nuntracked = \"\"\n", `[git].untracked must be one of normal, no, not ""`},
		"repository untracked": {"[[repositories]]\npath = \"/a\"\nuntracked = \"\"\n", `repositories[0].untracked must be one of normal, no, not ""`},
		"preset":               {"[ui.theme]\npreset = \"\"\n", `[ui.theme].preset must be one of `},
		"color":                {"[ui.theme]\nfocus = \"\"\n", `[ui.theme].focus: invalid color ""`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(tt.data), "/x", env(nil))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v; want %s", err, tt.want)
			}
		})
	}
}

func TestAgeMustFitIntoADuration(t *testing.T) {
	cfg, err := Parse([]byte("[branches]\nmax_age = \"106751d\"\n"), "/x", env(nil))
	if err != nil || cfg.Branches.MaxAge != 106751*24*time.Hour {
		t.Fatalf("largest age: %v %v", cfg, err)
	}
	for _, age := range []string{"106752d", "213504d"} {
		_, err := Parse([]byte("[branches]\nmax_age = \""+age+"\"\n"), "/x", env(nil))
		want := `[branches].max_age must be at most "106751d", not "` + age + `"`
		if err == nil || err.Error() != want {
			t.Errorf("error = %v; want %s", err, want)
		}
	}
}

func TestWorkspace(t *testing.T) {
	data := "[[repositories]]\npath = \"/a\"\nworkspace = \"~/ws\"\n" +
		"[[discovery]]\nroot = \"/r\"\nworkspace = \"../\"\n"
	cfg, err := Parse([]byte(data), "/x", env(map[string]string{"HOME": "/h"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Repositories[0].Workspace != "/h/ws" || cfg.Discovery[0].Workspace != ".." {
		t.Fatalf("workspace: %q %q", cfg.Repositories[0].Workspace, cfg.Discovery[0].Workspace)
	}
}

// TestDefaultThemeFollowsBackground checks that the default theme is the
// headquarters family, with or without naming it, and that the previous ANSI
// colors remain available as the preset ansi.
func TestDefaultThemeFollowsBackground(t *testing.T) {
	for _, data := range []string{"", "[ui.theme]\npreset = \"headquarters\"\n"} {
		cfg, err := Parse([]byte(data), "/x", env(nil))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.UI.ThemeFor(true) != ThemePresets["headquarters-dark"] || cfg.UI.ThemeFor(false) != ThemePresets["headquarters-light"] {
			t.Errorf("%q: the default theme must be the headquarters family", data)
		}
	}
	if DefaultTheme() != ThemePresets["headquarters-dark"] {
		t.Error("DefaultTheme must be the dark headquarters theme")
	}
	if th := ThemePresets["ansi"]; th.Focus != "green" || th.SelectedBackground != "237" {
		t.Errorf("the ansi preset keeps the previous colors: %+v", th)
	}
}

// TestDiffRenderer checks that [diff_renderer] names the program that draws
// diffs, resolved like the commit viewer, and the arguments for the diff of
// one file and for the whole terminal; without it, headquarters draws diffs itself.
func TestDiffRenderer(t *testing.T) {
	cfg, err := Parse([]byte(""), "/x", env(nil))
	if err != nil || len(cfg.DiffRenderer.Command) != 0 || len(cfg.DiffRenderer.FileArgs) != 0 {
		t.Fatalf("without [diff_renderer], no renderer is set: %+v %v", cfg.DiffRenderer, err)
	}
	cfg, err = Parse([]byte("[diff_renderer]\ncommand = [\"~/bin/delta\", \"--paging=never\", \"--width={width}\", \"--{background}\"]\n"+
		"file_args = [\"--file-style=omit\"]\nfullscreen_args = [\"--side-by-side\"]\n"), "/x", env(map[string]string{"HOME": "/h"}))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/h/bin/delta", "--paging=never", "--width={width}", "--{background}"}; !slices.Equal(cfg.DiffRenderer.Command, want) {
		t.Errorf("command = %q, want %q", cfg.DiffRenderer.Command, want)
	}
	if want := []string{"--file-style=omit"}; !slices.Equal(cfg.DiffRenderer.FileArgs, want) {
		t.Errorf("file_args = %q, want %q", cfg.DiffRenderer.FileArgs, want)
	}
	if want := []string{"--side-by-side"}; !slices.Equal(cfg.DiffRenderer.FullscreenArgs, want) {
		t.Errorf("fullscreen_args = %q, want %q", cfg.DiffRenderer.FullscreenArgs, want)
	}
}

// TestDiffRendererKeepsBracesOfTheRenderer checks that braces that are no
// placeholder of headquarters are no error: renderers have formats of their
// own, such as {nm} of delta.
func TestDiffRendererKeepsBracesOfTheRenderer(t *testing.T) {
	cfg, err := Parse([]byte("[diff_renderer]\ncommand = [\"delta\", \"--line-numbers-left-format={nm}:\"]\nfile_args = [\"{np}\"]\n"), "/x", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Concat(cfg.DiffRenderer.Command, cfg.DiffRenderer.FileArgs); !slices.Equal(got, []string{"delta", "--line-numbers-left-format={nm}:", "{np}"}) {
		t.Errorf("arguments = %q", got)
	}
}

// TestDiffRendererErrors checks that a renderer without a program and
// arguments for files without a renderer are configuration errors.
func TestDiffRendererErrors(t *testing.T) {
	for name, c := range map[string]struct{ text, want string }{
		"empty command":         {"[diff_renderer]\ncommand = []\n", "[diff_renderer].command must be a non-empty argument array"},
		"empty program":         {"[diff_renderer]\ncommand = [\"\"]\n", "[diff_renderer].command must be a non-empty argument array"},
		"file_args alone":       {"[diff_renderer]\nfile_args = [\"-x\"]\n", "[diff_renderer].command must be a non-empty argument array"},
		"fullscreen_args alone": {"[diff_renderer]\nfullscreen_args = [\"-x\"]\n", "[diff_renderer].command must be a non-empty argument array"},
	} {
		_, err := Parse([]byte(c.text), "/x", env(nil))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}
