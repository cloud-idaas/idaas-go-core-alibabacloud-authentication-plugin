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

package alibabacloud

import (
	"testing"
	"time"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/aliyun/credentials-go/credentials"
	"github.com/cloud-idaas/idaas-go-core-sdk/config"
	"github.com/cloud-idaas/idaas-go-core-sdk/credential"
	"github.com/cloud-idaas/idaas-go-core-sdk/enums"
	"github.com/cloud-idaas/idaas-go-core-sdk/factory"
	"github.com/cloud-idaas/idaas-go-core-sdk/plugin"
)

func TestCoreFactoryAndOfficialPluginShareStandardResponseContract(t *testing.T) {
	factory.Reset()
	registry := plugin.GetInstance()
	original, err := registry.GetPlugin(PluginName)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Unregister(PluginName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		factory.Reset()
		if err := registry.Unregister(PluginName); err != nil {
			t.Error(err)
		}
		if err := registry.Register(original); err != nil {
			t.Error(err)
		}
	})
	client := &fakeTokenClient{response: tokenResponse(dara.String("synthetic-contract-token"), dara.Int64(3600), dara.String("bearer"))}
	source := newCredentialProvider(
		func() (credentials.Credential, error) { return fakeCloudCredential{}, nil },
		func(*openapi.Config) (eiamTokenClient, error) { return client, nil },
		time.Now,
	)
	if err := registry.Register(source); err != nil {
		t.Fatal(err)
	}
	cfg := &config.IDaaSClientConfig{
		ClientId: "contract-client", InstanceId: "contract-instance", Scope: "resource|read",
		IssuerEndpoint: "https://example.test", TokenEndpoint: "https://example.test/token",
		OpenApiEndpoint: "https://eiam.cn-hangzhou.aliyuncs.com",
		AuthnConfiguration: &config.IdentityAuthenticationConfiguration{
			IdentityType: enums.AuthenticationIdentityClient, AuthnMethod: enums.TokenAuthnMethodPlugin, PluginName: PluginName,
		},
	}
	if err := factory.InitWithConfig(cfg); err != nil {
		t.Fatal(err)
	}
	provider, err := factory.GetIDaaSCredentialProvider()
	if err != nil {
		t.Fatal(err)
	}
	value, err := provider.GetCredential()
	if err != nil {
		t.Fatal(err)
	}
	response, ok := value.(*credential.IDaaSTokenResponse)
	if !ok || response.TokenType != "Bearer" || response.AccessToken != "synthetic-contract-token" || response.ExpiresAt == nil || response.GetExpiresAt() <= time.Now().Unix() {
		t.Fatal("Core did not validate and cache the official plugin response")
	}
	if client.request == nil || dara.StringValue(client.request.ApplicationId) != cfg.ClientId || dara.StringValue(client.request.InstanceId) != cfg.InstanceId {
		t.Fatal("plugin did not use the initialization configuration snapshot")
	}
}
