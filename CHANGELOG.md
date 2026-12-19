# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

Target version **`v0.1.3-beta.0`**.

### Error handling and migration

- Preserve bounded `GenerateOauthToken` error codes and request IDs through the OpenAPI runtime, including `X-IDaaS-Request-Id`. Treat POP HTTP 200 with `code=401` and no `TokenResponse` as a 401 client failure.
- Migrate `GenerateOAuthTokenError` checks to `Classify(err)` from the Core `errors` package. HTTP 400 `Throttling.User` remains a client error but qualifies for warmup retries. HTTP 500 `UnauthorizedOperation` remains a server error and fails immediately.
- Budget for up to three retries during Core `factory.Init` warmup on throttling or transient failures. Do not add retries to the injected transport. Ordinary renewal failures follow Core cooldown and retain valid tokens subject to `failureMode`.

### User-Agent

- Standardize User-Agent with the initiating SDK first, independent package versions, runtime and OS details, and a 512-byte header budget.
- Use Core `v0.1.3-beta.0` for the shared User-Agent configuration and header format.
- Sanitize diagnostic labels and fall back safely for invalid overrides; keep shared Core token requests isolated from downstream components.
- Send the IDaaS User-Agent without the official Alibaba Cloud client prefix.

### Added

- Support a caller-owned HTTP client for EIAM token requests through `WithHTTPClient`.
- Reuse the Core-managed HTTP transport during warmup and refresh when Core
  supplies it through the configuration callback.
- Support an optional application ID resolver for applications with distinct OAuth client and EIAM application IDs.
- Propagate Core `httpConfiguration` proxy settings (`useHttpsProxy`/`httpsProxy`, `IDAAS_USE_HTTPS_PROXY` / `HTTPS_PROXY`, and frozen `factory.GetProxyConfig()` snapshots) to EIAM OpenAPI HTTP requests, and preserve classified `HttpError`/`ConfigError` codes (including `ProxyError`, `ProxyConnectError`, `ConnectionRefused`, `ConnectError`, and `InvalidProxyConfiguration`) without retaining unsafe causes.

### Fixed

- Preserve receive-time `Retry-After` snapshots from EIAM HTTP error responses through the official OpenAPI runtime.

- Preserve file proxy settings in the documented initialization example and runnable sample by using `factory.Init(path)`.
- Preserve file proxy settings in both real-API integration tests. The positive case uses the default registered plugin through Core; the invalid-credential case passes the same file proxy settings directly to its provider.
- Require TLS certificate verification for EIAM token requests. Remove `httpConfiguration.unsafeIgnoreSslCert` or set it to `false` before upgrading.
- Apply diagnostic field validation to request IDs on invalid token responses.
- Avoid printing configuration values or paths in the integration runner.
- Stop release verification on the first failure and verify the resolved module version.
- Compile integration tests in both Go CI matrix entries without running real API calls.
- Verify the EIAM authentication error in the invalid-credential integration test independently of factory initialization.

### Core compatibility

The release targets Core `v0.1.3-beta.0` with shared plugin transport support. With
Core's default HTTP client, the default plugin uses the same resolved route and
connection pool for warmup and refresh. File-based `useHttpsProxy: false`
overrides environment proxy settings. A client supplied through `WithHTTPClient`
still takes precedence. Verify this pairing as described in
[the release procedure](RELEASE.md#prepare-the-release).

Core `v0.1.1-beta.0` uses the client-only callback. The plugin's first warmup
resolves environment routing even when the file specifies a proxy or
`useHttpsProxy=false`. Initialized calls matching the current Core configuration
can inherit its frozen snapshot. That Core release also permits JSON `false` to
fall back to the environment. Supply a client through `WithHTTPClient` when the
same explicit EIAM route or connection pool is needed during warmup and refresh.

Consumers of the earlier generic plugin response contract must upgrade Core and
the plugin together. Provider implementation details are in the
[extension contract](CONTRIBUTING.md#plugin-extension-contract).

## [v0.1.0-beta.2]

### Fixed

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
- Upgrade the Core SDK dependency to the published `v0.1.0-beta.2`.

### Changed

- Use the exact repository name `idaas-go-core-alibabacloud-authentication-plugin` for the plugin User-Agent component, retaining its own version and the official Alibaba Cloud SDK segment.
- **Beta migration:** all three credential methods use the standard `*credential.IDaaSTokenResponse` contract introduced in Core `v0.1.0-beta.2`. Consumers of the earlier contract should upgrade Core and the plugin together.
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

[v0.1.0-beta.2]: https://github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin/tree/v0.1.0-beta.2
[v0.1.0-beta.1]: https://github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin/releases/tag/v0.1.0-beta.1
