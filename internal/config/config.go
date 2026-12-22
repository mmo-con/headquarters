// Package config loads and validates the headquarters configuration file.
package config

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Config is the validated configuration with all paths expanded.
type Config struct {
	File         string // absolute path of the loaded file, empty if none exists
	Repositories []Repository
	Discovery    []Discovery
	Git          Git
	Branches     Branches
	GitClient    GitClient
	// CommitViewer is the command that shows one commit; {commit} is a
	// complete argument. Without it, headquarters runs git show.
	CommitViewer []string
	// DiffRenderer is the program that draws diffs in place of headquarters.
	DiffRenderer DiffRenderer
	Launchers    []Launcher
	UI           UI
}

// DiffRenderer is the configured [diff_renderer]: a program that reads a diff
// on its standard input and writes colored text. Command is empty without
// one. FileArgs follow the arguments of Command for the diff of one file,
// and FullscreenArgs for a commit in the whole terminal.
type DiffRenderer struct {
	Command        []string
	FileArgs       []string
	FullscreenArgs []string
}

type Repository struct {
	Path      string
	Name      string // empty means derived from the path
	Family    string
	Workspace string // empty, absolute, or relative to the repository
	Enabled   bool
	// PrimaryRemote names the primary remote; empty means origin, else the
	// alphabetically first one.
	PrimaryRemote string
	// ExpectedURL is the URL that PrimaryRemote, or else origin, must have;
	// empty means any.
	ExpectedURL string
	Untracked   string // empty means the [git] default
	// PinnedBranches replaces [branches].pinned if not nil; configured but
	// missing branches are then reported.
	PinnedBranches []string
}

type Discovery struct {
	Root           string
	MaxDepth       int
	Family         string
	Workspace      string // empty, absolute, or relative to the repository
	Include        []string
	Exclude        []string
	FollowSymlinks bool
}

// ScanOnly replaces the configured inventory with discovery below root, using
// the discovery defaults. All other settings are kept.
func (c *Config) ScanOnly(root string) {
	c.Repositories = nil
	c.Discovery = []Discovery{{Root: root, MaxDepth: DefaultMaxDepth, Include: []string{"**"}}}
}

type Git struct {
	Executable            string
	InspectionParallelism int
	InspectionTimeout     time.Duration
	FetchParallelism      int
	FetchTimeout          time.Duration
	FetchPrune            bool
	Untracked             string
}

// Branches configures the reporting of local branches other than HEAD.
type Branches struct {
	Enabled bool
	Pinned  []string
	Ignore  []string
	MaxAge  time.Duration // 0 disables the age filter
}

// GitClient configures the terminal Git client that Enter starts in the
// worktree of the selected repository.
type GitClient struct {
	Command []string
	// ContextArgs holds the configured arguments per context, such as
	// ContextFile, which follow the executable and precede the other
	// arguments of Command; a context without an entry uses the preset of
	// the client.
	ContextArgs map[string][]string
}

// Contexts of the Git client: the kind of the focused item of the detail
// panel that Enter opens it for.
const (
	ContextFile   = "file"
	ContextBranch = "branch"
)

// UI configures the appearance of the user interface.
type UI struct {
	Icons string // symbol set, one of IconSets
	View  string // initial repository view, one of Views
	Sort  string // initial sort order, one of SortOrders
	// ExpandedFamilies lists the families that start expanded in the tree.
	ExpandedFamilies []string
	// DetailPanel shows the detail panel at startup.
	DetailPanel bool
	// RecentCommits is the number of recent commits in the detail panel.
	RecentCommits int
	// IncomingCommits is the number of incoming upstream commits listed in
	// the detail panel, the update confirmation, and the operations view.
	IncomingCommits int
	// OutgoingCommits is the number of outgoing commits, which the upstream
	// lacks, listed in the detail panel.
	OutgoingCommits int
	// Theme is the theme for dark backgrounds, and for light ones unless
	// LightTheme is set.
	Theme Theme
	// LightTheme is the theme for light backgrounds if the preset is a
	// theme family; nil otherwise.
	LightTheme *Theme
}

// ThemeFor returns the theme for a dark or light terminal background.
func (u UI) ThemeFor(dark bool) Theme {
	if !dark && u.LightTheme != nil {
		return *u.LightTheme
	}
	return u.Theme
}

// The symbol sets of [ui].icons.
const (
	IconsUnicode = "unicode"
	IconsNerd    = "nerd"
	IconsASCII   = "ascii"
)

