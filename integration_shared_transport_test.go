//go:build integration && core_transport_integration

package alibabacloud

import (
	"context"
	"encoding/json"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"sync"
	"testing"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/cloud-idaas/idaas-go-core-sdk/config"
	"github.com/cloud-idaas/idaas-go-core-sdk/factory"
	sdkhttp "github.com/cloud-idaas/idaas-go-core-sdk/http"
	"github.com/cloud-idaas/idaas-go-core-sdk/plugin"
)

// Exercise the default registered plugin, not a wrapper provider. Observing the
// bridge never replaces signing, HTTP, TLS or the live service response.
func TestIntegration_DefaultFactorySharedTransport(t *testing.T) {
	livePluginConfig(t)
	if _, ok := any(factory.GetInstance()).(interface {
		GetPluginHTTPClient(context.Context) (sdkhttp.HttpClient, error)
	}); !ok {
		t.Fatal("this suite requires the unpublished Core callback transport")
	}
	data, err := os.ReadFile(os.Getenv("IDAAS_CONFIG_FILE"))
	if err != nil {
		t.Fatal("explicit live configuration is required")
	}
	var document map[string]interface{}
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal("invalid live configuration")
	}
	httpConfig, ok := document["httpConfiguration"].(map[string]interface{})
	if !ok {
		httpConfig = make(map[string]interface{})
		document["httpConfiguration"] = httpConfig
	}
	httpConfig["useHttpsProxy"] = false
	data, err = json.Marshal(document)
	if err != nil {
		t.Fatal("cannot serialize live configuration")
	}
	path := filepath.Join(t.TempDir(), "explicit-direct.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal("cannot prepare live configuration")
	}
	cfg, proxy, err := config.NewConfigReader().LoadFromFileWithProxy(path)
	if err != nil || proxy == nil || proxy.UseHttpsProxy == nil || *proxy.UseHttpsProxy {
		t.Fatal("JSON false must become an explicit direct proxy configuration")
	}
	t.Setenv("IDAAS_USE_HTTPS_PROXY", "true")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	factory.Reset()
	registered, err := plugin.GetInstance().GetPlugin(PluginName)
	if err != nil {
		t.Fatal(err)
	}
	p := registered.(*CredentialProvider)
	if p.httpClient != nil {
		t.Fatal("default transport test requires a provider without an injected client")
	}
	original := p.newClient
	var mu sync.Mutex
	var clients []sdkhttp.HttpClient
	var reused []bool
	p.newClient = func(c *openapi.Config) (eiamTokenClient, error) {
		bridge, ok := c.HttpClient.(*coreHTTPBridge)
		if !ok {
			t.Error("official client did not receive the Core bridge")
			return defaultClientFactory(c)
		}
		mu.Lock()
		clients = append(clients, bridge.client)
		mu.Unlock()
		bridge.ctx = httptrace.WithClientTrace(bridge.ctx, &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
			mu.Lock()
			reused = append(reused, info.Reused)
			mu.Unlock()
		}})
		return defaultClientFactory(c)
	}
	t.Cleanup(func() { factory.Reset(); p.newClient = original })
	if err := factory.InitWithConfigAndProxy(cfg, proxy); err != nil {
		t.Fatalf("explicit JSON false failed to bypass environment proxy: %v", err)
	}
	cached, err := factory.GetIDaaSCredentialProvider()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		cached.(interface{ Invalidate() }).Invalidate()
		token, err := cached.GetCredential()
		if err != nil || token == nil || token.GetAccessToken() == "" {
			t.Fatal("real refresh through the default shared transport failed")
		}
	}
	factory.Reset()
	if err := factory.InitWithConfigAndProxy(cfg, proxy); err != nil {
		t.Fatal("real warmup after reset failed")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(clients) != 4 || clients[0] != clients[1] || clients[0] != clients[2] || clients[0] == clients[3] {
		t.Fatal("default plugin transport did not follow the factory lifecycle")
	}
	if len(reused) != 4 || reused[0] || !reused[1] || !reused[2] || reused[3] {
		t.Fatal("default plugin did not reuse real EIAM connections or release them on reset")
	}
}
