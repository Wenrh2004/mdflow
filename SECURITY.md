# Security Policy

## Supported versions

No release is tagged yet. v0.1.0 is the upcoming first release, described in
[CHANGELOG.md](CHANGELOG.md). Until that tag exists, there is no supported
version to patch.

After v0.1.0 is tagged, security fixes target the latest release. The
[v0.x API stability](README.md#api-stability-v0x) rule allows exported-API
changes in any v0 release, so a fix may ship in the next v0 tag rather than
as a guaranteed patch of every earlier v0 tag.

## Reporting a vulnerability

Report a suspected vulnerability through GitHub private vulnerability
reporting. That channel is available for
[Wenrh2004/mdflow](https://github.com/Wenrh2004/mdflow):

<https://github.com/Wenrh2004/mdflow/security/advisories/new>

There are no published security advisories. The maintainer has not published
an email address or any other private contact. This file does not invent one.

Do not open a public GitHub issue, discussion, or pull request for a suspected
vulnerability.

Include:

- the module path (`github.com/Wenrh2004/mdflow`, `.../all`, or
  `.../extension/<name>`)
- the version or commit
- a minimal input
- the impact, such as cross-site scripting, denial of service, or an
  information leak
- whether the parser was built with `WithSafeLinks`, `WithURLPolicy`,
  `rawhtml.WithUnsafeHTML`, or `rawhtml.WithFilteredHTML`

Raw HTML is escaped in the default profile. Link and image destinations are
not scheme-filtered unless the caller opts in. A report about untrusted
Markdown should say which of those options was set.
