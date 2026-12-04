# 集成测试指南

> 本文档的英文版见 [INTEGRATION_TEST.md](INTEGRATION_TEST.md)。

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

脚本按“命令行参数 → `IDAAS_CONFIG_FILE` → 默认路径”的顺序选择配置，并将路径传给测试进程。直接运行 `go test` 时，也可用 `IDAAS_CONFIG_FILE=/path/to/config.json` 指定配置。显式指定的配置无法加载时，测试失败；仅未指定路径且默认文件不可用时跳过。脚本禁用测试缓存，避免将旧结果当作本次验收。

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

