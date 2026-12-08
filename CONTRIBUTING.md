# Contributing

Thank you for contributing.

## Development

This module supports Go 1.18 or later; newer toolchains are recommended
for development. Dependencies are resolved from their published Go modules.
CI verifies the 1.18 floor.

Before submitting a change, run:

```bash
gofmt -w .
go vet ./...
go test -race -cover ./...
go test -race -tags=integration -run '^TestIntegrationConfigurationRetainsFileProxySettings$' .
```

Add tests for behavior changes and avoid committing credentials, tokens,
generated coverage files, or environment-specific configuration. Keep public
API changes backward compatible unless a breaking release has been agreed.

By participating, you agree to follow [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).

## Testing with the published Core

Run from the plugin repository root with workspace overrides disabled.

```sh
GOWORK=off go list -m github.com/cloud-idaas/idaas-go-core-sdk
GOWORK=off go test -mod=readonly -race -count=1 ./...
GOWORK=off go test -mod=readonly -race -count=1 -tags=core_transport_integration ./...
```

Check the resolved Core version against the release's `go.mod` and record it
with the test results. The suite covers proxy routing during warmup and refresh
as well as caller-owned HTTP transport reuse. The current checkout selects
`v0.1.1-beta.1`, including default shared plugin transport support. Older
pairings are described in [Core compatibility](CHANGELOG.md#core-compatibility).

## Testing with an unreleased Core

To validate shared plugin transport support before the paired Core is published,
create a separate Go workspace using the actual checkout paths:

```go
go 1.18

use (
    /absolute/path/to/idaas-go-core-sdk
    /absolute/path/to/idaas-go-core-alibabacloud-authentication-plugin
)
```

Run from the plugin repository root:

```sh
GOWORK=/absolute/path/to/go.work go list -m -json github.com/cloud-idaas/idaas-go-core-sdk
GOWORK=/absolute/path/to/go.work go test -race -count=1 -tags=core_transport_integration ./...
```

Confirm that the module listing selects the intended Core checkout. The
`core_transport_integration` tag adds a local-server regression for default
transport reuse across warmup, refresh and Reset; it does not call real EIAM.
Record both repositories' commit IDs. This workspace check does not replace
published-module verification after the release dependency is updated.

## Plugin extension contract

When implementing or wrapping a provider, `GetIDaaSCredential`,
`GetIDaaSCredentialWithContext` and `GetIDaaSCredentialWithConfig` return
`(*credential.IDaaSTokenResponse, error)`. The configuration callback receives
an independent client configuration snapshot.
Keep cancellation and concurrent-scope support when adding custom behavior.

`ExpiresAt == nil` means absent; Core derives the deadline from invocation start
plus `ExpiresIn`. An explicit zero, negative or expired timestamp is invalid.
Custom wrappers must return their embedded standard response explicitly.
Core's generic credential-provider interfaces remain unchanged. See
[Core compatibility](CHANGELOG.md#core-compatibility) for version boundaries.

## Releases

Follow [RELEASE.md](RELEASE.md) for dependency ordering, version tags and
published-module verification. CI validates changes but does not publish them.
