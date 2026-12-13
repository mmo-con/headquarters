package git

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mmo-con/headquarters/internal/domain"
)

// inspectConfigPattern selects the configuration that the inspection reads
// with one process: the remote URLs, the filters, and which changes of
// submodules git status ignores. It matches every key below filter, and
// parseInspectConfig selects the clean filters: the name of a driver can be
// empty or, in a UTF-8 locale, contain bytes that no pattern matches, and a
// driver that is not found would run (ADR 0031).
const inspectConfigPattern = `^(remote\..+\.url$|filter\.|submodule\..+\.ignore$|diff\.ignoresubmodules$)`

// repositoryConfig is the configuration that the inspection reads.
type repositoryConfig struct {
	remotes []domain.Remote
	// filters are the filter drivers with a clean command or a process
	// that the configuration of the repository defines, as opposed to the
	// user's or the system's configuration (ADR 0021).
	filters []string
	// ignore is submodule.<name>.ignore by name, and ignoreDefault
	// diff.ignoreSubmodules.
	ignore        map[string]string
	ignoreDefault string
}

// parseInspectConfig parses the output of
// "git config -z --show-scope --get-regexp <inspectConfigPattern>". Each
// entry is the scope and "key\nvalue", both terminated by NUL.
func parseInspectConfig(out []byte) (repositoryConfig, error) {
	var cfg repositoryConfig
	fields := strings.Split(string(out), "\x00")
	if len(fields) > 0 && fields[len(fields)-1] == "" {
		fields = fields[:len(fields)-1]
	}
	if len(fields)%2 != 0 {
		return repositoryConfig{}, fmt.Errorf("unexpected git config output %q", out)
	}
	var remotes []string
	for i := 0; i < len(fields); i += 2 {
		scope, entry := fields[i], fields[i+1]
		key, value, _ := strings.Cut(entry, "\n")
		lower := strings.ToLower(key)
		switch {
		case lower == "diff.ignoresubmodules":
			cfg.ignoreDefault = value
			continue
		case strings.HasPrefix(lower, "submodule."):
			if cfg.ignore == nil {
				cfg.ignore = map[string]string{}
			}
			// A later scope overrides an earlier one.
			cfg.ignore[key[len("submodule."):strings.LastIndexByte(key, '.')]] = value
			continue
		case !strings.HasPrefix(lower, "filter."):
			remotes = append(remotes, entry)
			continue
		}
		switch scope {
		case "system", "global", "command":
			continue
		}
		// A key without the name of a driver, such as filter.clean, has no
		// second dot and defines no filter.
		rest := key[len("filter."):]
		dot := strings.LastIndexByte(rest, '.')
		if dot < 0 {
			continue
		}
		switch strings.ToLower(rest[dot+1:]) {
		case "clean", "process":
		default:
			continue
		}
		name := rest[:dot]
		if !slices.Contains(cfg.filters, name) {
			cfg.filters = append(cfg.filters, name)
		}
	}
	cfg.remotes = parseRemotes(remotes)
	return cfg, nil
}

// disableFilters returns the options that disable the filter drivers of
// the repository configuration: an empty command is no filter, and a filter
// that is not required lets Git use the file as it is.
func disableFilters(filters []string) ([]string, error) {
	var args []string
	for _, name := range filters {
		if strings.Contains(name, "=") {
			return nil, fmt.Errorf("filter %q of the repository configuration cannot be disabled", name)
		}
		p := "filter." + name + "."
		args = append(args, "-c", p+"clean=", "-c", p+"process=", "-c", p+"required=false")
	}
	return args, nil
}

// parseRemotes parses "key\nvalue" entries of remote URLs in the order of
// the configuration.
func parseRemotes(entries []string) []domain.Remote {
	var remotes []domain.Remote
	for _, entry := range entries {
		key, value, _ := strings.Cut(entry, "\n")
		lower := strings.ToLower(key)
		if !strings.HasPrefix(lower, "remote.") || !strings.HasSuffix(lower, ".url") {
			continue
		}
		name := key[len("remote.") : len(key)-len(".url")]
		dup := false
		for i := range remotes {
			if remotes[i].Name == name {
				dup = true // multiple url values: keep the first, as git remote get-url does
			}
		}
		if !dup {
			remotes = append(remotes, domain.Remote{Name: name, URL: value})
		}
	}
	return remotes
}
