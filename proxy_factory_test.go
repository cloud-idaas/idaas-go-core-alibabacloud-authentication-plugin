package alibabacloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/aliyun/credentials-go/credentials"
	"github.com/cloud-idaas/idaas-go-core-sdk/config"
	"github.com/cloud-idaas/idaas-go-core-sdk/constants"
	"github.com/cloud-idaas/idaas-go-core-sdk/credential"
	"github.com/cloud-idaas/idaas-go-core-sdk/enums"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
	"github.com/cloud-idaas/idaas-go-core-sdk/factory"
	sdkhttp "github.com/cloud-idaas/idaas-go-core-sdk/http"
	"github.com/cloud-idaas/idaas-go-core-sdk/plugin"
)

type overridingCredentialProvider struct{ *CredentialProvider }

func (*overridingCredentialProvider) GetIDaaSCredentialWithConfig(context.Context, string, *config.IDaaSClientConfig) (*credential.IDaaSTokenResponse, error) {
	return &credential.IDaaSTokenResponse{AccessToken: "custom-override", TokenType: "Bearer", ExpiresIn: 3600}, nil
}

type delegatingCredentialProvider struct{ *CredentialProvider }
type proxyContextTestKey struct{}

func (p *delegatingCredentialProvider) GetIDaaSCredentialWithConfig(ctx context.Context, scope string, cfg *config.IDaaSClientConfig) (*credential.IDaaSTokenResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ctx = context.WithValue(ctx, proxyContextTestKey{}, "fixture")
	return p.CredentialProvider.GetIDaaSCredentialWithConfig(ctx, scope, cfg)
}

