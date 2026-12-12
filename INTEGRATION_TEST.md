# Integration Test Guide

> 本文档的中文版见 [INTEGRATION_TEST_zh.md](INTEGRATION_TEST_zh.md)。

Real API tests exercise the plugin against Alibaba Cloud EIAM
`GenerateOauthToken` with the `integration` build tag. When running with this tag,
an unavailable default configuration skips the affected tests; an explicitly
selected configuration that cannot be loaded fails them. Shared-transport and
live-proxy tests require both tags as described below. Plain `go test` without
tags does not include the real API tests.

## Prerequisites

### 1. Alibaba Cloud credentials

For the successful credential test or helper script, export the credentials
used by the Alibaba Cloud default credential chain:

```bash
export ALIBABA_CLOUD_ACCESS_KEY_ID='<your AK>'
export ALIBABA_CLOUD_ACCESS_KEY_SECRET='<your SK>'
```

### 2. IDaaS configuration file

Copy the template and edit it:

```bash
cp config/integration-config.json.template config/integration-config.json
vim config/integration-config.json
```

Example configuration:

```json
{
  "idaasInstanceId": "idaas_xxx",
  "clientId": "app_xxx",
  "issuer": "https://your-instance.aliyunidaas.com/api/v2/iauths_system/oauth2",
  "tokenEndpoint": "https://your-instance.aliyunidaas.com/api/v2/iauths_system/oauth2/token",
  "scope": "api.example.com|read api.example.com|write",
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

| Field | Required | Description |
|------|------|------|
| idaasInstanceId | ✓ | IDaaS instance ID |
| clientId | ✓ | Application ID |
| issuer | ✓ | OAuth2 issuer endpoint |
| tokenEndpoint | ✓ | OAuth2 token endpoint |
| scope | ✓ | Grant scope (format: `audience\|scopeValue`) |
| openApiEndpoint | ✓ | EIAM OpenAPI endpoint (a bare host is accepted and normalized to `https://` at runtime) |
| authnMethod | ✓ | Authentication method, case-insensitive. The IDaaS configuration API returns the uppercase form `PLUGIN`; the canonical Core SDK enum value is lowercase `plugin` |
| pluginName | ✓ | Must be `alibabacloudPluginCredentialProvider`; with any other value the Core SDK cannot resolve this plugin |
| httpConfiguration.connectTimeout / readTimeout | ✗ | Optional, in milliseconds; valid range 2000-60000, `0` inherits the default |

For authorized Hangzhou preproduction testing, explicitly set `openApiEndpoint` to
`eiam-pre.cn-hangzhou.aliyuncs.com` and use a network that can reach that service.
TLS verification and port 443 remain required. Diagnose `OpenApiEndpointNotFound`
as local endpoint validation, separately from service errors such as `InvalidVersion`.
If the plugin returns `AlibabaCloudTlsVerificationRequired`, remove
`httpConfiguration.unsafeIgnoreSslCert` or set it to `false`.
When comparing with the official SDK, preserve its original API version/action and
signing header values through any custom HTTP adapter.

## Running the tests

### Option 1: helper script (recommended)

```bash
./run_integration_test.sh
```

Or with an explicit config path:

```bash
./run_integration_test.sh config/integration-config.json
```

### Option 2: run `go test` directly

```bash
go test -count=1 -v -tags=integration -run TestIntegration
```

The script selects configuration in this order: command-line argument, `IDAAS_CONFIG_FILE`, then the default path, and passes it to the test process. When running `go test` directly, set `IDAAS_CONFIG_FILE=/path/to/config.json` to select a file. An explicitly selected file that cannot be loaded fails the test; only an unavailable default file without an explicit selection is skipped. The script disables test caching so each run performs a fresh check. Both commands above run the credential and lifecycle tests below; they do not enable the additional shared-transport or live-proxy tests.

