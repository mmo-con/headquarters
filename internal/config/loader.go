package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/pelletier/go-toml/v2"
)

// EnvConfig names the environment variable that selects the configuration file.
const EnvConfig = "HEADQUARTERS_CONFIG"

// Locate returns the configuration path: the explicit flag value, then
// HEADQUARTERS_CONFIG, then the XDG configuration directory.
func Locate(flagValue string, getenv func(string) string) (string, error) {
	if flagValue != "" {
		return expandPath(flagValue, "", getenv)
	}
	if v := getenv(EnvConfig); v != "" {
		return expandPath(v, "", getenv)
	}
	base := getenv("XDG_CONFIG_HOME")
	if base == "" {
		home := getenv("HOME")
		if home == "" {
			return "", errors.New("cannot determine the configuration directory: HOME is not set")
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "headquarters", "config.toml"), nil
}

// Load reads the configuration at path. A missing file yields the default
// configuration with File left empty and no error.
func Load(path string, getenv func(string) string) (*Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading configuration: %w", err)
	}
	cfg, err := Parse(data, filepath.Dir(path), getenv)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	cfg.File = path
	return cfg, nil
}

// Parse decodes and validates configuration data. Relative paths are resolved
// against baseDir.
func Parse(data []byte, baseDir string, getenv func(string) string) (*Config, error) {
	var f file
	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		var strict *toml.StrictMissingError
		if errors.As(err, &strict) {
			return nil, fmt.Errorf("unknown configuration field:\n%s", strict.String())
		}
		var de *toml.DecodeError
		if errors.As(err, &de) {
			row, col := de.Position()
			return nil, fmt.Errorf("line %d, column %d: %s", row, col, decodeMessage(de))
		}
		return nil, err
	}
	return build(&f, baseDir, getenv)
}

// builder turns the decoded file into a Config. Each section has its own
// method; all of them record errors instead of stopping at the first one, so
// that the user sees every problem at once.
type builder struct {
	cfg     *Config
	baseDir string
	getenv  func(string) string
	errs    []error
}

func (b *builder) errorf(format string, args ...any) {
	b.errs = append(b.errs, fmt.Errorf(format, args...))
}

func (b *builder) warnf(format string, args ...any) {
	b.cfg.Warnings = append(b.cfg.Warnings, fmt.Sprintf(format, args...))
}

func build(f *file, baseDir string, getenv func(string) string) (*Config, error) {
	b := &builder{cfg: Default(), baseDir: baseDir, getenv: getenv}
	b.git(f.Git)
	b.branches(f.Branches)
	b.gitClient(f.GitClient)
	b.commitViewer(f.CommitViewer)
	b.diffRenderer(f.DiffRenderer)
	for i, r := range f.Repositories {
		b.repository(i, r)
	}
	for i, d := range f.Discovery {
		b.discovery(i, d)
	}
	b.ui(f.UI)
	for i, l := range f.Launchers {
		b.launcher(i, l)
	}
	b.launcherKeys(f.Launchers)
	if len(b.errs) > 0 {
		return nil, errors.Join(b.errs...)
	}
	return b.cfg, nil
}

func (b *builder) git(g fileGit) {
	cfg := &b.cfg.Git
	if g.Executable != "" {
		p, err := expandCommand(g.Executable, b.baseDir, b.getenv)
		if err != nil {
			b.errorf("[git].executable: %v", err)
		}
		cfg.Executable = p
	}
	if g.InspectionParallelism != nil {
		if *g.InspectionParallelism < 1 {
			b.errorf("[git].inspection_parallelism must be at least 1")
		}
		cfg.InspectionParallelism = *g.InspectionParallelism
	}
	if g.FetchParallelism != nil {
		if *g.FetchParallelism < 1 {
			b.errorf("[git].fetch_parallelism must be at least 1")
		}
		cfg.FetchParallelism = *g.FetchParallelism
	}
	for _, d := range []struct {
		key   string
		value *string
		field *time.Duration
	}{
		{"inspection_timeout", g.InspectionTimeout, &cfg.InspectionTimeout},
		{"fetch_timeout", g.FetchTimeout, &cfg.FetchTimeout},
	} {
		if d.value == nil {
			continue
		}
		v, err := parseDuration(*d.value)
		if err != nil {
			b.errorf("[git].%s %v", d.key, err)
			continue
		}
		*d.field = v
	}
	if g.FetchPrune != nil {
		cfg.FetchPrune = *g.FetchPrune
	}
	if g.Untracked != nil && b.oneOf("[git].untracked", *g.Untracked, untrackedModes) {
		cfg.Untracked = *g.Untracked
	}
}