func TestAutoRegisteredPluginUsesPublishedCoreProxyBehavior(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		delegate   bool
	}{
		{name: "explicit", mode: "explicit"},
		{name: "direct", mode: "direct"},
		{name: "empty_proxy_address", mode: "empty_proxy_address"},
		{name: "file_environment", mode: "file_environment"},
		{name: "custom_without_snapshot", mode: "custom_without_snapshot"},
		{name: "derived_context_explicit", mode: "explicit", delegate: true},
		{name: "derived_context_direct", mode: "direct", delegate: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mode := tc.mode
			factory.Reset()
			t.Cleanup(factory.Reset)
			const environmentRoute = "http://environment.example.test:3128"
			t.Setenv("IDAAS_USE_HTTPS_PROXY", "true")
			t.Setenv("HTTPS_PROXY", environmentRoute)
			if mode == "custom_without_snapshot" {
				client, err := sdkhttp.NewDefaultHttpClientWithProxy(nil, &config.ProxyConfiguration{UseHttpsProxy: boolPtr(false)})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(client.CloseIdleConnections)
				factory.GetInstance().WithHttpClient(struct{ sdkhttp.HttpClient }{client})
			}
			enabled := mode == "explicit"
			address := "http://explicit.example.test:3128"
			if mode == "empty_proxy_address" {
				enabled = true
				address = ""
			}
			proxy := &config.ProxyConfiguration{UseHttpsProxy: &enabled, HttpsProxy: &address}
			want := ""
			if enabled {
				want = address
			}
			if mode == "direct" {
				if err := json.Unmarshal([]byte(`{"useHttpsProxy":false}`), proxy); err != nil {
					t.Fatal(err)
				}
				// The published Core treats file false as environment fallback.
				want = environmentRoute
			}
			if mode == "file_environment" {
				if err := json.Unmarshal([]byte(`{}`), proxy); err != nil {
					t.Fatal(err)
				}
				want = environmentRoute
			}
			registry := plugin.GetInstance()
			registered, err := registry.GetPlugin(PluginName)
			if err != nil {
				t.Fatal(err)
			}
			p := registered.(*CredentialProvider)
			originalCredential, originalClient := p.newCredential, p.newClient
			t.Cleanup(func() { p.newCredential, p.newClient = originalCredential, originalClient })
			if tc.delegate {
				if err := registry.Unregister(PluginName); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					factory.Reset()
					_ = registry.Unregister(PluginName)
					if err := registry.Register(p); err != nil {
						t.Error(err)
					}
				})
				if err := registry.Register(&delegatingCredentialProvider{p}); err != nil {
					t.Fatal(err)
				}
			}
			_, paired := any(factory.GetInstance()).(interface {
				GetPluginHTTPClient(context.Context) (sdkhttp.HttpClient, error)
			})
			p.newCredential = func() (credentials.Credential, error) { return fakeCloudCredential{}, nil }
			calls := 0
			p.newClient = func(cfg *openapi.Config) (eiamTokenClient, error) {
				calls++
				bridge := cfg.HttpClient.(*coreHTTPBridge)
				snapshot := sdkhttp.ProxyConfigSnapshot(bridge.client)
				got := ""
				if snapshot != nil && snapshot.UseHttpsProxy != nil && *snapshot.UseHttpsProxy && snapshot.HttpsProxy != nil {
					got = *snapshot.HttpsProxy
				}
				expected := want
				if paired {
					if mode == "direct" {
						expected = ""
					}
				} else if calls == 1 {
					expected = environmentRoute
				}
				if got != expected {
					return nil, fmt.Errorf("plugin route differs from initialized Core route")
				}
				return &fakeTokenClient{response: &eiamTokenResponse{Body: &eiamTokenBody{TokenResponse: &eiamTokenData{
					AccessToken: dara.String("synthetic-token"), TokenType: dara.String("Bearer"), ExpiresIn: dara.Int64(3600),
				}}}}, nil
			}
			cfg := map[string]interface{}{
				"clientId": "client", "idaasInstanceId": "instance", "scope": "api.example.test|read",
				"issuer": "https://issuer.example.test", "tokenEndpoint": "https://token.example.test/token", "openApiEndpoint": "eiam.cn-hangzhou.aliyuncs.com",
				"authnConfiguration": &config.IdentityAuthenticationConfiguration{AuthnMethod: enums.TokenAuthnMethodPlugin, PluginName: PluginName},
				"httpConfiguration":  proxy,
			}
			encoded, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "client-config.json")
			if err := os.WriteFile(path, encoded, 0600); err != nil {
				t.Fatal(err)
			}
			if err := factory.Init(path); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatal("default plugin was not used for warmup")
			}
			t.Setenv("IDAAS_USE_HTTPS_PROXY", "invalid")
			t.Setenv("HTTPS_PROXY", "http://changed.example.test:3128")
			cached, err := factory.GetIDaaSCredentialProvider()
			if err != nil {
				t.Fatal(err)
			}
			cached.(interface{ Invalidate() }).Invalidate()
			if _, err := cached.GetCredential(); err != nil {
				t.Fatal(err)
			}
			if calls != 2 {
				t.Fatal("default plugin was not used for refresh")
			}
			if mode == "custom_without_snapshot" {
				if _, err := p.GetIDaaSCredentialWithContext(context.Background(), "api.example.test|read"); err != nil {
					t.Fatalf("legacy entry point did not use direct routing: %v", err)
				}
			}
		})
	}
}

