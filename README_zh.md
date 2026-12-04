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
| [`idaas-go-core-sdk`](https://github.com/cloud-idaas/idaas-go-core-sdk) | v0.1.0-beta.4 |
| [`darabonba-openapi/v2`](https://github.com/alibabacloud-go/darabonba-openapi) | v2.1.16 |
| [`tea`](https://github.com/alibabacloud-go/tea) | v1.4.0 |
| [`credentials-go`](https://github.com/aliyun/credentials-go) | v1.4.13 |

## 安装

```bash
go get github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin
```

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
| identityType | 是 | 必须为 `CLIENT` |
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

超时单位为毫秒。`0` 使用默认值；超出范围的值会在启动时被拒绝。

### OAuth client ID 与 EIAM 应用 ID 不同

用 `NewCredentialProviderWithApplicationIDResolver` 按实例和 OAuth client ID
映射到 EIAM 应用 ID，配置中的 `clientId` 保留 OAuth client ID。
初始化 Core 前，在 Core 插件注册表注销 `alibabacloud.PluginName`，再注册
配置后的 Provider，并处理两步的错误。映射失败或返回空值时，获取令牌会报错。
映射函数须支持并发调用并响应 Context 取消。Core 可以直接复用缓存的令牌，
因此每条映射在进程生命周期内应保持稳定。更新映射后，重启应用使其生效。

## Core 对齐兼容性

当前版本使用已发布的 Core SDK `v0.1.0-beta.4`。`GetIDaaSCredential`、
`GetIDaaSCredentialWithContext` 和 `GetIDaaSCredentialWithConfig`
继续返回标准的 `(*credential.IDaaSTokenResponse, error)`。
仍使用早期插件契约的调用方需配套升级 Core 和插件。

`ExpiresAt == nil` 表示未提供绝对期限，由 Core 按调用开始时间加 `ExpiresIn` 推导；显式零、负数或已过期时间戳会被拒绝。自定义包装类型须显式返回内嵌的标准响应。Core 的通用凭证提供者接口保持不变。

## 使用

通过匿名导入完成自动注册：

```go
package main

import (
    "fmt"
    "log"

    "github.com/cloud-idaas/idaas-go-core-sdk/config"
    "github.com/cloud-idaas/idaas-go-core-sdk/factory"
    _ "github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin"
)

func main() {
    cfg, err := config.NewConfigReader().LoadWithPriority(
        "~/.cloud_idaas/client-config.json",
    )
    if err != nil {
        log.Fatal(err)
    }

    if err := factory.InitWithConfig(cfg); err != nil {
        log.Fatal(err)
    }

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

## 故障排查

### 配置错误

| 错误码 | 原因 |
|---|---|
| `IDaaSCredentialProviderFactoryNotInit` | 工厂未初始化。请先调用 `factory.InitWithConfig(cfg)` |
| `IDaaSInstanceIdNotFound` | `idaasInstanceId` 为空 |
| `ClientIdNotFound` | `clientId` 为空 |
| `ApplicationIdResolutionError` | 配置的应用 ID 映射函数失败或返回空值 |
| `OpenApiEndpointNotFound` | `openApiEndpoint` 为空、非 HTTPS、非官方 EIAM Endpoint，或包含路径/IP/非 443 端口 |
| `AlibabaCloudTlsVerificationRequired` | 必须校验 TLS 证书。删除 `httpConfiguration.unsafeIgnoreSslCert` 或设为 `false` |
| `ConnectTimeoutNotValid` | `connectTimeout` 不在 2000–60000 ms 范围内 |
| `ReadTimeoutNotValid` | `readTimeout` 不在 2000–60000 ms 范围内 |
| `InvalidScope` | Scope 为空、超过 4096 字节、去重前超过 100 对，或存在格式错误的 `audience\|scopeValue` 对 |
| `MultipleAudienceNotSupported` | Scope 项引用了多个不同的 audience |
| `UnsafeSDKDebugConfiguration` | `DEBUG` 包含 `dara`、`tea` 或 `credential`，会启用可能泄漏凭据的上游日志；须在进程启动前移除这些标志 |

### 运行时错误

| 错误码 | 原因 |
|---|---|
| `AlibabaCloudCredentialError` | 阿里云默认凭证链未找到凭证 |
| `EIAMClientError` | EIAM OpenAPI 客户端创建失败 |
| `GenerateOAuthTokenError` | EIAM `GenerateOauthToken` API 调用失败 |
| `InvalidTokenResponse` | EIAM 返回了不完整、为空或已过期的令牌 |

EIAM API 返回 HTTP 错误时，按以下方式分类：

| HTTP 状态码 | 错误类别 |
|---|---|
| 500+ | ServerError |
| 400–499 | ClientError |
| 其他（`0` 表示无 HTTP 响应的传输失败，如连接超时、DNS 解析失败） | HttpError |

错误保留类别、经过长度和格式校验的服务端错误码，以及可用时的结构化 `RequestId()`。上游错误消息、响应正文和原始 cause 可能含凭据，因此不向调用方透出。取消和超时仍可通过 `errors.Is(err, context.Canceled)` 或 `context.DeadlineExceeded` 判断。

取消 Context 后，调用方停止等待阿里云凭据查询。不支持 Context 的凭据源可能继续运行到自身超时。
令牌缓存与轮转由 Core 管理。

## 开发验证

```bash
gofmt -w .
go vet ./...
go test -race -cover ./...
```

针对真实 EIAM API 的集成测试，参见[集成测试指南](INTEGRATION_TEST_zh.md)。

参见 [CONTRIBUTING.md](CONTRIBUTING.md)、[SECURITY.md](SECURITY.md) 和
[CHANGELOG.md](CHANGELOG.md)。

## 支持与反馈

- **问题反馈**：如有疑问或建议，请在
  [GitHub Issue](https://github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin/issues) 提交。
- **安全漏洞**：请参阅 [SECURITY.md](SECURITY.md)，请勿公开提 Issue。

## 许可证

本项目使用 Apache License 2.0，详见 [LICENSE](LICENSE) 和 [NOTICE](NOTICE)。