The successful case retains the file's separate proxy settings and initializes
Core with them, then reads the default registered plugin's warmed credential.
The invalid-credential case passes the same client and proxy settings directly
to its provider. The selected published Core `v0.1.2-beta.0` supports the default
shared transport; run the
[published Core checks](CONTRIBUTING.md#testing-with-the-published-core).
Older Core pairings have the routing limitations described in the
[compatibility notes](CHANGELOG.md#core-compatibility).

An offline regression checks that this configuration loader preserves the file's
explicit proxy switch and address, without contacting EIAM:

```sh
go test -count=1 -tags=integration -run '^TestIntegrationConfigurationRetainsFileProxySettings$' .
```

This loader check does not prove live routing or authorization. Use the
[published-version proxy tests](CONTRIBUTING.md#testing-with-the-published-core) for
warmup and refresh routing checks with synthetic credentials.

## Test cases

### 1. TestIntegration_GetIDaaSCredential_RealAPI

Calls the real EIAM API to obtain a token and verifies:
- an access token is returned
- the token type is correct
- the expiry is valid

### 2. TestIntegration_GetIDaaSCredential_InvalidCredentials

Uses a synthetic access key to call EIAM and expects a client error with code
`InvalidAccessKeyId` or `InvalidAccessKeyId.NotFound`. Run it independently with
the configured test file:

```bash
IDAAS_CONFIG_FILE=config/integration-config.json go test -count=1 -tags=integration -run '^TestIntegration_GetIDaaSCredential_InvalidCredentials$'
```

## Credential and lifecycle tests

In addition to the two real API tests above, the suite includes these cases:

```sh
GOWORK=off go test -count=1 -race -tags=integration -run '^TestIntegration' .
```

| Test | Checks | Real EIAM |
| --- | --- | --- |
| `TestIntegration_DirectProvider/host` | Bare host; signing, serialization and TLS; Bearer type, lifetime and normalized expiration | Yes |
| `TestIntegration_DirectProvider/https_url` | Token acquisition with an explicit HTTPS URL | Yes |
| `TestIntegration_DirectProvider/application_id_resolver` | Map a distinct OAuth client alias to ApplicationId and verify resolver inputs | Yes |
| `TestIntegration_DirectProvider/caller_owned_transport` | Token acquisition with an injected caller-owned Core HTTP client | Yes |
| `TestIntegration_FactoryCacheRefreshAndReset` | One request for warmup and initial retrieval; eight concurrent cache reads; new requests after Invalidate and Reset | Yes |
| `TestIntegration_CancelledContext` | Return context.Canceled without a token for an already canceled context | No |
| `TestIntegrationRealAPIRejectsNonPluginConfiguration`, `TestIntegrationPluginConfigurationValidation` | Reject invalid authentication, identity and plugin settings; accept explicit and default CLIENT | No |
| `TestIntegrationConfigurationRetainsFileProxySettings` | Preserve proxy and direct settings from a file | No |
| `TestIntegrationRunnerPassesConfigAndDisablesCache` | Pass argument/environment config paths, disable caching and avoid logging config values | No |

The lifecycle test counts real OpenAPI client construction without replacing
signing, networking or service responses. It forces refresh with `Invalidate`
and does not require token values to differ. It does not verify naturally timed
refresh, EIAM failures during refresh or TCP connection reuse. These tests use
environment AK/SK credentials; STS, RAM Role, ECS and RRSA chains need their own
environments. Local proxy and connection-pool regressions are covered by
`proxy_factory_test.go` and `core_transport_integration_test.go`.

### Default shared transport

With published Core `v0.1.2-beta.0`, run from the plugin directory with workspace
overrides disabled. Set the cloud credential variables from the prerequisites
and select the live configuration explicitly:

```sh
IDAAS_CONFIG_FILE=/path/to/config.json GOWORK=off go test -race -count=1 \
  -tags=integration,core_transport_integration \
  -run '^TestIntegration_DefaultFactorySharedTransport$' .
```

This test uses the default registered plugin against real EIAM. It verifies
that JSON `useHttpsProxy: false` overrides an unreachable environment proxy,
warmup and two refreshes share the Core transport and TLS connection, and Reset
creates a new transport and connection. `httptrace` observes real connections
without replacing OpenAPI signing or service responses. The `integration` tag
alone does not include this test.

For future unreleased Core changes, follow
[Testing with an unreleased Core](CONTRIBUTING.md#testing-with-an-unreleased-core)
to select the intended checkout in a separate workspace, then use both tags.
Record both repository revisions; a workspace result does not replace testing
the published dependency.

### Live proxy scenarios

`TestIntegration_ProxyLive` covers only this plugin's `GenerateOauthToken` hop;
it does not call PAM STS or an Adapter. Prepare a controlled proxy, readable
proxy logs and an authorized cloud credential source. Configure one scenario
per file using the [proxy routing settings](README.md#proxy-routing), and start
a separate test process for each scenario:

```sh
IDAAS_IT_PROXY_LIVE=on IDAAS_CONFIG_FILE=/path/to/case.json \
  GOWORK=off go test -count=1 -v -tags=integration,core_transport_integration \
  -run '^TestIntegration_ProxyLive$' .
```

To test an unreleased Core, replace `GOWORK=off` with the workspace path prepared
above. The test uses the default registered plugin and adds `httptrace` when
creating the real OpenAPI client; it does not inject `WithHTTPClient`. The
success path checks warmup, cached retrieval and two Invalidate refreshes using
one Core transport. Output contains only connection addresses, reuse status,
TLS verification and token presence/lifetime.

After Reset closes the connections, read the proxy-log increment using the
starting inode and byte offset. Match it to each request's connection evidence.
Obtaining a token alone does not prove proxy routing; log rotation or truncation
requires collecting evidence again.

For expected failures, set `IDAAS_IT_EXPECT_ERROR=ProxyError` or
`InvalidProxyConfiguration`; the test checks that warmup fails and the factory
remains uninitialized. Use `IDAAS_IT_PROGRAM_FALSE=true` for the programmatic
explicit-disable variant. These switches belong to the test driver, not SDK
configuration.

In Core `v0.1.2-beta.0`, JSON and programmatic `useHttpsProxy: false` both select
direct routing. If comparing against a Python baseline that falls back to an
environment proxy for file-based false, record the contract difference rather
than marking Go direct routing as a pass against that baseline. This test forces
refresh; it does not establish naturally timed refresh or a six-hour soak result.

## Troubleshooting

### "Alibaba Cloud credentials are not set"
Set `ALIBABA_CLOUD_ACCESS_KEY_ID` and `ALIBABA_CLOUD_ACCESS_KEY_SECRET`.

### "config file not found"
Copy the template first:
`cp config/integration-config.json.template config/integration-config.json`

### Authentication errors in the test run
Check:
1. the AK/SK pair is valid
2. the IDaaS instance ID is correct
3. the application is granted the requested scopes
4. the network can reach the EIAM OpenAPI endpoint

## Security notes

⚠️ **Important**:
- Never commit AK/SK to the repository
- Never commit a config file containing real values; `config/integration-config.json`
  is gitignored on purpose
- Clear the credential environment variables after the run