func (b *builder) branches(fb fileBranches) {
	cfg := &b.cfg.Branches
	if fb.Enabled != nil {
		cfg.Enabled = *fb.Enabled
	}
	if fb.Pinned != nil {
		cfg.Pinned = *fb.Pinned
		if err := validateBranchNames(*fb.Pinned); err != nil {
			b.errorf("[branches].pinned: %v", err)
		}
	}
	for _, p := range fb.Ignore {
		if err := validatePattern(p); err != nil {
			b.errorf("[branches].ignore: %v", err)
		}
	}
	cfg.Ignore = fb.Ignore
	if fb.MaxAge != nil {
		if age, err := parseAge(*fb.MaxAge); err != nil {
			b.errorf("[branches].max_age %v", err)
		} else {
			cfg.MaxAge = age
		}
	}
}

// gitClient reads [git_client]; without it, the default client applies.
func (b *builder) gitClient(c *fileGitClient) {
	if c == nil {
		return
	}
	cfg := &b.cfg.GitClient
	if c.Command != nil {
		if cmd, ok := b.command("[git_client].command", *c.Command); ok {
			b.placeholders("[git_client].command", cmd[1:], nil)
			cfg.Command = cmd
		}
	}
	for _, ctx := range []struct {
		name string
		args *[]string
	}{
		{ContextFile, c.FileArgs},
		{ContextBranch, c.BranchArgs},
	} {
		if ctx.args == nil {
			continue
		}
		b.placeholders("[git_client]."+ctx.name+"_args", *ctx.args, nil)
		if cfg.ContextArgs == nil {
			cfg.ContextArgs = map[string][]string{}
		}
		cfg.ContextArgs[ctx.name] = append([]string{}, *ctx.args...)
	}
}

// commitViewer reads [commit_viewer]; without it, CommitViewer stays nil and
// headquarters runs git show.
func (b *builder) commitViewer(v *fileCommitViewer) {
	if v == nil {
		return
	}
	cmd, ok := b.command("[commit_viewer].command", v.Command)
	if !ok {
		return
	}
	b.placeholders("[commit_viewer].command", cmd[1:], []string{"{commit}"})
	if !slices.ContainsFunc(cmd[1:], func(a string) bool { return strings.Contains(a, "{commit}") }) {
		b.errorf("[commit_viewer].command must contain {commit}, the commit to show")
	}
	b.cfg.CommitViewer = cmd
}

// diffRenderer reads [diff_renderer]; without it, DiffRenderer stays empty and
// headquarters draws diffs itself.
func (b *builder) diffRenderer(v *fileDiffRenderer) {
	if v == nil {
		return
	}
	cmd, ok := b.command("[diff_renderer].command", v.Command)
	if !ok {
		return
	}
	// Braces other than {width} and {background} are not checked: renderers
	// have formats of their own, such as {nm} of delta.
	b.cfg.DiffRenderer = DiffRenderer{Command: cmd, FileArgs: slices.Clone(v.FileArgs),
		FullscreenArgs: slices.Clone(v.FullscreenArgs)}
}

