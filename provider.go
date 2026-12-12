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
	"reflect"
	"strings"
	"time"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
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
		request *eiamTokenRequest,
		runtime *dara.RuntimeOptions,
	) (*eiamTokenResponse, error)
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

// ApplicationIDResolver maps an IDaaS instance and OAuth client ID to the
// EIAM ApplicationId used to request a token. It must support concurrent
// invocations and honor cancellation. An empty result fails the request.
// Keep each mapping stable while Core uses the provider. Core can reuse
// cached credentials without invoking the resolver.
type ApplicationIDResolver func(ctx context.Context, instanceID, clientID string) (string, error)

// CredentialProvider obtains IDaaS machine credentials through Alibaba Cloud
// EIAM. Token caching and refresh coordination are handled by the Core SDK.
type CredentialProvider struct {
	newCredential        credentialFactory
	newClient            clientFactory
	now                  func() time.Time
	resolveApplicationID ApplicationIDResolver
	httpClient           sdkhttp.HttpClient
}

var (
	_ coreprovider.PluginCredentialProvider            = (*CredentialProvider)(nil)
	_ coreprovider.PluginCredentialProviderWithContext = (*CredentialProvider)(nil)
	_ coreprovider.PluginCredentialProviderWithConfig  = (*CredentialProvider)(nil)
)

// AlibabaCloudPlugin is retained as a compatibility alias.
type AlibabaCloudPlugin = CredentialProvider

// WithHTTPClient sets the caller-owned client for EIAM token requests. Set it
// before registering or using the provider. A non-nil client must honor request
// contexts, support concurrent use, and implement RequireVerifiedTLS() error.
// A nil client restores the plugin's default HTTP transport behavior.
func (p *CredentialProvider) WithHTTPClient(client sdkhttp.HttpClient) *CredentialProvider {
	p.httpClient = client
	return p
}

// NewCredentialProvider creates a provider backed by the Alibaba Cloud default
// credential chain and the official Alibaba Cloud OpenAPI runtime.
func NewCredentialProvider() *CredentialProvider {
	return newCredentialProvider(
		defaultCredentialFactory,
		defaultClientFactory,
		time.Now,
	)
}

// NewCredentialProviderWithApplicationIDResolver creates a provider for
// applications whose EIAM ApplicationId differs from their OAuth client ID.
// A nil resolver uses the configured client ID as the application ID.
func NewCredentialProviderWithApplicationIDResolver(resolve ApplicationIDResolver) *CredentialProvider {
	p := NewCredentialProvider()
	p.resolveApplicationID = resolve
	return p
}

func defaultCredentialFactory() (credentials.Credential, error) {
	return credentials.NewCredential(nil)
}

func defaultClientFactory(config *openapi.Config) (eiamTokenClient, error) {
	return newEIAMTokenClient(config)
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
	cfg := factory.GetInstance().GetConfig() //nolint:staticcheck // Core exposes the complete legacy-call configuration snapshot only through the instance API.
	return p.GetIDaaSCredentialWithConfig(ctx, scope, cfg)
}

// GetIDaaSCredentialWithConfig uses the client's configuration snapshot and
// borrows the factory transport when Core supplies it for this invocation.
func (p *CredentialProvider) GetIDaaSCredentialWithConfig(ctx context.Context, scope string, cfg *config.IDaaSClientConfig) (*credential.IDaaSTokenResponse, error) {
	if p.httpClient != nil {
		return p.getIDaaSCredential(ctx, scope, cfg, p.httpClient, nil)
	}
	f := factory.GetInstance()
	// Structural detection also allows this plugin to run with older Core releases.
	if source, ok := any(f).(interface {
		GetPluginHTTPClient(context.Context) (sdkhttp.HttpClient, error)
	}); ok {
		client, err := source.GetPluginHTTPClient(ctx)
		if err != nil {
			return nil, err
		}
		if client != nil {
			return p.getIDaaSCredential(ctx, scope, cfg, client, nil)
		}
	}
	if cfg != nil && f.IsInitialized() && reflect.DeepEqual(cfg, f.GetConfig()) {
		return p.getIDaaSCredentialWithProxy(ctx, scope, cfg, f.GetProxyConfig())
	}
	return p.getIDaaSCredential(ctx, scope, cfg, nil, nil)
}

func (p *CredentialProvider) getIDaaSCredentialWithProxy(ctx context.Context, scope string, cfg *config.IDaaSClientConfig, proxy *config.ProxyConfiguration) (*credential.IDaaSTokenResponse, error) {
	if proxy == nil {
		direct := false
		proxy = &config.ProxyConfiguration{UseHttpsProxy: &direct}
	}
	return p.getIDaaSCredential(ctx, scope, cfg, p.httpClient, proxy)
}

func (p *CredentialProvider) getIDaaSCredential(ctx context.Context, scope string, cfg *config.IDaaSClientConfig, transport sdkhttp.HttpClient, proxyConfig *config.ProxyConfiguration) (*credential.IDaaSTokenResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg = cfg.Clone()
	proxyConfig = proxyConfig.Clone()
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
	if cfg.HttpConfiguration != nil && cfg.HttpConfiguration.UnsafeIgnoreSSLCert {
		return nil, sdkerrors.NewConfigError(errCodeTLSVerificationRequired, "Alibaba Cloud EIAM requires TLS certificate verification. Remove httpConfiguration.unsafeIgnoreSslCert or set it to false", nil)
	}
	if err := validateHTTPTimeouts(cfg.HttpConfiguration); err != nil {
		return nil, err
	}
	if transport != nil {
		tls, ok := transport.(interface{ RequireVerifiedTLS() error })
		if !ok || tls.RequireVerifiedTLS() != nil {
			return nil, sdkerrors.NewConfigError(errCodeTLSVerificationRequired, "Alibaba Cloud EIAM requires an HTTP client with verified TLS", nil)
		}
	}
	if unsafeSDKDebug || hasUnsafeSDKDebug(os.Getenv("DEBUG")) {
		return nil, sdkerrors.NewConfigError(errCodeUnsafeSDKDebug, "disable Alibaba Cloud SDK DEBUG flags (dara, tea, credential) before starting the process to protect credentials", nil)
	}

	applicationID := cfg.ClientId
	if p.resolveApplicationID != nil {
		resolved, err := p.resolveApplicationID(ctx, cfg.InstanceId, cfg.ClientId)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		applicationID = strings.TrimSpace(resolved)
		if err != nil || applicationID == "" {
			return nil, sdkerrors.NewConfigError(errCodeApplicationID, "failed to resolve EIAM application ID", safeErrorCause(err))
		}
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
	if transport == nil {
		owned, err := sdkhttp.NewDefaultHttpClientWithProxy(cfg.HttpConfiguration, proxyConfig)
		if err != nil {
			return nil, err
		}
		defer owned.CloseIdleConnections()
		transport = owned
	}
	bridge := &coreHTTPBridge{ctx: ctx, client: transport}
	clientConfig := &openapi.Config{
		UserAgent:  dara.String(ua),
		HttpClient: bridge,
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

	request := &eiamTokenRequest{
		InstanceId:    dara.String(cfg.InstanceId),
		ApplicationId: dara.String(applicationID),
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
		return nil, sdkerrors.WithRetryMetadata(translateSDKError(err, bridge.responseRequestID), bridge.responseRetryMetadata)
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
