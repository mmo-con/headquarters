package launcher

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"syscall"

	"github.com/charmbracelet/x/term"

	"github.com/mmo-con/headquarters/internal/config"
)

// Placeholders are replaced when they form a complete argument: {path} by the
// worktree root, {workspace} by the configured workspace directory,
// {web_url} by the web address of the primary remote, with
// commitPlaceholder, {commit_url} by the web page of the commit, {branch} by
// the checked-out or the focused branch, {remote} by the name of the
// primary remote, {upstream} by the short name of the upstream of that
// branch, and {file} by the absolute path of the focused changed file.
const (
	PathPlaceholder      = "{path}"
	WorkspacePlaceholder = "{workspace}"
	WebURLPlaceholder    = "{web_url}"
	CommitURLPlaceholder = "{commit_url}"
	BranchPlaceholder    = "{branch}"
	RemotePlaceholder    = "{remote}"
	UpstreamPlaceholder  = "{upstream}"
	FilePlaceholder      = "{file}"
)

// Values are the values of the placeholders; "" means that the context
// has none.
type Values struct {
	Path      string
	Workspace string
	WebURL    string
	Commit    string
	CommitURL string
	Branch    string
	Remote    string
	Upstream  string
	File      string
}

// Custom is a configured launcher.
type Custom struct {
	Name   string
	Key    string
	Detach bool
	Wait   bool
	// Hosts are the hosts in lower case for which the launcher is offered;
	// empty means every repository.
	Hosts []string
	Path  string
	Args  []string
	Err   error
}

// NewCustom resolves the configured launchers once at startup.
func NewCustom(cfgs []config.Launcher) []Custom {
	out := make([]Custom, 0, len(cfgs))
	for _, c := range cfgs {
		l := Custom{Name: c.Name, Key: c.Key, Detach: c.Detach, Wait: c.Wait, Hosts: c.Hosts, Args: c.Command[1:]}
		l.Path, l.Err = resolve(c.Command[0])
		out = append(out, l)
	}
	return out
}

// Command returns the child process, which starts in the worktree root.
func (c Custom) Command(v Values) *exec.Cmd {
	return command(c.Path, expandArgs(c.Args, v), v.Path)
}

// Uses reports whether an argument of the launcher is the placeholder ph.
func (c Custom) Uses(ph string) bool { return slices.Contains(c.Args, ph) }

// ForHost reports whether the launcher is offered for a repository whose
// primary remote is on host, "" if it has none.
func (c Custom) ForHost(host string) bool {
	return len(c.Hosts) == 0 || host != "" && slices.Contains(c.Hosts, host)
}

// ForCommits reports whether the launcher needs a commit, so that it is
// offered only on a focused commit.
func (c Custom) ForCommits() bool {
	return c.Uses(commitPlaceholder) || c.Uses(CommitURLPlaceholder)
}

// ForFiles reports whether the launcher needs a changed file, so that it is
// offered only on a focused file.
func (c Custom) ForFiles() bool { return c.Uses(FilePlaceholder) }

// WaitCommand runs a launcher in the terminal and, after it exits, shows
// its result and waits for Enter, so that its output stays readable. Like
// Bubble Tea's handover of an exec.Cmd, it gives the program the terminal
// for each stream the command leaves unset.
type WaitCommand struct {
	cmd    *exec.Cmd
	stdin  io.Reader
	stdout io.Writer
}

// NewWaitCommand returns cmd as a command that waits after it exits.
func NewWaitCommand(cmd *exec.Cmd) *WaitCommand { return &WaitCommand{cmd: cmd} }

func (w *WaitCommand) SetStdin(r io.Reader) {
	w.stdin = r
	if w.cmd.Stdin == nil {
		w.cmd.Stdin = r
	}
}

func (w *WaitCommand) SetStdout(o io.Writer) {
	w.stdout = o
	if w.cmd.Stdout == nil {
		w.cmd.Stdout = o
	}
}

func (w *WaitCommand) SetStderr(e io.Writer) {
	if w.cmd.Stderr == nil {
		w.cmd.Stderr = e
	}
}

// Run runs the program and returns its error. If the program ran, it then
// writes the result and reads one line, so that Enter returns; it reads
// byte by byte, so that no input after the line is taken from the
// dashboard. A program that is killed in raw mode leaves the terminal
// without line editing, where Enter sends a carriage return and neither
// Ctrl+C nor Ctrl+D ends the read; the state of the terminal is therefore
// restored before the prompt, and a carriage return ends the line too.
func (w *WaitCommand) Run() error {
	restore := saveTerminal(w.stdin)
	err := w.cmd.Run()
	ps := w.cmd.ProcessState
	if ps == nil || w.stdin == nil || w.stdout == nil {
		return err
	}
	if restore != nil {
		restore()
	}
	result := "finished"
	switch {
	case ps.ExitCode() > 0:
		result = fmt.Sprintf("exited with status %d", ps.ExitCode())
	case !ps.Success():
		result = "ended: " + ps.String()
	}
	// An error writing the prompt leaves nothing to wait for.
	if _, werr := fmt.Fprintf(w.stdout, "\n%s. Press Enter to return ", result); werr != nil {
		return err
	}
	b := make([]byte, 1)
	for {
		n, rerr := w.stdin.Read(b)
		if rerr != nil || n == 1 && (b[0] == '\n' || b[0] == '\r') {
			return err
		}
	}
}

// saveTerminal returns a function that restores the current state of the
// terminal r, or nil if r is no terminal. It is a variable so that a test
// can stand in for the terminal.
var saveTerminal = func(r io.Reader) func() {
	f, ok := r.(*os.File)
	if !ok || !term.IsTerminal(f.Fd()) {
		return nil
	}
	state, err := term.GetState(f.Fd())
	if err != nil {
		return nil
	}
	// The prompt still works without the restore, with a carriage return;
	// an error leaves nothing else to do.
	return func() { _ = term.Restore(f.Fd(), state) }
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
	// Reap the process; its exit status is not reported (ADR 0084).
	go func() { _ = cmd.Wait() }()
	return nil
}

// expandArgs replaces arguments that are exactly a placeholder.
func expandArgs(args []string, v Values) []string {
	out := make([]string, len(args))
	for i, a := range args {
		switch a {
		case PathPlaceholder:
			out[i] = v.Path
		case WorkspacePlaceholder:
			out[i] = v.Workspace
		case WebURLPlaceholder:
			out[i] = v.WebURL
		case commitPlaceholder:
			out[i] = v.Commit
		case CommitURLPlaceholder:
			out[i] = v.CommitURL
		case BranchPlaceholder:
			out[i] = v.Branch
		case RemotePlaceholder:
			out[i] = v.Remote
		case UpstreamPlaceholder:
			out[i] = v.Upstream
		case FilePlaceholder:
			out[i] = v.File
		default:
			out[i] = a
		}
	}
	return out
}
