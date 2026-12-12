package launcher

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mmo-con/headquarters/internal/config"
	"github.com/mmo-con/headquarters/internal/git"
)

// MaxFilterOutput limits the output that is kept of a diff filter. Color
// sequences make it several times as large as the diff, which is cut at
// domain.MaxDiffBytes; beyond the limit, a filter writes something else
// than a drawn diff.
const MaxFilterOutput = 8 << 20

// filterWaitDelay is the time a filter has to end after its context ended,
// before its pipes are closed.
const filterWaitDelay = 2 * time.Second

// DiffFilter is the configured [diff_filter]: a program that reads a diff
// on its standard input and writes it as colored text, such as delta
// (ADR 0071). It is no interactive child process: it runs in the
// background, bound to a context, and never gets the terminal.
type DiffFilter struct {
	// Path is the resolved executable; Args are its arguments and FileArgs
	// those that follow them for the diff of one file.
	Path     string
	Args     []string
	FileArgs []string
	name     string
	// Err says why a configured filter cannot run.
	Err error
	// maxOutput replaces MaxFilterOutput in tests.
	maxOutput int
}

// DiffFilterRun says for what a filter draws a diff: the width of the box
// in cells, whether the background of the terminal is dark, and whether
// the diff is that of one file, whose box names the file already.
type DiffFilterRun struct {
	Width int
	Dark  bool
	File  bool
}

// NewDiffFilter resolves the configured filter once at startup.
func NewDiffFilter(c config.DiffFilter) *DiffFilter {
	if len(c.Command) == 0 {
		return &DiffFilter{}
	}
	f := &DiffFilter{Args: c.Command[1:], FileArgs: c.FileArgs, name: filepath.Base(c.Command[0])}
	path, err := Resolve(c.Command[0])
	if err != nil {
		f.Err = errors.New("cannot start the diff filter: " + err.Error() + "; check [diff_filter].command")
	}
	f.Path = path
	return f
}

// Configured reports whether [diff_filter] names a filter.
func (f *DiffFilter) Configured() bool { return f.Path != "" || f.Err != nil }

// Name is the base name of the configured command.
func (f *DiffFilter) Name() string { return f.name }

// arguments returns the arguments of a run, with {width} and {background}
// replaced, also within an argument: headquarters sets their values, so
// none can start with a dash or hold anything from a repository.
func (f *DiffFilter) arguments(r DiffFilterRun) []string {
	background := "light"
	if r.Dark {
		background = "dark"
	}
	replace := strings.NewReplacer("{width}", strconv.Itoa(r.Width), "{background}", background)
	args := f.Args
	if r.File {
		args = append(append([]string{}, args...), f.FileArgs...)
	}
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = replace.Replace(a)
	}
	return out
}

// Run draws diff with the filter and returns what it wrote to its standard
// output, at most MaxFilterOutput bytes of whole lines; cut reports that
// it wrote more. The filter starts in the root directory, outside every
// repository: a filter such as delta reads the Git configuration of the
// repository it starts in, which is not trusted (ADR 0021), and the
// temporary directory is no place for it either, since other users can
// put a repository there. A filter that exits with an error fails with
// the first line of its standard error; ctx bounds its run, and its error
// is that of the failure then.
func (f *DiffFilter) Run(ctx context.Context, diff []byte, r DiffFilterRun) (out []byte, cut bool, err error) {
	if f.Err != nil {
		return nil, false, f.Err
	}
	if f.Path == "" {
		return nil, false, errors.New("no diff filter is configured")
	}
	limit := MaxFilterOutput
	if f.maxOutput > 0 {
		limit = f.maxOutput
	}
	stdout := &headWriter{limit: limit}
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, f.Path, f.arguments(r)...)
	cmd.Dir = string(filepath.Separator)
	cmd.Env = git.SanitizedEnvironment()
	cmd.Stdin = bytes.NewReader(diff)
	cmd.Stdout = stdout
	cmd.Stderr = &headWriter{limit: 4096, buf: &stderr}
	cmd.WaitDelay = filterWaitDelay
	if err := cmd.Run(); err != nil {
		if cause := ctx.Err(); cause != nil {
			// The scheduler tells a timeout from a cancellation by it.
			return nil, false, fmt.Errorf("%s did not finish: %w", f.name, cause)
		}
		if line, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n"); line != "" {
			return nil, false, fmt.Errorf("%s: %s", f.name, line)
		}
		return nil, false, fmt.Errorf("%s: %w", f.name, err)
	}
	out = stdout.bytes()
	if stdout.overflow {
		// The limit cut a line.
		out = out[:bytes.LastIndexByte(out, '\n')+1]
	}
	return out, stdout.overflow, nil
}

// headWriter keeps the first limit bytes written to it and drops the
// rest, so that a program that writes more still ends.
type headWriter struct {
	limit    int
	buf      *bytes.Buffer
	overflow bool
}

func (w *headWriter) Write(p []byte) (int, error) {
	if w.buf == nil {
		w.buf = &bytes.Buffer{}
	}
	if room := w.limit - w.buf.Len(); len(p) > room {
		w.overflow = true
		w.buf.Write(p[:max(room, 0)])
	} else {
		w.buf.Write(p)
	}
	return len(p), nil
}

func (w *headWriter) bytes() []byte {
	if w.buf == nil {
		return nil
	}
	return w.buf.Bytes()
}
