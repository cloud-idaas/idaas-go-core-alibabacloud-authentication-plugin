//go:build integration && core_transport_integration

package alibabacloud

import (
	"crypto/tls"
	"encoding/json"
	"net/http/httptrace"
	"os"
	"sync"
	"testing"
	"time"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/cloud-idaas/idaas-go-core-sdk/config"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
	"github.com/cloud-idaas/idaas-go-core-sdk/factory"
	sdkhttp "github.com/cloud-idaas/idaas-go-core-sdk/http"
	"github.com/cloud-idaas/idaas-go-core-sdk/plugin"
)

// Each scenario runs in a separate process. Only metadata is emitted: no
// authorization headers, request bodies, cloud credentials or token values.
func TestIntegration_ProxyLive(t *testing.T) {
	if os.Getenv("IDAAS_IT_PROXY_LIVE") != "on" {
		t.Skip("requires explicit live proxy opt-in")
	}
	cfg, proxy := loadConfig(t)
	if err := validateIntegrationPluginConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("IDAAS_IT_PROGRAM_FALSE") == "true" {
		direct := false
		proxy = &config.ProxyConfiguration{UseHttpsProxy: &direct}
	}
	factory.Reset()
	registered, err := plugin.GetInstance().GetPlugin(PluginName)
	if err != nil {
		t.Fatal(err)
	}
	p := registered.(*CredentialProvider)
	original := p.newClient
	var mu sync.Mutex
	var clients []sdkhttp.HttpClient
	var events []map[string]interface{}
	p.newClient = func(c *openapi.Config) (eiamTokenClient, error) {
		bridge := c.HttpClient.(*coreHTTPBridge)
		mu.Lock()
		clients = append(clients, bridge.client)
		mu.Unlock()
		bridge.ctx = httptrace.WithClientTrace(bridge.ctx, &httptrace.ClientTrace{
			ConnectStart: func(network, address string) {
				mu.Lock()
				events = append(events, map[string]interface{}{"event": "connect", "address": address})
				mu.Unlock()
			},
			GotConn: func(info httptrace.GotConnInfo) {
				mu.Lock()
				events = append(events, map[string]interface{}{"event": "connection", "peer": info.Conn.RemoteAddr().String(), "reused": info.Reused})
				mu.Unlock()
			},
			TLSHandshakeDone: func(state tls.ConnectionState, err error) {
				mu.Lock()
				events = append(events, map[string]interface{}{"event": "tls", "verified": err == nil && len(state.VerifiedChains) > 0})
				mu.Unlock()
			},
		})
		return defaultClientFactory(c)
	}
	t.Cleanup(func() { factory.Reset(); p.newClient = original })
	started := time.Now()
	err = factory.InitWithConfigAndProxy(cfg, proxy)
	out := map[string]interface{}{"events": events}
	if expected := os.Getenv("IDAAS_IT_EXPECT_ERROR"); expected != "" {
		if err == nil || !sdkerrors.HasCode(err, expected) {
			t.Fatal("expected a typed configuration or proxy failure")
		}
		if factory.GetInstance().IsInitialized() {
			t.Fatal("failed warmup must not publish initialized state")
		}
		out["expectedError"] = expected
		out["tokenPresent"] = false
	} else {
		if err != nil {
			if typed, ok := sdkerrors.AsIDaaSError(err); ok {
				t.Logf("failure code=%s requestId=%s", typed.ErrorCode(), typed.RequestId())
			}
			t.Fatal("real EIAM warmup failed")
		}
		cached, err := factory.GetIDaaSCredentialProvider()
		if err != nil {
			t.Fatal("provider unavailable")
		}
		for i := 0; i < 3; i++ {
			if i > 0 {
				cached.(interface{ Invalidate() }).Invalidate()
			}
			token, err := cached.GetCredential()
			if err != nil || token == nil || token.GetAccessToken() == "" || token.GetTokenType() != "Bearer" || token.GetExpiresIn() <= 0 {
				t.Fatal("real token retrieval or refresh failed")
			}
			out["tokenPresent"], out["tokenType"], out["expiresIn"] = true, token.GetTokenType(), token.GetExpiresIn()
		}
		if len(clients) != 3 || clients[0] != clients[1] || clients[0] != clients[2] {
			t.Fatal("default plugin must share the Core transport across warmup and refresh")
		}
		out["sharedTransport"] = true
	}
	factory.Reset()
	mu.Lock()
	out["events"] = events
	out["elapsedMillis"] = time.Since(started).Milliseconds()
	data, marshalErr := json.Marshal(out)
	mu.Unlock()
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	t.Logf("PROXY_OBSERVATION %s", data)
}
