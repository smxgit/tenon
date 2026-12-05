# Security policy

Tenon is secure by default: a weakness in its protections affects every
application built with it. Thank you for reporting one privately.

## Supported versions

Tenon is before 1.0. Fixes go into the latest minor release only: update
to it to receive them.

| Version | Supported |
| --- | --- |
| latest minor (v0.x) | yes |
| older | no |

Starters (`starters/*`) follow the same rule with their own tags.

## Reporting a vulnerability

Do not open a public issue, pull request or discussion.

Use GitHub's private reporting: the **Security** tab of this repository,
then **Report a vulnerability**. The report stays visible to the
maintainers only.

Please include:

- the affected package and version (or commit);
- what an attacker can do, and under which configuration;
- the steps or a minimal program that reproduces it.

## What happens next

- An acknowledgement within 7 days.
- An assessment, and a fix or a mitigation, as soon as possible; the
  report is kept updated on the progress.
- A release with the fix, then a GitHub security advisory that credits
  you, unless you prefer not to be named. Please keep the issue private
  until the advisory is published.

## Scope

In scope: the root module, `cmd/tenon` and the starters in this
repository, including insecure defaults (a protection that is off
without an explicit option is a vulnerability).

Out of scope: `examples/`, which are demonstrations, and weaknesses of
an application's own code or configuration that Tenon does not cause.
Vulnerabilities in Go itself go to the Go security team
(https://go.dev/security/policy).
