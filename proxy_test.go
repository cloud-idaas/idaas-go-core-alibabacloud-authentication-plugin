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
	stderrors "errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/aliyun/credentials-go/credentials"
	"github.com/cloud-idaas/idaas-go-core-sdk/config"
	"github.com/cloud-idaas/idaas-go-core-sdk/constants"
	"github.com/cloud-idaas/idaas-go-core-sdk/domain"
	"github.com/cloud-idaas/idaas-go-core-sdk/enums"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
	"github.com/cloud-idaas/idaas-go-core-sdk/factory"
	sdkhttp "github.com/cloud-idaas/idaas-go-core-sdk/http"
	"github.com/cloud-idaas/idaas-go-core-sdk/plugin"
)

func boolPtr(v bool) *bool {
	return &v
}

func strPtr(v string) *string {
	return &v
}

func TestPluginUsesInvocationProxySnapshot(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("enabled-%t", enabled), func(t *testing.T) {
			t.Setenv("IDAAS_USE_HTTPS_PROXY", "invalid")
			proxyURL := "http://proxy.example.test:3128"
			proxy := &config.ProxyConfiguration{UseHttpsProxy: &enabled, HttpsProxy: &proxyURL}
			p := NewCredentialProvider()
			p.newCredential = func() (credentials.Credential, error) { return fakeCloudCredential{}, nil }
			p.newClient = func(cfg *openapi.Config) (eiamTokenClient, error) {
				snapshot := sdkhttp.ProxyConfigSnapshot(cfg.HttpClient.(*coreHTTPBridge).client)
				if snapshot == nil || snapshot.UseHttpsProxy == nil || *snapshot.UseHttpsProxy != enabled {
					t.Fatal("unexpected invocation proxy route")
				}
				if enabled && (snapshot.HttpsProxy == nil || *snapshot.HttpsProxy != proxyURL) {
					t.Fatal("proxy address was not preserved")
				}
				return &fakeTokenClient{response: &eiamTokenResponse{Body: &eiamTokenBody{TokenResponse: &eiamTokenData{
					AccessToken: dara.String("synthetic-token"), TokenType: dara.String("Bearer"), ExpiresIn: dara.Int64(60),
				}}}}, nil
			}
			cfg := &config.IDaaSClientConfig{ClientId: "client", InstanceId: "instance", OpenApiEndpoint: "eiam.cn-hangzhou.aliyuncs.com"}
			for i := 0; i < 2; i++ {
				t.Setenv("HTTPS_PROXY", fmt.Sprintf("http://changed-%d.example.test:3128", i))
				if _, err := p.getIDaaSCredentialWithProxy(context.Background(), "api.example.test|read", cfg, proxy); err != nil {
					t.Fatal(err)
				}
			}
			if !enabled {
				if _, err := p.getIDaaSCredentialWithProxy(nil, "api.example.test|read", cfg, nil); err != nil {
					t.Fatal(err)
				}
			}
			canceled, cancel := context.WithCancel(context.Background())
			cancel()
			if _, err := p.getIDaaSCredentialWithProxy(canceled, "api.example.test|read", cfg, proxy); !stderrors.Is(err, context.Canceled) {
				t.Fatalf("cancellation lost: %v", err)
			}
			badProxy := &config.ProxyConfiguration{UseHttpsProxy: boolPtr(true), HttpsProxy: strPtr("socks5://invalid.example.test")}
			if _, err := p.getIDaaSCredentialWithProxy(context.Background(), "api.example.test|read", cfg, badProxy); !sdkerrors.HasCode(err, constants.InvalidProxyConfiguration) {
				t.Fatalf("expected InvalidProxyConfiguration, got %v", err)
			}
		})
	}
}

type bridgeTokenClient struct {
	call func(*eiamTokenRequest, *dara.RuntimeOptions) (*eiamTokenResponse, error)
}

type injectedEIAMTransport struct {
	sdkhttp.HttpClient
	ctx       context.Context
	calls     int
	closes    int
	verifyErr error
}

func (c *injectedEIAMTransport) RequireVerifiedTLS() error { return c.verifyErr }
func (c *injectedEIAMTransport) CloseIdleConnections()     { c.closes++ }
func (c *injectedEIAMTransport) ExecuteContext(ctx context.Context, _ *domain.HttpRequest) (*domain.HttpResponse, error) {
	c.ctx = ctx
	c.calls++
	return nil, sdkerrors.NewHttpError(constants.ReadTimeOut, "private transport data", 0, context.DeadlineExceeded).WithRequestId("req-fixture")
}

