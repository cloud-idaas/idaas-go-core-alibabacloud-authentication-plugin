# 集成测试指南

> 本文档的英文版见 [INTEGRATION_TEST.md](INTEGRATION_TEST.md)。

真实 API 测试通过 `integration` 标签调用 EIAM `GenerateOauthToken`。
启用该标签后，默认配置不可用时跳过受影响的测试；显式指定的配置无法加载时失败。
共享传输和真实代理测试还需启用第二个标签，见后文。无标签的 `go test` 不包含真实 API 测试。

## 前置条件

### 1. 配置阿里云凭证

运行正向取证用例或集成脚本时，设置以下环境变量：

```bash
export ALIBABA_CLOUD_ACCESS_KEY_ID='你的AK'
export ALIBABA_CLOUD_ACCESS_KEY_SECRET='你的SK'
```

### 2. 准备 IDaaS 配置文件

复制模板并编辑：

```bash
cp config/integration-config.json.template config/integration-config.json
vim config/integration-config.json
```

配置文件示例：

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

**配置字段说明：**

| 字段 | 必填 | 说明 |
|------|------|------|
| idaasInstanceId | ✓ | IDaaS 实例 ID |
| clientId | ✓ | 应用 ID |
| issuer | ✓ | OAuth2 issuer 端点 |
| tokenEndpoint | ✓ | OAuth2 token 端点 |
| scope | ✓ | 权限范围（格式：`audience\|scopeValue`） |
| openApiEndpoint | ✓ | EIAM OpenAPI 端点（裸 host 即可，运行时自动补全 `https://`） |
| authnMethod | ✓ | 认证方式，大小写不敏感；IDaaS 配置信息接口返回大写 `PLUGIN`，SDK 枚举规范值为小写 `plugin` |
| pluginName | ✓ | 必须为 `alibabacloudPluginCredentialProvider`，填错会导致 Core SDK 解析不到本插件 |
| httpConfiguration.connectTimeout / readTimeout | ✗ | 可选，单位毫秒；有效范围 2000–60000，`0` 使用默认值 |

杭州预发联验显式配置 `openApiEndpoint=eiam-pre.cn-hangzhou.aliyuncs.com`，
并使用能够访问该服务的网络；保持 HTTPS 证书校验和 443 端口。
`OpenApiEndpointNotFound` 属于本地端点校验，应与服务端 `InvalidVersion` 等
错误分开定位。遇到 `AlibabaCloudTlsVerificationRequired` 时，删除
`httpConfiguration.unsafeIgnoreSslCert` 或设为 `false`。
与官方 SDK 对照时，自定义 HTTP 适配层须完整保留 API 版本、
操作名、签名及 Content-Type 等原始请求头值。

## 运行集成测试

### 方式 1：使用运行脚本（推荐）

```bash
./run_integration_test.sh
```

或指定配置文件：

```bash
./run_integration_test.sh config/integration-config.json
```

### 方式 2：直接运行 go test

```bash
go test -count=1 -v -tags=integration -run TestIntegration
```

脚本按“命令行参数 → `IDAAS_CONFIG_FILE` → 默认路径”的顺序选择配置，并将路径传给测试进程。直接运行 `go test` 时，也可用 `IDAAS_CONFIG_FILE=/path/to/config.json` 指定配置。显式指定的配置无法加载时，测试失败；仅未指定路径且默认文件不可用时跳过。脚本禁用测试缓存，避免将旧结果当作本次验收。以上两种命令运行下文的取证与生命周期测试，不会启用额外的共享传输和真实代理测试。