// IconSets names the symbol sets of [ui].icons; the interactive view has
// the symbols of each.
var IconSets = []string{IconsUnicode, IconsNerd, IconsASCII}

// The repository views of [ui].view.
const (
	ViewList = "list"
	ViewTree = "tree"
)

// Views names the repository views of [ui].view.
var Views = []string{ViewList, ViewTree}

// SortOrders names the sort orders of [ui].sort, in the order of the sort
// overlay.
var SortOrders = []string{"name", "family", "commit", "worktree", "upstream", "health"}

// Theme holds colors: ANSI names, numbers 0-255, or #rrggbb.
type Theme struct {
	Focus              string
	Rule               string
	Family             string
	SelectedBackground string
	SelectedForeground string
	SelectedAccent     string
	HeaderBackground   string
	HeaderForeground   string
	Key                string
	Branch             string
	Clean              string
	Dirty              string
	Ahead              string
	Behind             string
	Success            string
	Error              string
	Warning            string
	Dim                string
	// Surface is the background of the panels; "default" keeps the
	// terminal background. Band is the background of the header and footer
	// lines, family rows, and section titles. Foreground is the text color
	// on both; "default" keeps the terminal foreground.
	Surface    string
	Band       string
	Foreground string
}

type Launcher struct {
	Name    string
	Command []string
	// Key starts the launcher in the open menu; "" means none.
	Key string
	// Detach starts the program without the terminal.
	Detach bool
	// Wait shows the result of the program and waits for Enter before the
	// dashboard returns.
	Wait bool
	// Hosts limits the launcher to repositories whose primary remote is on
	// one of these hosts, in lower case; empty means every repository.
	Hosts []string
}

// The placeholders of a launcher command, which are replaced when they form
// a complete argument: {path} by the worktree root, {workspace} by the
// configured workspace directory, {web_url} by the web address of the
// primary remote, {commit} by the full ID of the focused commit,
// {commit_url} by the web page of that commit, {branch} by the checked-out
// or the focused branch, {remote} by the name of the primary remote,
// {upstream} by the short name of the upstream of that branch, and {file}
// by the absolute path of the focused changed file. The commit viewer has
// {commit} alone.
const (
	PlaceholderPath      = "{path}"
	PlaceholderWorkspace = "{workspace}"
	PlaceholderWebURL    = "{web_url}"
	PlaceholderCommit    = "{commit}"
	PlaceholderCommitURL = "{commit_url}"
	PlaceholderBranch    = "{branch}"
	PlaceholderRemote    = "{remote}"
	PlaceholderUpstream  = "{upstream}"
	PlaceholderFile      = "{file}"
)

// LauncherPlaceholders lists the placeholders of a launcher. It is their
// only list: the loader accepts them, the launcher replaces them, and the
// interactive view gives each its value and names, in this order, why one
// has none.
var LauncherPlaceholders = []string{PlaceholderPath, PlaceholderWorkspace, PlaceholderWebURL, PlaceholderCommit,
	PlaceholderCommitURL, PlaceholderBranch, PlaceholderRemote, PlaceholderUpstream, PlaceholderFile}

// parseDuration reads a positive Go duration such as "10s". The error
// completes a sentence that starts with the name of the option.
func parseDuration(s string) (time.Duration, error) {
	v, err := time.ParseDuration(s)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("must be a positive duration such as \"10s\", not %q", s)
	}
	return v, nil
}

// maxAgeDays is the largest number of days that fits into a time.Duration.
const maxAgeDays = math.MaxInt64 / int64(24*time.Hour)

// parseAge reads an age such as "30d", a Go duration such as "12h", or "0".
// The error completes a sentence that starts with the name of the option.
func parseAge(s string) (time.Duration, error) {
	if s == "0" {
		return 0, nil
	}
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.ParseInt(days, 10, 64)
		if err == nil && n > maxAgeDays {
			return 0, fmt.Errorf("must be at most \"%dd\", not %q", maxAgeDays, s)
		}
		if err == nil && n >= 0 {
			return time.Duration(n) * 24 * time.Hour, nil
		}
	} else if v, err := time.ParseDuration(s); err == nil && v >= 0 {
		return v, nil
	}
	return 0, fmt.Errorf("must be an age such as \"30d\" or \"36h\", or \"0\", not %q", s)
}

// file mirrors the TOML layout. Pointers distinguish absent values.
type file struct {
	Repositories []fileRepository  `toml:"repositories"`
	Discovery    []fileDiscovery   `toml:"discovery"`
	Git          fileGit           `toml:"git"`
	Branches     fileBranches      `toml:"branches"`
	GitClient    *fileGitClient    `toml:"git_client"`
	CommitViewer *fileCommitViewer `toml:"commit_viewer"`
	DiffRenderer *fileDiffRenderer `toml:"diff_renderer"`
	Launchers    []fileLauncher    `toml:"launchers"`
	UI           fileUI            `toml:"ui"`
}

