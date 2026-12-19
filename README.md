# idaas-go-core-alibabacloud-authentication-plugin

[![CI](https://github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin/actions/workflows/ci.yml/badge.svg)](https://github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/badge/go-1.18%2B-blue)](https://go.dev/)
[![License](https://img.shields.io/badge/license-Apache%202.0-green.svg)](LICENSE)
[![Development Status](https://img.shields.io/badge/status-Beta-yellow)](https://github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin)

[简体中文](README_zh.md) | English


Authentication plugin for machine-to-machine access to Alibaba Cloud IDaaS
EIAM. The plugin obtains an Alibaba Cloud credential from the official default
credential chain and calls EIAM
[GenerateOauthToken](https://www.alibabacloud.com/help/en/idaas/eiam/developer-reference/api-eiam-2021-12-01-generateoauthtoken)
to acquire an OAuth2 access token.

[Configuration](#configuration) · [Usage](#usage) · [Troubleshooting](#troubleshooting) · [Development and tests](CONTRIBUTING.md)


## Features

- **Alibaba Cloud EIAM Integration**: Acquires OAuth2 access tokens via the EIAM
  `GenerateOauthToken` API using the Alibaba Cloud default credential chain.
- **Plugin Architecture**: Implements the `PluginCredentialProvider` interface
  from `idaas-go-core-sdk`.
- **Automatic Registration**: Auto-registers with the Core SDK plugin registry
  via blank import — no manual setup required.

## Overview

```
┌─────────────────────┐     ┌──────────────────┐     ┌──────────────────┐
│   idaas-go-core-sdk  │────▶│  this plugin     │────▶│  EIAM OpenAPI    │
│  (config · factory  │     │  (Alibaba Cloud   │     │  GenerateOauthToken│
│   · cache · refresh)│     │   credential →    │     │  → OAuth2 token  │
└─────────────────────┘     │   EIAM token)     │     └──────────────────┘
                            └──────────────────┘
```

The Core SDK loads configuration and coordinates token caching/refresh;
this plugin obtains the Alibaba Cloud credential and calls EIAM
`GenerateOauthToken`. The official OpenAPI runtime handles request signing.

## Requirements

- Go 1.18 or later, matching the minimum version declared by
  [`idaas-go-core-sdk`](https://github.com/cloud-idaas/idaas-go-core-sdk).
  Note: Go 1.18 is end-of-life upstream and only used as the compatibility
  floor verified by CI; prefer a supported Go release for new deployments
- An Alibaba Cloud credential accepted by
  [credentials-go](https://github.com/aliyun/credentials-go)
  (environment variables, instance RAM role, etc.)
- An IDaaS EIAM application authorized for the requested scopes

### Dependencies

| Module | Version used |
|---|---|
| [`idaas-go-core-sdk`](https://github.com/cloud-idaas/idaas-go-core-sdk) | Selected for each plugin release; see [go.mod](go.mod) |
| [`darabonba-openapi/v2`](https://github.com/alibabacloud-go/darabonba-openapi) | v2.1.16 |
| [`tea`](https://github.com/alibabacloud-go/tea) | v1.4.0 |
| [`credentials-go`](https://github.com/aliyun/credentials-go) | v1.4.13 |

## Installation

```bash
go get github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin
```

This checkout targets Core `v0.1.3-beta.0` with shared plugin transport support: warmup and
refresh reuse the resolved route and connection pool. For an older Core pairing,
see the [compatibility notes](CHANGELOG.md#core-compatibility). To test future
unreleased Core changes, follow
[Testing with an unreleased Core](CONTRIBUTING.md#testing-with-an-unreleased-core).

## Configuration

The plugin name is stable and must be configured as
`alibabacloudPluginCredentialProvider`.

Create `~/.cloud_idaas/client-config.json`:

```json
{
  "idaasInstanceId": "idaas_xxx",
  "clientId": "app_xxx",
  "issuer": "https://example.com/api/v2/iauths_system/oauth2",
  "tokenEndpoint": "https://example.com/api/v2/iauths_system/oauth2/token",
  "scope": "api.example.com|read:file api.example.com|write:file",
  "openApiEndpoint": "eiam.cn-hangzhou.aliyuncs.com",
  "authnConfiguration": {
    "identityType": "CLIENT",
    "authnMethod": "PLUGIN",
    "pluginName": "alibabacloudPluginCredentialProvider"
  },
  "httpConfiguration": {
    "connectTimeout": 5000,
    "readTimeout": 10000
  }
}
```

### Plugin-specific fields

| Field | Required | Description |
|---|---:|---|
| idaasInstanceId | Yes | IDaaS EIAM instance ID |
| clientId | Yes | IDaaS application ID by default. Use the OAuth client ID when supplying an application ID resolver |
| scope | Yes | One or more `audience\|scopeValue` pairs for a single audience. Maximum 4096 bytes and 100 pairs before deduplication |
| openApiEndpoint | Yes | Official EIAM endpoint (`eiam.<region>.aliyuncs.com` or `eiam-vpc.<region>.aliyuncs.com`), plus the explicitly configured Hangzhou preproduction host `eiam-pre.cn-hangzhou.aliyuncs.com`. A bare host is accepted and normalized to `https://` at runtime; an explicit scheme must be `https` |
| identityType | No | Defaults to `CLIENT`; this plugin supports only `CLIENT` |
| authnMethod | Yes | Must be `plugin` (the Go Core SDK enum value, case-insensitive; `PLUGIN` is also accepted) |
| pluginName | Yes | Must be `alibabacloudPluginCredentialProvider` |

### Core SDK shared fields

| Field | Description |
|---|---|
| issuer | OIDC issuer endpoint for the IDaaS instance |
| tokenEndpoint | OAuth2 token endpoint URL |

| Field | Default | Valid range | Description |
|---|---:|---|---|
| httpConfiguration.connectTimeout | 5000 | 2000–60000 ms | TCP connection timeout |
| httpConfiguration.readTimeout | 10000 | 2000–60000 ms | HTTP read timeout |
| httpConfiguration.useHttpsProxy / httpsProxy | unset | boolean / URL | Explicit HTTPS proxy settings (takes precedence over environment variables) |

Timeouts are in milliseconds. `0` inherits the default; out-of-range values are
rejected at startup.

### Proxy routing

Environment proxy routing is disabled by default. To use an environment proxy,
omit explicit proxy settings in the configuration file and set both variables
before initializing Core:

```bash
export IDAAS_USE_HTTPS_PROXY=true
export HTTPS_PROXY='http://127.0.0.1:3128'
```

Replace the address with your reachable HTTP(S) proxy. `HTTPS_PROXY` alone does
not enable proxy routing. If requests still connect directly, check the enable
switch and any explicit `useHttpsProxy: false` setting first.

With Core's default HTTP client, the default plugin borrows the Core transport
during warmup and refresh, reusing its frozen proxy route and connection pool.
File-based `useHttpsProxy: false` selects direct routing even when an environment
proxy is configured. Core owns this transport and closes idle connections on
`factory.Reset()`.

If a custom HTTP client is injected into Core, the plugin uses a separate
Core-managed transport with the client's proxy snapshot. Without a snapshot,
the plugin uses direct routing.

To supply a separate caller-owned EIAM client, call
`NewCredentialProvider().WithHTTPClient(client)`, then replace the default
`alibabacloud.PluginName` registration before initializing Core. The caller owns
the injected client and its timeout and proxy settings. The client must support
concurrent requests, honor request contexts, and implement
`RequireVerifiedTLS() error`.

### Distinct OAuth client and EIAM application IDs

Use `NewCredentialProviderWithApplicationIDResolver` to map the instance and
OAuth client ID to the EIAM application ID. Keep the OAuth client ID in
`clientId`. Before initializing Core, use its plugin registry to unregister
`alibabacloud.PluginName` and register the configured provider, checking both
operations for errors. An empty or failed mapping stops token acquisition.
The resolver must support concurrent calls and honor its context. Core can
reuse a cached token without calling the resolver, so keep each mapping stable
for the lifetime of the process. Restart the application to apply a new mapping.

## Usage

Import the plugin for its registration side effect:

```go
package main

import (
    "fmt"
    "log"

    "github.com/cloud-idaas/idaas-go-core-sdk/factory"
    _ "github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin"
)

func main() {
    if err := factory.Init("~/.cloud_idaas/client-config.json"); err != nil {
        log.Fatal(err)
    }
    defer factory.Reset()

    provider, err := factory.GetIDaaSCredentialProvider()
    if err != nil {
        log.Fatal(err)
    }
    cred, err := provider.GetCredential()
    if err != nil {
        log.Fatal(err)
    }

    // Never print or log the access token.
    fmt.Printf("Credential obtained: type=%s expiresIn=%ds\n",
        cred.GetTokenType(), cred.GetExpiresIn())
}
```

Run the included sample:

```bash
go run ./samples/plugin_authentication.go \
  -config ~/.cloud_idaas/client-config.json
```

The default mode uses Core's shared transport. Add `-reuse-eiam-transport` to
try the caller-owned EIAM client path instead. That mode resolves proxy routing
once and supplies the same route to Core and EIAM; the sample closes the injected
client's idle connections after resetting Core.

## Troubleshooting

### Configuration errors

| Error code | Cause |
|---|---|
| `IDaaSCredentialProviderFactoryNotInit` | Factory is uninitialized. Load the configuration with `factory.Init(path)` first |
| `IDaaSInstanceIdNotFound` | `idaasInstanceId` is empty |
| `ClientIdNotFound` | `clientId` is empty |
| `ApplicationIdResolutionError` | The configured application ID resolver failed or returned a blank value |
| `OpenApiEndpointNotFound` | `openApiEndpoint` is empty, not HTTPS, not an official EIAM endpoint, or contains a path/IP/non-443 port |
| `AlibabaCloudTlsVerificationRequired` | TLS certificate verification is required. Remove `httpConfiguration.unsafeIgnoreSslCert` or set it to `false` |
| `ConnectTimeoutNotValid` | `connectTimeout` is outside 2000–60000 ms |
| `ReadTimeoutNotValid` | `readTimeout` is outside 2000–60000 ms |
| `InvalidProxyConfiguration` | The environment enable switch is not `true`/`false`, or the selected proxy URL is invalid; check `IDAAS_USE_HTTPS_PROXY` and the file or environment proxy address |
| `InvalidScope` | Scope is empty, exceeds 4096 bytes, contains more than 100 pairs before deduplication, or contains a malformed `audience\|scopeValue` pair |
| `MultipleAudienceNotSupported` | Scope items reference more than one audience |
| `UnsafeSDKDebugConfiguration` | `DEBUG` contains `dara`, `tea` or `credential`, which enable unsafe upstream logging; remove these flags before starting the process |

### Runtime errors

| Error code | Cause |
|---|---|
| `AlibabaCloudCredentialError` | The Alibaba Cloud default credential chain could not find a credential |
| `EIAMClientError` | EIAM OpenAPI client creation failed |
| `GenerateOAuthTokenError` | The EIAM `GenerateOauthToken` call failed without a usable service code |
| `InvalidTokenResponse` | EIAM returned an incomplete, empty, or expired token |
| `ProxyError` | Connection to the selected proxy failed; check its address and listener. The request does not fall back to a direct connection |

When the EIAM API returns an HTTP error, it is classified as follows:

| HTTP status | Error category |
|---|---|
| 500+ | ServerError |
| 400–499 | ClientError |
| Other (`0` = transport failure without an HTTP response, e.g. connect timeout or DNS error) | HttpError |

Errors retain their category, bounded service error code and structured `RequestId()` when available. Upstream messages, response bodies and raw causes are not exposed because they can contain credentials. Context cancellation remains identifiable with `errors.Is(err, context.Canceled)` or `context.DeadlineExceeded`.

Cancellation stops the caller from waiting for Alibaba Cloud credential
lookup. A credential source without context support may continue until its own
timeout. Core manages token caching and refresh.

### Upgrading to `v0.1.3-beta.0`

Import `github.com/cloud-idaas/idaas-go-core-sdk/errors` as `coreerrors`. Replace checks for the fallback `GenerateOAuthTokenError` with `Kind`, `StatusCode`, `ErrorCode` and `RequestId` from `coreerrors.Classify(err)`. Before the OpenAPI runtime processes the response, the plugin captures bounded service codes, request IDs from the body or headers such as `X-IDaaS-Request-Id`, and `Retry-After`. POP HTTP 200 with `code=401` and no `TokenResponse` is a 401 authentication failure.

- HTTP 400 `Throttling.User` remains a `ClientError` and `coreerrors.IsThrottling(err)` returns `true`. HTTP 500 `UnauthorizedOperation` remains a `ServerError` and `coreerrors.IsRetryable(err)` returns `false`.
- Core `factory.Init` retries warmup up to three times for throttling or transient failures only. Each retry logs a sanitized warning. Local waits are 250–500, 500–1000 and 1000–2000 ms. A valid `Retry-After` can extend a wait to 5 s. A longer delay stops retries. Final failure returns an error and leaves the factory uninitialized. Disable extra retries in transports supplied via `WithHTTPClient`.
- Ordinary renewal failures retain the valid token and start cooldown without warmup retries. Both modes may serve it after a failed prefetch. From `stale` onward, only `LENIENT` may fall back during cooldown or on failure. `STRICT` returns an error. Expired tokens are never returned.

## Development

See [Contributing](CONTRIBUTING.md) for builds, static checks and unit tests
against published Core. For real EIAM setup and execution,
see [integration testing](INTEGRATION_TEST.md). See the [release procedure](RELEASE.md)
for dependency ordering and artifact verification, and the [changelog](CHANGELOG.md)
for upgrade changes.

## Support and feedback

- **Issues**: Please open a
  [GitHub issue](https://github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin/issues)
  for questions or suggestions.
- **Security vulnerabilities**: see [SECURITY.md](SECURITY.md) — please do not
  open a public issue.

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
