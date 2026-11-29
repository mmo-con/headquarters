package launcher

import (
	"errors"
	"os/exec"
	"path/filepath"

	"github.com/mmo-con/headquarters/internal/config"
)

// GitClient starts the terminal Git client, lazygit by default, in a
// worktree.
type GitClient struct {
	Path string
	Args []string
	name string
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
	return &GitClient{Path: path, Args: cfg.Args, name: name}
}

// Name is the base name of the configured command, shown in the footer.
func (c *GitClient) Name() string { return c.name }

// Available reports whether the client can be started.
func (c *GitClient) Available() bool { return c.Err == nil }

// Command returns the child process for the worktree. The client discovers
// the repository from its working directory.
func (c *GitClient) Command(worktreeRoot string) *exec.Cmd {
	return command(c.Path, c.Args, worktreeRoot)
}
