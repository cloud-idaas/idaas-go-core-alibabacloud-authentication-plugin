# idaas-go-core-alibabacloud-authentication-plugin

[![CI](https://github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin/actions/workflows/ci.yml/badge.svg)](https://github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/badge/go-1.18%2B-blue)](https://go.dev/)
[![License](https://img.shields.io/badge/license-Apache%202.0-green.svg)](LICENSE)
[![Development Status](https://img.shields.io/badge/status-Beta-yellow)](https://github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin)

[English](README.md) | 简体中文


本插件面向机器到机器认证，使用阿里云官方默认凭证链获取云凭证，并调用
IDaaS EIAM
[GenerateOauthToken](https://www.alibabacloud.com/help/en/idaas/eiam/developer-reference/api-eiam-2021-12-01-generateoauthtoken)
接口获取 OAuth2 访问令牌。

[配置](#配置) · [使用](#使用) · [故障排查](#故障排查) · [开发与测试](CONTRIBUTING.md)


## 特性

- **阿里云 EIAM 集成**：通过 EIAM `GenerateOauthToken` 接口，使用阿里云默认凭证链获取 OAuth2 访问令牌。
- **插件架构**：实现 `idaas-go-core-sdk` 的 `PluginCredentialProvider` 接口。
- **自动注册**：通过匿名导入自动注册到 Core SDK 插件注册表 — 无需手动配置。

## 概述

```
┌─────────────────────┐     ┌──────────────────┐     ┌──────────────────┐
│   idaas-go-core-sdk  │────▶│  本插件           │────▶│  EIAM OpenAPI    │
│  (配置 · 工厂        │     │  (阿里云凭证 →     │     │  GenerateOauthToken│
│   · 缓存 · 刷新)     │     │   EIAM 令牌)      │     │  → OAuth2 令牌   │
└─────────────────────┘     └──────────────────┘     └──────────────────┘
```

Core SDK 加载配置并协调令牌缓存/刷新；本插件获取阿里云凭证并调用
EIAM `GenerateOauthToken`，请求签名由官方 OpenAPI 运行库处理。

## 环境要求

- Go 1.18 及以上，与
  [`idaas-go-core-sdk`](https://github.com/cloud-idaas/idaas-go-core-sdk) 声明的最低版本一致。
  注：Go 1.18 上游已停止维护，仅作为 CI 验证的兼容下限；新部署建议使用受支持的 Go 版本
- credentials-go 支持的阿里云凭证
  （环境变量、实例 RAM 角色等）
- 已授权目标 Scope 的 IDaaS EIAM 应用

### 依赖项

| 模块 | 使用版本 |
|---|---|
| [`idaas-go-core-sdk`](https://github.com/cloud-idaas/idaas-go-core-sdk) | 随插件发布版本确定，见 [go.mod](go.mod) |
| [`darabonba-openapi/v2`](https://github.com/alibabacloud-go/darabonba-openapi) | v2.1.16 |
| [`tea`](https://github.com/alibabacloud-go/tea) | v1.4.0 |
| [`credentials-go`](https://github.com/aliyun/credentials-go) | v1.4.13 |

## 安装

```bash
go get github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin
```

当前分支依赖 Core `v0.1.3-beta.0`：预热和刷新复用已解析的路由及连接池。
旧版 Core 配套行为见[兼容性说明](CHANGELOG.md#core-compatibility)。
验证后续尚未发布的 Core 改动，见[未发布 Core 联验](CONTRIBUTING.md#testing-with-an-unreleased-core)。

## 配置

插件名固定，必须配置为 `alibabacloudPluginCredentialProvider`。

创建 `~/.cloud_idaas/client-config.json`：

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

### 插件特有字段

| 字段 | 必填 | 说明 |
|---|---:|---|
| idaasInstanceId | 是 | IDaaS EIAM 实例 ID |
| clientId | 是 | 默认填 IDaaS 应用 ID。使用应用 ID 映射函数时填 OAuth client ID |
| scope | 是 | 一个或多个使用同一 audience 的 `audience\|scopeValue` 对。输入最多 4096 字节，去重前最多 100 对 |
| openApiEndpoint | 是 | 官方 EIAM Endpoint（`eiam.<region>.aliyuncs.com` 或 `eiam-vpc.<region>.aliyuncs.com`），以及显式配置的杭州预发地址 `eiam-pre.cn-hangzhou.aliyuncs.com`。可直接写裸 host，运行时自动补全为 `https://`；显式 scheme 时仅允许 `https` |
| identityType | 否 | 默认 `CLIENT`；本插件仅支持 `CLIENT` |
| authnMethod | 是 | 必须为 `plugin`（Go Core SDK 枚举值，大小写不敏感） |
| pluginName | 是 | 必须为 `alibabacloudPluginCredentialProvider` |

### Core SDK 共享字段

| 字段 | 说明 |
|---|---|
| issuer | IDaaS 实例的 OIDC 签发者 Endpoint |
| tokenEndpoint | OAuth2 令牌 Endpoint URL |

| 字段 | 默认值 | 有效范围 | 说明 |
|---|---:|---|---|
| httpConfiguration.connectTimeout | 5000 | 2000–60000 ms | TCP 连接超时 |
| httpConfiguration.readTimeout | 10000 | 2000–60000 ms | HTTP 读取超时 |
| httpConfiguration.useHttpsProxy / httpsProxy | 未设置 | bool / URL | 显式 HTTPS 代理配置，优先于环境变量 |

超时单位为毫秒。`0` 使用默认值；超出范围的值会在启动时被拒绝。

### 代理路由

环境代理默认关闭。通过环境变量使用代理时，省略配置文件中的显式代理设置，
并在初始化 Core 前同时设置：

```bash
export IDAAS_USE_HTTPS_PROXY=true
export HTTPS_PROXY='http://127.0.0.1:3128'
```

将地址替换为可达的 HTTP(S) 代理。仅设置 `HTTPS_PROXY` 不会启用代理。
若请求仍然直连，先检查启用开关，以及文件中是否显式设置了 `useHttpsProxy: false`。

使用 Core 默认 HTTP 客户端时，默认插件在预热和刷新期间借用 Core 传输，
复用已冻结的代理路由及连接池。文件中显式配置 `useHttpsProxy: false` 时走直连，
即使环境中配置了代理。传输由 Core 管理，`factory.Reset()` 时关闭空闲连接。

向 Core 注入自定义 HTTP 客户端时，插件使用单独的 Core 托管传输，并继承该客户端的
代理快照。自定义客户端未提供快照时，插件走直连。

需要单独指定由调用方管理的 EIAM 客户端时，调用
`NewCredentialProvider().WithHTTPClient(client)`，并在初始化 Core 前替换
注册表中的 `alibabacloud.PluginName`。调用方负责客户端生命周期及超时、代理配置。
客户端须支持并发请求和 Context 取消，并实现 `RequireVerifiedTLS() error`。

### OAuth client ID 与 EIAM 应用 ID 不同

用 `NewCredentialProviderWithApplicationIDResolver` 按实例和 OAuth client ID
映射到 EIAM 应用 ID，配置中的 `clientId` 保留 OAuth client ID。
初始化 Core 前，在 Core 插件注册表注销 `alibabacloud.PluginName`，再注册
配置后的 Provider，并处理两步的错误。映射失败或返回空值时，获取令牌会报错。
映射函数须支持并发调用并响应 Context 取消。Core 可以直接复用缓存的令牌，
因此每条映射在进程生命周期内应保持稳定。更新映射后，重启应用使其生效。

## 使用

通过匿名导入完成自动注册：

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

    // 切勿打印或记录访问令牌。
    fmt.Printf("Credential obtained: type=%s expiresIn=%ds\n",
        cred.GetTokenType(), cred.GetExpiresIn())
}
```

运行示例：

```bash
go run ./samples/plugin_authentication.go \
  -config ~/.cloud_idaas/client-config.json
```

默认模式使用 Core 共享传输。加上 `-reuse-eiam-transport` 可试用由调用方管理的
EIAM 客户端接法：示例只解析一次代理路由，再将同一路由提供给 Core 和 EIAM；
退出时先重置 Core，再关闭注入客户端的空闲连接。

## 故障排查

### 配置错误

| 错误码 | 原因 |
|---|---|
| `IDaaSCredentialProviderFactoryNotInit` | 工厂未初始化。请先调用 `factory.Init(path)` 加载配置 |
| `IDaaSInstanceIdNotFound` | `idaasInstanceId` 为空 |
| `ClientIdNotFound` | `clientId` 为空 |
| `ApplicationIdResolutionError` | 配置的应用 ID 映射函数失败或返回空值 |
| `OpenApiEndpointNotFound` | `openApiEndpoint` 为空、非 HTTPS、非官方 EIAM Endpoint，或包含路径/IP/非 443 端口 |
| `AlibabaCloudTlsVerificationRequired` | 必须校验 TLS 证书。删除 `httpConfiguration.unsafeIgnoreSslCert` 或设为 `false` |
| `ConnectTimeoutNotValid` | `connectTimeout` 不在 2000–60000 ms 范围内 |
| `ReadTimeoutNotValid` | `readTimeout` 不在 2000–60000 ms 范围内 |
| `InvalidProxyConfiguration` | 环境启用开关不是 `true`/`false`，或选中的代理 URL 无效；检查 `IDAAS_USE_HTTPS_PROXY` 及文件或环境中的代理地址 |
| `InvalidScope` | Scope 为空、超过 4096 字节、去重前超过 100 对，或存在格式错误的 `audience\|scopeValue` 对 |
| `MultipleAudienceNotSupported` | Scope 项引用了多个不同的 audience |
| `UnsafeSDKDebugConfiguration` | `DEBUG` 包含 `dara`、`tea` 或 `credential`，会启用可能泄漏凭据的上游日志；须在进程启动前移除这些标志 |

### 运行时错误

| 错误码 | 原因 |
|---|---|
| `AlibabaCloudCredentialError` | 阿里云默认凭证链未找到凭证 |
| `EIAMClientError` | EIAM OpenAPI 客户端创建失败 |
| `GenerateOAuthTokenError` | EIAM `GenerateOauthToken` 调用失败且无可用的服务端错误码 |
| `InvalidTokenResponse` | EIAM 返回了不完整、为空或已过期的令牌 |
| `ProxyError` | 无法连接选中的代理；检查代理地址和监听状态。请求不会回退为直连 |

EIAM API 返回 HTTP 错误时，按以下方式分类：

| HTTP 状态码 | 错误类别 |
|---|---|
| 500+ | ServerError |
| 400–499 | ClientError |
| 其他（`0` 表示无 HTTP 响应的传输失败，如连接超时、DNS 解析失败） | HttpError |

错误保留类别、经过长度和格式校验的服务端错误码，以及可用时的结构化 `RequestId()`。上游错误消息、响应正文和原始 cause 可能含凭据，因此不向调用方透出。取消和超时仍可通过 `errors.Is(err, context.Canceled)` 或 `context.DeadlineExceeded` 判断。

取消 Context 后，调用方停止等待阿里云凭据查询。不支持 Context 的凭据源可能继续运行到自身超时。
令牌缓存与轮转由 Core 管理。

### 升级至 `v0.1.3-beta.0`

将 `github.com/cloud-idaas/idaas-go-core-sdk/errors` 导入为 `coreerrors`。请把依赖 `GenerateOAuthTokenError` 兜底码的分支改为检查 `coreerrors.Classify(err)` 的 `Kind`、`StatusCode`、`ErrorCode` 和 `RequestId`。插件在 OpenAPI 处理响应前提取格式合法的服务端错误码、响应体或 `X-IDaaS-Request-Id` 等响应头中的请求 ID，并保留 `Retry-After`。POP 返回 HTTP 200、`code=401` 且缺少 `TokenResponse` 时按 401 认证失败处理。

- HTTP 400 `Throttling.User` 仍是 `ClientError`，`coreerrors.IsThrottling(err)` 返回 `true`。HTTP 500 `UnauthorizedOperation` 仍是 `ServerError`，`coreerrors.IsRetryable(err)` 返回 `false`。
- Core 的 `factory.Init` 只对预热限流和瞬态失败最多重试 3 次。每次重试前记录脱敏警告，本地等待依次为 250–500、500–1000、1000–2000 毫秒，有效 `Retry-After` 可延长单次等待至 5 秒，超过则停止。最终失败时返回错误并回到未初始化状态。请勿在 `WithHTTPClient` 注入的传输层叠加自动重试。
- 普通续期失败时 Core 保留有效令牌并冷却，不执行预热重试。预取失败时两种模式均可返回有效值。进入 `stale` 后，只有 `LENIENT` 可在失败或冷却期间回退，`STRICT` 返回错误。过期令牌不可交付。

## 开发验证

构建、静态检查及发布版 Core 的单元测试见[贡献指南](CONTRIBUTING.md)。
真实 EIAM API 的环境准备与执行步骤见[集成测试指南](INTEGRATION_TEST_zh.md)，
发布顺序与制品验证见[发布流程](RELEASE.md)，升级变化见[变更记录](CHANGELOG.md)。

## 支持与反馈

- **问题反馈**：如有疑问或建议，请在
  [GitHub Issue](https://github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin/issues) 提交。
- **安全漏洞**：请参阅 [SECURITY.md](SECURITY.md)，请勿公开提 Issue。

## 许可证

本项目使用 Apache License 2.0，详见 [LICENSE](LICENSE) 和 [NOTICE](NOTICE)。
