package config

import "time"

const (
	defaultGitExecutable         = "git"
	defaultInspectionParallelism = 8
	DefaultInspectionTimeout     = 10 * time.Second
	defaultFetchParallelism      = 4
	defaultFetchTimeout          = 120 * time.Second
	DefaultMaxDepth              = 3
	defaultGitClientCommand      = "lazygit"
	defaultUntracked             = "normal"
	defaultBranchesMaxAge        = 30 * 24 * time.Hour
	defaultRecentCommits         = 3
	defaultIncomingCommits       = 10
	defaultOutgoingCommits       = 10
	// maxListedCommits bounds the commit lists of [ui], such as
	// recent_commits; the detail panel is not a history browser, and
	// reviewing longer lists is left to the Git client.
	maxListedCommits = 50
)

// defaultPinnedBranches are evaluated in every repository, regardless of age
// and ignore patterns.
var defaultPinnedBranches = []string{"main", "master"}

// Default returns the configuration used when no file exists.
func Default() *Config {
	return &Config{
		Git: Git{
			Executable:            defaultGitExecutable,
			InspectionParallelism: defaultInspectionParallelism,
			InspectionTimeout:     DefaultInspectionTimeout,
			FetchParallelism:      defaultFetchParallelism,
			FetchTimeout:          defaultFetchTimeout,
			FetchPrune:            true,
			Untracked:             defaultUntracked,
		},
		Branches: Branches{
			Enabled: true,
			Pinned:  append([]string(nil), defaultPinnedBranches...),
			MaxAge:  defaultBranchesMaxAge,
		},
		GitClient: GitClient{Command: []string{defaultGitClientCommand}},
		UI: UI{Icons: IconsUnicode, View: ViewList, Sort: "name", DetailPanel: true, RecentCommits: defaultRecentCommits,
			IncomingCommits: defaultIncomingCommits,
			OutgoingCommits: defaultOutgoingCommits, Theme: DefaultTheme(), LightTheme: new(defaultLightTheme())},
	}
}

// DefaultTheme returns the colors of the headquarters theme for dark
// terminal backgrounds, the default.
func DefaultTheme() Theme {
	return Theme{
		Focus: "#7aa7ff", Rule: "#d6dae4", Family: "#c0a6ff",
		SelectedBackground: "#262c3f", SelectedForeground: "#f2f4f8", SelectedAccent: "#7aa7ff",
		HeaderBackground: "#7aa7ff", HeaderForeground: "#101219",
		Key: "#7aa7ff", Branch: "#8fb8ff", Clean: "#79d28f", Dirty: "#e6b65c",
		Ahead: "#b79cff", Behind: "#63c7d6", Success: "#79d28f",
		Error: "#ff7a85", Warning: "#d9c27a", Dim: "#737b90",
		Surface: "#151823", Band: "#1d2130", Foreground: "#d6dae4",
	}
}

// defaultLightTheme returns the colors of the headquarters theme for light
// terminal backgrounds.
func defaultLightTheme() Theme {
	return Theme{
		Focus: "#2f5fd0", Rule: "#1d2130", Family: "#6b3fc4",
		SelectedBackground: "#dde3f3", SelectedForeground: "#1d2130", SelectedAccent: "#2f5fd0",
		HeaderBackground: "#2f5fd0", HeaderForeground: "#ffffff",
		Key: "#2f5fd0", Branch: "#2f5fd0", Clean: "#1f6b35", Dirty: "#8a5d00",
		Ahead: "#6b3fc4", Behind: "#0d6470", Success: "#1f6b35",
		Error: "#c8243b", Warning: "#7a5f00", Dim: "#5b6275",
		Surface: "#f7f7f4", Band: "#e9eaf0", Foreground: "#1d2130",
	}
}

// ansiTheme returns the colors of the ansi preset, which follow the
// terminal's palette; they were the defaults before 2.0.
func ansiTheme() Theme {
	return Theme{
		Focus:              "green",
		Rule:               "gray",
		Family:             "green",
		SelectedBackground: "237",
		SelectedForeground: "bright-white",
		SelectedAccent:     "cyan",
		HeaderBackground:   "24",
		HeaderForeground:   "bright-white",
		Key:                "cyan",
		Branch:             "cyan",
		Clean:              "gray",
		Dirty:              "yellow",
		Ahead:              "green",
		Behind:             "magenta",
		Success:            "green",
		Error:              "red",
		Warning:            "yellow",
		Dim:                "gray",
		Surface:            "default",
		Band:               "default",
		Foreground:         "default",
	}
}