func (b *builder) repository(i int, r fileRepository) {
	if r.Path == "" {
		b.errorf("repositories[%d]: path is required", i)
		return
	}
	p, err := expandPath(r.Path, b.baseDir, b.getenv)
	if err != nil {
		b.errorf("repositories[%d].path: %v", i, err)
		return
	}
	untracked := ""
	if r.Untracked != nil && b.oneOf(fmt.Sprintf("repositories[%d].untracked", i), *r.Untracked, untrackedModes) {
		untracked = *r.Untracked
	}
	var pinned []string
	if r.PinnedBranches != nil {
		pinned = append([]string{}, *r.PinnedBranches...)
		if err := validateBranchNames(pinned); err != nil {
			b.errorf("repositories[%d].pinned_branches: %v", i, err)
		}
	}
	ws, err := expandWorkspace(r.Workspace, b.getenv)
	if err != nil {
		b.errorf("repositories[%d].workspace: %v", i, err)
	}
	enabled := true
	if r.Enabled != nil {
		enabled = *r.Enabled
	}
	b.cfg.Repositories = append(b.cfg.Repositories, Repository{
		Path: p, Name: strings.TrimSpace(r.Name), Family: r.Family, Workspace: ws, Enabled: enabled,
		PrimaryRemote: r.PrimaryRemote, ExpectedURL: r.ExpectedURL, Untracked: untracked, PinnedBranches: pinned,
	})
}

func (b *builder) discovery(i int, d fileDiscovery) {
	if d.Root == "" {
		b.errorf("discovery[%d]: root is required", i)
		return
	}
	root, err := expandPath(d.Root, b.baseDir, b.getenv)
	if err != nil {
		b.errorf("discovery[%d].root: %v", i, err)
		return
	}
	depth := DefaultMaxDepth
	if d.MaxDepth != nil {
		depth = *d.MaxDepth
		if depth < 1 {
			b.errorf("discovery[%d].max_depth must be at least 1", i)
		}
	}
	include := []string{"**"}
	if d.Include != nil {
		include = *d.Include
		if len(include) == 0 {
			b.errorf("discovery[%d].include must not be empty; leave it out to include everything", i)
		}
	}
	for _, p := range append(append([]string{}, include...), d.Exclude...) {
		if err := validatePattern(p); err != nil {
			b.errorf("discovery[%d]: %v", i, err)
		}
	}
	ws, err := expandWorkspace(d.Workspace, b.getenv)
	if err != nil {
		b.errorf("discovery[%d].workspace: %v", i, err)
	}
	b.cfg.Discovery = append(b.cfg.Discovery, Discovery{
		Root: root, MaxDepth: depth, Family: d.Family, Workspace: ws, Include: include,
		Exclude: d.Exclude, FollowSymlinks: d.FollowSymlinks,
	})
}

func (b *builder) ui(u fileUI) {
	cfg := &b.cfg.UI
	for _, o := range []struct {
		key     string
		value   *string
		allowed []string
		field   *string
	}{
		{"icons", u.Icons, []string{"unicode", "nerd", "ascii"}, &cfg.Icons},
		{"view", u.View, []string{"list", "tree"}, &cfg.View},
		{"sort", u.Sort, SortOrders, &cfg.Sort},
	} {
		if o.value != nil && b.oneOf("[ui]."+o.key, *o.value, o.allowed) {
			*o.field = *o.value
		}
	}
	for _, f := range u.ExpandedFamilies {
		if f == "" {
			b.errorf("[ui].expanded_families must not contain an empty family name")
		}
	}
	cfg.ExpandedFamilies = u.ExpandedFamilies
	if u.DetailPanel != nil {
		cfg.DetailPanel = *u.DetailPanel
	}
	for _, l := range []struct {
		key   string
		value *int
		field *int
	}{
		{"recent_commits", u.RecentCommits, &cfg.RecentCommits},
		{"incoming_commits", u.IncomingCommits, &cfg.IncomingCommits},
		{"outgoing_commits", u.OutgoingCommits, &cfg.OutgoingCommits},
	} {
		if l.value == nil {
			continue
		}
		if *l.value < 0 || *l.value > MaxListedCommits {
			b.errorf("[ui].%s must be between 0 and %d, not %d", l.key, MaxListedCommits, *l.value)
			continue
		}
		*l.field = *l.value
	}
	b.theme(u.Theme)
}

