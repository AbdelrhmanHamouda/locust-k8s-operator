# Security Policy

## Supported Versions

| Version | Supported          |
| ------- | ------------------ |
| 2.x     | :white_check_mark: |
| 1.x     | :x:                |

Version 1.x (Java operator) is no longer maintained. Please upgrade to version 2.x (Go operator) to receive security updates.

## Reporting a Vulnerability

### Preferred Method: GitHub Security Advisories

Please report vulnerabilities through [GitHub Security Advisories](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/security/advisories/new), so that they can be discussed and fixed in private before disclosure.

### Alternative: Private Email

If you prefer email or cannot use GitHub Security Advisories, please contact the project maintainers directly. You can find maintainer contact information in the project's GitHub repository.

### What to Include

1. A description of the vulnerability
2. What an attacker could achieve with it
3. Steps to reproduce it
4. The affected versions
5. Your ideas for a fix, if you have any

### Response Timeline

- **Initial response**: Within 48 hours of report
- **Status update**: Within 7 days with assessment and next steps
- **Fix**: Depends on severity, see [CVE Remediation](#cve-remediation)

## Scope

Security reports should relate to:

- The operator's Go code (controller logic, webhook validation, resource management)
- The Helm chart (RBAC, security contexts, defaults)
- CI/CD pipeline security (supply chain, artifact integrity)
- Dependencies (Go modules, container base images)

Out of scope:

- Issues in Locust itself (report to [locustio/locust](https://github.com/locustio/locust))
- Issues in Kubernetes core (report to [kubernetes/kubernetes](https://github.com/kubernetes/kubernetes))
- General usage questions (use GitHub Discussions or Issues)

## Disclosure Policy

Once a security fix is released:

1. We will publish a GitHub Security Advisory with details
2. The advisory will be linked in release notes
3. Credit will be given to the reporter (unless anonymity is requested)
4. CVE assignment will be requested for critical or high-severity issues

We allow time for users to update before full public disclosure.

## Vulnerability Scanning & CVE Management

### Automated Security Scanning

- **Pull requests**: Trivy scans the operator image built in CI. A CRITICAL or HIGH vulnerability blocks the pull request
- **Every day at 6 AM UTC**: Trivy scans the published `latest` image and opens a GitHub issue for new vulnerabilities
- **Every week**: Dependabot updates Go modules, Docker base images and GitHub Actions

The results of the scans are in the [GitHub Security tab](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/security/code-scanning).

### CVE Remediation

We assess a new CVE within 24 hours, and check whether it can be exploited in the operator. The fix depends on the severity:

| Severity | Fix |
| -------- | --- |
| CRITICAL | Within 48 hours |
| HIGH | Within 7 days |
| MEDIUM | Within 30 days |
| LOW | In the next regular release |

The fix is a new release of the image and the chart. The release notes mention it.

### Base Image

Release images are built with [ko](https://ko.build/) on `cgr.dev/chainguard/static`, which is set in `.ko.yaml`. The base isn't pinned to a digest, so each release picks up the current one. If the daily scan finds a vulnerability in the base of a published image, a new release fixes it once the base has the fix.

The `Dockerfile` is only for local builds. It uses `gcr.io/distroless/static:nonroot`, also without a digest.

### False Positive Management

If a reported vulnerability is a false positive or does not affect our usage, we add it to `.trivyignore` with the reason and a review date, typically 3 to 6 months later.

### Verifying Security Status

To scan the published image yourself:

```bash
trivy image lotest/locust-k8s-operator:latest --severity CRITICAL,HIGH
```
