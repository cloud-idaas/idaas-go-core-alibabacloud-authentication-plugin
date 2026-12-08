// Copyright 2026 Alibaba Cloud
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

//go:build integration
// +build integration

package alibabacloud

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/alibabacloud-go/tea/dara"
	"github.com/aliyun/credentials-go/credentials"
	"github.com/cloud-idaas/idaas-go-core-sdk/config"
	"github.com/cloud-idaas/idaas-go-core-sdk/enums"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
	"github.com/cloud-idaas/idaas-go-core-sdk/factory"
)

// loadConfig 加载配置文件（使用 SDK 的 ConfigReader，会自动处理大小写归一化）
func loadConfig(t *testing.T) (*config.IDaaSClientConfig, *config.ProxyConfiguration) {
	t.Helper()

	configPath := os.Getenv("IDAAS_CONFIG_FILE")
	explicitConfig := configPath != ""
	if configPath == "" {
		configPath = "config/integration-config.json"
	}

	// 使用 SDK 的 ConfigReader 加载配置，会触发 UnmarshalJSON 的大小写归一化
	cfg, proxy, err := config.NewConfigReader().LoadFromFileWithProxy(configPath)
	if err != nil {
		if explicitConfig {
			t.Fatal("指定的集成测试配置加载失败，请检查配置路径和内容")
		}
		t.Skip("默认集成测试配置加载失败。可设置 IDAAS_CONFIG_FILE 指定路径")
	}

	return cfg, proxy
}

func validateIntegrationPluginConfig(cfg *config.IDaaSClientConfig) error {
	if cfg == nil || cfg.AuthnConfiguration == nil {
		return errors.New("EIAM integration requires plugin authentication configuration")
	}
	authn := cfg.AuthnConfiguration
	// Core defaults an omitted identityType to CLIENT during initialization.
	if authn.IdentityType != "" && authn.IdentityType != enums.AuthenticationIdentityClient {
		return errors.New("EIAM integration requires CLIENT identityType")
	}
	if authn.AuthnMethod != enums.TokenAuthnMethodPlugin || authn.PluginName != PluginName {
		return errors.New("EIAM integration requires PLUGIN authentication with alibabacloudPluginCredentialProvider")
	}
	return nil
}

// TestIntegration_GetIDaaSCredential_RealAPI 集成测试：调用真实的阿里云 EIAM API
func TestIntegration_GetIDaaSCredential_RealAPI(t *testing.T) {
	// 检查阿里云凭证
	if os.Getenv("ALIBABA_CLOUD_ACCESS_KEY_ID") == "" || os.Getenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET") == "" {
		t.Skip("阿里云凭证未设置，跳过集成测试。请设置 ALIBABA_CLOUD_ACCESS_KEY_ID 和 ALIBABA_CLOUD_ACCESS_KEY_SECRET")
	}

	// 加载配置文件
	cfg, proxy := loadConfig(t)
	if err := validateIntegrationPluginConfig(cfg); err != nil {
		t.Fatal(err)
	}

	// 初始化 factory
	factory.Reset()
	t.Cleanup(factory.Reset)
	err := factory.InitWithConfigAndProxy(cfg, proxy)
	if err != nil {
		t.Fatalf("InitWithConfigAndProxy() 失败: %v", err)
	}

	// 读取默认插件预热得到的凭证，沿用正式接入路径。
	provider, err := factory.GetIDaaSCredentialProvider()
	if err != nil {
		t.Fatalf("GetIDaaSCredentialProvider() 失败: %v", err)
	}

	cred, err := provider.GetCredential()
	if err != nil {
		t.Fatalf("GetCredential() 失败: %v", err)
	}

	// 验证返回的凭证
	if cred == nil {
		t.Fatal("返回的凭证为 nil")
	}

	accessToken := cred.GetAccessToken()
	if accessToken == "" {
		t.Error("AccessToken 为空")
	}

	expiresIn := cred.GetExpiresIn()
	if expiresIn <= 0 {
		t.Errorf("ExpiresIn 应该大于 0，实际值: %d", expiresIn)
	}

	tokenType := cred.GetTokenType()
	if tokenType == "" {
		t.Error("TokenType 为空")
	}

	t.Logf("✅ 成功获取 token:")
	t.Logf("   Token Type: %s", tokenType)
	t.Logf("   Expires In: %d 秒", expiresIn)
	t.Logf("   Access Token: [已隐藏，长度=%d]", len(accessToken))
}

// TestIntegration_GetIDaaSCredential_InvalidCredentials 集成测试：使用无效凭证
func TestIntegration_GetIDaaSCredential_InvalidCredentials(t *testing.T) {
	cfg, proxy := loadConfig(t)
	provider := NewCredentialProvider()
	provider.newCredential = func() (credentials.Credential, error) {
		return credentials.NewCredential(&credentials.Config{
			Type:            dara.String("access_key"),
			AccessKeyId:     dara.String("invalid_key"),
			AccessKeySecret: dara.String("invalid_secret"),
		})
	}

	_, err := provider.getIDaaSCredentialWithProxy(context.Background(), cfg.Scope, cfg, proxy)
	var clientErr *sdkerrors.ClientError
	if !errors.As(err, &clientErr) {
		t.Fatalf("期望 EIAM 返回无效访问密钥的客户端错误，实际为 %v", err)
	}
	switch clientErr.ErrorCode() {
	case "InvalidAccessKeyId", "InvalidAccessKeyId.NotFound":
		return
	default:
		t.Fatalf("期望 EIAM 返回 InvalidAccessKeyId 或 InvalidAccessKeyId.NotFound，实际为 %v", err)
	}
}
