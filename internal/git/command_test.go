package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	tu "github.com/mmo-con/headquarters/internal/testutil"
)

// fakeGit writes a shell script that stands in for the Git executable.
func fakeGit(t *testing.T, body string) (runner, string) {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	exe := filepath.Join(dir, "git")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nOUT="+out+"\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return runner{executable: exe}, out
}

func TestCancelTerminatesBeforeKilling(t *testing.T) {
	r, out := fakeGit(t, "trap 'echo term > $OUT; exit 143' TERM\necho started > $OUT\nwhile :; do sleep 0.05; done\n")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for {
			if data, _ := os.ReadFile(out); strings.Contains(string(data), "started") {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	start := time.Now()
	_, err := r.network(ctx, "", "fetch")
	if err == nil {
		t.Fatal("cancelled command must fail")
	}
	if d := time.Since(start); d >= terminationGrace {
		t.Fatalf("SIGTERM was not honored; took %v", d)
	}
	if data, _ := os.ReadFile(out); strings.TrimSpace(string(data)) != "term" {
		t.Fatalf("process did not receive SIGTERM: %q", data)
	}
}

// cancelWhenStarted cancels when the fake Git has written "started".
func cancelWhenStarted(out string, cancel context.CancelFunc) {
	for {
		if data, _ := os.ReadFile(out); strings.Contains(string(data), "started") {
			cancel()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestSuccessWinsOverCancellation checks that a command that exits
// successfully is reported as successful although ctx was cancelled
// meanwhile: what it did is done.
func TestSuccessWinsOverCancellation(t *testing.T) {
	r, out := fakeGit(t, "trap 'exit 0' TERM\necho started > $OUT\nwhile :; do sleep 0.05; done\n")
	ctx, cancel := context.WithCancel(context.Background())
	go cancelWhenStarted(out, cancel)
	if _, err := r.network(ctx, "", "update-ref"); err != nil {
		t.Fatalf("a command that exited successfully failed: %v", err)
	}
}

// TestLocalChangeFinishesDespiteCancellation checks that a local change
// that has started is not interrupted by cancellation, so that it does not
// leave a half-written worktree behind.
func TestLocalChangeFinishesDespiteCancellation(t *testing.T) {
	r, out := fakeGit(t, "echo started > $OUT\nsleep 0.3\necho finished >> $OUT\n")
	ctx, cancel := context.WithCancel(context.Background())
	go cancelWhenStarted(out, cancel)
	if _, err := r.change(ctx, "", nil, "merge"); err != nil {
		t.Fatalf("change failed: %v", err)
	}
	if data, _ := os.ReadFile(out); !strings.Contains(string(data), "finished") {
		t.Fatalf("change was interrupted: %q", data)
	}
}

func TestCancelledLocalChangeDoesNotStart(t *testing.T) {
	r, out := fakeGit(t, "echo started > $OUT\n")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.change(ctx, "", nil, "merge"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("a cancelled change started")
	}
}

func TestLocalChangeStopsAtItsLimit(t *testing.T) {
	old := localChangeLimit
	localChangeLimit = 100 * time.Millisecond
	t.Cleanup(func() { localChangeLimit = old })
	r, _ := fakeGit(t, "while :; do sleep 0.05; done\n")
	_, err := r.change(context.Background(), "", nil, "merge")
	var stopped *StoppedError
	if !errors.As(err, &stopped) {
		t.Fatalf("err = %v, want a StoppedError", err)
	}
}

func TestCancelKillsAfterGrace(t *testing.T) {
	old := terminationGrace
	terminationGrace = 200 * time.Millisecond
	t.Cleanup(func() { terminationGrace = old })
	r, _ := fakeGit(t, "trap '' TERM\nwhile :; do sleep 0.05; done\n")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := r.network(ctx, "", "fetch"); err == nil {
		t.Fatal("cancelled command must fail")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("process ignoring SIGTERM was not killed; took %v", d)
	}
}

// TestCancelKillsAGrandchildIgnoringSIGTERM checks that a cancellation
// ends the whole process group also when Git obeys SIGTERM but a child of
// it, such as a credential helper, ignores it: SIGKILL follows at the end
// of the grace period, although Wait has returned before.
func TestCancelKillsAGrandchildIgnoringSIGTERM(t *testing.T) {
	old := terminationGrace
	terminationGrace = 300 * time.Millisecond
	t.Cleanup(func() { terminationGrace = old })
	r, out := fakeGit(t, "(trap '' TERM; exec sleep 30) >/dev/null 2>&1 &\necho $! > $OUT.pid\necho started >> $OUT\nwait\n")
	ctx, cancel := context.WithCancel(context.Background())
	go cancelWhenStarted(out, cancel)
	if _, err := r.network(ctx, "", "fetch"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	pid := tu.ReadPID(t, out+".pid")
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if !tu.Gone(pid, terminationGrace+2*time.Second) {
		t.Errorf("the grandchild %d ignoring SIGTERM survived the grace period", pid)
	}
}

func TestTailBufferTruncatesWithEllipsis(t *testing.T) {
	var b tailBuffer
	b.limit = 4
	if _, err := b.Write([]byte("abcdef")); err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != "…cdef" {
		t.Fatalf("tail = %q, want %q", got, "…cdef")
	}
	if _, err := b.Write([]byte("gh")); err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != "…efgh" {
		t.Fatalf("tail after append = %q, want %q", got, "…efgh")
	}
}

func TestGrandchildHoldingPipesDoesNotBlock(t *testing.T) {
	old := pipeDelay
	pipeDelay = 100 * time.Millisecond
	t.Cleanup(func() { pipeDelay = old })
	// The background sleep inherits stdout and stderr, like a persistent ssh
	// connection master.
	r, _ := fakeGit(t, "sleep 5 &\necho ok\nexit 0\n")
	start := time.Now()
	res, err := r.network(context.Background(), "", "fetch")
	if err != nil {
		t.Fatalf("successful command reported %v", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("Wait blocked on the grandchild for %v", d)
	}
	if strings.TrimSpace(string(res.stdout)) != "ok" {
		t.Fatalf("stdout = %q", res.stdout)
	}
}

// TestStderrWithCRLF checks that the line ends of SSH, which writes CR LF,
// do not reach the messages, where a carriage return would be shown as a
// replacement character.
func TestStderrWithCRLF(t *testing.T) {
	r, _ := fakeGit(t, "printf 'Permission denied (publickey).\\r\\nfatal: no access\\n' >&2\nexit 128\n")
	_, err := r.network(context.Background(), "", "fetch")
	if want := "Permission denied (publickey).\nfatal: no access"; err == nil || err.Error() != want || strings.Contains(Stderr(err), "\r") {
		t.Errorf("error = %q, stderr = %q, want %q", err, Stderr(err), want)
	}
}

// TestEntryPointsProtectWhatTheyPromise checks the environment that each
// entry point of the runner gives its process: a read can neither take
// optional locks nor contact a server, also with options, while the fetch
// and a local change keep the settings of the user.
func TestEntryPointsProtectWhatTheyPromise(t *testing.T) {
	t.Setenv("GIT_OPTIONAL_LOCKS", "1")
	t.Setenv("GIT_NO_LAZY_FETCH", "0")
	t.Setenv("GIT_ALLOW_PROTOCOL", "ssh")
	ctx := context.Background()
	protected := map[string]string{"GIT_OPTIONAL_LOCKS": "0", "GIT_NO_LAZY_FETCH": "1", "GIT_ALLOW_PROTOCOL": ""}
	inherited := map[string]string{"GIT_OPTIONAL_LOCKS": "1", "GIT_NO_LAZY_FETCH": "0", "GIT_ALLOW_PROTOCOL": "ssh"}
	for _, tc := range []struct {
		name string
		run  func(runner) (result, error)
		want map[string]string
	}{
		{"read", func(r runner) (result, error) { return r.read(ctx, "", "status") }, protected},
		{"readWith", func(r runner) (result, error) {
			return r.readWith(ctx, "", runOptions{env: map[string]string{"LC_ALL": "C"}}, "status")
		}, protected},
		{"network", func(r runner) (result, error) { return r.network(ctx, "", "fetch") }, inherited},
		{"change", func(r runner) (result, error) { return r.change(ctx, "", nil, "merge") }, inherited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := fakeGit(t, "env\n")
			res, err := tc.run(r)
			if err != nil {
				t.Fatal(err)
			}
			env := envMap(strings.Split(string(res.stdout), "\n"))
			for k, want := range tc.want {
				if got, ok := env[k]; !ok || got != want {
					t.Errorf("%s = %q, set %v; want %q", k, got, ok, want)
				}
			}
		})
	}
}
