package launcher

import (
	"net/url"
	"regexp"
	"strings"
)

// Host returns the host of the web address of a remote, in lower case, or
// "" if the remote has none. SSH host aliases are not resolved.
func Host(remote string) string {
	web, ok := BrowserURL(remote)
	if !ok {
		return ""
	}
	u, err := url.Parse(web)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// BrowserURL converts a remote URL to the web address of the repository.
// HTTP and HTTPS remotes keep their scheme and port, since a forge served
// over HTTP has no HTTPS address, and lose credentials and a ".git" suffix.
// SSH remotes become HTTPS with the same host and repository path, without
// the SSH user or port.
func BrowserURL(remote string) (string, bool) {
	remote = strings.TrimSpace(remote)
	var host, path string
	switch {
	case transportHelper.MatchString(remote):
		// The address is for the helper, such as a command for ext::, and
		// would otherwise be read as scp syntax.
		return "", false
	case strings.HasPrefix(remote, "https://") || strings.HasPrefix(remote, "http://"):
		u, err := url.Parse(remote)
		if err != nil || u.Host == "" {
			return "", false
		}
		u.User = nil
		// A query or fragment would precede the path of {commit_url}.
		u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = "", false, "", ""
		u.Path = strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), ".git")
		return u.String(), true
	case strings.HasPrefix(remote, "ssh://"):
		u, err := url.Parse(remote)
		if err != nil {
			return "", false
		}
		host, path = u.Hostname(), u.Path
	case strings.Contains(remote, ":") && !strings.Contains(remote, "://"):
		// scp-like syntax: [user@]host:path
		hostPart, p, _ := strings.Cut(remote, ":")
		if i := strings.LastIndexByte(hostPart, '@'); i >= 0 {
			hostPart = hostPart[i+1:]
		}
		host, path = hostPart, p
	default:
		return "", false
	}
	host = strings.ToLower(host)
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	u, err := url.Parse("https://" + host)
	if err != nil || u.Host != host || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if path == "" {
		return "", false
	}
	u.Path = "/" + path
	return u.String(), true
}

// transportHelper matches a remote of a remote helper, <transport>::<address>,
// with the transport names that Git accepts.
var transportHelper = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+.-]*::`)

// CommitURL returns the web page of a commit on the host of a remote, with
// the path that GitHub, GitLab, and Gitea use.
func CommitURL(remote, commit string) (string, bool) {
	u, ok := BrowserURL(remote)
	if !ok {
		return "", false
	}
	return u + "/commit/" + commit, true
}