func (b *builder) theme(t fileTheme) {
	ui := &b.cfg.UI
	if t.Preset != nil && b.oneOf("[ui.theme].preset", *t.Preset, ThemePresetNames()) {
		if p, ok := ThemePresets[*t.Preset]; ok {
			ui.Theme, ui.LightTheme = p, nil
		} else {
			f := ThemeFamilies[*t.Preset]
			light := ThemePresets[f.Light]
			ui.Theme, ui.LightTheme = ThemePresets[f.Dark], &light
		}
	}
	themes := []*Theme{&ui.Theme}
	if ui.LightTheme != nil {
		themes = append(themes, ui.LightTheme)
	}
	for _, c := range []struct {
		key   string
		val   *string
		field func(*Theme) *string
	}{
		{"focus", t.Focus, func(t *Theme) *string { return &t.Focus }},
		{"rule", t.Rule, func(t *Theme) *string { return &t.Rule }},
		{"family", t.Family, func(t *Theme) *string { return &t.Family }},
		{"selected_background", t.SelectedBackground, func(t *Theme) *string { return &t.SelectedBackground }},
		{"selected_foreground", t.SelectedForeground, func(t *Theme) *string { return &t.SelectedForeground }},
		{"selected_accent", t.SelectedAccent, func(t *Theme) *string { return &t.SelectedAccent }},
		{"header_background", t.HeaderBackground, func(t *Theme) *string { return &t.HeaderBackground }},
		{"header_foreground", t.HeaderForeground, func(t *Theme) *string { return &t.HeaderForeground }},
		{"key", t.Key, func(t *Theme) *string { return &t.Key }},
		{"branch", t.Branch, func(t *Theme) *string { return &t.Branch }},
		{"clean", t.Clean, func(t *Theme) *string { return &t.Clean }},
		{"dirty", t.Dirty, func(t *Theme) *string { return &t.Dirty }},
		{"ahead", t.Ahead, func(t *Theme) *string { return &t.Ahead }},
		{"behind", t.Behind, func(t *Theme) *string { return &t.Behind }},
		{"success", t.Success, func(t *Theme) *string { return &t.Success }},
		{"error", t.Error, func(t *Theme) *string { return &t.Error }},
		{"warning", t.Warning, func(t *Theme) *string { return &t.Warning }},
		{"dim", t.Dim, func(t *Theme) *string { return &t.Dim }},
		{"surface", t.Surface, func(t *Theme) *string { return &t.Surface }},
		{"band", t.Band, func(t *Theme) *string { return &t.Band }},
		{"foreground", t.Foreground, func(t *Theme) *string { return &t.Foreground }},
	} {
		if c.val == nil {
			continue
		}
		if err := validateColor(*c.val); err != nil {
			b.errorf("[ui.theme].%s: %v", c.key, err)
			continue
		}
		for _, th := range themes {
			*c.field(th) = *c.val
		}
	}
}

func (b *builder) launcher(i int, l fileLauncher) {
	if l.Name == "" {
		b.errorf("launchers[%d]: name is required", i)
	}
	where := fmt.Sprintf("launchers[%d].command", i)
	cmd, ok := b.command(where, l.Command)
	if !ok {
		return
	}
	b.placeholders(where, cmd[1:], launcherPlaceholders)
	if slices.Contains(cmd[1:], "{file}") && (slices.Contains(cmd[1:], "{commit}") || slices.Contains(cmd[1:], "{commit_url}")) {
		b.errorf("launchers[%d] %q: {file} and a commit placeholder are never offered together", i, l.Name)
	}
	if l.Wait && l.Detach {
		b.errorf("launchers[%d] %q: wait needs the terminal and cannot be combined with detach", i, l.Name)
	}
	var hosts []string
	if l.Hosts != nil && len(*l.Hosts) == 0 {
		b.errorf("launchers[%d] %q: hosts must not be empty; leave it out to offer the launcher for every repository", i, l.Name)
	}
	for _, h := range l.hosts() {
		if strings.TrimSpace(h) == "" {
			b.errorf("launchers[%d] %q: hosts must not contain an empty name", i, l.Name)
			continue
		}
		// The host of the web address of a remote is compared, without a
		// scheme, user, port, or path, so such a name would never match.
		if strings.ContainsAny(h, "/:@") || strings.ContainsFunc(h, unicode.IsSpace) {
			b.errorf("launchers[%d] %q: hosts must be host names such as \"github.com\", not %q", i, l.Name, h)
			continue
		}
		hosts = append(hosts, strings.ToLower(h))
	}
	key := ""
	if l.Key != nil {
		key = *l.Key
	}
	b.cfg.Launchers = append(b.cfg.Launchers, Launcher{Name: l.Name, Command: cmd, Key: key, Detach: l.Detach, Wait: l.Wait,
		Hosts: hosts})
}

