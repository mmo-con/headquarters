package launcher

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mmo-con/headquarters/internal/config"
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
		"http://example.com/x/y/":                                      "https://example.com/x/y",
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
		Path:      "/ws/repo",
		Workspace: "/ws",
		WebURL:    "https://example.com/api",
		Commit:    "abc123",
		CommitURL: "https://example.com/api/commit/abc123",
		Branch:    "feature/x",
		Remote:    "origin",
		Upstream:  "origin/feature/x",
	}
	got := ExpandArgs([]string{"{path}", "--dir={path}", "{workspace}", "{web_url}", "{commit}", "{commit_url}", "{branch}",
		"--head={branch}", "{remote}", "{upstream}", "."}, v)
	want := "/ws/repo --dir={path} /ws https://example.com/api abc123 https://example.com/api/commit/abc123 feature/x " +
		"--head={branch} origin origin/feature/x ."
	if strings.Join(got, " ") != want {
		t.Fatalf("got %v", got)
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
	if err := l.Start(Values{Path: repo, WebURL: "https://example.com/api"}); err != nil {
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

func TestCommitURL(t *testing.T) {
	id := strings.Repeat("a", 40)
	if got, ok := CommitURL("git@github.com:example/api.git", id); !ok || got != "https://github.com/example/api/commit/"+id {
		t.Errorf("got %q %v", got, ok)
	}
	if _, ok := CommitURL("/srv/git/api.git", id); ok {
		t.Error("a local remote has no commit page")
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
	lg := NewGitClient(config.GitClient{Command: exe, Args: []string{"--debug"}, Enabled: true}, "")
	if !lg.Available() {
		t.Fatal(lg.Err)
	}
	cmd := lg.Command(repo, "", "")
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
	const id = "0123456789abcdef0123456789abcdef01234567"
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
		{"lazygit files", config.GitClient{Command: "lazygit", Args: []string{"-sm", "half"}}, config.ContextFiles, []string{"status", "-sm", "half"}},
		{"lazygit by path", config.GitClient{Command: filepath.Join(dir, "lazygit"), Args: []string{}}, config.ContextCommit, []string{"log"}},
		{"lazygit branch", config.GitClient{Command: "lazygit"}, config.ContextBranch, []string{"branch"}},
		{"tig files", config.GitClient{Command: "tig"}, config.ContextFiles, []string{"status"}},
		{"tig commit", config.GitClient{Command: "tig", Args: []string{"--all"}}, config.ContextCommit, []string{"show", id, "--all"}},
		{"tig branch", config.GitClient{Command: "tig"}, config.ContextBranch, []string{"refs"}},
		{"table", config.GitClient{Command: "tig", Args: []string{"--all"}}, "", []string{"--all"}},
		{"other client", config.GitClient{Command: "gitui"}, config.ContextCommit, []string{}},
		{"wrapper of lazygit", config.GitClient{Command: "lazygit-wrapper"}, config.ContextFiles, []string{}},
		{"configured", config.GitClient{Command: "gitui", ContextArgs: map[string][]string{config.ContextCommit: {"x{commit}", "{commit}"}}}, config.ContextCommit, []string{"x{commit}", id}},
		{"configured replaces the preset", config.GitClient{Command: "lazygit", ContextArgs: map[string][]string{config.ContextFiles: {"log"}}}, config.ContextFiles, []string{"log"}},
		{"empty turns the preset off", config.GitClient{Command: "lazygit", ContextArgs: map[string][]string{config.ContextBranch: {}}}, config.ContextBranch, []string{}},
		{"other contexts keep the preset", config.GitClient{Command: "lazygit", ContextArgs: map[string][]string{config.ContextBranch: {}}}, config.ContextFiles, []string{"status"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.cfg.Enabled = true
			c := NewGitClient(tt.cfg, "")
			if !c.Available() {
				t.Fatal(c.Err)
			}
			if got := c.Command("/repo", tt.context, id).Args[1:]; !slices.Equal(got, tt.want) {
				t.Errorf("arguments = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGitClientUnavailable(t *testing.T) {
	c := NewGitClient(config.GitClient{Command: "definitely-not-installed-xyz", Enabled: true}, "/cfg/config.toml")
	if c.Available() || !strings.Contains(c.Err.Error(), "definitely-not-installed-xyz") ||
		!strings.Contains(c.Err.Error(), "[git_client].command in /cfg/config.toml") {
		t.Fatalf("err = %v", c.Err)
	}
	if strings.Contains(c.Err.Error(), "lazygit") {
		t.Errorf("a missing client must not be called lazygit: %v", c.Err)
	}
	disabled := NewGitClient(config.GitClient{Command: "sh", Enabled: false}, "")
	if disabled.Available() || !strings.Contains(disabled.Err.Error(), "[git_client].enabled") ||
		strings.Contains(disabled.Err.Error(), "lazygit") {
		t.Fatalf("disabled client: %v", disabled.Err)
	}
	if _, err := Resolve(t.TempDir()); err == nil {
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
	_ = ls[0].Command(Values{Path: repo, Workspace: repo}).Run()
	data, _ := os.ReadFile(out)
	if !strings.HasSuffix(strings.TrimSpace(string(data)), repo) {
		t.Fatalf("output: %q", data)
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
