# Contributing to HydroGo

Thanks for helping. Short version: open an issue for anything bigger than a bug fix, keep changes small, and run the checks.

- **Read first:** [AGENTS.md](AGENTS.md) holds the architecture rules (JSON-only Go, one migration per dialect, no customer-specific content in core, zero build on publish). It is written for AI agents but applies to everyone.
- **Set up:** Go 1.27+ and Node 22. `go run ./tools/devserver` starts the server with demo data at http://127.0.0.1:8090 (admin at `/admin`). Run `go run ./cmd/hydro doctor` to diagnose and verify local environment health.
- **Branches:** `main` is the release branch: it only receives finished work and release tags (`vX.Y.Z`) are cut from it. Day-to-day work happens on short-lived branches that are merged into `main` by pull request and then deleted; run the checks locally first. CI runs on pull requests into `main` and on pushes to `main`.
- **Before you push:** `go run ./tools/check` (or `make check`). It builds, vets, formats, runs the guards, Go tests and the admin lint/typecheck/tests/build. If you changed admin UI, open the screen and look at it (see AGENTS.md).
- **Tests:** add a test next to every feature or fix. `tools/testguard` enforces anti-skip rules, diff-line coverage (`>= 80%` on new/changed executable Go lines), and per-package coverage ratchets across Go (`tools/testguard/coverage-baseline.json`), Admin (`admin/vite.config.ts`), and `@hydrohq/client` (`packages/client/scripts/check-coverage.mjs`). Run `go run ./tools/check -coverage` to verify locally. Do not skip or rename failing tests; fix them or explain a deletion in the commit message.
- **Commits and PRs:** explain the why in the commit message. Describe what a user would notice: Before, After, then how. Link the issue.
- **New content types** are YAML only (`content-types/`); see [docs/content-types.md](docs/content-types.md). **New migrations** need all three dialects.
- **Security issues:** do not open a public issue; see [docs/SECURITY.md](docs/SECURITY.md).

## Contributor License Agreement

Before your first pull request is merged, sign the [Contributor License Agreement](CLA.md). The CLA bot comments on your pull request with the sentence to post; you sign once and it covers all your later contributions.

You keep the copyright in your work. The CLA gives the licensor (Arda Özyıldırım) the right to distribute it under the repository's license and under other terms, including commercial ones. That keeps the open-core model working: the same code can ship in the source-available core and in hosted or commercial editions.

Also add a `Signed-off-by` line to every commit (`git commit -s`), certifying the [Developer Certificate of Origin 1.1](https://developercertificate.org/).

## License of contributions

Contributions are distributed under the PolyForm Shield 1.0.0 license of this repository (see LICENSE) and are licensed to the licensor under the terms of [CLA.md](CLA.md).

## Conduct

Participation is governed by the [Code of Conduct](CODE_OF_CONDUCT.md).
