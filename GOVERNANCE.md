# Governance

This document defines the project governance for Vald, complementing [MAINTAINERS.md](./MAINTAINERS.md), [CONTRIBUTING.md](./CONTRIBUTING.md), [CODE_OF_CONDUCT.md](./CODE_OF_CONDUCT.md), and [SECURITY.md](./SECURITY.md).

## Principles

- **Open Collaboration:** Technical design, roadmaps, and code reviews are conducted openly via GitHub Issues and Pull Requests.
- **Consensus-Oriented Decisions:** Maintainers strive for lazy consensus on routine changes and explicit majority agreement on architectural, API, or breaking changes.
- **Security & Stability First:** All changes to `main` require signed commits, automated CI/security checks, and independent code review.

## Roles & Responsibilities

- **Contributors:** Community members submitting issues, pull requests, documentation improvements, or bug reports under the Apache 2.0 License and CLA.
- **Maintainers ([MAINTAINERS.md](./MAINTAINERS.md)):** Contributors with merge and review responsibilities across `vdaas/vald` and sub-repositories. Maintainers review pull requests, triage issues, maintain CI/release pipelines, and uphold code quality and security standards.
- **Owner / Lead Maintainer:** Holds final tie-breaking responsibility for architecture, release authorization, and repository administration when consensus cannot be reached.

## Decision-Making Process

1. **Routine Changes:** Require passing automated CI checks and approval from eligible maintainers via GitHub Pull Request reviews (including CODEOWNERS for sensitive areas).
2. **Architectural & API Changes:** Changes affecting Protobuf APIs (`apis/proto/v1/`), Helm charts, or core algorithms are proposed via GitHub Issues or Pull Requests and require maintainer review before merge.
3. **Security Advisories:** Handled confidentially by maintainers via GitHub Private Vulnerability Reporting ([SECURITY.md](./SECURITY.md)) under a 90-day coordinated disclosure process.

## Maintainer Lifecycle

- **Nomination & Election:** Contributors with sustained, high-quality contributions may be nominated by any existing maintainer and approved by a majority vote of current maintainers.
- **Stepping Down / Emeritus Status:** Maintainers who are inactive or step back move to Emeritus Maintainer status in [MAINTAINERS.md](./MAINTAINERS.md) while retaining recognition for past stewardship.

## Conflict Resolution & Code of Conduct

All participants must follow [CODE_OF_CONDUCT.md](./CODE_OF_CONDUCT.md). Governance or conduct escalations can be directed privately to `vald@vdaas.org`.
