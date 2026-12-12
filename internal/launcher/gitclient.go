package launcher

import (
	"errors"
	"maps"
	"os/exec"
	"path/filepath"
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
	name := filepath.Base(cfg.Command)
	if !cfg.Enabled {
		return &GitClient{name: name, Err: errors.New("the Git client is disabled in [git_client].enabled")}
	}
	path, err := Resolve(cfg.Command)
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
	return &GitClient{Path: path, Args: cfg.Args, contexts: contexts, name: name}
}

// gitClientPresets opens the clients that can start at the panel of a
// context there; lazygit selects only the panel, tig shows the commit.
var gitClientPresets = map[string]map[string][]string{
	"lazygit": {config.ContextFiles: {"status"}, config.ContextCommit: {"log"}, config.ContextBranch: {"branch"}},
	"tig":     {config.ContextFiles: {"status"}, config.ContextCommit: {"show", CommitPlaceholder}, config.ContextBranch: {"refs"}},
}

// Name is the base name of the configured command, shown in the footer.
func (c *GitClient) Name() string { return c.name }

// Available reports whether the client can be started.
func (c *GitClient) Available() bool { return c.Err == nil }

// Command returns the child process for the worktree, with the arguments of
// context before Args, since tig reads a subcommand such as status only as
// its first argument; context is empty for the table. Each argument that is
// exactly {commit} is replaced by commit. The client discovers the
// repository from its working directory.
func (c *GitClient) Command(worktreeRoot, context, commit string) *exec.Cmd {
	var args []string
	for _, a := range c.contexts[context] {
		if a == CommitPlaceholder {
			a = commit
		}
		args = append(args, a)
	}
	return command(c.Path, append(args, c.Args...), worktreeRoot)
}
