# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Fixed

- Include the published Core `v0.1.0-beta.2` checksums for standalone builds.
- Redact upstream error messages and causes while retaining classified errors and structured request IDs.
- Omit rejected endpoint URLs from configuration error causes to avoid exposing URL credentials.
- Reject upstream `DEBUG` flags `dara`, `tea` and `credential` when visible during plugin initialization or invocation. Keep these flags disabled throughout process startup; the current upstream runtime cannot reliably disable a previously enabled logger.
- Classify default cloud credential lookup failures as `CredentialError` / `AlibabaCloudCredentialError`, separately from EIAM service and transport failures; retain cancellation identity and error redaction.
- Honor caller cancellation during cloud credential resolution and bound unfinished lookups across plugin instances.
- Pass the selected integration configuration to the test process, fail on invalid explicit configuration and disable cached integration results.

- Preserve headers populated with lowercase names by the official SDK when bridging to Core HTTP. Retain API version/action, signing and content-type values rather than silently replacing them with empty strings.

- Accept the exact Hangzhou EIAM preproduction host `eiam-pre.cn-hangzhou.aliyuncs.com` when explicitly configured. Preserve HTTPS, port 443 and host-only validation, and rejection of lookalike or unverified preproduction hosts.

### Dependency upgrade

- Use the official OpenAPI runtime for EIAM token generation, preserving standard token fields and Go 1.18 support without a WebSocket dependency.
- Upgrade the Core SDK dependency to the published `v0.1.0-beta.2`, including its module checksums. Verify releases without a local workspace or replacement modules.

### Changed

- Use the exact repository name `idaas-go-core-alibabacloud-authentication-plugin` for the plugin User-Agent component, retaining its own version and the official Alibaba Cloud SDK segment.
- **Breaking Beta API change:** all three credential methods return `*credential.IDaaSTokenResponse`. Implement Core's ordinary, context and configuration-snapshot plugin interfaces with compile-time checks. This plugin must be built with the matching Core contract; old/new contracts cannot be mixed. Requires the published Core `v0.1.0-beta.2` or a compatible later version.
- Preserve optional absolute expiry through the standard response, with Core validation, independent snapshots and conservative request-time accounting.

## [v0.1.0-beta.1] - 2026-10-26

Incremental changes on top of 0.1.0-alpha.1.

### Added

- Apache-2.0 license headers on every source file.
- Dependabot updates for Go modules and GitHub Actions.
- Runnable godoc example for the plugin registry.
- English integration-test guide (`INTEGRATION_TEST.md`) alongside the
  Chinese version (`INTEGRATION_TEST_zh.md`), both linked from the READMEs.
- CI step that builds all packages, including `samples/`.

### Changed

- Set the minimum supported Go version to 1.18 to match the Core SDK
  (CI verifies the 1.18 floor).
- Upgrade `idaas-go-core-sdk` dependency to v0.1.0-beta.1.
- Keep `openApiEndpoint` examples as bare hosts; the Core SDK normalizes
  them to `https://` before validation during `factory.Initialize`.
- Document `authnMethod` case handling: configuration examples keep the
  uppercase `PLUGIN` spelling returned by the IDaaS configuration API, while
  README usage examples show the canonical enum value `plugin`; the Core SDK
  normalizes the field case-insensitively on config load.
- Document that error responses carrying HTTP status code `0` indicate a
  transport failure without an HTTP response.
- Replace the internal email-list contact with GitHub Issues and
  GitHub private vulnerability reporting across all public documentation.

### Fixed

- Reject EIAM endpoint region labels with a trailing hyphen
  (e.g. `eiam.cn-hangzhou-.aliyuncs.com`).

## [0.1.0-alpha.1] - 2026-10-16

### Fixed

- Classify transport failures without an HTTP response as HTTP errors instead
  of 4xx client errors.
- Validate optional connect and read timeouts against the documented
  2,000-60,000 millisecond range before creating the EIAM client.

### Added

- Explicit provider construction API with automatic plugin registration.
- Strict scope, endpoint, and token response validation.
- Configurable client dependencies and clock for deterministic testing.
- Unit, fuzz, race, and error-mapping tests.

### Changed

- Align the module path with the `cloud-idaas` GitHub organization.
- Split provider responsibilities into focused source files.
- Propagate configured connect and read timeouts to EIAM requests.
- Return stable, classified errors for credential and service failures.

### Security

- Restrict endpoints to HTTPS Alibaba Cloud EIAM hosts and port 443.
- Remove token material from sample output.
- Add an actionable private vulnerability-reporting channel and CI scan.

[v0.1.0-beta.1]: https://github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin/releases/tag/v0.1.0-beta.1
