package config

import "time"

const (
	CurrentVersion               = 1
	DefaultGitExecutable         = "git"
	DefaultInspectionParallelism = 8
	DefaultInspectionTimeout     = 10 * time.Second
	DefaultFetchParallelism      = 4
	DefaultFetchTimeout          = 120 * time.Second
	DefaultMaxDepth              = 3
	DefaultGitClientCommand      = "lazygit"
	DefaultUntracked             = "normal"
	DefaultBranchesMaxAge        = 30 * 24 * time.Hour
	DefaultDetailCommits         = 3
	// MaxDetailCommits bounds [ui].detail_commits; the detail panel is not a
	// history browser, the Git client is.
	MaxDetailCommits       = 20
	DefaultIncomingCommits = 10
	// MaxIncomingCommits bounds [ui].incoming_commits; reviewing longer
	// lists is left to the Git client.
	MaxIncomingCommits     = 50
	DefaultOutgoingCommits = 10
	// MaxOutgoingCommits bounds [ui].outgoing_commits, like
	// MaxIncomingCommits.
	MaxOutgoingCommits = 50
)

// DefaultPinnedBranches are evaluated in every repository, regardless of age
// and ignore patterns.
var DefaultPinnedBranches = []string{"main", "master"}

// Default returns the configuration used when no file exists.
func Default() *Config {
	return &Config{
		Version: CurrentVersion,
		Git: Git{
			Executable:            DefaultGitExecutable,
			InspectionParallelism: DefaultInspectionParallelism,
			InspectionTimeout:     DefaultInspectionTimeout,
			FetchParallelism:      DefaultFetchParallelism,
			FetchTimeout:          DefaultFetchTimeout,
			FetchPrune:            true,
			Untracked:             DefaultUntracked,
		},
		Branches: Branches{
			Enabled: true,
			Pinned:  append([]string(nil), DefaultPinnedBranches...),
			MaxAge:  DefaultBranchesMaxAge,
		},
		GitClient: GitClient{Command: []string{DefaultGitClientCommand}, Enabled: true},
		UI: UI{Icons: "unicode", View: "list", Sort: "name", DetailPanel: true, DetailCommits: DefaultDetailCommits,
			IncomingCommits: DefaultIncomingCommits,
			OutgoingCommits: DefaultOutgoingCommits, Theme: DefaultTheme(), LightTheme: new(DefaultLightTheme())},
	}
}

// DefaultTheme returns the colors of the headquarters theme for dark
// terminal backgrounds, the default.
func DefaultTheme() Theme {
	return Theme{
		ActiveBorder: "#7aa7ff", InactiveBorder: "#d6dae4", Title: "#c0a6ff",
		SelectedBackground: "#262c3f", SelectedForeground: "#f2f4f8", SelectedAccent: "#7aa7ff",
		HeaderBackground: "#7aa7ff", HeaderForeground: "#101219",
		Key: "#7aa7ff", Branch: "#8fb8ff", Clean: "#79d28f", Dirty: "#e6b65c",
		Ahead: "#b79cff", Behind: "#63c7d6", Success: "#79d28f",
		Error: "#ff7a85", Warning: "#d9c27a", Dim: "#737b90",
		Surface: "#151823", Band: "#1d2130", Foreground: "#d6dae4",
	}
}

// DefaultLightTheme returns the colors of the headquarters theme for light
// terminal backgrounds.
func DefaultLightTheme() Theme {
	return Theme{
		ActiveBorder: "#2f5fd0", InactiveBorder: "#1d2130", Title: "#6b3fc4",
		SelectedBackground: "#dde3f3", SelectedForeground: "#1d2130", SelectedAccent: "#2f5fd0",
		HeaderBackground: "#2f5fd0", HeaderForeground: "#ffffff",
		Key: "#2f5fd0", Branch: "#2f5fd0", Clean: "#1f6b35", Dirty: "#8a5d00",
		Ahead: "#6b3fc4", Behind: "#0d6470", Success: "#1f6b35",
		Error: "#c8243b", Warning: "#7a5f00", Dim: "#5b6275",
		Surface: "#f7f7f4", Band: "#e9eaf0", Foreground: "#1d2130",
	}
}

// AnsiTheme returns the colors of the ansi preset, which follow the
// terminal's palette; they were the defaults before 2.0.
func AnsiTheme() Theme {
	return Theme{
		ActiveBorder:       "green",
		InactiveBorder:     "gray",
		Title:              "green",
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