func TestPluginInjectedEIAMTransportKeepsReadTimeoutDiagnostics(t *testing.T) {
	transport := &injectedEIAMTransport{}
	p := NewCredentialProvider().WithHTTPClient(transport)
	p.newCredential = func() (credentials.Credential, error) { return fakeCloudCredential{}, nil }
	p.newClient = func(cfg *openapi.Config) (eiamTokenClient, error) {
		bridge := cfg.HttpClient.(*coreHTTPBridge)
		return &bridgeTokenClient{call: func(_ *eiamTokenRequest, _ *dara.RuntimeOptions) (*eiamTokenResponse, error) {
			req, err := http.NewRequest(http.MethodPost, "https://eiam.cn-hangzhou.aliyuncs.com", nil)
			if err != nil {
				return nil, err
			}
			_, err = bridge.Call(req, nil)
			return nil, err
		}}, nil
	}
	cfg := &config.IDaaSClientConfig{ClientId: "client", InstanceId: "instance", OpenApiEndpoint: "eiam.cn-hangzhou.aliyuncs.com"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for i := 0; i < 2; i++ {
		_, err := p.GetIDaaSCredentialWithConfig(ctx, "api.example.test|read", cfg)
		if !sdkerrors.HasCode(err, constants.ReadTimeOut) || !stderrors.Is(err, context.DeadlineExceeded) ||
			sdkerrors.RequestIdOf(err) != "req-fixture" || strings.Contains(err.Error(), "private transport data") {
			t.Fatalf("read timeout lost its safe diagnostics: %v", err)
		}
	}
	if transport.calls != 2 || transport.closes != 0 || transport.ctx != ctx {
		t.Fatal("plugin did not preserve the injected transport, its ownership, or its context")
	}
	transport.verifyErr = stderrors.New("private TLS details")
	_, err := p.GetIDaaSCredentialWithConfig(ctx, "api.example.test|read", cfg)
	if !sdkerrors.HasCode(err, errCodeTLSVerificationRequired) || strings.Contains(err.Error(), "private TLS details") || transport.calls != 2 {
		t.Fatalf("unverified transport was not safely rejected: %v", err)
	}
}

func (b *bridgeTokenClient) GenerateOauthTokenWithOptions(req *eiamTokenRequest, runtime *dara.RuntimeOptions) (*eiamTokenResponse, error) {
	return b.call(req, runtime)
}

func TestTranslateSDKErrorPreservesClassifiedHTTPAndConfigCodes(t *testing.T) {
	const reqID = "01234567-89ab-cdef-0123-456789abcdef"
	const secret = "synthetic-proxy-credential"

	httpErr := fmt.Errorf("wrapped: %w", sdkerrors.NewHttpError(constants.ProxyError, secret, 407, stderrors.New(secret)).WithRequestId(reqID))
	gotHTTP := translateSDKError(httpErr, "")
	if !sdkerrors.HasCode(gotHTTP, constants.ProxyError) || sdkerrors.RequestIdOf(gotHTTP) != reqID {
		t.Fatalf("unexpected translated HttpError: err=%v reqID=%q", gotHTTP, sdkerrors.RequestIdOf(gotHTTP))
	}
	if stderrors.Unwrap(gotHTTP) != nil || strings.Contains(gotHTTP.Error(), secret) {
		t.Fatalf("translated HttpError leaked cause or secret: %v", gotHTTP)
	}

	cfgErr := fmt.Errorf("wrapped: %w", sdkerrors.NewConfigError(constants.InvalidProxyConfiguration, secret, stderrors.New(secret)).WithRequestId(reqID))
	gotCfg := translateSDKError(cfgErr, "")
	if !sdkerrors.HasCode(gotCfg, constants.InvalidProxyConfiguration) || sdkerrors.RequestIdOf(gotCfg) != reqID {
		t.Fatalf("unexpected translated ConfigError: err=%v reqID=%q", gotCfg, sdkerrors.RequestIdOf(gotCfg))
	}
	if stderrors.Unwrap(gotCfg) != nil || strings.Contains(gotCfg.Error(), secret) {
		t.Fatalf("translated ConfigError leaked cause or secret: %v", gotCfg)
	}
}

func TestPluginHonorsProxySettingsAndFrozenFactorySnapshot(t *testing.T) {
	t.Setenv("USE_HTTPS_PROXY", "true")
	t.Setenv("HTTPS_PROXY", "http://ignored-unprefixed.invalid:3128")
	t.Setenv("IDAAS_USE_HTTPS_PROXY", "")
	t.Setenv("IDAAS_HTTPS_PROXY", "http://ignored-idaas.invalid:3128")

	t.Setenv("IDAAS_USE_HTTPS_PROXY", "invalid")
	p := NewCredentialProvider()
	cfg := &config.IDaaSClientConfig{
		ClientId:        "client-1",
		InstanceId:      "inst-1",
		OpenApiEndpoint: "eiam.cn-hangzhou.aliyuncs.com",
		AuthnConfiguration: &config.IdentityAuthenticationConfiguration{
			AuthnMethod: enums.TokenAuthnMethodPlugin,
			PluginName:  PluginName,
		},
	}
	_, err := p.GetIDaaSCredentialWithConfig(context.Background(), "api.example.test|read", cfg)
	if !sdkerrors.HasCode(err, constants.InvalidProxyConfiguration) {
		t.Fatalf("expected InvalidProxyConfiguration, got %v", err)
	}

	var proxyCalls int32
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&proxyCalls, 1)
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	t.Cleanup(proxyServer.Close)

	var directSent int32
	fakePlugin := newCredentialProvider(
		func() (credentials.Credential, error) {
			return fakeCloudCredential{}, nil
		},
		func(clientCfg *openapi.Config) (eiamTokenClient, error) {
			bridge, ok := clientCfg.HttpClient.(*coreHTTPBridge)
			if !ok {
				return nil, fmt.Errorf("expected *coreHTTPBridge, got %T", clientCfg.HttpClient)
			}
			return &bridgeTokenClient{call: func(*eiamTokenRequest, *dara.RuntimeOptions) (*eiamTokenResponse, error) {
				req, _ := http.NewRequest(http.MethodPost, "https://eiam.cn-hangzhou.aliyuncs.com/", nil)
				if _, callErr := bridge.Call(req, nil); callErr != nil {
					return nil, callErr
				}
				return nil, stderrors.New("unreachable")
			}}, nil
		},
		time.Now,
	)

	// 1) Explicit file proxy routes through proxyServer -> ProxyError (407), ignoring IDAAS_NO_PROXY/NO_PROXY.
	t.Setenv("IDAAS_USE_HTTPS_PROXY", "false")
	t.Setenv("HTTPS_PROXY", "http://ignored-env.invalid:3128")
	t.Setenv("IDAAS_HTTPS_PROXY", "http://ignored-idaas.invalid:3128")
	t.Setenv("IDAAS_NO_PROXY", "*")
	t.Setenv("NO_PROXY", "*")
	cfg.HttpConfiguration = &config.HttpConfiguration{
		ConnectTimeout: 2000,
		ReadTimeout:    2000,
	}
	_, err = fakePlugin.getIDaaSCredentialWithProxy(context.Background(), "api.example.test|read", cfg, &config.ProxyConfiguration{UseHttpsProxy: boolPtr(true), HttpsProxy: strPtr(proxyServer.URL)})
	if !sdkerrors.HasCode(err, constants.ProxyError) || atomic.LoadInt32(&proxyCalls) != 1 {
		t.Fatalf("expected ProxyError via file proxy, err=%v calls=%d", err, proxyCalls)
	}

	// 2) Programmatic UseHttpsProxy=false skips proxy even when env vars are set.
	bypassPlugin := newCredentialProvider(
		func() (credentials.Credential, error) {
			return fakeCloudCredential{}, nil
		},
		func(clientCfg *openapi.Config) (eiamTokenClient, error) {
			bridge := clientCfg.HttpClient.(*coreHTTPBridge)
			return &bridgeTokenClient{call: func(*eiamTokenRequest, *dara.RuntimeOptions) (*eiamTokenResponse, error) {
				req, _ := http.NewRequest(http.MethodPost, "https://127.0.0.1:1/", nil)
				if _, callErr := bridge.Call(req, nil); callErr != nil {
					atomic.AddInt32(&directSent, 1)
					return nil, callErr
				}
				return nil, nil
			}}, nil
		},
		time.Now,
	)
	t.Setenv("IDAAS_USE_HTTPS_PROXY", "true")
	t.Setenv("HTTPS_PROXY", proxyServer.URL)
	_, _ = bypassPlugin.getIDaaSCredentialWithProxy(context.Background(), "api.example.test|read", cfg, &config.ProxyConfiguration{UseHttpsProxy: boolPtr(false)})
	if atomic.LoadInt32(&proxyCalls) != 1 || atomic.LoadInt32(&directSent) != 1 {
		t.Fatalf("UseHttpsProxy=false should stay direct: proxyCalls=%d directSent=%d", proxyCalls, directSent)
	}

	// 3) GetIDaaSCredentialWithContext inherits frozen factory.GetProxyConfig() even after env mutates.
	factory.Reset()
	registry := plugin.GetInstance()
	original, regErr := registry.GetPlugin(PluginName)
	if regErr != nil {
		t.Fatal(regErr)
	}
	t.Cleanup(func() {
		factory.Reset()
		_ = registry.Unregister(PluginName)
		if err := registry.Register(original); err != nil {
			t.Error(err)
		}
	})

	// Seed factory with PLUGIN config using a fake success plugin so Initialize populates GetProxyConfig().
	var allowWarmup int32 = 1
	snapshotPlugin := newCredentialProvider(
		func() (credentials.Credential, error) {
			return fakeCloudCredential{}, nil
		},
		func(clientCfg *openapi.Config) (eiamTokenClient, error) {
			if atomic.LoadInt32(&allowWarmup) == 1 {
				return &fakeTokenClient{response: &eiamTokenResponse{
					Body: &eiamTokenBody{
						RequestId: dara.String("req-warmup"),
						TokenResponse: &eiamTokenData{
							AccessToken:     dara.String("warmup-token"),
							TokenType:       dara.String("bearer"),
							ExpiresIn:       dara.Int64(60),
							IssuedTokenType: dara.String("issued"),
						},
					},
				}}, nil
			}
			bridge := clientCfg.HttpClient.(*coreHTTPBridge)
			return &bridgeTokenClient{call: func(*eiamTokenRequest, *dara.RuntimeOptions) (*eiamTokenResponse, error) {
				req, _ := http.NewRequest(http.MethodPost, "https://eiam.cn-hangzhou.aliyuncs.com/", nil)
				_, callErr := bridge.Call(req, nil)
				return nil, callErr
			}}, nil
		},
		time.Now,
	)
	if err := registry.Unregister(PluginName); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(snapshotPlugin); err != nil {
		t.Fatal(err)
	}

	t.Setenv("IDAAS_USE_HTTPS_PROXY", "true")
	t.Setenv("HTTPS_PROXY", proxyServer.URL)
	t.Setenv("IDAAS_NO_PROXY", "")
	initCfg := &config.IDaaSClientConfig{
		ClientId:        "client-1",
		InstanceId:      "inst-1",
		Scope:           "api.example.test|read",
		IssuerEndpoint:  "https://issuer.example.invalid",
		TokenEndpoint:   "https://token.example.invalid/token",
		OpenApiEndpoint: "eiam.cn-hangzhou.aliyuncs.com",
		AuthnConfiguration: &config.IdentityAuthenticationConfiguration{
			AuthnMethod: enums.TokenAuthnMethodPlugin,
			PluginName:  PluginName,
		},
		HttpConfiguration: &config.HttpConfiguration{
			ConnectTimeout: 2000,
			ReadTimeout:    2000,
		},
	}
	if err := factory.InitWithConfig(initCfg); err != nil {
		t.Fatalf("InitWithConfig failed: %v", err)
	}

	// Mutate environment after Core init and invoke GetIDaaSCredentialWithContext directly.
	atomic.StoreInt32(&allowWarmup, 0)
	t.Setenv("IDAAS_USE_HTTPS_PROXY", "false")
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("IDAAS_NO_PROXY", "*")

	beforeCalls := atomic.LoadInt32(&proxyCalls)
	_, ctxErr := snapshotPlugin.GetIDaaSCredentialWithContext(context.Background(), "api.example.test|read")
	if !sdkerrors.HasCode(ctxErr, constants.ProxyError) || atomic.LoadInt32(&proxyCalls) != beforeCalls+1 {
		t.Fatalf("expected frozen factory proxy snapshot to hit proxyServer (ProxyError), err=%v calls=%d", ctxErr, atomic.LoadInt32(&proxyCalls))
	}
}
