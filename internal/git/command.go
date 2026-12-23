// Package git wraps the official Git CLI. It never parses human-oriented
// output and never involves a shell.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const maxStderr = 16 * 1024

// terminationGrace is the time a cancelled process group has between SIGTERM
// and SIGKILL to remove its lock files and exit.
var terminationGrace = 3 * time.Second

// pipeDelay bounds how long Wait waits for output pipes after Git has exited.
// A grandchild such as an ssh ControlPersist master may keep them open.
var pipeDelay = 2 * time.Second

// CommandError describes a Git process that exited unsuccessfully.
type CommandError struct {
	Args     []string
	ExitCode int
	Stderr   string
	Err      error
}

// Error is the message of the process, which names the cause; ExitCode
// stands for it only if there is none, since nearly every failure of Git has
// the same status.
func (e *CommandError) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if e.ExitCode >= 0 {
		if msg == "" {
			return fmt.Sprintf("git exited with status %d", e.ExitCode)
		}
		return msg
	}
	if msg != "" {
		return fmt.Sprintf("git: %v: %s", e.Err, msg)
	}
	return fmt.Sprintf("git: %v", e.Err)
}

func (e *CommandError) Unwrap() error { return e.Err }

// runner executes non-interactive Git commands.
type runner struct {
	executable string
}

type result struct {
	stdout []byte
	// truncated reports output beyond runOptions.maxStdout.
	truncated bool
	stderr    string
	exitCode  int
}

// access says what a Git process may do. Only the entry points of runner
// name it, so that no call decides on the network protection with a bare
// argument; the zero value is the protected one.
type access int

const (
	// reads is a command that only reads: it takes no optional locks and
	// never contacts a server (ADR 0081).
	reads access = iota
	// fetches is the fetch, the only command that contacts a server.
	fetches
	// changes is a local change, which runs to completion once it has
	// started.
	changes
)

// read runs a command that only reads the repository in dir. It cannot
// contact a server, also not for an object that a partial clone lacks
// (ADR 0012).
func (r runner) read(ctx context.Context, dir string, args ...string) (result, error) {
	return r.execute(ctx, dir, reads, runOptions{}, args...)
}

// readWith is read with the options o.
func (r runner) readWith(ctx context.Context, dir string, o runOptions, args ...string) (result, error) {
	return r.execute(ctx, dir, reads, o, args...)
}

// network runs the fetch, which is the only command that may contact a
// server (ADR 0012).
func (r runner) network(ctx context.Context, dir string, args ...string) (result, error) {
	return r.execute(ctx, dir, fetches, runOptions{}, args...)
}

// runOptions extend a command.
type runOptions struct {
	// input is standard input instead of the null device if it is not nil.
	input []byte
	// env overrides variables of the environment.
	env map[string]string
	// maxStdout keeps only the first maxStdout bytes of the output if it is
	// positive; result.truncated reports that more were written.
	maxStdout int
}

// localChangeLimit stops a local change that runs this long. It is an
// emergency brake, far beyond the time any fast-forward or ref change
// takes.
var localChangeLimit = 30 * time.Minute

// StoppedError reports a local change that was stopped at its limit; it may
// have left the worktree or the refs partly changed.
type StoppedError struct{ After time.Duration }

func (e *StoppedError) Error() string {
	return "stopped after " + e.After.String() + "; the repository may be partly changed, check it with git status"
}

// change runs a local change, such as a fast-forward or a ref update, that
// must not be interrupted once it has started: stopping git merge while it
// writes files would leave a worktree that differs from its index and HEAD
// (ADR 0081). Cancellation of ctx stops it only before it starts, and
// localChangeLimit bounds it. env overrides variables of the environment and
// may be nil.
func (r runner) change(ctx context.Context, dir string, env map[string]string, args ...string) (result, error) {
	return r.execute(ctx, dir, changes, runOptions{env: env}, args...)
}

