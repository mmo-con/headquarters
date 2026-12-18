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
	"headquarters-light": defaultLightTheme(),
	"ansi":               ansiTheme(),
	"high-contrast": {
		Focus: "bright-cyan", Rule: "default", Family: "bright-cyan",
		SelectedBackground: "bright-black", SelectedForeground: "bright-white", SelectedAccent: "bright-yellow",
		HeaderBackground: "white", HeaderForeground: "black",
		Key: "bright-cyan", Branch: "bright-cyan", Clean: "default", Dirty: "bright-yellow",
		Ahead: "bright-green", Behind: "bright-magenta", Success: "bright-green",
		Error: "bright-red", Warning: "bright-yellow", Dim: "default",
		Surface: "default", Band: "default", Foreground: "default",
	},
	"low-color": {
		Focus: "green", Rule: "default", Family: "green",
		SelectedBackground: "blue", SelectedForeground: "white", SelectedAccent: "cyan",
		HeaderBackground: "cyan", HeaderForeground: "black",
		Key: "cyan", Branch: "cyan", Clean: "default", Dirty: "yellow",
		Ahead: "green", Behind: "magenta", Success: "green",
		Error: "red", Warning: "yellow", Dim: "default",
		Surface: "default", Band: "default", Foreground: "default",
	},
	"monochrome": {
		Focus: "default", Rule: "gray", Family: "default",
		SelectedBackground: "white", SelectedForeground: "black", SelectedAccent: "black",
		HeaderBackground: "gray", HeaderForeground: "bright-white",
		Key: "default", Branch: "default", Clean: "gray", Dirty: "default",
		Ahead: "default", Behind: "default", Success: "default",
		Error: "default", Warning: "default", Dim: "gray",
		Surface: "default", Band: "default", Foreground: "default",
	},
	"catppuccin-mocha": {
		Focus: "#89b4fa", Rule: "#6c7086", Family: "#cba6f7",
		SelectedBackground: "#45475a", SelectedForeground: "#cdd6f4", SelectedAccent: "#89b4fa",
		HeaderBackground: "#89b4fa", HeaderForeground: "#11111b",
		Key: "#89dceb", Branch: "#74c7ec", Clean: "#a6e3a1", Dirty: "#f9e2af",
		Ahead: "#cba6f7", Behind: "#94e2d5", Success: "#a6e3a1",
		Error: "#f38ba8", Warning: "#fab387", Dim: "#7f849c",
		Surface: "#1e1e2e", Band: "#313244", Foreground: "#cdd6f4",
	},
	"catppuccin-latte": {
		Focus: "#1d62eb", Rule: "#9ca0b0", Family: "#8538ea",
		SelectedBackground: "#ccd0da", SelectedForeground: "#4c4f69", SelectedAccent: "#1d62eb",
		HeaderBackground: "#1d62eb", HeaderForeground: "#eff1f5",
		Key: "#0373a0", Branch: "#187686", Clean: "#327d22", Dirty: "#986114",
		Ahead: "#8839ef", Behind: "#13787d", Success: "#327d22",
		Error: "#ce0f38", Warning: "#b74808", Dim: "#7a7c90",
		Surface: "#eff1f5", Band: "#e6e9ef", Foreground: "#4c4f69",
	},
	"dracula": {
		Focus: "#bd93f9", Rule: "#6272a4", Family: "#ff79c6",
		SelectedBackground: "#44475a", SelectedForeground: "#f8f8f2", SelectedAccent: "#bd93f9",
		HeaderBackground: "#bd93f9", HeaderForeground: "#282a36",
		Key: "#8be9fd", Branch: "#8be9fd", Clean: "#50fa7b", Dirty: "#f1fa8c",
		Ahead: "#ff79c6", Behind: "#8be9fd", Success: "#50fa7b",
		Error: "#ff6d6d", Warning: "#ffb86c", Dim: "#7280ad",
		Surface: "#282a36", Band: "#343746", Foreground: "#f8f8f2",
	},
	"one-dark": {
		Focus: "#61afef", Rule: "#5c6370", Family: "#c77bde",
		SelectedBackground: "#3e4451", SelectedForeground: "#dcdfe4", SelectedAccent: "#61afef",
		HeaderBackground: "#61afef", HeaderForeground: "#282c34",
		Key: "#56b6c2", Branch: "#61afef", Clean: "#98c379", Dirty: "#e5c07b",
		Ahead: "#c678dd", Behind: "#56b6c2", Success: "#98c379",
		Error: "#e1727b", Warning: "#d19a66", Dim: "#7f848e",
		Surface: "#282c34", Band: "#2c313a", Foreground: "#abb2bf",
	},
	"one-light": {
		Focus: "#3a6cda", Rule: "#a0a1a7", Family: "#a626a4",
		SelectedBackground: "#e5e5e6", SelectedForeground: "#383a42", SelectedAccent: "#3a6cda",
		HeaderBackground: "#3a6cda", HeaderForeground: "#fafafa",
		Key: "#0179ad", Branch: "#3a6cda", Clean: "#40813f", Dirty: "#9a6a01",
		Ahead: "#a626a4", Behind: "#0179ad", Success: "#40813f",
		Error: "#c44a3f", Warning: "#986801", Dim: "#696c77",
		Surface: "#fafafa", Band: "#f0f0f1", Foreground: "#383a42",
	},
	"monokai": {
		Focus: "#66d9ef", Rule: "#75715e", Family: "#a6e22e",
		SelectedBackground: "#49483e", SelectedForeground: "#f8f8f2", SelectedAccent: "#66d9ef",
		HeaderBackground: "#66d9ef", HeaderForeground: "#272822",
		Key: "#66d9ef", Branch: "#66d9ef", Clean: "#a6e22e", Dirty: "#e6db74",
		Ahead: "#b993ff", Behind: "#66d9ef", Success: "#a6e22e",
		Error: "#fb7daa", Warning: "#fd971f", Dim: "#8b8878",
		Surface: "#272822", Band: "#3e3d32", Foreground: "#f8f8f2",
	},
	"gruvbox-dark": {
		Focus: "#88a99c", Rule: "#665c54", Family: "#fe8019",
		SelectedBackground: "#504945", SelectedForeground: "#ebdbb2", SelectedAccent: "#88a99c",
		HeaderBackground: "#88a99c", HeaderForeground: "#282828",
		Key: "#8ec07c", Branch: "#88a99c", Clean: "#b8bb26", Dirty: "#fabd2f",
		Ahead: "#d68da1", Behind: "#8ec07c", Success: "#b8bb26",
		Error: "#fc7565", Warning: "#fe8019", Dim: "#928374",
		Surface: "#282828", Band: "#3c3836", Foreground: "#ebdbb2",
	},
	"gruvbox-light": {
		Focus: "#076678", Rule: "#a89984", Family: "#ac3903",
		SelectedBackground: "#d5c4a1", SelectedForeground: "#3c3836", SelectedAccent: "#076678",
		HeaderBackground: "#076678", HeaderForeground: "#fbf1c7",
		Key: "#3d7151", Branch: "#076678", Clean: "#6f6b0d", Dirty: "#af3a03",
		Ahead: "#8f3f71", Behind: "#3d7151", Success: "#6f6b0d",
		Error: "#9d0006", Warning: "#8d5c10", Dim: "#7c6f64",
		Surface: "#fbf1c7", Band: "#ebdbb2", Foreground: "#3c3836",
	},
	"gruvbox-material-dark": {
		Focus: "#7daea3", Rule: "#5a524c", Family: "#e78a4e",
		SelectedBackground: "#45403d", SelectedForeground: "#d4be98", SelectedAccent: "#7daea3",
		HeaderBackground: "#7daea3", HeaderForeground: "#282828",
		Key: "#89b482", Branch: "#7daea3", Clean: "#a9b665", Dirty: "#d8a657",
		Ahead: "#d3869b", Behind: "#89b482", Success: "#a9b665",
		Error: "#ea6c65", Warning: "#e78a4e", Dim: "#928374",
		Surface: "#282828", Band: "#32302f", Foreground: "#d4be98",
	},
	"gruvbox-material-light": {
		Focus: "#45707a", Rule: "#a89984", Family: "#a65008",
		SelectedBackground: "#e5d5ad", SelectedForeground: "#654735", SelectedAccent: "#45707a",
		HeaderBackground: "#45707a", HeaderForeground: "#fbf1c7",
		Key: "#4a765a", Branch: "#45707a", Clean: "#68732c", Dirty: "#9b6108",
		Ahead: "#935d7f", Behind: "#4a765a", Success: "#68732c",
		Error: "#b94747", Warning: "#ae5409", Dim: "#7c6f64",
		Surface: "#fbf1c7", Band: "#f4e8be", Foreground: "#654735",
	},
	// Carbonfox has no yellow or orange of its own: dirty and warning take
	// yellow 30 and orange 40 of the IBM Carbon palette it is built on.
	"carbonfox": {
		Focus: "#78a9ff", Rule: "#484848", Family: "#be95ff",
		SelectedBackground: "#353535", SelectedForeground: "#f2f4f8", SelectedAccent: "#78a9ff",
		HeaderBackground: "#78a9ff", HeaderForeground: "#161616",
		Key: "#33b1ff", Branch: "#3ddbd9", Clean: "#25be6a", Dirty: "#f1c21b",
		Ahead: "#be95ff", Behind: "#08bdba", Success: "#25be6a",
		Error: "#ee5396", Warning: "#ff832b", Dim: "#7b7c7e",
		Surface: "#161616", Band: "#252525", Foreground: "#f2f4f8",
	},
	"dayfox": {
		Focus: "#2848a9", Rule: "#aab0ad", Family: "#953aa5",
		SelectedBackground: "#e7d2be", SelectedForeground: "#3d2b5a", SelectedAccent: "#2848a9",
		HeaderBackground: "#2848a9", HeaderForeground: "#f6f2ee",
		Key: "#267278", Branch: "#2848a9", Clean: "#396847", Dirty: "#a35002",
		Ahead: "#6e33ce", Behind: "#267278", Success: "#396847",
		Error: "#a5222f", Warning: "#8f5b5d", Dim: "#837a72",
		Surface: "#f6f2ee", Band: "#e4dcd4", Foreground: "#3d2b5a",
	},
	// The hues of Posterpole are close to each other: behind takes its bright
	// cyan and the accent its bright magenta, so that the states stay apart.
	"posterpole": {
		Focus: "#ccb3c6", Rule: "#4b4444", Family: "#cc9166",
		SelectedBackground: "#4b4444", SelectedForeground: "#c6c0b9", SelectedAccent: "#ccb3c6",
		HeaderBackground: "#ccb3c6", HeaderForeground: "#24222a",
		Key: "#8ea4a2", Branch: "#8a99a8", Clean: "#92a38f", Dirty: "#d9ac8c",
		Ahead: "#b894af", Behind: "#aabbba", Success: "#92a38f",
		Error: "#b68585", Warning: "#cc9166", Dim: "#7c7673",
		Surface: "#24222a", Band: "#2c2c30", Foreground: "#aea79c",
	},
	"tokyonight-night": {
		Focus: "#7aa2f7", Rule: "#565f89", Family: "#bb9af7",
		SelectedBackground: "#292e42", SelectedForeground: "#c0caf5", SelectedAccent: "#7aa2f7",
		HeaderBackground: "#7aa2f7", HeaderForeground: "#1a1b26",
		Key: "#7dcfff", Branch: "#73daca", Clean: "#9ece6a", Dirty: "#e0af68",
		Ahead: "#bb9af7", Behind: "#7dcfff", Success: "#9ece6a",
		Error: "#f7768e", Warning: "#ff9e64", Dim: "#737aa2",
		Surface: "#1a1b26", Band: "#24283b", Foreground: "#c0caf5",
	},
	"tokyonight-moon": {
		Focus: "#82aaff", Rule: "#636da6", Family: "#c099ff",
		SelectedBackground: "#2f334d", SelectedForeground: "#c8d3f5", SelectedAccent: "#82aaff",
		HeaderBackground: "#82aaff", HeaderForeground: "#222436",
		Key: "#86e1fc", Branch: "#4fd6be", Clean: "#c3e88d", Dirty: "#ffc777",
		Ahead: "#c099ff", Behind: "#86e1fc", Success: "#c3e88d",
		Error: "#ff757f", Warning: "#ff966c", Dim: "#737aa2",
		Surface: "#222436", Band: "#292c42", Foreground: "#c8d3f5",
	},
	"tokyonight-day": {
		Focus: "#2462b6", Rule: "#848cb5", Family: "#7440b7",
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

// themeFamilies are the preset names that select a variant by the terminal
// background.
var themeFamilies = map[string]ThemeVariants{
	"catppuccin":       {Dark: "catppuccin-mocha", Light: "catppuccin-latte"},
	"headquarters":     {Dark: "headquarters-dark", Light: "headquarters-light"},
	"gruvbox":          {Dark: "gruvbox-dark", Light: "gruvbox-light"},
	"gruvbox-material": {Dark: "gruvbox-material-dark", Light: "gruvbox-material-light"},
	"nightfox":         {Dark: "carbonfox", Light: "dayfox"},
	"one":              {Dark: "one-dark", Light: "one-light"},
	"tokyonight":       {Dark: "tokyonight-night", Light: "tokyonight-day"},
}

// themePresetNames returns the preset and family names in alphabetical
// order.
func themePresetNames() []string {
	names := slices.AppendSeq(slices.Collect(maps.Keys(ThemePresets)), maps.Keys(themeFamilies))
	slices.Sort(names)
	return names
}
