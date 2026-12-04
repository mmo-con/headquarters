package config

import (
	"maps"
	"slices"
)

// ThemePresets are the built-in color schemes selectable with
// [ui.theme].preset. The ANSI-based presets follow the terminal's palette and
// suit light and dark backgrounds; the others use fixed colors and come in a
// dark and a light variant.
var ThemePresets = map[string]Theme{
	"headquarters-dark":  DefaultTheme(),
	"headquarters-light": DefaultLightTheme(),
	"ansi":               AnsiTheme(),
	"high-contrast": {
		ActiveBorder: "bright-cyan", InactiveBorder: "default", Title: "bright-cyan",
		SelectedBackground: "blue", SelectedForeground: "bright-white", SelectedAccent: "bright-yellow",
		HeaderBackground: "white", HeaderForeground: "black",
		Key: "bright-cyan", Branch: "bright-cyan", Clean: "default", Dirty: "bright-yellow",
		Ahead: "bright-green", Behind: "bright-magenta", Success: "bright-green",
		Error: "bright-red", Warning: "bright-yellow", Dim: "default",
		Surface: "default", Band: "default", Foreground: "default",
	},
	"low-color": {
		ActiveBorder: "green", InactiveBorder: "default", Title: "green",
		SelectedBackground: "blue", SelectedForeground: "white", SelectedAccent: "cyan",
		HeaderBackground: "cyan", HeaderForeground: "black",
		Key: "cyan", Branch: "cyan", Clean: "default", Dirty: "yellow",
		Ahead: "green", Behind: "magenta", Success: "green",
		Error: "red", Warning: "yellow", Dim: "default",
		Surface: "default", Band: "default", Foreground: "default",
	},
	"monochrome": {
		ActiveBorder: "default", InactiveBorder: "gray", Title: "default",
		SelectedBackground: "white", SelectedForeground: "black", SelectedAccent: "black",
		HeaderBackground: "gray", HeaderForeground: "bright-white",
		Key: "default", Branch: "default", Clean: "gray", Dirty: "default",
		Ahead: "default", Behind: "default", Success: "default",
		Error: "default", Warning: "default", Dim: "gray",
		Surface: "default", Band: "default", Foreground: "default",
	},
	"catppuccin-mocha": {
		ActiveBorder: "#89b4fa", InactiveBorder: "#6c7086", Title: "#cba6f7",
		SelectedBackground: "#45475a", SelectedForeground: "#cdd6f4", SelectedAccent: "#cba6f7",
		HeaderBackground: "#cba6f7", HeaderForeground: "#11111b",
		Key: "#89dceb", Branch: "#94e2d5", Clean: "#7f849c", Dirty: "#f9e2af",
		Ahead: "#a6e3a1", Behind: "#f5c2e7", Success: "#a6e3a1",
		Error: "#f38ba8", Warning: "#fab387", Dim: "#7f849c",
		Surface: "#1e1e2e", Band: "#313244", Foreground: "#cdd6f4",
	},
	"catppuccin-latte": {
		ActiveBorder: "#1e66f5", InactiveBorder: "#9ca0b0", Title: "#8839ef",
		SelectedBackground: "#ccd0da", SelectedForeground: "#4c4f69", SelectedAccent: "#8839ef",
		HeaderBackground: "#8839ef", HeaderForeground: "#eff1f5",
		Key: "#04a5e5", Branch: "#179299", Clean: "#8c8fa1", Dirty: "#df8e1d",
		Ahead: "#40a02b", Behind: "#ea76cb", Success: "#40a02b",
		Error: "#d20f39", Warning: "#fe640b", Dim: "#8c8fa1",
		Surface: "#eff1f5", Band: "#e6e9ef", Foreground: "#4c4f69",
	},
	"dracula": {
		ActiveBorder: "#bd93f9", InactiveBorder: "#6272a4", Title: "#ff79c6",
		SelectedBackground: "#44475a", SelectedForeground: "default", SelectedAccent: "#bd93f9",
		HeaderBackground: "#bd93f9", HeaderForeground: "#282a36",
		Key: "#8be9fd", Branch: "#8be9fd", Clean: "#6272a4", Dirty: "#f1fa8c",
		Ahead: "#50fa7b", Behind: "#ff79c6", Success: "#50fa7b",
		Error: "#ff5555", Warning: "#ffb86c", Dim: "#6272a4",
		Surface: "#282a36", Band: "#343746", Foreground: "#f8f8f2",
	},
	"one-dark": {
		ActiveBorder: "#61afef", InactiveBorder: "#5c6370", Title: "#c678dd",
		SelectedBackground: "#3e4451", SelectedForeground: "#dcdfe4", SelectedAccent: "#c678dd",
		HeaderBackground: "#61afef", HeaderForeground: "#282c34",
		Key: "#56b6c2", Branch: "#61afef", Clean: "#7f848e", Dirty: "#e5c07b",
		Ahead: "#98c379", Behind: "#c678dd", Success: "#98c379",
		Error: "#e06c75", Warning: "#d19a66", Dim: "#7f848e",
		Surface: "#282c34", Band: "#2c313a", Foreground: "#abb2bf",
	},
	"one-light": {
		ActiveBorder: "#4078f2", InactiveBorder: "#a0a1a7", Title: "#a626a4",
		SelectedBackground: "#e5e5e6", SelectedForeground: "#383a42", SelectedAccent: "#a626a4",
		HeaderBackground: "#4078f2", HeaderForeground: "#fafafa",
		Key: "#0184bc", Branch: "#4078f2", Clean: "#696c77", Dirty: "#c18401",
		Ahead: "#50a14f", Behind: "#a626a4", Success: "#50a14f",
		Error: "#e45649", Warning: "#986801", Dim: "#696c77",
		Surface: "#fafafa", Band: "#f0f0f1", Foreground: "#383a42",
	},
	"monokai": {
		ActiveBorder: "#a6e22e", InactiveBorder: "#75715e", Title: "#a6e22e",
		SelectedBackground: "#49483e", SelectedForeground: "default", SelectedAccent: "#ae81ff",
		HeaderBackground: "#66d9ef", HeaderForeground: "#272822",
		Key: "#66d9ef", Branch: "#66d9ef", Clean: "#75715e", Dirty: "#e6db74",
		Ahead: "#a6e22e", Behind: "#ae81ff", Success: "#a6e22e",
		Error: "#f92672", Warning: "#fd971f", Dim: "#75715e",
		Surface: "#272822", Band: "#3e3d32", Foreground: "#f8f8f2",
	},
	"gruvbox-dark": {
		ActiveBorder: "#83a598", InactiveBorder: "#665c54", Title: "#fe8019",
		SelectedBackground: "#504945", SelectedForeground: "#ebdbb2", SelectedAccent: "#fabd2f",
		HeaderBackground: "#458588", HeaderForeground: "#fbf1c7",
		Key: "#8ec07c", Branch: "#83a598", Clean: "#928374", Dirty: "#fabd2f",
		Ahead: "#b8bb26", Behind: "#d3869b", Success: "#b8bb26",
		Error: "#fb4934", Warning: "#fe8019", Dim: "#928374",
		Surface: "#282828", Band: "#3c3836", Foreground: "#ebdbb2",
	},
	"gruvbox-light": {
		ActiveBorder: "#076678", InactiveBorder: "#a89984", Title: "#af3a03",
		SelectedBackground: "#d5c4a1", SelectedForeground: "#3c3836", SelectedAccent: "#b57614",
		HeaderBackground: "#076678", HeaderForeground: "#fbf1c7",
		Key: "#427b58", Branch: "#076678", Clean: "#7c6f64", Dirty: "#b57614",
		Ahead: "#79740e", Behind: "#8f3f71", Success: "#79740e",
		Error: "#9d0006", Warning: "#af3a03", Dim: "#7c6f64",
		Surface: "#fbf1c7", Band: "#ebdbb2", Foreground: "#3c3836",
	},
	"tokyonight-night": {
		ActiveBorder: "#7aa2f7", InactiveBorder: "#565f89", Title: "#bb9af7",
		SelectedBackground: "#292e42", SelectedForeground: "#c0caf5", SelectedAccent: "#bb9af7",
		HeaderBackground: "#7aa2f7", HeaderForeground: "#1a1b26",
		Key: "#7dcfff", Branch: "#73daca", Clean: "#737aa2", Dirty: "#e0af68",
		Ahead: "#9ece6a", Behind: "#bb9af7", Success: "#9ece6a",
		Error: "#f7768e", Warning: "#ff9e64", Dim: "#737aa2",
		Surface: "#1a1b26", Band: "#24283b", Foreground: "#c0caf5",
	},
	"tokyonight-moon": {
		ActiveBorder: "#82aaff", InactiveBorder: "#636da6", Title: "#c099ff",
		SelectedBackground: "#2f334d", SelectedForeground: "#c8d3f5", SelectedAccent: "#c099ff",
		HeaderBackground: "#82aaff", HeaderForeground: "#222436",
		Key: "#86e1fc", Branch: "#4fd6be", Clean: "#737aa2", Dirty: "#ffc777",
		Ahead: "#c3e88d", Behind: "#c099ff", Success: "#c3e88d",
		Error: "#ff757f", Warning: "#ff966c", Dim: "#737aa2",
		Surface: "#222436", Band: "#292c42", Foreground: "#c8d3f5",
	},
	"tokyonight-day": {
		ActiveBorder: "#2e7de9", InactiveBorder: "#848cb5", Title: "#9854f1",
		SelectedBackground: "#c4c8da", SelectedForeground: "#3760bf", SelectedAccent: "#9854f1",
		HeaderBackground: "#2e7de9", HeaderForeground: "#e1e2e7",
		Key: "#007197", Branch: "#387068", Clean: "#68709a", Dirty: "#8c6c3e",
		Ahead: "#587539", Behind: "#9854f1", Success: "#587539",
		Error: "#f52a65", Warning: "#b15c00", Dim: "#68709a",
		Surface: "#e1e2e7", Band: "#d6d8e1", Foreground: "#3760bf",
	},
}

// ThemeVariants names the presets of a theme family for dark and light
// terminal backgrounds.
type ThemeVariants struct{ Dark, Light string }

// ThemeFamilies are the preset names that select a variant by the terminal
// background.
var ThemeFamilies = map[string]ThemeVariants{
	"catppuccin":   {Dark: "catppuccin-mocha", Light: "catppuccin-latte"},
	"default":      {Dark: "headquarters-dark", Light: "headquarters-light"},
	"headquarters": {Dark: "headquarters-dark", Light: "headquarters-light"},
	"gruvbox":      {Dark: "gruvbox-dark", Light: "gruvbox-light"},
	"one":          {Dark: "one-dark", Light: "one-light"},
	"tokyonight":   {Dark: "tokyonight-night", Light: "tokyonight-day"},
}

// ThemePresetNames returns the preset and family names in alphabetical
// order.
func ThemePresetNames() []string {
	names := slices.AppendSeq(slices.Collect(maps.Keys(ThemePresets)), maps.Keys(ThemeFamilies))
	slices.Sort(names)
	return names
}