正向用例保留文件中的独立代理设置，将客户端和代理配置一并用于 Core 初始化，
再读取默认注册插件预热得到的凭证。无效凭据用例直接将同一份客户端和代理设置
传给其 Provider。当前依赖的已发布 Core `v0.1.2-beta.0` 支持默认共享传输，
可运行[发布版 Core 测试](CONTRIBUTING.md#testing-with-the-published-core)。
旧版 Core 配套存在[兼容性说明](CHANGELOG.md#core-compatibility)中的路由限制。

可离线检查这条配置读取路径是否保留文件中的显式代理开关和地址，不会访问 EIAM：

```sh
go test -count=1 -tags=integration -run '^TestIntegrationConfigurationRetainsFileProxySettings$' .
```

该用例只验证配置保留，不证明真实路由或授权成功。使用合成凭据验证预热与刷新路由，
参见[发布版 Core 测试](CONTRIBUTING.md#testing-with-the-published-core)。

## 测试用例

### 1. TestIntegration_GetIDaaSCredential_RealAPI

调用真实的阿里云 EIAM API 获取 token，验证：
- 能够成功获取 access token
- token 类型正确
- 过期时间有效

### 2. TestIntegration_GetIDaaSCredential_InvalidCredentials

使用合成的无效访问密钥调用 EIAM，断言返回客户端错误，错误码为
`InvalidAccessKeyId` 或 `InvalidAccessKeyId.NotFound`。
可以使用测试配置文件单独运行：

```bash
IDAAS_CONFIG_FILE=config/integration-config.json go test -count=1 -tags=integration -run '^TestIntegration_GetIDaaSCredential_InvalidCredentials$'
```

## 取证与生命周期测试

除上述两条真实 API 用例外，测试集还包含以下用例：

```sh
GOWORK=off go test -count=1 -race -tags=integration -run '^TestIntegration' .
```

| 用例 | 验证内容 | 是否访问真实 EIAM |
| --- | --- | --- |
| `TestIntegration_DirectProvider/host` | 裸 host 端点；签名、序列化、TLS；Bearer、有效期及归一化过期时间 | 是 |
| `TestIntegration_DirectProvider/https_url` | 显式 HTTPS URL 端点取得有效 token | 是 |
| `TestIntegration_DirectProvider/application_id_resolver` | 与 ApplicationId 不同的 client 别名经 resolver 映射后取证，核对 resolver 输入 | 是 |
| `TestIntegration_DirectProvider/caller_owned_transport` | 注入调用方创建的 Core HTTP client 后取证 | 是 |
| `TestIntegration_FactoryCacheRefreshAndReset` | 预热与首次读取共用一次取证；8 路并发命中缓存；Invalidate 后重新取证；Reset 后再次预热 | 是 |
| `TestIntegration_CancelledContext` | 已取消上下文返回 context.Canceled 且不返回 token | 否 |
| `TestIntegrationRealAPIRejectsNonPluginConfiguration`、`TestIntegrationPluginConfigurationValidation` | 拒绝非插件配置、错误身份或插件名；接受显式及默认 CLIENT | 否 |
| `TestIntegrationConfigurationRetainsFileProxySettings` | 文件代理配置保留（代理/直连两种情况） | 否 |
| `TestIntegrationRunnerPassesConfigAndDisablesCache` | 参数及环境变量配置路径传递、禁用测试缓存、日志不泄漏配置 | 否 |

生命周期用例仅计数真实 OpenAPI client 的创建，不替换签名、网络或服务响应。
刷新通过显式 `Invalidate` 触发，不要求前后 token 内容不同。
它不验证自然过期的定时刷新、刷新期间 EIAM 故障，也不证明跨请求 TCP 连接复用。
真实代理链路、STS/RAM Role/ECS/RRSA 凭证链需要各自环境；本套真实用例使用环境 AK/SK。
代理路由和连接复用的本地服务回归见 `proxy_factory_test.go`，
新版 Core 默认共享传输回归见 `core_transport_integration_test.go`。

### 默认共享传输

使用已发布 Core `v0.1.2-beta.0` 时，在插件目录关闭 workspace 替换，
设置前置条件中的云凭据环境变量，并显式指定真实测试配置：

```sh
IDAAS_CONFIG_FILE=/path/to/config.json GOWORK=off go test -race -count=1 \
  -tags=integration,core_transport_integration \
  -run '^TestIntegration_DefaultFactorySharedTransport$' .
```

`TestIntegration_DefaultFactorySharedTransport` 使用默认注册插件访问真实 EIAM，
验证 JSON `useHttpsProxy: false` 覆盖不可达的环境代理、预热和两次刷新共用同一
Core transport 与 TLS 连接，以及 Reset 后重新创建 transport 和连接。
它通过 `httptrace` 观察实际连接，不替换 OpenAPI 签名或服务响应。
此用例要求显式 `IDAAS_CONFIG_FILE` 及阿里云环境凭据；两个标签同时启用。
仅有 `integration` 标签时，不应声称已验证新版默认共享传输。

验证后续未发布的 Core 改动时，按[未发布 Core 联验](CONTRIBUTING.md#testing-with-an-unreleased-core)
准备独立 workspace，确认选中目标检出目录，再启用两个标签运行。
记录两个仓库的提交号；workspace 结果不能替代发布依赖的验证。

### 认证插件真实代理场景

`TestIntegration_ProxyLive` 专门验证认证插件的 `GenerateOauthToken` 跳，
不调用 PAM STS 或任何 Adapter。准备已有的受控代理、可读代理日志及获准的云凭据来源，
按[代理路由配置](README_zh.md#代理路由)为每个场景准备独立配置文件，
每个场景启动独立测试进程：

```sh
IDAAS_IT_PROXY_LIVE=on IDAAS_CONFIG_FILE=/path/to/case.json \
  GOWORK=off go test -count=1 -v -tags=integration,core_transport_integration \
  -run '^TestIntegration_ProxyLive$' .
```

测试未发布 Core 时，将 `GOWORK=off` 换成上一节准备的 workspace 路径。
测试使用默认注册插件，
只在创建真实 OpenAPI client 时附加 `httptrace` 观察，不注入 `WithHTTPClient`。
成功路径验证预热、缓存读取和两次 Invalidate 刷新使用同一 Core transport；
输出仅含连接地址、复用状态、TLS 校验、token 存在性与有效期。
代理日志应在工厂 Reset 关闭连接后按 inode 和字节偏移读取增量，
与逐请求连接证据关联，不能只凭取得 token 判断代理生效。
日志轮转或截断时需重新采集证据。

预期失败场景设置 `IDAAS_IT_EXPECT_ERROR=ProxyError` 或
`InvalidProxyConfiguration`，验证预热失败且工厂未初始化。
程序显式关闭代理的变体使用 `IDAAS_IT_PROGRAM_FALSE=true`。
这些开关只用于测试驱动，不是 SDK 产品配置。

Core `v0.1.2-beta.0` 中，JSON `useHttpsProxy: false` 与程序显式 false 都选择直连。
与“文件 false 回退环境代理”的 Python 基线对比时，应记录契约差异，
不要将 Go 的直连结果写成符合该基线的 PASS。
本测试使用强制刷新，不代表自然定时刷新或六小时长稳已通过。

## 常见问题

### Q: 提示"环境变量未设置"
A: 确保已设置 `ALIBABA_CLOUD_ACCESS_KEY_ID` 和 `ALIBABA_CLOUD_ACCESS_KEY_SECRET`

### Q: 提示"配置文件不存在"
A: 先复制模板：`cp config/integration-config.json.template config/integration-config.json`

### Q: 测试失败，返回认证错误
A: 检查：
1. AK/SK 是否正确
2. IDaaS 实例 ID 是否正确
3. 应用是否已授权对应的 scope
4. 网络是否可以访问 EIAM OpenAPI 端点

## 安全提示

⚠️ **重要**：
- 不要将 AK/SK 提交到代码仓库
- 不要将包含真实配置的文件提交到 Git
- 使用 `.gitignore` 忽略 `config/integration-config.json`
- 测试完成后及时清理环境变量

