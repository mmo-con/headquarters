package git

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mmo-con/headquarters/internal/domain"
)

// repositoryConfig is the configuration that the inspection reads.
type repositoryConfig struct {
	remotes []domain.Remote
	// filters are the filter drivers with a clean command or a process
	// that the configuration of the repository defines, as opposed to the
	// user's or the system's configuration (ADR 0082).
	filters []string
	// ignore is submodule.<name>.ignore by name, and ignoreDefault
	// diff.ignoreSubmodules.
	ignore        map[string]string
	ignoreDefault string
}

// parseInspectConfig parses the output of "git config -z --show-scope
// --list" and selects the remote URLs, the filters, and which changes of
// submodules git status ignores. Each entry is the scope and "key\nvalue",
// both terminated by NUL. An error does not quote the output, which can
// contain credentials.
func parseInspectConfig(out []byte) (repositoryConfig, error) {
	var cfg repositoryConfig
	fields := strings.Split(string(out), "\x00")
	if len(fields) > 0 && fields[len(fields)-1] == "" {
		fields = fields[:len(fields)-1]
	}
	if len(fields)%2 != 0 {
		return repositoryConfig{}, errors.New("unexpected git config output")
	}
	for i := 0; i < len(fields); i += 2 {
		scope, entry := fields[i], fields[i+1]
		key, value, _ := strings.Cut(entry, "\n")
		section, name, variable := splitConfigKey(key)
		switch section + "." + variable {
		case "diff.ignoresubmodules":
			cfg.ignoreDefault = value
		case "submodule.ignore":
			if cfg.ignore == nil {
				cfg.ignore = map[string]string{}
			}
			// A later scope overrides an earlier one.
			cfg.ignore[name] = value
		case "remote.url":
			// Of multiple url values, keep the first, as git remote get-url
			// does.
			if name != "" && !slices.ContainsFunc(cfg.remotes, func(r domain.Remote) bool { return r.Name == name }) {
				cfg.remotes = append(cfg.remotes, domain.Remote{Name: name, URL: value})
			}
		case "filter.clean", "filter.process":
			switch scope {
			case "system", "global", "command":
				continue
			}
			// The name can be empty. A key without a name, such as
			// filter.clean, defines no filter, and disabling one with an
			// empty name does no harm.
			if !slices.Contains(cfg.filters, name) {
				cfg.filters = append(cfg.filters, name)
			}
		}
	}
	return cfg, nil
}

// splitConfigKey splits a configuration key into its section and variable,
// in lower case, and the name between them, which is "" without one. Only
// the name can contain further dots.
func splitConfigKey(key string) (section, name, variable string) {
	first, last := strings.IndexByte(key, '.'), strings.LastIndexByte(key, '.')
	if first < 0 {
		return strings.ToLower(key), "", ""
	}
	if first < last {
		name = key[first+1 : last]
	}
	return strings.ToLower(key[:first]), name, strings.ToLower(key[last+1:])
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
