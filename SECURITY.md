# Security Policy

## Supported Versions

Only the latest release gets security fixes. Please update before you report a problem.

## Reporting a Vulnerability

Please do not open a public issue for security problems. Use
[Report a vulnerability](https://github.com/NixieSterling/drahtzieher/security/advisories/new)
instead. Only the maintainer can see your report.

Please include:

- the version of the app, the Android version and the phone
- what happens, and what an attacker could do with it
- the steps to reproduce it

Never send private keys, complete WireGuard configurations or packet captures with
personal data.

This is a hobby project, so there is no guaranteed response time and no bug bounty. You
can usually expect a first answer within two weeks. If the problem is confirmed, it is
fixed in a new release and described in a security advisory. You are credited there if
you like. If it is not considered a vulnerability, you get an explanation.

## Known Limits

These are documented in the [user guide](docs/guide.md) and are not vulnerabilities:

- Packet captures are not encrypted.
- Those who know the password of a Wi-Fi can copy it and trigger its profile.
- DNS queries do not follow the rules for single apps.
