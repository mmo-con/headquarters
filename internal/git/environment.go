package git

import (
	"os"
	"slices"
	"strings"
)

// redirectingVars override -C and would redirect every command to the same
// repository if they were inherited.
var redirectingVars = []string{
	"GIT_DIR",
	"GIT_WORK_TREE",
	"GIT_INDEX_FILE",
	"GIT_COMMON_DIR",
	"GIT_OBJECT_DIRECTORY",
	"GIT_NAMESPACE",
}

// RedirectingVariables returns the names of the environment variables that
// name a repository to Git, for a shell command that has to unset them
// because Git starts it: Git sets GIT_DIR for its pager, for example in a
// linked worktree.
func RedirectingVariables() []string { return slices.Clone(redirectingVars) }

// sanitizedEnvironment returns the process environment without
// repository-redirecting GIT_* variables. It is the environment of every
// child process; one that starts in a directory of its own gets
// SanitizedEnvironmentIn.
func sanitizedEnvironment() []string {
	return sanitize(os.Environ())
}

// SanitizedEnvironmentIn returns sanitizedEnvironment for a child process
// that starts in dir, with PWD naming dir. os/exec updates PWD only for a
// child that inherits the whole environment, so the inherited PWD would
// name the directory headquarters was started in, and a program that trusts
// PWD, such as yazi, would start there.
func SanitizedEnvironmentIn(dir string) []string {
	env := slices.DeleteFunc(sanitizedEnvironment(), func(kv string) bool {
		return strings.HasPrefix(kv, "PWD=")
	})
	return append(env, "PWD="+dir)
}

func sanitize(env []string) []string {
	out := make([]string, 0, len(env))
outer:
	for _, kv := range env {
		for _, name := range redirectingVars {
			if strings.HasPrefix(kv, name+"=") {
				continue outer
			}
		}
		out = append(out, kv)
	}
	return out
}

// backgroundEnvironment returns the environment for non-interactive Git
// processes that run while the TUI owns the terminal. A command that only
// reads takes no optional locks and never contacts a server: in a partial
// clone, Git would fetch a missing object from the promisor remote with the
// transport of the repository configuration (ADR 0012, ADR 0082). An empty
// GIT_ALLOW_PROTOCOL forbids every transport in every supported Git version;
// GIT_NO_LAZY_FETCH, which Git 2.44 honors, does not even try the fetch.
func backgroundEnvironment(a access) []string {
	env := withOverrides(sanitizedEnvironment(), map[string]string{
		"GIT_TERMINAL_PROMPT": "0",
		"GIT_PAGER":           "cat",
		"PAGER":               "cat",
		"GIT_EDITOR":          "true",
		"GIT_SEQUENCE_EDITOR": "true",
	})
	if a == reads {
		env = withOverrides(env, map[string]string{
			"GIT_OPTIONAL_LOCKS": "0",
			"GIT_NO_LAZY_FETCH":  "1",
			"GIT_ALLOW_PROTOCOL": "",
		})
	}
	return env
}

func withOverrides(env []string, overrides map[string]string) []string {
	out := make([]string, 0, len(env)+len(overrides))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if _, ok := overrides[name]; ok {
			continue
		}
		out = append(out, kv)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}
