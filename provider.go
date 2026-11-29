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
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	eiam "github.com/alibabacloud-go/eiam-20211201/v2/client"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/aliyun/credentials-go/credentials"
	"github.com/cloud-idaas/idaas-go-core-sdk/config"
	"github.com/cloud-idaas/idaas-go-core-sdk/constants"
	"github.com/cloud-idaas/idaas-go-core-sdk/credential"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
	"github.com/cloud-idaas/idaas-go-core-sdk/factory"
	sdkhttp "github.com/cloud-idaas/idaas-go-core-sdk/http"
	coreprovider "github.com/cloud-idaas/idaas-go-core-sdk/provider"
)

type eiamTokenClient interface {
	GenerateOauthTokenWithOptions(
		request *eiam.GenerateOauthTokenRequest,
		runtime *dara.RuntimeOptions,
	) (*eiam.GenerateOauthTokenResponse, error)
}

type credentialFactory func() (credentials.Credential, error)
type clientFactory func(*openapi.Config) (eiamTokenClient, error)

const (
	minHTTPTimeoutMillis = 2000
	maxHTTPTimeoutMillis = 60000
)

// Upstream SDKs capture DEBUG during package initialization, before our transport runs.
var unsafeSDKDebug = hasUnsafeSDKDebug(os.Getenv("DEBUG"))

func hasUnsafeSDKDebug(value string) bool {
	for _, flag := range strings.Split(value, ",") {
		if flag == "dara" || flag == "tea" || flag == "credential" {
			return true
		}
	}
	return false
}

// CredentialProvider obtains IDaaS machine credentials through Alibaba Cloud
// EIAM. Token caching and refresh coordination are handled by the Core SDK.
type CredentialProvider struct {
	newCredential credentialFactory
	newClient     clientFactory
	now           func() time.Time
}

var (
	_ coreprovider.PluginCredentialProvider            = (*CredentialProvider)(nil)
	_ coreprovider.PluginCredentialProviderWithContext = (*CredentialProvider)(nil)
	_ coreprovider.PluginCredentialProviderWithConfig  = (*CredentialProvider)(nil)
)

// AlibabaCloudPlugin is retained as a compatibility alias.
type AlibabaCloudPlugin = CredentialProvider

// NewCredentialProvider creates a provider backed by the Alibaba Cloud default
// credential chain and the official EIAM SDK.
func NewCredentialProvider() *CredentialProvider {
	return newCredentialProvider(
		defaultCredentialFactory,
		defaultClientFactory,
		time.Now,
	)
}

func defaultCredentialFactory() (credentials.Credential, error) {
	return credentials.NewCredential(nil)
}

func defaultClientFactory(config *openapi.Config) (eiamTokenClient, error) {
	return eiam.NewClient(config)
}

func newCredentialProvider(
	newCredential credentialFactory,
	newClient clientFactory,
	now func() time.Time,
) *CredentialProvider {
	return &CredentialProvider{
		newCredential: newCredential,
		newClient:     newClient,
		now:           now,
	}
}

// GetName returns the stable name used to select this plugin in IDaaS
// configuration.
func (p *CredentialProvider) GetName() string {
	return PluginName
}

// GetIDaaSCredential obtains an OAuth2 access token from Alibaba Cloud EIAM.
// Scope must contain one or more "audience|scopeValue" items sharing the same
// audience. The method never logs credential material; the Core SDK owns token
// caching and refresh behavior.
func (p *CredentialProvider) GetIDaaSCredential(scope string) (*credential.IDaaSTokenResponse, error) {
	return p.GetIDaaSCredentialWithContext(context.Background(), scope)
}

// GetIDaaSCredentialWithContext obtains a standard response and honors ctx.
// Cancellation stops waiting for cloud credentials; an upstream lookup without
// context support may continue until its own timeout, under a concurrency limit.
func (p *CredentialProvider) GetIDaaSCredentialWithContext(ctx context.Context, scope string) (*credential.IDaaSTokenResponse, error) {
	return p.GetIDaaSCredentialWithConfig(ctx, scope, factory.GetInstance().GetConfig()) //nolint:staticcheck // Core exposes the complete legacy-call configuration snapshot only through the instance API.
}

