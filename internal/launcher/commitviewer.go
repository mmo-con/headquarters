package launcher

import (
	"errors"
	"os/exec"
	"path/filepath"
)

// CommitPlaceholder is replaced by the full commit ID when it forms a
// complete argument of [commit_viewer].command.
const CommitPlaceholder = "{commit}"

// CommitViewer shows one commit in the terminal. Without a configured
// command, the caller runs git show instead.
type CommitViewer struct {
	Path string
	Args []string
	name string
	// Err is set if the configured command cannot be started.
	Err error
}

// NewCommitViewer resolves the configured viewer once at startup.
func NewCommitViewer(command []string) *CommitViewer {
	if len(command) == 0 {
		return &CommitViewer{name: "git show"}
	}
	v := &CommitViewer{Args: command[1:], name: filepath.Base(command[0])}
	path, err := Resolve(command[0])
	if err != nil {
		v.Err = errors.New("cannot start the commit viewer: " + err.Error() + "; check [commit_viewer].command")
	}
	v.Path = path
	return v
}

// Configured reports whether [commit_viewer] names a viewer.
func (v *CommitViewer) Configured() bool { return v.Path != "" || v.Err != nil }

// Name is the base name of the configured command, or "git show".
func (v *CommitViewer) Name() string { return v.name }

// Command returns the child process in the worktree root, with every
// argument that is exactly {commit} replaced by the commit ID.
func (v *CommitViewer) Command(worktreeRoot, commit string) *exec.Cmd {
	args := make([]string, len(v.Args))
	for i, a := range v.Args {
		if a == CommitPlaceholder {
			a = commit
		}
		args[i] = a
	}
	return command(v.Path, args, worktreeRoot)
}
