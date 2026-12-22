package launcher

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mmo-con/headquarters/internal/config"
	tu "github.com/mmo-con/headquarters/internal/testutil"
)

func TestBrowserURL(t *testing.T) {
	tests := map[string]string{
		"git@github.com:example/api.git":                               "https://github.com/example/api",
		"ssh://git@gitlab.com/group/sub/repo.git":                      "https://gitlab.com/group/sub/repo",
		"ssh://git@codeberg.org:22/user/repo":                          "https://codeberg.org/user/repo",
		"git@gitlab.example.org:group/repo.git":                        "https://gitlab.example.org/group/repo",
		"git@gitlab.example.org:Admins/de.example.config.standard.git": "https://gitlab.example.org/Admins/de.example.config.standard",
		"ssh://git@gitlab.example.org:2222/group/repo.git":             "https://gitlab.example.org/group/repo",
		"ssh://git@[::1]:2222/group/repo.git":                          "https://[::1]/group/repo",
		"git@example.org:group/a#b.git":                                "https://example.org/group/a%23b",
		"https://user:token@example.com/x/y.git":                       "https://example.com/x/y",
		"http://example.com/x/y/":                                      "http://example.com/x/y",
		"http://git.local:3000/a/b.git":                                "http://git.local:3000/a/b",
		"https://example.com/a/b.git?ref=x#frag":                       "https://example.com/a/b",
		"ext::sh -c foo":                                               "",
		"git@my-host-alias:example/api.git":                            "https://my-host-alias/example/api",
		"/srv/git/repo.git":                                            "",
		"git@github.com:":                                              "",
		"git@bad/host:group/repo.git":                                  "",
		"ssh:///group/repo.git":                                        "",
	}
	for in, want := range tests {
		got, ok := BrowserURL(in)
		if got != want || ok != (want != "") {
			t.Errorf("%q: got %q %v, want %q", in, got, ok, want)
		}
	}
}

func TestExpandArgs(t *testing.T) {
	v := Values{
		config.PlaceholderPath:      "/ws/repo",
		config.PlaceholderWorkspace: "/ws",
		config.PlaceholderWebURL:    "https://example.com/api",
		config.PlaceholderCommit:    "abc123",
		config.PlaceholderCommitURL: "https://example.com/api/commit/abc123",
		config.PlaceholderBranch:    "feature/x",
		config.PlaceholderRemote:    "origin",
		config.PlaceholderUpstream:  "origin/feature/x",
	}
	got := expandArgs([]string{"{path}", "--dir={path}", "{workspace}", "{web_url}", "{commit}", "{commit_url}", "{branch}",
		"--head={branch}", "{remote}", "{upstream}", "."}, v)
	want := "/ws/repo --dir={path} /ws https://example.com/api abc123 https://example.com/api/commit/abc123 feature/x " +
		"--head={branch} origin origin/feature/x ."
	if strings.Join(got, " ") != want {
		t.Fatalf("got %v", got)
	}
}

// TestExpandArgsReplacesEveryPlaceholder checks that every placeholder that
// the configuration accepts is replaced by its value when it is a complete
// argument, and left as text when it is part of one.
func TestExpandArgsReplacesEveryPlaceholder(t *testing.T) {
	v := Values{}
	var args, want []string
	for i, ph := range config.LauncherPlaceholders {
		v[ph] = fmt.Sprintf("value-%d", i)
		args = append(args, ph, "--option="+ph)
		want = append(want, v[ph], "--option="+ph)
	}
	if got := expandArgs(args, v); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// A placeholder without a value becomes an empty argument and keeps
	// the position of the following ones.
	if got := expandArgs([]string{config.PlaceholderBranch, "."}, Values{}); !slices.Equal(got, []string{"", "."}) {
		t.Fatalf("without a value: %q", got)
	}
}

func TestLauncherForCommits(t *testing.T) {
	tests := map[string]bool{
		"{path}":       false,
		"{workspace}":  false,
		"{web_url}":    false,
		"{commit}":     true,
		"{commit_url}": true,
	}
	for arg, want := range tests {
		l := NewCustom([]config.Launcher{{Name: "x", Command: []string{"true", "--flag", arg}}})[0]
		if got := l.ForCommits(); got != want {
			t.Errorf("a launcher with %s: ForCommits() = %v; want %v", arg, got, want)
		}
	}
}

