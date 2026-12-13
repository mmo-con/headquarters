# ADR 0063: Launchers for the hosts of repositories

Status: Accepted

## Context

Launchers for forge CLIs, such as `gh pr view --web` or
`glab mr view --web`, were offered for every repository, also where they
cannot work: `gh` fails in a repository on GitLab. A collection on
several forges needed one launcher and one key per forge for the same
task, and the user had to remember which forge a repository is on. Forge
state is deliberately left to such launchers
([ADR 0060](0060-reading-in-headquarters-acting-in-the-git-client.md)),
so they should fit the forge of the repository.

## Decision

This record amends [ADR 0051](0051-launchers-and-keys-in-menus.md).

A launcher may list `hosts`. It is offered only for a repository whose
primary remote has a web address on one of them; the host is that of
`{web_url}`, compared without regard to case. A repository without a
remote or without a web address gets no launcher with `hosts`. SSH host
aliases from `~/.ssh/config` are not resolved, as for `{web_url}`, so an
alias such as `github-work` for a second account is listed in `hosts`
itself. A launcher without `hosts` is offered everywhere, as before. An
empty host name is a configuration error, and so is an empty list
([ADR 0072](0072-consistency-of-the-configuration.md)).

Keys stay unique among the launchers that one menu can offer. Two
launchers may share a key only if both list `hosts` and no host is in
both lists; otherwise the configuration is rejected, and the message
names the shared host. The menu of a repository on one host then offers
at most one of them, and its key starts that one.

## Consequences

- One key, such as `p` for the pull or merge request of the branch, works
  for repositories on GitHub and on GitLab.
- A launcher limited to hosts disappears from the menu of other
  repositories instead of naming a reason; a repository whose primary
  remote is on an unlisted host, such as a mirror, does not offer it.
- The host comes from the primary remote; a fork whose upstream is on
  another forge is matched by its own remote.