type fileUI struct {
	Icons            *string   `toml:"icons"`
	View             *string   `toml:"view"`
	Sort             *string   `toml:"sort"`
	DetailPanel      *bool     `toml:"detail_panel"`
	RecentCommits    *int      `toml:"recent_commits"`
	IncomingCommits  *int      `toml:"incoming_commits"`
	OutgoingCommits  *int      `toml:"outgoing_commits"`
	ExpandedFamilies []string  `toml:"expanded_families"`
	Theme            fileTheme `toml:"theme"`
}

type fileTheme struct {
	Preset             *string `toml:"preset"`
	Focus              *string `toml:"focus"`
	Rule               *string `toml:"rule"`
	Family             *string `toml:"family"`
	SelectedBackground *string `toml:"selected_background"`
	SelectedForeground *string `toml:"selected_foreground"`
	SelectedAccent     *string `toml:"selected_accent"`
	HeaderBackground   *string `toml:"header_background"`
	HeaderForeground   *string `toml:"header_foreground"`
	Key                *string `toml:"key"`
	Branch             *string `toml:"branch"`
	Clean              *string `toml:"clean"`
	Dirty              *string `toml:"dirty"`
	Ahead              *string `toml:"ahead"`
	Behind             *string `toml:"behind"`
	Success            *string `toml:"success"`
	Error              *string `toml:"error"`
	Warning            *string `toml:"warning"`
	Dim                *string `toml:"dim"`
	Surface            *string `toml:"surface"`
	Band               *string `toml:"band"`
	Foreground         *string `toml:"foreground"`
}

type fileRepository struct {
	Path          string  `toml:"path"`
	Name          string  `toml:"name"`
	Family        string  `toml:"family"`
	Workspace     string  `toml:"workspace"`
	Enabled       *bool   `toml:"enabled"`
	PrimaryRemote string  `toml:"primary_remote"`
	ExpectedURL   string  `toml:"expected_url"`
	Untracked     *string `toml:"untracked"`
	// A pointer distinguishes an absent list from an empty one.
	PinnedBranches *[]string `toml:"pinned_branches"`
}

type fileBranches struct {
	Enabled *bool     `toml:"enabled"`
	Pinned  *[]string `toml:"pinned"`
	Ignore  []string  `toml:"ignore"`
	MaxAge  *string   `toml:"max_age"`
}

type fileDiscovery struct {
	Root      string `toml:"root"`
	MaxDepth  *int   `toml:"max_depth"`
	Family    string `toml:"family"`
	Workspace string `toml:"workspace"`
	// A pointer distinguishes an absent list from an empty one.
	Include        *[]string `toml:"include"`
	Exclude        []string  `toml:"exclude"`
	FollowSymlinks bool      `toml:"follow_symlinks"`
}

type fileGit struct {
	Executable            string  `toml:"executable"`
	InspectionParallelism *int    `toml:"inspection_parallelism"`
	InspectionTimeout     *string `toml:"inspection_timeout"`
	FetchParallelism      *int    `toml:"fetch_parallelism"`
	FetchTimeout          *string `toml:"fetch_timeout"`
	FetchPrune            *bool   `toml:"fetch_prune"`
	Untracked             *string `toml:"untracked"`
}

type fileGitClient struct {
	// Pointers distinguish absent lists from empty ones.
	Command    *[]string `toml:"command"`
	FileArgs   *[]string `toml:"file_args"`
	BranchArgs *[]string `toml:"branch_args"`
}

type fileCommitViewer struct {
	Command []string `toml:"command"`
}

type fileDiffRenderer struct {
	Command        []string `toml:"command"`
	FileArgs       []string `toml:"file_args"`
	FullscreenArgs []string `toml:"fullscreen_args"`
}

type fileLauncher struct {
	Name    string   `toml:"name"`
	Command []string `toml:"command"`
	Key     *string  `toml:"key"`
	Detach  bool     `toml:"detach"`
	Wait    bool     `toml:"wait"`
	// A pointer distinguishes an absent list from an empty one.
	Hosts *[]string `toml:"hosts"`
}

// hosts returns the configured hosts; none means every repository.
func (l fileLauncher) hosts() []string {
	if l.Hosts == nil {
		return nil
	}
	return *l.Hosts
}
