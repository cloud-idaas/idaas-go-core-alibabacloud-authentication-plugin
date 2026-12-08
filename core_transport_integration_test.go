//go:build core_transport_integration

package alibabacloud

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/aliyun/credentials-go/credentials"
	"github.com/cloud-idaas/idaas-go-core-sdk/config"
	"github.com/cloud-idaas/idaas-go-core-sdk/constants"
	"github.com/cloud-idaas/idaas-go-core-sdk/enums"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
	"github.com/cloud-idaas/idaas-go-core-sdk/factory"
	sdkhttp "github.com/cloud-idaas/idaas-go-core-sdk/http"
	"github.com/cloud-idaas/idaas-go-core-sdk/plugin"
)

// Run with a workspace selecting the Core implementation that supplies the
// callback transport. The default module dependency covers the legacy path.
func TestFactoryDefaultEIAMTransportReusesConnections(t *testing.T) {
	t.Setenv("IDAAS_USE_HTTPS_PROXY", "true")
	t.Setenv("HTTPS_PROXY", "http://environment.example.test:3128")

	var proxyCalls int32
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			atomic.AddInt32(&proxyCalls, 1)
		}
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	t.Cleanup(proxyServer.Close)

	var mu sync.Mutex
	var peers []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		peers = append(peers, r.RemoteAddr)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	factory.Reset()
	registered, err := plugin.GetInstance().GetPlugin(PluginName)
	if err != nil {
		t.Fatal(err)
	}
	p := registered.(*CredentialProvider)
	oldCredential, oldClient, oldTransport := p.newCredential, p.newClient, p.httpClient
	t.Cleanup(func() {
		factory.Reset()
		p.newCredential, p.newClient, p.httpClient = oldCredential, oldClient, oldTransport
	})
	p.httpClient = nil
	p.newCredential = func() (credentials.Credential, error) { return fakeCloudCredential{}, nil }
	p.newClient = func(cfg *openapi.Config) (eiamTokenClient, error) {
		bridge := cfg.HttpClient.(*coreHTTPBridge)
		snapshot := sdkhttp.ProxyConfigSnapshot(bridge.client)
		if snapshot == nil || snapshot.HttpsProxy == nil || *snapshot.HttpsProxy != proxyServer.URL {
			return nil, errors.New("EIAM transport did not inherit the configured proxy")
		}
		return &bridgeTokenClient{call: func(*eiamTokenRequest, *dara.RuntimeOptions) (*eiamTokenResponse, error) {
			proxyRequest, err := http.NewRequest(http.MethodPost, "https://eiam.example.test/token", nil)
			if err != nil {
				return nil, err
			}
			if _, err := bridge.Call(proxyRequest, nil); !sdkerrors.HasCode(err, constants.ProxyError) {
				return nil, errors.New("expected the configured CONNECT proxy to reject the fixture request")
			}
			// Plain HTTP is used to observe TCP reuse independently of HTTPS CONNECT.
			req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL, nil)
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
			return tokenResponse(dara.String("fixture"), dara.Int64(3600), dara.String("Bearer")), nil
		}}, nil
	}
	cfg := &config.IDaaSClientConfig{
		ClientId: "client", InstanceId: "instance", Scope: "api.example.test|read",
		IssuerEndpoint: "https://issuer.example.test", TokenEndpoint: "https://token.example.test/token",
		OpenApiEndpoint:    "eiam.cn-hangzhou.aliyuncs.com",
		AuthnConfiguration: &config.IdentityAuthenticationConfiguration{AuthnMethod: enums.TokenAuthnMethodPlugin, PluginName: PluginName},
	}
	proxy := &config.ProxyConfiguration{UseHttpsProxy: boolPtr(true), HttpsProxy: strPtr(proxyServer.URL)}
	if err := factory.InitWithConfigAndProxy(cfg, proxy); err != nil {
		t.Fatal(err)
	}
	t.Setenv("IDAAS_USE_HTTPS_PROXY", "invalid")
	cached, err := factory.GetIDaaSCredentialProvider()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		cached.(interface{ Invalidate() }).Invalidate()
		if _, err := cached.GetCredential(); err != nil {
			t.Fatal(err)
		}
	}
	factory.Reset()
	if err := factory.InitWithConfigAndProxy(cfg, proxy); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(peers) != 4 || peers[0] != peers[1] || peers[0] != peers[2] || peers[0] == peers[3] {
		t.Fatalf("expected one connection per factory lifecycle, got %v", peers)
	}
	if calls := atomic.LoadInt32(&proxyCalls); calls != 4 {
		t.Fatalf("expected four calls to the configured CONNECT proxy, got %d", calls)
	}
}
