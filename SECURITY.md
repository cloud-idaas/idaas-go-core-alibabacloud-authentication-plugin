# Security Policy

## Supported versions

Security fixes are provided for the latest released minor version. This
development branch is not a supported release until a version is published.

## Reporting a vulnerability

Please use
[GitHub private vulnerability reporting](https://github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin/security/advisories/new).
Do not open a public issue and do
not include credentials, access tokens, personal data, or production
configuration in a report.

Include the affected version, impact, reproduction steps, and a minimal
redacted example where possible. Maintainers will acknowledge the report,
coordinate remediation, and disclose it after a fix is available.

## Credential handling

Never commit or log Alibaba Cloud access keys, secret keys, STS credentials,
or IDaaS access tokens. Revoke and rotate any credential that may have been
exposed.

The plugin refuses the `DEBUG` flags `dara`, `tea` and `credential` because
upstream loggers can print signed request headers or credential-source data
before our HTTP transport runs. Remove these flags before process startup;
clearing them afterward cannot disable upstream cached loggers.
The guard cannot detect a logger enabled before another dependency clears
`DEBUG` during package initialization. Keep these flags disabled throughout
startup, including in initialization functions.
Public errors omit upstream messages, bodies and raw causes, retaining only
classified errors and bounded diagnostic codes/request IDs.

## Trusted endpoints

The plugin accepts HTTPS EIAM public/VPC regional hosts and the explicitly
configured Hangzhou preproduction host `eiam-pre.cn-hangzhou.aliyuncs.com`.
Other preproduction-looking hosts remain rejected. Port 443 and host-only
validation also apply to preproduction. The plugin rejects userinfo, paths,
queries, fragments and attempts to disable TLS certificate verification before
loading cloud credentials.