func TestInjectedEIAMTransportReusesConnectionAcrossRefreshAndReset(t *testing.T) {
	factory.Reset()
	t.Cleanup(factory.Reset)
	var mu sync.Mutex
	var peers []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		peers = append(peers, r.RemoteAddr)
		wait := len(peers) == 5
		mu.Unlock()
		if wait {
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	registered, err := plugin.GetInstance().GetPlugin(PluginName)
	if err != nil {
		t.Fatal(err)
	}
	p := registered.(*CredentialProvider)
	httpConfig := &config.HttpConfiguration{ConnectTimeout: 2500, ReadTimeout: 2000}
	proxy := &config.ProxyConfiguration{UseHttpsProxy: boolPtr(false)}
	client, err := sdkhttp.NewDefaultHttpClientWithProxy(httpConfig, proxy)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.CloseIdleConnections)
	oldCredential, oldClient, oldTransport := p.newCredential, p.newClient, p.httpClient
	t.Cleanup(func() {
		factory.Reset()
		p.newCredential, p.newClient, p.httpClient = oldCredential, oldClient, oldTransport
	})
	p.WithHTTPClient(client)
	p.newCredential = func() (credentials.Credential, error) { return fakeCloudCredential{}, nil }
	p.newClient = func(cfg *openapi.Config) (eiamTokenClient, error) {
		if dara.IntValue(cfg.ConnectTimeout) != 2500 || dara.IntValue(cfg.ReadTimeout) != 2000 {
			return nil, fmt.Errorf("timeouts not propagated to the EIAM client")
		}
		bridge := cfg.HttpClient.(*coreHTTPBridge)
		return &bridgeTokenClient{call: func(_ *eiamTokenRequest, runtime *dara.RuntimeOptions) (*eiamTokenResponse, error) {
			if dara.IntValue(runtime.ConnectTimeout) != 2500 || dara.IntValue(runtime.ReadTimeout) != 2000 {
				return nil, fmt.Errorf("timeouts not propagated to the EIAM runtime")
			}
			req, err := http.NewRequest(http.MethodPost, server.URL, nil)
			if err != nil {
				return nil, err
			}
			resp, err := bridge.Call(req, nil)
			if err != nil {
				return nil, err
			}
			if err := resp.Body.Close(); err != nil {
				return nil, err
			}
			return &eiamTokenResponse{Body: &eiamTokenBody{TokenResponse: &eiamTokenData{
				AccessToken: dara.String("fixture"), TokenType: dara.String("Bearer"), ExpiresIn: dara.Int64(3600),
			}}}, nil
		}}, nil
	}
	cfg := &config.IDaaSClientConfig{
		ClientId: "client", InstanceId: "instance", Scope: "api.example.test|read",
		IssuerEndpoint: "https://issuer.example.test", TokenEndpoint: "https://token.example.test/token", OpenApiEndpoint: "eiam.cn-hangzhou.aliyuncs.com",
		AuthnConfiguration: &config.IdentityAuthenticationConfiguration{AuthnMethod: enums.TokenAuthnMethodPlugin, PluginName: PluginName},
		HttpConfiguration:  httpConfig,
	}
	initialize := func() {
		t.Helper()
		if err := factory.InitWithConfigAndProxy(cfg, proxy); err != nil {
			t.Fatal(err)
		}
	}
	initialize()
	cached, err := factory.GetIDaaSCredentialProvider()
	if err != nil {
		t.Fatal(err)
	}
	cached.(interface{ Invalidate() }).Invalidate()
	if _, err := cached.GetCredential(); err != nil {
		t.Fatal(err)
	}
	if _, err := factory.GetIDaaSCredentialProviderByScope("api.example.test|write"); err != nil {
		t.Fatal(err)
	}
	factory.Reset()
	initialize()

	cached, err = factory.GetIDaaSCredentialProvider()
	if err != nil {
		t.Fatal(err)
	}
	invalidate := cached.(interface{ Invalidate() }).Invalidate
	invalidate()
	if _, err := cached.GetCredential(); !sdkerrors.HasCode(err, constants.ReadTimeOut) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("pooled request lost its configured read timeout: %v", err)
	}
	// The published callback contract honors a custom override after replacement.
	registry := plugin.GetInstance()
	if err := registry.Unregister(PluginName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = registry.Unregister(PluginName)
		if err := registry.Register(p); err != nil {
			t.Error(err)
		}
	})
	invalidate()
	if _, err := cached.GetCredential(); !sdkerrors.HasCode(err, constants.PluginNotFound) {
		t.Fatalf("refresh still used the unregistered plugin: %v", err)
	}
	if err := registry.Register(&overridingCredentialProvider{p}); err != nil {
		t.Fatal(err)
	}
	invalidate()
	value, err := cached.GetCredential()
	if err != nil || value == nil || value.GetAccessToken() != "custom-override" {
		t.Fatalf("refresh did not use the replacement's override: %v", err)
	}
	if p.httpClient != client {
		t.Fatal("factory modified the injected transport")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(peers) != 5 || peers[0] != peers[1] || peers[0] != peers[2] || peers[0] != peers[3] || peers[0] != peers[4] {
		t.Fatalf("expected one caller-owned TCP connection across refresh and reset, got %v", peers)
	}
}
