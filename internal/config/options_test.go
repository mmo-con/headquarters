package config

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// allOptions sets every option to a value other than its default, so that
// a test fails if an option stops taking effect.
const allOptions = `
[[repositories]]
path = "~/src/api"
name = "API"
family = "Work"
workspace = ".."
enabled = false
primary_remote = "upstream"
expected_url = "git@example.com:team/api.git"
untracked = "no"
pinned_branches = ["trunk"]

[[discovery]]
root = "~/src"
max_depth = 5
family = "Found"
workspace = "ws"
include = ["team/**"]
exclude = ["team/archive"]
follow_symlinks = true

[git]
executable = "/opt/git/bin/git"
inspection_parallelism = 3
inspection_timeout = "7s"
fetch_parallelism = 2
fetch_timeout = "90s"
fetch_prune = false
untracked = "no"

[branches]
enabled = false
pinned = ["trunk"]
ignore = ["wip/*"]
max_age = "7d"

[git_client]
command = ["tig"]
file_args = ["status"]
branch_args = ["refs"]

[commit_viewer]
command = ["tig", "show", "{commit}"]

[diff_renderer]
command = ["delta"]
file_args = ["--file"]
fullscreen_args = ["--side-by-side"]

[[launchers]]
name = "Browser"
key = "b"
command = ["xdg-open", "{web_url}"]
detach = true
hosts = ["github.com"]

[[launchers]]
name = "Shell"
command = ["bash"]
wait = true

[ui]
icons = "nerd"
view = "tree"
sort = "health"
detail_panel = false
recent_commits = 7
incoming_commits = 8
outgoing_commits = 9
expanded_families = ["Work"]

[ui.theme]
preset = "ansi"
`

// minimalOptions holds the entries of allOptions with only their required
// keys, so that their other fields have the default values.
const minimalOptions = `
[[repositories]]
path = "/m"

[[discovery]]
root = "/m"

[[launchers]]
name = "x"
command = ["x"]
`

// TestEveryOptionTakesEffect checks that every option of allOptions
// arrives in its field, and that allOptions sets every option, also one
// added later, to a value other than its default. The theme colors are
// checked by TestEveryThemeKeyReachesItsField.
func TestEveryOptionTakesEffect(t *testing.T) {
	parse := func(data string) *Config {
		t.Helper()
		cfg, err := Parse([]byte(data), "/etc/hq", env(map[string]string{"HOME": "/home/u"}))
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	want := &Config{
		Repositories: []Repository{{Path: "/home/u/src/api", Name: "API", Family: "Work", Workspace: "..", Enabled: false,
			PrimaryRemote: "upstream", ExpectedURL: "git@example.com:team/api.git", Untracked: "no", PinnedBranches: []string{"trunk"}}},
		Discovery: []Discovery{{Root: "/home/u/src", MaxDepth: 5, Family: "Found", Workspace: "ws", Include: []string{"team/**"},
			Exclude: []string{"team/archive"}, FollowSymlinks: true}},
		Git: Git{Executable: "/opt/git/bin/git", InspectionParallelism: 3, InspectionTimeout: 7 * time.Second,
			FetchParallelism: 2, FetchTimeout: 90 * time.Second, FetchPrune: false, Untracked: "no"},
		Branches:     Branches{Enabled: false, Pinned: []string{"trunk"}, Ignore: []string{"wip/*"}, MaxAge: 7 * 24 * time.Hour},
		GitClient:    GitClient{Command: []string{"tig"}, ContextArgs: map[string][]string{ContextFile: {"status"}, ContextBranch: {"refs"}}},
		CommitViewer: []string{"tig", "show", "{commit}"},
		DiffRenderer: DiffRenderer{Command: []string{"delta"}, FileArgs: []string{"--file"}, FullscreenArgs: []string{"--side-by-side"}},
		Launchers: []Launcher{
			{Name: "Browser", Command: []string{"xdg-open", "{web_url}"}, Key: "b", Detach: true, Hosts: []string{"github.com"}},
			{Name: "Shell", Command: []string{"bash"}, Wait: true},
		},
		UI: UI{Icons: "nerd", View: "tree", Sort: "health", ExpandedFamilies: []string{"Work"}, DetailPanel: false,
			RecentCommits: 7, IncomingCommits: 8, OutgoingCommits: 9, Theme: AnsiTheme(), LightTheme: nil},
	}
	if got := parse(allOptions); !reflect.DeepEqual(got, want) {
		t.Errorf("parsed configuration differs:\n got %#v\nwant %#v", *got, *want)
	}
	def := parse(minimalOptions)
	w, d := reflect.ValueOf(*want), reflect.ValueOf(*def)
	for i := range w.NumField() {
		// File and Warnings are no options.
		if name := w.Type().Field(i).Name; name != "File" && name != "Warnings" {
			assertEveryFieldDiffers(t, name, w.Field(i), d.Field(i))
		}
	}
}

// assertEveryFieldDiffers reports each field of want, recursively, whose
// value equals that of def. In a list of entries, some entry must differ
// from the first entry of def in each field.
func assertEveryFieldDiffers(t *testing.T, path string, want, def reflect.Value) {
	t.Helper()
	switch {
	case want.Kind() == reflect.Struct:
		for i := range want.NumField() {
			assertEveryFieldDiffers(t, path+"."+want.Type().Field(i).Name, want.Field(i), def.Field(i))
		}
	case want.Kind() == reflect.Slice && want.Type().Elem().Kind() == reflect.Struct:
		et := want.Type().Elem()
		for i := range et.NumField() {
			differs := false
			for j := range want.Len() {
				differs = differs || !reflect.DeepEqual(want.Index(j).Field(i).Interface(), def.Index(0).Field(i).Interface())
			}
			if !differs {
				t.Errorf("%s[].%s: allOptions sets it in no entry to a value other than its default", path, et.Field(i).Name)
			}
		}
	case reflect.DeepEqual(want.Interface(), def.Interface()):
		t.Errorf("%s: allOptions sets it to its default %v", path, want.Interface())
	}
}

// TestEveryThemeKeyReachesItsField sets each key of [ui.theme] to a color
// of its own and checks that it arrives in the field of the same name, in
// the themes for dark and light backgrounds, and that every color of a
// theme has a key.
func TestEveryThemeKeyReachesItsField(t *testing.T) {
	keys := reflect.TypeFor[fileTheme]()
	colors := map[string]string{}
	var b strings.Builder
	b.WriteString("[ui.theme]\n")
	for i := range keys.NumField() {
		f := keys.Field(i)
		if f.Name == "Preset" {
			continue
		}
		colors[f.Name] = fmt.Sprintf("#%06x", i)
		fmt.Fprintf(&b, "%s = %q\n", f.Tag.Get("toml"), colors[f.Name])
	}
	cfg, err := Parse([]byte(b.String()), "/x", env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if n := reflect.TypeFor[Theme]().NumField(); n != len(colors) {
		t.Errorf("Theme has %d colors, [ui.theme] %d keys", n, len(colors))
	}
	for _, th := range []*Theme{&cfg.UI.Theme, cfg.UI.LightTheme} {
		v := reflect.ValueOf(*th)
		for name, c := range colors {
			if got := v.FieldByName(name).String(); got != c {
				t.Errorf("%s = %q, want %q", name, got, c)
			}
		}
	}
}
