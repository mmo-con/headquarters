package clipboard

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	tu "github.com/mmo-con/headquarters/internal/testutil"
)

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func names(tools []Tool) string {
	var out []string
	for _, t := range tools {
		out = append(out, strings.Join(append([]string{t.Name}, t.Args...), " "))
	}
	return strings.Join(out, ", ")
}

func TestCandidates(t *testing.T) {
	cases := []struct {
		goos string
		env  map[string]string
		want string
	}{
		{"darwin", nil, "pbcopy"},
		{"linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0", "DISPLAY": ":0"},
			"wl-copy, xclip -selection clipboard, xsel --clipboard --input"},
		{"linux", map[string]string{"DISPLAY": ":0"}, "xclip -selection clipboard, xsel --clipboard --input"},
		{"linux", nil, ""},
	}
	for _, tc := range cases {
		if got := names(Candidates(tc.goos, env(tc.env))); got != tc.want {
			t.Errorf("%s %v: got %q, want %q", tc.goos, tc.env, got, tc.want)
		}
	}
}

// tool writes an executable shell script, like the controlled helper of
// docs/adr/0008-compatibility-performance-and-testing.md.
func tool(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCopyPassesArgumentsAndText(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	exe := tool(t, "fake-copy", `echo "$@" > `+out+`.args; cat > `+out)
	used, err := Clipboard{Tools: []Tool{{Name: exe, Args: []string{"-selection", "clipboard"}}}}.
		Copy(context.Background(), "/r/my repo")
	if err != nil || used != "fake-copy" {
		t.Fatalf("used %q, err %v", used, err)
	}
	args, _ := os.ReadFile(out + ".args")
	text, _ := os.ReadFile(out)
	if string(args) != "-selection clipboard\n" || string(text) != "/r/my repo" {
		t.Fatalf("args %q, text %q", args, text)
	}
}

func TestCopyFallsBackToTheNextTool(t *testing.T) {
	broken := tool(t, "broken", `echo "Error: Can't open display" >&2; exit 1`)
	works := tool(t, "works", `cat > /dev/null`)
	used, err := Clipboard{Tools: []Tool{{Name: broken}, {Name: works}}}.Copy(context.Background(), "x")
	if err != nil || used != "works" {
		t.Fatalf("used %q, err %v", used, err)
	}

	_, err = Clipboard{Tools: []Tool{{Name: works + "-missing"}, {Name: broken}}}.Copy(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "broken") || !strings.Contains(err.Error(), "Can't open display") {
		t.Fatalf("err = %v", err)
	}
}

func TestCopyWithoutTools(t *testing.T) {
	_, err := Clipboard{Tools: []Tool{{Name: "no-such-copy-xyz"}, {Name: "no-such-sel-xyz"}}}.Copy(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "no-such-copy-xyz, no-such-sel-xyz") {
		t.Fatalf("err = %v", err)
	}
	_, err = Clipboard{}.Copy(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "DISPLAY") {
		t.Fatalf("err without candidates = %v", err)
	}
}

func TestCopyTimesOut(t *testing.T) {
	hang := tool(t, "hang", `sleep 10`)
	start := time.Now()
	_, err := Clipboard{Tools: []Tool{{Name: hang}}, Timeout: 200 * time.Millisecond}.Copy(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("copy took %v", d)
	}
}

// TestCopyKillsTheProcessGroupOfAToolThatTimesOut checks that a timeout
// ends the children of a tool too, not only the tool (ADR 0078).
func TestCopyKillsTheProcessGroupOfAToolThatTimesOut(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	hang := tool(t, "hang", "sleep 30 &\necho $! > "+pidFile+"\nwait")
	_, err := Clipboard{Tools: []Tool{{Name: hang}}, Timeout: 200 * time.Millisecond}.Copy(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v", err)
	}
	pid := tu.ReadPID(t, pidFile)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if !tu.Gone(pid, 2*time.Second) {
		t.Errorf("the child %d of the tool survived the timeout", pid)
	}
}

// TestCopyReturnsWhileToolServesSelection checks a tool that, like wl-copy or
// xclip, leaves a background process holding its inherited output.
func TestCopyReturnsWhileToolServesSelection(t *testing.T) {
	serve := tool(t, "serve", `cat > /dev/null; sleep 5 &`)
	start := time.Now()
	if _, err := (Clipboard{Tools: []Tool{{Name: serve}}}).Copy(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("copy waited %v for the background process", d)
	}
}

func TestCheckRejectsUnsafeText(t *testing.T) {
	for _, s := range []string{"", "a\nb", "a\rb", "a\x1b[31mb", "a\x00b", "a\x7fb", "a\xffb"} {
		if Check(s) == nil {
			t.Errorf("%q must be rejected", s)
		}
	}
	if err := Check("/home/me/Projekte/größe café"); err != nil {
		t.Error(err)
	}
	works := tool(t, "works", `cat > /dev/null`)
	if _, err := (Clipboard{Tools: []Tool{{Name: works}}}).Copy(context.Background(), "a\nb"); err == nil {
		t.Error("Copy must check the text")
	}
}

// TestCopyLinesPassesLineBreaks checks that text of several lines reaches
// the tool unchanged, also a diff of a file with CRLF line ends.
func TestCopyLinesPassesLineBreaks(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	exe := tool(t, "fake-copy", `cat > `+out)
	want := "subject\n\n\tindented\n+crlf\r\n"
	used, err := Clipboard{Tools: []Tool{{Name: exe}}}.CopyLines(context.Background(), want)
	if err != nil || used != "fake-copy" {
		t.Fatalf("used %q, err %v", used, err)
	}
	if text, _ := os.ReadFile(out); string(text) != want {
		t.Errorf("text %q, want %q", text, want)
	}
}

// TestCheckLinesRejectsUnsafeText checks that only the line ends and tabs
// of text are allowed besides printable characters: an escape sequence
// could end the bracketed paste of a shell, after which its lines would
// run.
func TestCheckLinesRejectsUnsafeText(t *testing.T) {
	for _, s := range []string{"", "a\n\x1b[201~b", "a\rb", "a\r\r\nb", "a\n\r", "a\x00b", "a\x7fb", "a\u009bb", "a\xffb", "\xc3\n\xa9"} {
		if CheckLines(s) == nil {
			t.Errorf("%q must be rejected", s)
		}
	}
	works := tool(t, "works", `cat > /dev/null`)
	if _, err := (Clipboard{Tools: []Tool{{Name: works}}}).CopyLines(context.Background(), "a\x1bb"); err == nil {
		t.Error("CopyLines must check the text")
	}
}
