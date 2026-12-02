# OpenSSF Best Practices & Scorecard Compliance

Vald aligns with the [OpenSSF Best Practices Badge](https://www.bestpractices.dev/en/projects/8059) (Project `#8059`) and [OpenSSF Scorecard](https://scorecard.dev/) guidelines.

## Criteria Mapping

| Area                       | Control                                                               | Implementation in `vdaas/vald`                                                                                           |
| -------------------------- | --------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| License & Legal            | OSI-approved Apache 2.0 license                                       | [LICENSE](./../../LICENSE), enforced via `make license`                                                                  |
| Governance & Ownership     | Documented governance, maintainers, and review ownership              | [`GOVERNANCE.md`](./../../GOVERNANCE.md), [`MAINTAINERS.md`](./../../MAINTAINERS.md), `.github/CODEOWNERS`               |
| Vulnerability Disclosure   | Private vulnerability reporting, SLAs, 90-day disclosure              | [`SECURITY.md`](./../../SECURITY.md), `.github/ISSUE_TEMPLATE/config.yml`, [`CONTRIBUTING.md`](./../../CONTRIBUTING.md)  |
| Workflow Hardening         | Top-level `permissions: {}` and SHA-pinned GitHub Actions             | Enforced by `make options/check`, `make workflow/lint`, and `ghalint`                                                    |
| Dependency Pinning         | Digest-pinned external container images & automated updates           | [`hack/docker/gen/main.go`](./../../hack/docker/gen/main.go), [`renovate.json`](./../../renovate.json)                   |
| Release Integrity          | Signed Git tags, `SHA256SUMS.txt`, Cosign signatures, SLSA provenance | `.github/workflows/release.yaml`, `.github/workflows/build-binaries.yaml`, `.github/workflows/_docker-image.yaml`        |
| SAST & Vulnerability Scans | CodeQL, Trivy, `govulncheck`, OSV-Scanner, `cargo-audit`, Scorecard   | `.github/workflows/codeql-analysis.yml`, `.github/workflows/vulnerability-scan.yaml`, `.github/workflows/scorecard.yaml` |
| Fuzzing & Testing          | Go native fuzz tests, Go race tests, Rust unit tests, E2E V2          | `make test/fuzz`, `make test`, `make test/rust/core`, `.github/workflows/fuzz.yaml`                                      |

## Local Verification Commands

```bash
make license
make shell/options/check options/check workflow/lint
make security/govulncheck
make FUZZ_TIME=3s test/fuzz
make test/rust/core lint/rust
```

## GitHub Repository Settings

Maintainers with repository admin permissions can audit and apply all API-managed OpenSSF repository settings (branch protection, least-privilege default workflow permissions, vulnerability alerts, private vulnerability reporting, secret scanning, and immutable releases) in one command via the `gh` CLI:

```bash
make github/openssf/settings/check
make github/openssf/settings/apply
# Optionally enforce specific required CI check names:
REQUIRED_STATUS_CHECKS=check-1,check-2 make github/openssf/settings/apply
```
