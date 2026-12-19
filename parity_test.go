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
	"errors"
	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/aliyun/credentials-go/credentials"
	"github.com/cloud-idaas/idaas-go-core-sdk/config"
	"github.com/cloud-idaas/idaas-go-core-sdk/domain"
	sdkhttp "github.com/cloud-idaas/idaas-go-core-sdk/http"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type parityWire struct {
	body    string
	request *domain.HttpRequest
	err     error
}

func (c *parityWire) Execute(r *domain.HttpRequest) (*domain.HttpResponse, error) {
	return c.ExecuteContext(context.Background(), r)
}
func (c *parityWire) ExecuteContext(ctx context.Context, r *domain.HttpRequest) (*domain.HttpResponse, error) {
	c.request = r
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if c.err != nil {
		return nil, c.err
	}
	body := c.body
	if body == "" {
		body = `{"RequestId":"mock-request","TokenResponse":{"AccessToken":"mock-token","TokenType":"bearer","ExpiresIn":60,"IssuedTokenType":"issued"}}`
	}
	return &domain.HttpResponse{StatusCode: 200, Headers: http.Header{"Content-Type": {"application/json"}}, Body: []byte(body)}, nil
}
func (*parityWire) Get(string, map[string]string) (*domain.HttpResponse, error) { panic("unexpected") }
func (*parityWire) Post(string, map[string]string, interface{}) (*domain.HttpResponse, error) {
	panic("unexpected")
}
func parityConfig() *config.IDaaSClientConfig {
	return &config.IDaaSClientConfig{InstanceId: "instance", ClientId: "client", OpenApiEndpoint: "https://eiam.cn-hangzhou.aliyuncs.com", HttpConfiguration: &config.HttpConfiguration{ConnectTimeout: 2000, ReadTimeout: 2000, UserAgentHostname: "alias", UserAgentApplicationName: "service", UserAgentDeploymentEnvironment: "test"}}
}
func TestOfficialSDKWireUserAgentAndSnapshot(t *testing.T) {
	t.Setenv("ALIBABA_CLOUD_USER_AGENT", "caller-agent/1")
	wire := &parityWire{}
	p := newCredentialProvider(func() (credentials.Credential, error) {
		return credentials.NewCredential(&credentials.Config{Type: dara.String("access_key"), AccessKeyId: dara.String("test-id"), AccessKeySecret: dara.String("test-secret")})
	}, func(c *openapi.Config) (eiamTokenClient, error) {
		bridge := c.HttpClient.(*coreHTTPBridge)
		if err := bridge.client.(*sdkhttp.DefaultHttpClient).RequireVerifiedTLS(); err != nil {
			t.Fatalf("the official SDK transport must verify TLS: %v", err)
		}
		bridge.client = wire
		return defaultClientFactory(c)
	}, time.Now)
	cfg := parityConfig()
	r, e := p.GetIDaaSCredentialWithConfig(context.Background(), "a|write a|read", cfg)
	if e != nil {
		t.Fatal(e)
	}
	if r.GetTokenType() != "Bearer" || r.GetAccessToken() != "mock-token" || r.GetIssuedTokenType() != "issued" {
		t.Fatal(r)
	}
	if wire.request == nil {
		t.Fatal("official SDK bypassed configured client")
	}
	endpoint, err := url.Parse(wire.request.URL)
	if err != nil {
		t.Fatal(err)
	}
	query := endpoint.Query()
	if wire.request.Method != "POST" || endpoint.Scheme != "https" || endpoint.Host != "eiam.cn-hangzhou.aliyuncs.com" || endpoint.Path != "/" {
		t.Fatal("EIAM RPC route changed")
	}
	for key, want := range map[string]string{"InstanceId": "instance", "ApplicationId": "client", "Audience": "a", "ScopeValues.1": "read", "ScopeValues.2": "write"} {
		if query.Get(key) != want {
			t.Errorf("EIAM query %s changed", key)
		}
	}
	ua := ""
	for k, v := range wire.request.Headers {
		if strings.EqualFold(k, "user-agent") {
			ua = v
		}
	}
	wantPrefix := "idaas-go-core-alibabacloud-authentication-plugin/" + resolvePluginVersion() + " idaas-go-core-sdk/"
	if !strings.HasPrefix(ua, wantPrefix) {
		t.Errorf("expected prefix %q, got %q", wantPrefix, ua)
	}
	if strings.Contains(ua, "AlibabaCloud") || strings.Contains(ua, "TeaDSL") {
		t.Errorf("official client prefix must be removed, got %q", ua)
	}
	if strings.Contains(ua, "caller-agent/1") {
		t.Errorf("ALIBABA_CLOUD_USER_AGENT must be ignored, got %q", ua)
	}
	for _, part := range []string{"idaas-go-core-sdk/", "idaas-go-core-alibabacloud-authentication-plugin/", "Go/", "OS(", "hostname/alias", "app/service", "deployment/test"} {
		if !strings.Contains(ua, part) {
			t.Errorf("missing %s from %q", part, ua)
		}
	}
	if wire.request.Headers["x-acs-version"] != "2021-12-01" || wire.request.Headers["x-acs-action"] != "GenerateOauthToken" {
		t.Fatal("official SDK routing headers were not preserved")
	}
	if strings.Contains(ua, "cloud-idaas-go-core-alibabacloud-authentication-plugin/") {
		t.Fatal("plugin User-Agent component does not match the repository name")
	}
	wantComponent := "idaas-go-core-alibabacloud-authentication-plugin/" + resolvePluginVersion()
	componentCount := 0
	for _, component := range strings.Fields(ua) {
		if component == wantComponent {
			componentCount++
		}
	}
	if componentCount != 1 {
		t.Fatal("plugin component must appear once with its own version")
	}
	if cfg.HttpConfiguration.ReadTimeout != 2000 || cfg.ClientId != "client" {
		t.Fatal("snapshot mutated")
	}
	wire.err = errors.New("transport failed")
	if _, e = p.GetIDaaSCredentialWithConfig(context.Background(), "a|read", cfg); e == nil {
		t.Fatal("wire error swallowed")
	}
	wire.err = nil
	t.Setenv("ALIBABA_CLOUD_USER_AGENT", "bad\nheader")
	if _, e = p.GetIDaaSCredentialWithConfig(context.Background(), "a|read", cfg); e != nil {
		t.Fatalf("ALIBABA_CLOUD_USER_AGENT should be ignored without blocking: %v", e)
	}
}
func TestSnapshotValidationAndCancellation(t *testing.T) {
	p := newCredentialProvider(func() (credentials.Credential, error) { return fakeCloudCredential{}, nil }, func(*openapi.Config) (eiamTokenClient, error) {
		return &fakeTokenClient{response: tokenResponse(dara.String("token"), dara.Int64(60), dara.String("Bearer"))}, nil
	}, time.Now)
	for _, mutate := range []func(*config.IDaaSClientConfig){func(c *config.IDaaSClientConfig) { c.InstanceId = "" }, func(c *config.IDaaSClientConfig) { c.ClientId = "" }, func(c *config.IDaaSClientConfig) { c.OpenApiEndpoint = "" }, func(c *config.IDaaSClientConfig) { c.HttpConfiguration.ReadTimeout = 1 }} {
		c := parityConfig()
		mutate(c)
		if _, e := p.GetIDaaSCredentialWithConfig(context.Background(), "a|read", c); e == nil {
			t.Fatal("invalid snapshot accepted")
		}
	}
	if _, e := p.GetIDaaSCredentialWithConfig(context.Background(), "a|read", nil); e == nil {
		t.Fatal("nil snapshot accepted")
	}
	if _, e := p.GetIDaaSCredentialWithConfig(nil, "bad-scope", parityConfig()); e == nil { //nolint:staticcheck // Exercise the documented nil-context compatibility path.
		t.Fatal("invalid scope accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := p.GetIDaaSCredentialWithConfig(ctx, "a|read", parityConfig()); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	ctx, cancel = context.WithCancel(context.Background())
	p.newCredential = func() (credentials.Credential, error) { cancel(); return fakeCloudCredential{}, nil }
	if _, e := p.GetIDaaSCredentialWithConfig(ctx, "a|read", parityConfig()); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
func TestCoreHTTPBridgeBodies(t *testing.T) {
	wire := &parityWire{}
	bridge := &coreHTTPBridge{ctx: context.Background(), client: wire}
	request, _ := http.NewRequest("POST", "https://eiam.cn-hangzhou.aliyuncs.com", strings.NewReader("body"))
	request.Header.Set("X-Test", "value")
	response, e := bridge.Call(request, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer response.Body.Close()
	if wire.request.Body != "body" || wire.request.Headers["X-Test"] != "value" {
		t.Fatal(wire.request)
	}
	request.Body = io.NopCloser(strings.NewReader(strings.Repeat("x", (4<<20)+1)))
	if _, e = bridge.Call(request, nil); e == nil {
		t.Fatal("oversize body accepted")
	}
	request.Body = &errorBody{}
	if _, e = bridge.Call(request, nil); e == nil {
		t.Fatal("body read error ignored")
	}
	request.Body = nil
	if _, e = bridge.Call(request, nil); e != nil {
		t.Fatal(e)
	}
	pluginVersion = "v-test"
	t.Cleanup(func() { pluginVersion = "0.0.0-dev" })
	if resolvePluginVersion() != "v-test" {
		t.Fatal("injected version ignored")
	}
}

func TestCoreHTTPBridgePreservesNonCanonicalHeaders(t *testing.T) {
	wire := &parityWire{}
	bridge := &coreHTTPBridge{ctx: context.Background(), client: wire}
	request, err := http.NewRequest(http.MethodPost, "https://eiam.cn-hangzhou.aliyuncs.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	// The official SDK can populate Header directly with lowercase keys. Get
	// canonicalizes its lookup key and would silently read an empty value here.
	want := map[string]string{
		"x-acs-version": "2021-12-01",
		"x-acs-action":  "GenerateOauthToken",
		"authorization": "synthetic-signature-only",
		"content-type":  "application/x-www-form-urlencoded",
		"user-agent":    "synthetic-official-sdk/1",
	}
	request.Header = make(http.Header)
	for key, value := range want {
		request.Header[key] = []string{value}
	}
	request.Header["X-Multiple"] = []string{"first", "second"}
	request.Header["X-Empty"] = nil
	response, err := bridge.Call(request, nil)
	if err != nil {
		t.Fatal("bridge rejected a legitimate SDK header layout")
	}
	defer response.Body.Close()
	if wire.request == nil {
		t.Fatal("request did not reach the delegate")
	}
	for key, value := range want {
		if wire.request.Headers[key] != value {
			t.Errorf("bridge changed header %s", key)
		}
	}
	if wire.request.Headers["X-Multiple"] != "first" {
		t.Fatal("bridge changed its existing first-value header policy")
	}
	if value, exists := wire.request.Headers["X-Empty"]; !exists || value != "" {
		t.Fatal("bridge changed its existing empty-value header policy")
	}
}

type errorBody struct{}

func (*errorBody) Read([]byte) (int, error) { return 0, errors.New("read failed") }
func (*errorBody) Close() error             { return nil }

func TestPluginFinalUserAgentLimits(t *testing.T) {
	wire := &parityWire{}
	bridge := &coreHTTPBridge{ctx: context.Background(), client: wire}
	r, _ := http.NewRequest("POST", "https://eiam.cn-hangzhou.aliyuncs.com", nil)
	r.Header.Set("User-Agent", strings.Repeat("a", maxPluginUserAgentLength+1))
	resp, e := bridge.Call(r, nil)
	if e != nil {
		t.Fatalf("oversized UA should fall back rather than blocking: %v", e)
	}
	resp.Body.Close()
	if wire.request == nil {
		t.Fatal("fallback request did not reach wire")
	}
	gotUA := wire.request.Headers["User-Agent"]
	if len(gotUA) > maxPluginUserAgentLength || !strings.HasPrefix(gotUA, "idaas-go-core-alibabacloud-authentication-plugin/") {
		t.Fatalf("expected bounded fallback UA, got %q", gotUA)
	}

	paddedWire := &parityWire{}
	paddedBridge := &coreHTTPBridge{ctx: context.Background(), client: paddedWire}
	paddedReq, _ := http.NewRequest("POST", "https://eiam.cn-hangzhou.aliyuncs.com", nil)
	paddedReq.Header.Set("User-Agent", "  "+strings.Repeat("p", maxPluginUserAgentLength)+"  ")
	paddedResp, paddedErr := paddedBridge.Call(paddedReq, nil)
	if paddedErr != nil {
		t.Fatalf("padded valid UA should succeed: %v", paddedErr)
	}
	paddedResp.Body.Close()
	if paddedWire.request == nil || paddedWire.request.Headers["User-Agent"] != strings.Repeat("p", maxPluginUserAgentLength) {
		t.Fatalf("expected trimmed 512-byte UA to pass, got %v", paddedWire.request)
	}

	original := pluginVersion
	pluginVersion = strings.Repeat("v", maxPluginUserAgentLength)
	t.Cleanup(func() { pluginVersion = original })
	p := newCredentialProvider(func() (credentials.Credential, error) { return fakeCloudCredential{}, nil }, func(c *openapi.Config) (eiamTokenClient, error) {
		var ua string
		if c.GlobalParameters != nil && c.GlobalParameters.Headers["user-agent"] != nil {
			ua = *c.GlobalParameters.Headers["user-agent"]
		}
		if len(ua) > maxPluginUserAgentLength || !strings.HasPrefix(ua, "idaas-go-core-alibabacloud-authentication-plugin/unknown ") {
			t.Fatalf("expected unknown fallback within 512 bytes, got %q", ua)
		}
		return &fakeTokenClient{response: tokenResponse(dara.String("token"), dara.Int64(60), dara.String("Bearer"))}, nil
	}, time.Now)
	if _, e := p.GetIDaaSCredentialWithConfig(context.Background(), "a|read", parityConfig()); e != nil {
		t.Fatalf("oversized plugin version should fall back without error: %v", e)
	}

	// Custom HttpConfiguration.UserAgent override and non-blocking metadata sanitization.
	pluginVersion = "0.0.0-dev"
	overrideCfg := parityConfig()
	overrideCfg.HttpConfiguration.UserAgent = "custom-plugin-ua/1.0"
	pOverride := newCredentialProvider(func() (credentials.Credential, error) { return fakeCloudCredential{}, nil }, func(c *openapi.Config) (eiamTokenClient, error) {
		var ua string
		if c.GlobalParameters != nil && c.GlobalParameters.Headers["user-agent"] != nil {
			ua = *c.GlobalParameters.Headers["user-agent"]
		}
		if ua != "custom-plugin-ua/1.0" {
			t.Fatalf("expected custom UserAgent override, got %q", ua)
		}
		return &fakeTokenClient{response: tokenResponse(dara.String("token"), dara.Int64(60), dara.String("Bearer"))}, nil
	}, time.Now)
	if _, e := pOverride.GetIDaaSCredentialWithConfig(context.Background(), "a|read", overrideCfg); e != nil {
		t.Fatalf("override failed: %v", e)
	}
}

func TestOfficialSDKRejectsMalformedTokenFields(t *testing.T) {
	wire := &parityWire{body: `{"TokenResponse":{"AccessToken":"synthetic-sensitive-value","TokenType":"Bearer","ExpiresIn":"not-a-number"}}`}
	p := newCredentialProvider(func() (credentials.Credential, error) {
		return credentials.NewCredential(&credentials.Config{Type: dara.String("access_key"), AccessKeyId: dara.String("test-id"), AccessKeySecret: dara.String("test-secret")})
	}, func(c *openapi.Config) (eiamTokenClient, error) {
		c.HttpClient.(*coreHTTPBridge).client = wire
		return defaultClientFactory(c)
	}, time.Now)
	got, err := p.GetIDaaSCredentialWithConfig(context.Background(), "a|read", parityConfig())
	if got != nil || err == nil {
		t.Fatal("malformed token response accepted")
	}
	if strings.Contains(err.Error(), "synthetic-sensitive-value") || errors.Unwrap(err) != nil {
		t.Fatal("malformed response material escaped in error")
	}
}