// command checks the argument array of the key named by where and expands its
// executable. It reports false if there is no executable to use.
func (b *builder) command(where string, argv []string) ([]string, bool) {
	if len(argv) == 0 || argv[0] == "" {
		b.errorf("%s must be a non-empty argument array", where)
		return nil, false
	}
	exe, err := expandCommand(argv[0], b.baseDir, b.getenv)
	if err != nil {
		b.errorf("%s: %v", where, err)
	}
	return append([]string{exe}, argv[1:]...), true
}

// placeholderForm is the form of a placeholder and of a misspelled one.
// Braces of programs, such as {} and {1} of fzf or {{.name}} of a Go
// template, do not have it; those that do, such as {name} of jq, can be
// written with spaces.
var placeholderForm = regexp.MustCompile(`^\{[A-Za-z][A-Za-z0-9_-]*\}$`)

// placeholders checks the arguments of a command, named by where: a known
// placeholder must be a complete argument, since it is replaced only then,
// and an argument that looks like a placeholder must be a known one, or the
// program would get a misspelled one as text.
func (b *builder) placeholders(where string, args, known []string) {
	for _, a := range args {
		for _, ph := range known {
			if strings.Contains(a, ph) && a != ph {
				b.errorf("%s: %s must be a complete argument, not part of %q", where, ph, a)
			}
		}
		switch {
		case !placeholderForm.MatchString(a) || slices.Contains(known, a):
		case len(known) == 0:
			b.errorf("%s has no placeholders; %q would reach the program as text", where, a)
		default:
			b.errorf("%s: unknown placeholder %q; known are %s", where, a, strings.Join(known, ", "))
		}
	}
}

// launcherPlaceholders are replaced in the arguments of a launcher only when
// they form a complete argument.
var launcherPlaceholders = []string{"{path}", "{workspace}", "{web_url}", "{commit}", "{commit_url}", "{branch}", "{remote}",
	"{upstream}", "{file}"}

// keyConflict returns the first of the launchers at indexes that one menu
// can offer together with l, and the host they share if both have hosts.
func keyConflict(ls []fileLauncher, indexes []int, l fileLauncher) (int, string, bool) {
	for _, j := range indexes {
		if len(ls[j].hosts()) == 0 || len(l.hosts()) == 0 {
			return j, "", true
		}
		// Hosts are compared as the menu matches them, in lower case.
		for _, h := range l.hosts() {
			h = strings.ToLower(h)
			if slices.ContainsFunc(ls[j].hosts(), func(o string) bool { return strings.ToLower(o) == h }) {
				return j, h, true
			}
		}
	}
	return 0, "", false
}

// menuKeys are the keys that the launcher menu itself uses (ADR 0085).
// Reserving another one rejects configurations that use it.
const menuKeys = "jkoq"

// launcherKeys checks that each key can start its launcher in the menu: one
// letter or digit, not a key of the menu, and unique among the launchers
// that one menu can offer, because the menu of a commit lists the launchers
// of repositories and commits together. Launchers for different hosts can
// share a key, since a repository is on one host.
func (b *builder) launcherKeys(ls []fileLauncher) {
	users := map[string][]int{}
	for i, l := range ls {
		if l.Key == nil {
			continue
		}
		k := *l.Key
		switch {
		case len(k) != 1 || !(k[0] >= 'a' && k[0] <= 'z' || k[0] >= '0' && k[0] <= '9'):
			b.errorf("launchers[%d] %q: key %q must be a letter a-z or a digit 0-9", i, l.Name, k)
		case strings.Contains(menuKeys, k):
			b.errorf("launchers[%d] %q: key %q is reserved for the menu", i, l.Name, k)
		default:
			if j, host, ok := keyConflict(ls, users[k], l); ok {
				if host != "" {
					b.errorf("launchers[%d] %q: key %q is already used by launchers[%d] %q for host %q", i, l.Name, k, j, ls[j].Name, host)
				} else {
					b.errorf("launchers[%d] %q: key %q is already used by launchers[%d] %q", i, l.Name, k, j, ls[j].Name)
				}
				continue
			}
			users[k] = append(users[k], i)
		}
	}
}

