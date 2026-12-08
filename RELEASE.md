# Release procedure

## Prepare the release

1. Publish the latest Core version with shared plugin transport support first,
   then update `go.mod` and `go.sum` to select that release. Confirm that it
   supplies the callback transport during warmup and refresh and honors
   file-based `useHttpsProxy: false` over environment proxy settings.
2. With no local module replacements, update dependencies and verify them:

   ```sh
   GOWORK=off go mod tidy
   GOWORK=off go mod verify
   GOWORK=off go build -mod=readonly ./...
   GOWORK=off go test -mod=readonly -race ./...
   ```

3. Review and commit dependency changes without raising the Go 1.18 floor.
   Align the READMEs and CHANGELOG, review licenses and release contents for
   secrets, and verify the private reporting channel in [SECURITY.md](SECURITY.md).
4. Pass every [CI](.github/workflows/ci.yml) job on the exact revision to release.
   Verify the plugin's public interfaces against the selected Core version and
   record real EIAM acceptance separately from unit tests.

Verify that the resolved Core version matches the release dependency selected
in `go.mod`, with no workspace or local replacement, and run the
[published-version checks](CONTRIBUTING.md#testing-with-the-published-core).

## Publish

Run from a clean clone of the public repository. Set `version` to the approved
canonical tag (`vMAJOR.MINOR.PATCH`, optionally with a prerelease suffix) and
`revision` to a verified commit already on its public default branch.
The current module path supports major versions 0 and 1.

```sh
git tag -a "$version" "$revision" -m "$version"
git push https://github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin.git "refs/tags/$version"
```

The Go module is distributed by its Git tag. CI does not create tags or
GitHub Releases. If creating a Release manually, mark beta, alpha and RC tags
as prereleases. Never move a published tag; fixes use a new version.

## Verify the published module

Keep `version` set to the published tag. Build a fresh consumer outside the
repository and check that Go resolves that exact version.

```sh
(
  set -eu
  : "${version:?Set version to the published tag}"
  export GOWORK=off
  module=github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin
  consumer_dir="$(mktemp -d)"
  trap 'rm -rf "$consumer_dir"' EXIT
  cd "$consumer_dir"
  go mod init example.com/authentication-plugin-consumer
  go get "$module@$version"
  resolved_version="$(go list -m -mod=readonly -f '{{.Version}}' "$module")"
  if [ "$resolved_version" != "$version" ]; then
    printf 'Expected %s, resolved %s\n' "$version" "$resolved_version" >&2
    exit 1
  fi
  printf 'package main\nimport _ "%s"\nfunc main() {}\n' "$module" > main.go
  go build -mod=readonly ./...
  go mod verify
)
```

Verify both the supported minimum and a current patched toolchain before
announcing availability. Interface pairing in a local workspace does not prove
that the published versions can be installed together.
