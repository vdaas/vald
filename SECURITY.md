# Security Policy

## Supported Versions

Security updates are provided for the two most recent Vald minor release series:

| Version | Supported          |
| ------- | ------------------ |
| v1.8.x  | :white_check_mark: |
| v1.7.x  | :white_check_mark: |
| < v1.7  | :x:                |

## Reporting a Vulnerability

Do **not** open public GitHub issues, pull requests, or public Slack threads for security vulnerabilities.

Please report suspected vulnerabilities confidentially through **GitHub Private Vulnerability Reporting**:

- <https://github.com/vdaas/vald/security/advisories/new>

If you cannot use GitHub Private Vulnerability Reporting, email `vald@vdaas.org` with the prefix `[SECURITY]` in the subject line.

When submitting a report, please include:

- A clear description of the vulnerability and affected components or versions.
- Minimal reproduction steps, proof-of-concept, or failing test case.
- Configuration details or deployment topology relevant to exploitation.
- Any suggested mitigations or patches, if available.

## Response & Disclosure Process

- **Acknowledgment:** Within 72 hours of receipt.
- **Initial Triage & Severity Assessment:** Within 7 days, using CVSS where applicable.
- **Coordinated Disclosure Window:** We target a 90-day coordinated disclosure timeline and coordinate CVE / GitHub Security Advisory (GHSA) publication with the reporter once fixes are released for supported versions.
- **Credit:** With the reporter's permission, we acknowledge researchers in the published GitHub Security Advisory and release notes.

## Security Update & Dependency Policy

- Upon confirming a vulnerability, maintainers prepare fixes in private security advisories, publish patched releases for supported minor series, and issue a GHSA / CVE as appropriate.
- Dependencies across Go and Rust are continuously scanned via `govulncheck`, OSV-Scanner, CodeQL, Trivy, OpenSSF Scorecard, and `cargo-audit`, and updated via Renovate.

## Verifying Releases & Artifacts

All official releases provide signed Git tags, `SHA256SUMS.txt`, keyless Cosign `.sigstore.json` signature bundles, container image signatures, and SLSA build provenance attestations.

### Binary archives

```bash
sha256sum -c SHA256SUMS.txt

cosign verify-blob \
  --bundle "<asset>.sigstore.json" \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  --certificate-identity-regexp "^https://github\\.com/vdaas/vald/\\.github/workflows/build-binaries\\.yaml@refs/tags/.*$" \
  "<asset>"

gh attestation verify "<asset>" \
  --repo vdaas/vald \
  --signer-workflow "vdaas/vald/.github/workflows/build-binaries.yaml"
```

### Container images

```bash
cosign verify \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  --certificate-identity-regexp "^https://github\\.com/vdaas/vald/\\.github/workflows/_docker-image-sign\\.yaml@refs/tags/.*$" \
  "ghcr.io/vdaas/vald/<image>:<tag>"

gh attestation verify "oci://ghcr.io/vdaas/vald/<image>:<tag>" \
  --repo vdaas/vald \
  --signer-workflow "vdaas/vald/.github/workflows/_docker-image-sign.yaml"
```
