# Security policy

## Supported versions

miniblue is developed on the `main` branch. Security fixes apply only to `main` and the next tagged release.

| Version | Supported |
| --- | --- |
| `main` and latest release | Yes |
| Older commits and tags | No |

## Reporting a vulnerability

Do not report security vulnerabilities through public GitHub issues.

Report vulnerabilities privately through GitHub Private Vulnerability Reporting:

1. Open the repository **Security** tab.
2. Select **Advisories** and then **Report a vulnerability**.
3. Include a clear description of the issue, reproduction steps or proof of concept, and potential impact.

If Private Vulnerability Reporting is unavailable, reach out to the repository maintainer through their GitHub profile `@kewalaka`.

## Response expectations

This is an open-source project maintained on a best-effort basis:

- **Acknowledgement.** We aim to acknowledge reports within 7 days.
- **Remediation.** Confirmed issues are triaged and patched on `main` as soon as practical, with credit given in the advisory if desired.

## Scope notes

miniblue is a local development and testing emulator and is not intended to be exposed to untrusted networks. Security concerns in scope include unintended network exposure, container execution boundaries, and keeping mock tokens distinct from real Azure credentials. Report vulnerabilities in upstream dependencies such as Go packages or container base images to their respective maintainers.
