# Security Policy

## Supported Versions

Security fixes are intended for the latest released version of headquarters.
Older versions may not receive security updates.

## Reporting a Vulnerability

Please report suspected security vulnerabilities privately through
[GitHub Security Advisories](https://github.com/mmo-con/headquarters/security/advisories/new).

Do not disclose vulnerabilities in public issues, discussions, or pull requests
before the maintainers have had an opportunity to investigate.

Please include, where possible:

- The affected headquarters version and operating system.
- A description of the vulnerability and its potential impact.
- Steps to reproduce, preferably with a minimal example.
- Any relevant configuration or logs, with credentials and sensitive data removed.

The maintainers will review the report and coordinate further investigation
and disclosure with you. Response and resolution times may vary.

## Dependencies

CI checks the code with govulncheck on every change and daily, using the
newest stable Go release that also builds the release archives. Dependabot
proposes dependency updates. A vulnerability that affects headquarters is
fixed in a patch release; see
[ADR 0014](docs/adr/0014-dependency-security-and-go-toolchain.md).

## Security Considerations

headquarters invokes the installed Git CLI and uses your Git configuration,
credential helpers, and SSH configuration. It can also launch configured
external programs. Use trusted repositories, configuration files, and tools.

Inspecting a repository runs no program that the repository's configuration
names: background Git processes disable `core.fsmonitor` and signature
verification, and `git status` disables the clean filters that the
configuration of the repository and of its submodules defines. Reading
never contacts a server, also not for objects that a partial clone lacks.
Fetching, the safe update, the branch cleanup, the diff of a
changed file in the detail panel, the Git client, and launchers still use
the repository's configuration, for example
`core.sshCommand`, merge drivers, filters, or hooks; see
[ADR 0082](docs/adr/0082-untrusted-repository-configuration.md).

Release archives are accompanied by SHA-256 checksums. These checksums are
published alongside the archives and are not independent signatures.
