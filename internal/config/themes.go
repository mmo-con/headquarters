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
		SelectedBackground: "bright-black", SelectedForeground: "bright-white", SelectedAccent: "bright-yellow",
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
		SelectedBackground: "#45475a", SelectedForeground: "#cdd6f4", SelectedAccent: "#89b4fa",
		HeaderBackground: "#89b4fa", HeaderForeground: "#11111b",
		Key: "#89dceb", Branch: "#74c7ec", Clean: "#a6e3a1", Dirty: "#f9e2af",
		Ahead: "#cba6f7", Behind: "#94e2d5", Success: "#a6e3a1",
		Error: "#f38ba8", Warning: "#fab387", Dim: "#7f849c",
		Surface: "#1e1e2e", Band: "#313244", Foreground: "#cdd6f4",
	},
	"catppuccin-latte": {
		ActiveBorder: "#1d62eb", InactiveBorder: "#9ca0b0", Title: "#8538ea",
		SelectedBackground: "#ccd0da", SelectedForeground: "#4c4f69", SelectedAccent: "#1d62eb",
		HeaderBackground: "#1d62eb", HeaderForeground: "#eff1f5",
		Key: "#0373a0", Branch: "#187686", Clean: "#327d22", Dirty: "#986114",
		Ahead: "#8839ef", Behind: "#13787d", Success: "#327d22",
		Error: "#ce0f38", Warning: "#b74808", Dim: "#7a7c90",
		Surface: "#eff1f5", Band: "#e6e9ef", Foreground: "#4c4f69",
	},
	"dracula": {
		ActiveBorder: "#bd93f9", InactiveBorder: "#6272a4", Title: "#ff79c6",
		SelectedBackground: "#44475a", SelectedForeground: "#f8f8f2", SelectedAccent: "#bd93f9",
		HeaderBackground: "#bd93f9", HeaderForeground: "#282a36",
		Key: "#8be9fd", Branch: "#8be9fd", Clean: "#50fa7b", Dirty: "#f1fa8c",
		Ahead: "#ff79c6", Behind: "#8be9fd", Success: "#50fa7b",
		Error: "#ff6d6d", Warning: "#ffb86c", Dim: "#7280ad",
		Surface: "#282a36", Band: "#343746", Foreground: "#f8f8f2",
	},
	"one-dark": {
		ActiveBorder: "#61afef", InactiveBorder: "#5c6370", Title: "#c77bde",
		SelectedBackground: "#3e4451", SelectedForeground: "#dcdfe4", SelectedAccent: "#61afef",
		HeaderBackground: "#61afef", HeaderForeground: "#282c34",
		Key: "#56b6c2", Branch: "#61afef", Clean: "#98c379", Dirty: "#e5c07b",
		Ahead: "#c678dd", Behind: "#56b6c2", Success: "#98c379",
		Error: "#e1727b", Warning: "#d19a66", Dim: "#7f848e",
		Surface: "#282c34", Band: "#2c313a", Foreground: "#abb2bf",
	},
	"one-light": {
		ActiveBorder: "#3a6cda", InactiveBorder: "#a0a1a7", Title: "#a626a4",
		SelectedBackground: "#e5e5e6", SelectedForeground: "#383a42", SelectedAccent: "#3a6cda",
		HeaderBackground: "#3a6cda", HeaderForeground: "#fafafa",
		Key: "#0179ad", Branch: "#3a6cda", Clean: "#40813f", Dirty: "#9a6a01",
		Ahead: "#a626a4", Behind: "#0179ad", Success: "#40813f",
		Error: "#c44a3f", Warning: "#986801", Dim: "#696c77",
		Surface: "#fafafa", Band: "#f0f0f1", Foreground: "#383a42",
	},
	"monokai": {
		ActiveBorder: "#66d9ef", InactiveBorder: "#75715e", Title: "#a6e22e",
		SelectedBackground: "#49483e", SelectedForeground: "#f8f8f2", SelectedAccent: "#66d9ef",
		HeaderBackground: "#66d9ef", HeaderForeground: "#272822",
		Key: "#66d9ef", Branch: "#66d9ef", Clean: "#a6e22e", Dirty: "#e6db74",
		Ahead: "#b993ff", Behind: "#66d9ef", Success: "#a6e22e",
		Error: "#fb7daa", Warning: "#fd971f", Dim: "#8b8878",
		Surface: "#272822", Band: "#3e3d32", Foreground: "#f8f8f2",
	},
	"gruvbox-dark": {
		ActiveBorder: "#88a99c", InactiveBorder: "#665c54", Title: "#fe8019",
		SelectedBackground: "#504945", SelectedForeground: "#ebdbb2", SelectedAccent: "#88a99c",
		HeaderBackground: "#83a598", HeaderForeground: "#282828",
		Key: "#8ec07c", Branch: "#88a99c", Clean: "#b8bb26", Dirty: "#fabd2f",
		Ahead: "#d68da1", Behind: "#8ec07c", Success: "#b8bb26",
		Error: "#fc7565", Warning: "#fe8019", Dim: "#928374",
		Surface: "#282828", Band: "#3c3836", Foreground: "#ebdbb2",
	},
	"gruvbox-light": {
		ActiveBorder: "#076678", InactiveBorder: "#a89984", Title: "#ac3903",
		SelectedBackground: "#d5c4a1", SelectedForeground: "#3c3836", SelectedAccent: "#076678",
		HeaderBackground: "#076678", HeaderForeground: "#fbf1c7",
		Key: "#3d7151", Branch: "#076678", Clean: "#6f6b0d", Dirty: "#af3a03",
		Ahead: "#8f3f71", Behind: "#3d7151", Success: "#6f6b0d",
		Error: "#9d0006", Warning: "#8d5c10", Dim: "#7c6f64",
		Surface: "#fbf1c7", Band: "#ebdbb2", Foreground: "#3c3836",
	},
	"tokyonight-night": {
		ActiveBorder: "#7aa2f7", InactiveBorder: "#565f89", Title: "#bb9af7",
		SelectedBackground: "#292e42", SelectedForeground: "#c0caf5", SelectedAccent: "#7aa2f7",
		HeaderBackground: "#7aa2f7", HeaderForeground: "#1a1b26",
		Key: "#7dcfff", Branch: "#73daca", Clean: "#9ece6a", Dirty: "#e0af68",
		Ahead: "#bb9af7", Behind: "#7dcfff", Success: "#9ece6a",
		Error: "#f7768e", Warning: "#ff9e64", Dim: "#737aa2",
		Surface: "#1a1b26", Band: "#24283b", Foreground: "#c0caf5",
	},
	"tokyonight-moon": {
		ActiveBorder: "#82aaff", InactiveBorder: "#636da6", Title: "#c099ff",
		SelectedBackground: "#2f334d", SelectedForeground: "#c8d3f5", SelectedAccent: "#82aaff",
		HeaderBackground: "#82aaff", HeaderForeground: "#222436",
		Key: "#86e1fc", Branch: "#4fd6be", Clean: "#c3e88d", Dirty: "#ffc777",
		Ahead: "#c099ff", Behind: "#86e1fc", Success: "#c3e88d",
		Error: "#ff757f", Warning: "#ff966c", Dim: "#737aa2",
		Surface: "#222436", Band: "#292c42", Foreground: "#c8d3f5",
	},
	"tokyonight-day": {
		ActiveBorder: "#2462b6", InactiveBorder: "#848cb5", Title: "#7440b7",
		SelectedBackground: "#c4c8da", SelectedForeground: "#2e51a0", SelectedAccent: "#2462b6",
		HeaderBackground: "#2462b6", HeaderForeground: "#e1e2e7",
		Key: "#006c91", Branch: "#376e66", Clean: "#516c34", Dirty: "#7b5f37",
		Ahead: "#7d45c6", Behind: "#006c91", Success: "#516c34",
		Error: "#b51f4b", Warning: "#984f00", Dim: "#68709a",
		Surface: "#e1e2e7", Band: "#d6d8e1", Foreground: "#345ab4",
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
