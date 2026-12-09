package launcher

import (
	"os/exec"
	"slices"
	"syscall"

	"github.com/mmo-con/headquarters/internal/config"
)

// Placeholders are replaced when they form a complete argument: {path} by the
// worktree root, {workspace} by the configured workspace directory,
// {web_url} by the web address of the primary remote, and, with
// CommitPlaceholder, {commit_url} by the web page of the commit.
const (
	PathPlaceholder      = "{path}"
	WorkspacePlaceholder = "{workspace}"
	WebURLPlaceholder    = "{web_url}"
	CommitURLPlaceholder = "{commit_url}"
)

// Values are the values of the placeholders; "" means that the context
// has none.
type Values struct {
	Path      string
	Workspace string
	WebURL    string
	Commit    string
	CommitURL string
}

// Custom is a configured launcher.
type Custom struct {
	Name   string
	Key    string
	Detach bool
	Path   string
	Args   []string
	Err    error
}

// NewCustom resolves the configured launchers once at startup.
func NewCustom(cfgs []config.Launcher) []Custom {
	out := make([]Custom, 0, len(cfgs))
	for _, c := range cfgs {
		l := Custom{Name: c.Name, Key: c.Key, Detach: c.Detach, Args: c.Command[1:]}
		l.Path, l.Err = Resolve(c.Command[0])
		out = append(out, l)
	}
	return out
}

// Command returns the child process, which starts in the worktree root.
func (c Custom) Command(v Values) *exec.Cmd {
	return command(c.Path, ExpandArgs(c.Args, v), v.Path)
}

// Uses reports whether an argument of the launcher is the placeholder ph.
func (c Custom) Uses(ph string) bool { return slices.Contains(c.Args, ph) }

// ForCommits reports whether the launcher needs a commit, so that it is
// offered only on a focused commit.
func (c Custom) ForCommits() bool {
	return c.Uses(CommitPlaceholder) || c.Uses(CommitURLPlaceholder)
}

// Start starts a detached launcher without the terminal: in its own
// session, without standard input or output, and without waiting for it.
func (c Custom) Start(v Values) error {
	if c.Err != nil {
		return c.Err
	}
	cmd := c.Command(v)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	// Reap the process; its exit status is not reported (ADR 0051).
	go func() { _ = cmd.Wait() }()
	return nil
}

// ExpandArgs replaces arguments that are exactly a placeholder.
func ExpandArgs(args []string, v Values) []string {
	out := make([]string, len(args))
	for i, a := range args {
		switch a {
		case PathPlaceholder:
			out[i] = v.Path
		case WorkspacePlaceholder:
			out[i] = v.Workspace
		case WebURLPlaceholder:
			out[i] = v.WebURL
		case CommitPlaceholder:
			out[i] = v.Commit
		case CommitURLPlaceholder:
			out[i] = v.CommitURL
		default:
			out[i] = a
		}
	}
	return out
}
