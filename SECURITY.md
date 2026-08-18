# Security Policy

mad-dash executes user-authored queries against external databases and issues embed
tokens to third-party pages — security reports get priority attention.

## Reporting a vulnerability

**Please do not open a public issue for security problems.**

Report privately, either way:

- GitHub: **Security → Report a vulnerability** (private advisory) on this repository
- Email: **dev@axonsoul.com** (subject prefix `[mad-dash security]`)

Include what you can: affected endpoint/component, reproduction steps or PoC, and
impact as you understand it. You'll get an acknowledgment within **72 hours** and a
status update at least weekly until resolution. Please give us a reasonable window to
ship a fix before public disclosure — we'll credit you in the release notes unless you
prefer otherwise.

Especially interesting areas: the SQL guard and expression compiler (anything that
makes the server execute non-SELECT statements or reach data across organizations),
embed token scoping (escaping locked params, cross-dashboard access, isolation between
`/api/v1`, `/api/embed/v1` and the anonymous `/api/public/v1`), the assistants' tool
surfaces (prompt injection that changes *which rows* are queried, not just the wording),
SSRF via data source configuration, and credential handling.

## Supported versions

mad-dash is in beta (pre-1.0). Security fixes land on the latest release only:

| Version | Supported |
|---|---|
| latest 0.x release | ✅ |
| older 0.x releases | ❌ — upgrade to latest |

Once 1.0 ships, this table will widen to the current and previous minor series.

## Hardening your deployment

See the production notes in [docs/self-hosting.md](docs/self-hosting.md): HTTPS,
read-only database roles, `MD_BLOCK_PRIVATE_NETWORKS`, `MD_SQLITE_ROOT`, and embed
secret rotation.