// untrackedModes are the values of untracked in [git] and [[repositories]].
var untrackedModes = []string{"normal", "no"}

// oneOf reports whether value is one of allowed and records an error that
// names the option at where otherwise. An empty value is no exception: a
// left-out option means the default (ADR 0072).
func (b *builder) oneOf(where, value string, allowed []string) bool {
	if slices.Contains(allowed, value) {
		return true
	}
	b.errorf("%s must be one of %s, not %q", where, strings.Join(allowed, ", "), value)
	return false
}

// expandCommand expands a command that is either a bare executable name,
// looked up in PATH later, or a path. Variables are expanded first, as in
// paths, so $NAME without braces is rejected; a value without a slash, such
// as ${EDITOR} for nvim, then names a program in PATH.
func expandCommand(v, baseDir string, getenv func(string) string) (string, error) {
	if !strings.ContainsAny(v, "/$") && !strings.HasPrefix(v, "~") {
		return v, nil
	}
	expanded, err := expandVars(v, getenv)
	if err != nil {
		return "", err
	}
	if !strings.ContainsRune(expanded, '/') {
		return expanded, nil
	}
	return resolvePath(expanded, baseDir)
}

// expandPath expands a leading ~ and ${NAME} references and resolves relative
// paths against baseDir. Undefined variables are errors.
func expandPath(v, baseDir string, getenv func(string) string) (string, error) {
	expanded, err := expandVars(v, getenv)
	if err != nil {
		return "", err
	}
	return resolvePath(expanded, baseDir)
}

// resolvePath resolves an expanded relative path against baseDir, or the
// working directory if baseDir is empty.
func resolvePath(expanded, baseDir string) (string, error) {
	if !filepath.IsAbs(expanded) {
		if baseDir == "" {
			wd, err := os.Getwd()
			if err != nil {
				return "", err
			}
			baseDir = wd
		}
		expanded = filepath.Join(baseDir, expanded)
	}
	return filepath.Clean(expanded), nil
}

// expandWorkspace expands variables and ~ but keeps a relative path relative;
// the inventory resolves it against the repository.
func expandWorkspace(v string, getenv func(string) string) (string, error) {
	if v == "" {
		return "", nil
	}
	expanded, err := expandVars(v, getenv)
	if err != nil {
		return "", err
	}
	return filepath.Clean(expanded), nil
}

// expandVars expands ${NAME} references and a leading ~.
func expandVars(v string, getenv func(string) string) (string, error) {
	if strings.Contains(v, "$") && !validVarSyntax(v) {
		return "", fmt.Errorf("%q: only ${NAME} variable references are supported", v)
	}
	var missing []string
	expanded := os.Expand(v, func(name string) string {
		val := getenv(name)
		if val == "" {
			missing = append(missing, name)
		}
		return val
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("%q: undefined environment variable %s", v, strings.Join(missing, ", "))
	}
	if expanded == "~" || strings.HasPrefix(expanded, "~/") {
		home := getenv("HOME")
		if home == "" {
			return "", fmt.Errorf("%q: HOME is not set", v)
		}
		expanded = filepath.Join(home, strings.TrimPrefix(expanded, "~"))
	}
	return expanded, nil
}

// validVarSyntax accepts only ${NAME} forms. ${} has no name, which
// os.Expand would drop without a lookup, so that "${}/src" became "/src".
func validVarSyntax(v string) bool {
	for i := 0; i < len(v); i++ {
		if v[i] != '$' {
			continue
		}
		if i+1 >= len(v) || v[i+1] != '{' {
			return false
		}
		end := strings.IndexByte(v[i:], '}')
		if end < 0 || end == 2 {
			return false
		}
		i += end
	}
	return true
}
