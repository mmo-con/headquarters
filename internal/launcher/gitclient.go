package launcher

import (
	"errors"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mmo-con/headquarters/internal/config"
)

// GitClient starts the terminal Git client, lazygit by default, in a
// worktree.
type GitClient struct {
	Path string
	Args []string
	// contexts holds the arguments per context that precede Args: the
	// configured ones, else the preset of the client.
	contexts map[string][]string
	name     string
	// Err is set if the client is disabled or unavailable.
	Err error
}

// NewGitClient resolves the configured client executable once at startup.
func NewGitClient(cfg config.GitClient, configFile string) *GitClient {
	name := filepath.Base(cfg.Command[0])
	if !cfg.Enabled {
		return &GitClient{name: name, Err: errors.New("the Git client is disabled in [git_client].enabled")}
	}
	path, err := Resolve(cfg.Command[0])
	if err != nil {
		where := "[git_client].command"
		if configFile != "" {
			where += " in " + configFile
		}
		return &GitClient{name: name, Err: errors.New("cannot start the Git client: " + err.Error() + "; configure the executable with " + where)}
	}
	contexts := maps.Clone(gitClientPresets[strings.TrimSuffix(name, ".exe")])
	if contexts == nil {
		contexts = map[string][]string{}
	}
	maps.Copy(contexts, cfg.ContextArgs)
	return &GitClient{Path: path, Args: cfg.Command[1:], contexts: contexts, name: name}
}

// gitClientPresets opens the clients that can start at the panel of a
// context there.
var gitClientPresets = map[string]map[string][]string{
	"lazygit": {config.ContextFile: {"status"}, config.ContextBranch: {"branch"}},
	"tig":     {config.ContextFile: {"status"}, config.ContextBranch: {"refs"}},
}

// Name is the base name of the configured command, shown in the footer.
func (c *GitClient) Name() string { return c.name }

// Available reports whether the client can be started.
func (c *GitClient) Available() bool { return c.Err == nil }

// Command returns the child process for the worktree, with the arguments of
// context between the executable and Args, since tig reads a subcommand such as status only as
// its first argument; context is empty for the table. The client discovers
// the repository from its working directory.
func (c *GitClient) Command(worktreeRoot, context string) *exec.Cmd {
	args := slices.Clone(c.contexts[context])
	return command(c.Path, append(args, c.Args...), worktreeRoot)
}