// TestDetachedLauncher checks that a detached launcher runs in the worktree
// root with its arguments and that Start does not wait for it: the program
// waits for a file that the test creates only after Start has returned.
func TestDetachedLauncher(t *testing.T) {
	dir := t.TempDir()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gate, out := filepath.Join(dir, "gate"), filepath.Join(dir, "out")
	exe := filepath.Join(dir, "detached")
	script := "#!/bin/sh\ni=0\nwhile [ ! -e " + gate + " ] && [ $i -lt 500 ]; do sleep 0.01; i=$((i+1)); done\n" +
		"[ -e " + gate + " ] || exit 1\n{ pwd; echo \"$@\"; } > " + out + ".tmp && mv " + out + ".tmp " + out + "\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	l := NewCustom([]config.Launcher{{Name: "x", Command: []string{exe, "{web_url}"}, Detach: true}})[0]
	if err := l.Start(Values{config.PlaceholderPath: repo, config.PlaceholderWebURL: "https://example.com/api"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		data, err := os.ReadFile(out)
		if err == nil {
			if got := strings.Split(strings.TrimSpace(string(data)), "\n"); len(got) != 2 || got[0] != repo || got[1] != "https://example.com/api" {
				t.Fatalf("the launcher must run in the worktree root with its arguments: %q", got)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the detached launcher did not run after Start returned")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// sessionHelperOut names the file to which TestSessionHelper writes.
const sessionHelperOut = "HEADQUARTERS_TEST_SESSION_OUT"

// TestSessionHelper is no test of its own: TestDetachedLauncherLeadsItsSession
// starts the test binary with it as a launcher, and it writes its session
// and process ID.
func TestSessionHelper(t *testing.T) {
	out := os.Getenv(sessionHelperOut)
	if out == "" {
		return
	}
	if err := os.WriteFile(out+".tmp", fmt.Appendf(nil, "%d %d\n", sessionID(), os.Getpid()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(out+".tmp", out); err != nil {
		t.Fatal(err)
	}
}

// TestDetachedLauncherLeadsItsSession checks that a detached launcher runs
// in a session of its own, so that a browser does not end with the
// terminal (ADR 0084).
func TestDetachedLauncherLeadsItsSession(t *testing.T) {
	out := filepath.Join(t.TempDir(), "session")
	t.Setenv(sessionHelperOut, out)
	l := NewCustom([]config.Launcher{{Name: "x", Command: []string{os.Args[0], "-test.run=^TestSessionHelper$"}, Detach: true}})[0]
	if err := l.Start(Values{config.PlaceholderPath: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		data, err := os.ReadFile(out)
		if err == nil {
			var sid, pid int
			if _, err := fmt.Sscan(string(data), &sid, &pid); err != nil || sid != pid || sid == sessionID() {
				t.Fatalf("the launcher must lead a session of its own: session %d, process %d, test session %d", sid, pid, sessionID())
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the detached launcher did not report its session")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCommitURL(t *testing.T) {
	id := strings.Repeat("a", 40)
	if got, ok := CommitURL("git@github.com:example/api.git", id); !ok || got != "https://github.com/example/api/commit/"+id {
		t.Errorf("got %q %v", got, ok)
	}
	if _, ok := CommitURL("/srv/git/api.git", id); ok {
		t.Error("a local remote has no commit page")
	}
	if got, ok := CommitURL("https://example.com/a/b.git?ref=x#frag", id); !ok || got != "https://example.com/a/b/commit/"+id {
		t.Errorf("query and fragment: got %q %v", got, ok)
	}
}

// helper writes an executable script that records its working directory and
// environment, like the controlled helper described in
// docs/adr/0008-compatibility-performance-and-testing.md.
func helper(t *testing.T) (path, out string) {
	dir := t.TempDir()
	out = filepath.Join(dir, "out")
	path = filepath.Join(dir, "helper")
	script := "#!/bin/sh\npwd > " + out + "\necho \"GIT_DIR=${GIT_DIR:-unset}\" >> " + out + "\necho \"$@\" >> " + out + "\nexit 3\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, out
}

func TestGitClientHandoverCommand(t *testing.T) {
	exe, out := helper(t)
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", "/elsewhere/.git")
	lg := NewGitClient(config.GitClient{Command: []string{exe, "--debug"}}, "")
	if !lg.Available() {
		t.Fatal(lg.Err)
	}
	cmd := lg.Command(repo, "")
	err = cmd.Run()
	if code := cmd.ProcessState.ExitCode(); code != 3 || err == nil {
		t.Fatalf("exit code %d, err %v", code, err)
	}
	data, _ := os.ReadFile(out)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if lines[0] != repo || lines[1] != "GIT_DIR=unset" || lines[2] != "--debug" {
		t.Fatalf("helper output: %q", lines)
	}
}

func TestGitClientContexts(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"lazygit", "tig", "gitui", "lazygit-wrapper"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	tests := []struct {
		name    string
		cfg     config.GitClient
		context string
		want    []string
	}{
		{"lazygit files", config.GitClient{Command: []string{"lazygit", "-sm", "half"}}, config.ContextFile, []string{"status", "-sm", "half"}},
		{"lazygit by path", config.GitClient{Command: []string{filepath.Join(dir, "lazygit")}}, config.ContextBranch, []string{"branch"}},
		{"lazygit branch", config.GitClient{Command: []string{"lazygit"}}, config.ContextBranch, []string{"branch"}},
		{"tig files", config.GitClient{Command: []string{"tig"}}, config.ContextFile, []string{"status"}},
		{"tig branch", config.GitClient{Command: []string{"tig", "--all"}}, config.ContextBranch, []string{"refs", "--all"}},
		{"table", config.GitClient{Command: []string{"tig", "--all"}}, "", []string{"--all"}},
		{"other client", config.GitClient{Command: []string{"gitui"}}, config.ContextBranch, []string{}},
		{"wrapper of lazygit", config.GitClient{Command: []string{"lazygit-wrapper"}}, config.ContextFile, []string{}},
		{"configured", config.GitClient{Command: []string{"gitui"}, ContextArgs: map[string][]string{config.ContextFile: {"-x"}}}, config.ContextFile, []string{"-x"}},
		{"configured replaces the preset", config.GitClient{Command: []string{"lazygit"}, ContextArgs: map[string][]string{config.ContextFile: {"log"}}}, config.ContextFile, []string{"log"}},
		{"empty turns the preset off", config.GitClient{Command: []string{"lazygit"}, ContextArgs: map[string][]string{config.ContextBranch: {}}}, config.ContextBranch, []string{}},
		{"other contexts keep the preset", config.GitClient{Command: []string{"lazygit"}, ContextArgs: map[string][]string{config.ContextBranch: {}}}, config.ContextFile, []string{"status"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewGitClient(tt.cfg, "")
			if !c.Available() {
				t.Fatal(c.Err)
			}
			if got := c.Command("/repo", tt.context).Args[1:]; !slices.Equal(got, tt.want) {
				t.Errorf("arguments = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGitClientUnavailable(t *testing.T) {
	c := NewGitClient(config.GitClient{Command: []string{"definitely-not-installed-xyz"}}, "/cfg/config.toml")
	if c.Available() || !strings.Contains(c.Err.Error(), "definitely-not-installed-xyz") ||
		!strings.Contains(c.Err.Error(), "[git_client].command in /cfg/config.toml") {
		t.Fatalf("err = %v", c.Err)
	}
	if strings.Contains(c.Err.Error(), "lazygit") {
		t.Errorf("a missing client must not be called lazygit: %v", c.Err)
	}
	if _, err := resolve(t.TempDir()); err == nil {
		t.Fatal("a directory is not an executable")
	}
}

func TestCustomLauncher(t *testing.T) {
	exe, out := helper(t)
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	ls := NewCustom([]config.Launcher{{Name: "x", Command: []string{exe, "{path}"}, Key: "x", Detach: true}, {Name: "y", Command: []string{"nope-xyz"}}})
	if ls[0].Err != nil || ls[1].Err == nil {
		t.Fatalf("resolution: %v %v", ls[0].Err, ls[1].Err)
	}
	if ls[0].Key != "x" || !ls[0].Detach || ls[1].Key != "" || ls[1].Detach {
		t.Errorf("key and detach must be kept: %+v %+v", ls[0], ls[1])
	}
	_ = ls[0].Command(Values{config.PlaceholderPath: repo, config.PlaceholderWorkspace: repo}).Run()
	data, _ := os.ReadFile(out)
	if !strings.HasSuffix(strings.TrimSpace(string(data)), repo) {
		t.Fatalf("output: %q", data)
	}
}

// TestHandoverCommandsGetTheirDirectoryAsPWD checks that the programs that
// take over the terminal get the worktree root as PWD: a program that
// trusts PWD, such as yazi, would otherwise start in the directory
// headquarters was started in. A shell corrects PWD itself, so the
// environment of the command is checked instead of what the helper sees.
func TestHandoverCommandsGetTheirDirectoryAsPWD(t *testing.T) {
	exe, _ := helper(t)
	repo := t.TempDir()
	t.Setenv("PWD", t.TempDir())
	cmds := map[string]*exec.Cmd{
		"launcher":      NewCustom([]config.Launcher{{Name: "x", Command: []string{exe}}})[0].Command(Values{config.PlaceholderPath: repo}),
		"git client":    NewGitClient(config.GitClient{Command: []string{exe}}, "").Command(repo, ""),
		"commit viewer": NewCommitViewer([]string{exe, "{commit}"}).Command(repo, "abc123"),
	}
	for name, cmd := range cmds {
		if got, want := pwdEntries(cmd.Env), []string{"PWD=" + repo}; !slices.Equal(got, want) {
			t.Errorf("%s: PWD entries = %q, want %q", name, got, want)
		}
	}
}

func TestCommitViewer(t *testing.T) {
	exe, out := helper(t)
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	v := NewCommitViewer([]string{exe, "show", "{commit}"})
	if !v.Configured() || v.Err != nil || v.Name() != "helper" {
		t.Fatalf("configured viewer: %+v", v)
	}
	_ = v.Command(repo, "abc123").Run()
	data, _ := os.ReadFile(out)
	if lines := strings.Split(strings.TrimSpace(string(data)), "\n"); lines[0] != repo || lines[2] != "show abc123" {
		t.Fatalf("the viewer must start in the worktree with the commit ID: %q", lines)
	}
	if v := NewCommitViewer([]string{"nope-xyz", "{commit}"}); v.Err == nil || !strings.Contains(v.Err.Error(), "[commit_viewer].command") {
		t.Errorf("an unavailable viewer must name its configuration: %v", v.Err)
	}
	if v := NewCommitViewer(nil); v.Configured() || v.Name() != "git show" {
		t.Errorf("without configuration, git show is the viewer: %+v", v)
	}
}

// TestWaitCommand checks that a launcher with wait shows the result of its
// program, returns its error, and then reads exactly one line, or returns
// at the end of input. Standard input is a pipe, an *os.File like the
// terminal, so that the program inherits it instead of a copy of it.
func TestWaitCommand(t *testing.T) {
	tests := []struct {
		name, script, input, want string
		fails, eof                bool
	}{
		{"finished", "echo out", "\nrest", "out\n\nfinished. Press Enter to return ", false, false},
		{"failed", "exit 3", "\nrest", "\nexited with status 3. Press Enter to return ", true, false},
		{"signal", "kill -TERM $$", "\nrest", "\nended: signal: terminated. Press Enter to return ", true, false},
		{"end of input", "true", "", "\nfinished. Press Enter to return ", false, true},
		// A program that leaves the terminal raw makes Enter send a carriage
		// return.
		{"carriage return", "true", "\rrest", "\nfinished. Press Enter to return ", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, wr, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if _, err := wr.WriteString(tt.input); err != nil {
				t.Fatal(err)
			}
			if tt.eof {
				wr.Close()
			} else {
				defer wr.Close()
			}
			w := NewWaitCommand(exec.Command("sh", "-c", tt.script))
			var out bytes.Buffer
			w.SetStdin(r)
			w.SetStdout(&out)
			w.SetStderr(&out)
			done := make(chan error, 1)
			go func() { done <- w.Run() }()
			select {
			case err = <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("Run did not return after a line or the end of input")
			}
			if (err != nil) != tt.fails {
				t.Errorf("err = %v, want failure %v", err, tt.fails)
			}
			if out.String() != tt.want {
				t.Errorf("output = %q, want %q", out.String(), tt.want)
			}
			if !tt.eof {
				wr.Close()
				rest, _ := io.ReadAll(r)
				if string(rest) != "rest" {
					t.Errorf("unread input = %q, want only the first line read", rest)
				}
			}
		})
	}
}

// TestWaitCommandRestoresTheTerminalBeforeThePrompt checks that the state
// of the terminal is saved before the program runs and restored after it,
// before the prompt, since a program killed in raw mode leaves the terminal
// without line editing.
func TestWaitCommandRestoresTheTerminalBeforeThePrompt(t *testing.T) {
	var out bytes.Buffer
	old := saveTerminal
	saveTerminal = func(io.Reader) func() {
		out.WriteString("<saved>")
		return func() { out.WriteString("<restored>") }
	}
	t.Cleanup(func() { saveTerminal = old })
	w := NewWaitCommand(exec.Command("sh", "-c", "echo out"))
	w.SetStdin(strings.NewReader("\n"))
	w.SetStdout(&out)
	w.SetStderr(&out)
	if err := w.Run(); err != nil {
		t.Fatal(err)
	}
	if want := "<saved>out\n<restored>\nfinished. Press Enter to return "; out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
}

// rendererScript writes an executable shell script and returns a diff renderer
// that runs it with the arguments args and, for files, fileArgs.
func rendererScript(t *testing.T, script string, args, fileArgs []string) *DiffRenderer {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "renderer")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	f := NewDiffRenderer(config.DiffRenderer{Command: append([]string{exe}, args...), FileArgs: fileArgs})
	if f.Err != nil {
		t.Fatal(f.Err)
	}
	return f
}

// TestDiffRendererReadsTheDiffAndWritesItsOutput checks that the renderer gets
// the diff on its standard input and that its standard output comes back.
func TestDiffRendererReadsTheDiffAndWritesItsOutput(t *testing.T) {
	f := rendererScript(t, "echo first\nsed 's/^/> /'\n", nil, nil)
	out, cut, err := f.Run(t.Context(), []byte("+a\n-b\n"), DiffRendererRun{Width: 80})
	if err != nil || cut || string(out) != "first\n> +a\n> -b\n" {
		t.Errorf("output %q, cut %v, error %v", out, cut, err)
	}
	if !f.Configured() || f.Name() != "renderer" {
		t.Errorf("configured %v, name %q", f.Configured(), f.Name())
	}
}

// TestDiffRendererArguments checks that {width} and {background} are
// replaced, also within an argument, and that the arguments for files
// follow only for the diff of one file.
func TestDiffRendererArguments(t *testing.T) {
	// Other braces, such as a format of the renderer, stay as they are.
	f := rendererScript(t, "cat >/dev/null\necho \"$@\"\n", []string{"--width={width}", "--{background}", "{width}", "{nm}"}, []string{"--file", "w{width}"})
	for _, c := range []struct {
		run  DiffRendererRun
		want string
	}{
		{DiffRendererRun{Width: 72, Dark: true}, "--width=72 --dark 72 {nm}\n"},
		{DiffRendererRun{Width: 120, File: true}, "--width=120 --light 120 {nm} --file w120\n"},
	} {
		if out, _, err := f.Run(t.Context(), []byte("x\n"), c.run); err != nil || string(out) != c.want {
			t.Errorf("%+v: output %q, error %v; want %q", c.run, out, err, c.want)
		}
	}
}

// pagerOutput runs the shell command pager as Git runs its pager, with in
// on its standard input.
func pagerOutput(t *testing.T, pager, in string) string {
	t.Helper()
	cmd := exec.Command("sh", "-c", pager)
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader(in)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", pager, err, out)
	}
	return string(out)
}

// TestDiffRendererFullscreenArguments checks that the renderer gets its
// arguments for the whole terminal there, not those for one file, with the
// placeholders replaced, and every argument as it is configured, whatever
// characters of the shell it holds.
func TestDiffRendererFullscreenArguments(t *testing.T) {
	special := []string{"two words", "it's", "$HOME", "`id`", "a;b|c&d", "*", "", "\"q\"", "back\\slash"}
	d := rendererScript(t, "cat >/dev/null\nfor a; do printf '<%s>' \"$a\"; done\n", append([]string{"--width={width}"}, special...), []string{"--file"})
	d.FullscreenArgs = []string{"--side-by-side", "--{background}"}
	got := pagerOutput(t, d.PagerCommand(DiffRendererRun{Width: 200, Dark: true, Fullscreen: true}, "cat"), "x\n")
	if want := "<--width=200><" + strings.Join(special, "><") + "><--side-by-side><--dark>"; got != want {
		t.Errorf("arguments %s\nwant %s", got, want)
	}
	// The box does not get them.
	out, _, err := d.Run(t.Context(), []byte("x\n"), DiffRendererRun{Width: 80, File: true})
	if err != nil || strings.Contains(string(out), "side-by-side") || !strings.Contains(string(out), "<--file>") {
		t.Errorf("arguments in the box: %s, error %v", out, err)
	}
}

// TestDiffRendererFailureReachesThePager checks that the pager names the
// failure of a renderer, with what it says about it, so that it is never
// empty without a reason.
func TestDiffRendererFailureReachesThePager(t *testing.T) {
	for script, want := range map[string]string{
		"echo 'bad option' >&2\nexit 2\n": "pager: bad option\npager: diff renderer failed: renderer exited with status 2\n",
		"exit 1\n":                        "pager: diff renderer failed: renderer exited with status 1\n",
	} {
		d := rendererScript(t, "cat >/dev/null\n"+script, nil, nil)
		if got := pagerOutput(t, d.PagerCommand(DiffRendererRun{Fullscreen: true}, "sed 's/^/pager: /'"), "x\n"); got != want {
			t.Errorf("the pager got %q, want %q", got, want)
		}
	}
}

// TestDiffRendererRunsOutsideTheRepository checks that the renderer does not
// start in the working directory of headquarters or in a repository, whose
// configuration a renderer such as delta would read.
func TestDiffRendererRunsOutsideTheRepository(t *testing.T) {
	f := rendererScript(t, "cat >/dev/null\npwd -P\necho \"GIT_DIR=${GIT_DIR:-unset}\"\n", nil, nil)
	t.Setenv("GIT_DIR", "/elsewhere/.git")
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := f.Run(t.Context(), nil, DiffRendererRun{})
	if err != nil {
		t.Fatal(err)
	}
	dir, env, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	// Not the temporary directory either, which other users can write to.
	if dir == wd || dir != string(filepath.Separator) {
		t.Errorf("the renderer ran in %q, want the root directory", dir)
	}
	if env != "GIT_DIR=unset" {
		t.Errorf("the renderer must not inherit GIT_DIR: %q", env)
	}
}

// TestDiffRendererGetsTheRootDirectoryAsPWD checks that the renderer, which
// starts in the root directory so that it reads no repository
// configuration, gets it as PWD too, not the directory headquarters was
// started in, which may be a repository. env prints PWD as it gets it,
// where a shell would correct it.
func TestDiffRendererGetsTheRootDirectoryAsPWD(t *testing.T) {
	t.Setenv("PWD", t.TempDir())
	f := NewDiffRenderer(config.DiffRenderer{Command: []string{"env"}})
	if f.Err != nil {
		t.Fatal(f.Err)
	}
	out, _, err := f.Run(t.Context(), nil, DiffRendererRun{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pwdEntries(strings.Split(string(out), "\n")), []string{"PWD=" + string(filepath.Separator)}; !slices.Equal(got, want) {
		t.Errorf("PWD entries = %q, want %q", got, want)
	}
}

// pwdEntries returns the PWD entries of an environment.
func pwdEntries(env []string) []string {
	var out []string
	for _, kv := range env {
		if strings.HasPrefix(kv, "PWD=") {
			out = append(out, kv)
		}
	}
	return out
}

// TestDiffRendererFailures checks that a renderer that exits with an error
// names the first line of what it wrote to its standard error, and that a
// program that is missing is an error from the start.
func TestDiffRendererFailures(t *testing.T) {
	f := rendererScript(t, "cat >/dev/null\necho 'bad option' >&2\necho 'more' >&2\nexit 2\n", nil, nil)
	if _, _, err := f.Run(t.Context(), []byte("x\n"), DiffRendererRun{}); err == nil || !strings.Contains(err.Error(), "bad option") || strings.Contains(err.Error(), "more") {
		t.Errorf("error %v, want the first line of the standard error", err)
	}
	missing := NewDiffRenderer(config.DiffRenderer{Command: []string{filepath.Join(t.TempDir(), "nope")}})
	if missing.Err == nil || !strings.Contains(missing.Err.Error(), "[diff_renderer].command") || !missing.Configured() {
		t.Errorf("a missing program must be an error that names the option: %v", missing.Err)
	}
	if _, _, err := missing.Run(t.Context(), nil, DiffRendererRun{}); err == nil {
		t.Error("a missing program must not run")
	}
	if none := NewDiffRenderer(config.DiffRenderer{}); none.Configured() || none.Err != nil {
		t.Errorf("without a command, no renderer is configured: %+v", none)
	}
}

// TestDiffRendererStopsAtTheDeadline checks that a renderer that does not end
// is stopped when its context ends.
func TestDiffRendererStopsAtTheDeadline(t *testing.T) {
	f := rendererScript(t, "exec sleep 30\n", nil, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, _, err := f.Run(ctx, []byte("x\n"), DiffRendererRun{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a renderer stopped at the deadline must fail with the error of its context: %v", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("the renderer ran for %v after a deadline of 200 ms", d)
	}
}

// TestDiffRendererOutputIsLimited checks that output beyond the limit is
// dropped, with the line that the limit cut, and reported.
func TestDiffRendererOutputIsLimited(t *testing.T) {
	// 100 bytes a line, more lines than the limit holds.
	line := strings.Repeat("x", 99)
	f := rendererScript(t, "cat >/dev/null\ni=0\nwhile [ $i -lt 400 ]; do echo "+line+"; i=$((i+1)); done\n", nil, nil)
	f.maxOutput = 10_050
	out, cut, err := f.Run(t.Context(), nil, DiffRendererRun{})
	if err != nil || !cut || len(out) != 10_000 || !bytes.HasSuffix(out, []byte(line+"\n")) {
		t.Errorf("%d bytes, cut %v, error %v; want 100 whole lines and the cut reported", len(out), cut, err)
	}
}

// TestDiffRendererKillsItsProcessGroupAtTheDeadline checks that a deadline
// ends the children of a renderer too, such as those of a wrapper script,
// not only the renderer (ADR 0106).
func TestDiffRendererKillsItsProcessGroupAtTheDeadline(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	f := rendererScript(t, "sleep 30 &\necho $! > "+pidFile+"\nwait\n", nil, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, _, err := f.Run(ctx, []byte("x\n"), DiffRendererRun{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	pid := tu.ReadPID(t, pidFile)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if !tu.Gone(pid, 2*time.Second) {
		t.Errorf("the child %d of the renderer survived the deadline", pid)
	}
}

// TestDiffRendererOutputSurvivesABackgroundChild checks that a renderer that
// exits successfully keeps its output while a child it left behind holds
// its standard output open.
func TestDiffRendererOutputSurvivesABackgroundChild(t *testing.T) {
	old := rendererWaitDelay
	rendererWaitDelay = 100 * time.Millisecond
	t.Cleanup(func() { rendererWaitDelay = old })
	f := rendererScript(t, "cat\nsleep 5 &\n", nil, nil)
	out, _, err := f.Run(t.Context(), []byte("+a\n"), DiffRendererRun{})
	if err != nil || string(out) != "+a\n" {
		t.Fatalf("output %q, error %v", out, err)
	}
}