// execute starts git with args in dir. Standard input is the null device, output
// is captured, and the process runs isolated from the terminal. Cancellation
// of ctx terminates the complete process group: first with SIGTERM, so that
// Git can clean up its lock files, and with SIGKILL after terminationGrace.
// core.fsmonitor is disabled, because its value is a program that the
// configuration of a repository can name (ADR 0082); an empty value disables
// it in every supported Git version.
func (r runner) execute(ctx context.Context, dir string, a access, o runOptions, args ...string) (result, error) {
	finish := a == changes
	full := append([]string{"-c", "core.fsmonitor=", "--no-pager"}, args...)
	if dir != "" {
		full = append([]string{"-C", dir}, full...)
	}
	cmd := exec.Command(r.executable, full...)
	cmd.Env = backgroundEnvironment(a)
	if o.env != nil {
		cmd.Env = withOverrides(cmd.Env, o.env)
	}
	cmd.Stdin = nil
	if o.input != nil {
		cmd.Stdin = bytes.NewReader(o.input)
	}
	stdout := &headBuffer{limit: o.maxStdout}
	stderr := &tailBuffer{limit: maxStderr}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = pipeDelay
	isolate(cmd)

	if err := ctx.Err(); err != nil {
		return result{exitCode: -1}, &CommandError{Args: args, ExitCode: -1, Err: err}
	}
	if err := cmd.Start(); err != nil {
		return result{exitCode: -1}, &CommandError{Args: args, ExitCode: -1, Err: err}
	}
	stop := ctx
	if finish {
		var cancel context.CancelFunc
		stop, cancel = context.WithTimeout(context.WithoutCancel(ctx), localChangeLimit)
		defer cancel()
	}
	done, finished := make(chan struct{}), make(chan struct{})
	// killAt is set once the group was asked to exit; finished orders the
	// write before the read below.
	var killAt time.Time
	grace := terminationGrace
	go func() {
		defer close(finished)
		select {
		case <-stop.Done():
		case <-done:
			return
		}
		terminateGroup(cmd)
		killAt = time.Now().Add(grace)
		t := time.NewTimer(grace)
		defer t.Stop()
		select {
		case <-t.C:
			killGroup(cmd)
		case <-done:
		}
	}()
	err := cmd.Wait()
	close(done)
	<-finished
	if !killAt.IsZero() {
		// Wait returns when Git has exited, while a child of it, such as a
		// credential helper, may ignore SIGTERM.
		reapGroup(cmd, killAt)
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		// Git exited successfully; only a grandchild kept the pipes open.
		err = nil
	}

	// SSH ends its lines with CR LF.
	messages := strings.ReplaceAll(stderr.String(), "\r\n", "\n")
	res := result{stdout: stdout.buf.Bytes(), truncated: stdout.overflow, stderr: messages, exitCode: 0}
	if err == nil {
		// Git finished, so what it did is done, even if ctx was cancelled
		// meanwhile.
		return res, nil
	}
	if finish && stop.Err() != nil {
		res.exitCode = -1
		return res, &CommandError{Args: args, ExitCode: -1, Stderr: res.stderr, Err: &StoppedError{After: localChangeLimit}}
	}
	if ctxErr := ctx.Err(); ctxErr != nil && !finish {
		res.exitCode = -1
		return res, &CommandError{Args: args, ExitCode: -1, Stderr: res.stderr, Err: ctxErr}
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.exitCode = exitErr.ExitCode()
		return res, &CommandError{Args: args, ExitCode: res.exitCode, Stderr: res.stderr, Err: err}
	}
	res.exitCode = -1
	return res, &CommandError{Args: args, ExitCode: -1, Stderr: res.stderr, Err: err}
}

// reapGroup waits until no process of the group of cmd is left, and kills
// the group at killAt if one is.
func reapGroup(cmd *exec.Cmd, killAt time.Time) {
	for groupAlive(cmd) {
		if !time.Now().Before(killAt) {
			killGroup(cmd)
			return
		}
		time.Sleep(min(50*time.Millisecond, time.Until(killAt)))
	}
}

// headBuffer keeps the first limit bytes written to it, or all of them if
// limit is not positive, and discards the rest.
type headBuffer struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
}

// Write accepts all of p, as io.Writer requires, also the part it
// discards.
func (h *headBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if h.limit > 0 {
		if room := h.limit - h.buf.Len(); n > room {
			h.overflow = true
			p = p[:max(room, 0)]
		}
	}
	h.buf.Write(p)
	return n, nil
}

// tailBuffer keeps the last limit bytes written to it.
type tailBuffer struct {
	limit     int
	buf       []byte
	truncated bool
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.limit {
		t.buf = t.buf[len(t.buf)-t.limit:]
		t.truncated = true
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	if t.truncated {
		return "…" + string(t.buf)
	}
	return string(t.buf)
}

// ExitCode extracts the exit code from an error returned by the client.
func ExitCode(err error) *int {
	var ce *CommandError
	if errors.As(err, &ce) && ce.ExitCode >= 0 {
		c := ce.ExitCode
		return &c
	}
	return nil
}

// Stderr extracts captured standard error from an error returned by the client.
func Stderr(err error) string {
	var ce *CommandError
	if errors.As(err, &ce) {
		return ce.Stderr
	}
	return ""
}