// GetIDaaSCredentialWithConfig uses only this invocation's configuration snapshot.
func (p *CredentialProvider) GetIDaaSCredentialWithConfig(ctx context.Context, scope string, cfg *config.IDaaSClientConfig) (*credential.IDaaSTokenResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg = cfg.Clone()
	if cfg == nil {
		return nil, sdkerrors.NewConfigError(
			constants.IDaaSCredentialProviderFactoryNotInit,
			"IDaaS credential provider factory is not initialized",
			nil,
		)
	}
	if strings.TrimSpace(cfg.InstanceId) == "" {
		return nil, sdkerrors.NewConfigError(constants.IDaaSInstanceIdNotFound, "IDaaS instance ID is required", nil)
	}
	if strings.TrimSpace(cfg.ClientId) == "" {
		return nil, sdkerrors.NewConfigError(constants.ClientIdNotFound, "client ID is required", nil)
	}

	parsedScope, err := parseAudienceScope(scope)
	if err != nil {
		return nil, err
	}
	endpoint, err := parseAndValidateEndpoint(cfg.OpenApiEndpoint)
	if err != nil {
		return nil, err
	}
	if err := validateHTTPTimeouts(cfg.HttpConfiguration); err != nil {
		return nil, err
	}
	if unsafeSDKDebug || hasUnsafeSDKDebug(os.Getenv("DEBUG")) {
		return nil, sdkerrors.NewConfigError(errCodeUnsafeSDKDebug, "disable Alibaba Cloud SDK DEBUG flags (dara, tea, credential) before starting the process to protect credentials", nil)
	}

	newCredential := p.newCredential
	if newCredential == nil {
		newCredential = defaultCredentialFactory
	}
	newClient := p.newClient
	if newClient == nil {
		newClient = defaultClientFactory
	}
	now := p.now
	if now == nil {
		now = time.Now
	}

	requestedAt := now()
	cloudCredential, err := newCredential()
	if err != nil {
		return nil, newCloudCredentialError(err)
	}

	ua, err := sdkhttp.BuildUserAgentWithConfiguration(cfg.HttpConfiguration)
	if err != nil {
		return nil, err
	}
	ua += " idaas-go-core-alibabacloud-authentication-plugin/" + resolvePluginVersion()
	if extra := os.Getenv("ALIBABA_CLOUD_USER_AGENT"); extra != "" {
		if err := config.ValidateUserAgentConfiguration(&config.HttpConfiguration{UserAgentApplicationName: extra}); err != nil {
			return nil, err
		}
		ua += " " + extra
	}
	if err := config.ValidateUserAgentValue(ua); err != nil {
		return nil, err
	}
	hc := config.DefaultHttpConfiguration()
	if cfg.HttpConfiguration != nil {
		hc = cfg.HttpConfiguration
		hc.ApplyDefaults()
	}
	transport := sdkhttp.NewDefaultHttpClientWithOptions(hc.ConnectTimeout, hc.ReadTimeout, hc.UnsafeIgnoreSSLCert)
	defer transport.CloseIdleConnections()
	clientConfig := &openapi.Config{
		UserAgent:  dara.String(ua),
		HttpClient: &coreHTTPBridge{ctx: ctx, client: transport},
		Credential: &contextCloudCredential{Credential: cloudCredential, ctx: ctx},
		Endpoint:   dara.String(endpoint),
		Protocol:   dara.String("HTTPS"),
	}
	runtime := &dara.RuntimeOptions{}
	if cfg.HttpConfiguration != nil {
		if cfg.HttpConfiguration.ConnectTimeout > 0 {
			clientConfig.ConnectTimeout = dara.Int(cfg.HttpConfiguration.ConnectTimeout)
			runtime.ConnectTimeout = dara.Int(cfg.HttpConfiguration.ConnectTimeout)
		}
		if cfg.HttpConfiguration.ReadTimeout > 0 {
			clientConfig.ReadTimeout = dara.Int(cfg.HttpConfiguration.ReadTimeout)
			runtime.ReadTimeout = dara.Int(cfg.HttpConfiguration.ReadTimeout)
		}
	}

	client, err := newClient(clientConfig)
	if err != nil {
		return nil, sdkerrors.NewClientError(errCodeEIAMClient, "failed to create the EIAM client", safeErrorCause(err))
	}

	request := &eiam.GenerateOauthTokenRequest{
		InstanceId:    dara.String(cfg.InstanceId),
		ApplicationId: dara.String(cfg.ClientId),
		Audience:      dara.String(parsedScope.audience),
		ScopeValues:   dara.StringSlice(parsedScope.scopeValues),
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	response, err := client.GenerateOauthTokenWithOptions(request, runtime)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, translateSDKError(err)
	}
	return mapTokenResponse(response, requestedAt, now())
}

func validateHTTPTimeouts(httpConfig *config.HttpConfiguration) error {
	if httpConfig == nil {
		return nil
	}
	if err := validateOptionalTimeout(httpConfig.ConnectTimeout, constants.ConnectTimeoutNotValid, "connectTimeout"); err != nil {
		return err
	}
	return validateOptionalTimeout(httpConfig.ReadTimeout, constants.ReadTimeoutNotValid, "readTimeout")
}

func validateOptionalTimeout(value int, code, field string) error {
	if value == 0 {
		return nil
	}
	if value < minHTTPTimeoutMillis || value > maxHTTPTimeoutMillis {
		return sdkerrors.NewConfigError(
			code,
			fmt.Sprintf("%s must be between %d and %d milliseconds", field, minHTTPTimeoutMillis, maxHTTPTimeoutMillis),
			nil,
		)
	}
	return nil
}
