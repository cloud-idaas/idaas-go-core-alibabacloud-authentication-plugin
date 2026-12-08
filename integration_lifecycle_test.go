//go:build integration

package alibabacloud

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/cloud-idaas/idaas-go-core-sdk/config"
	"github.com/cloud-idaas/idaas-go-core-sdk/credential"
	"github.com/cloud-idaas/idaas-go-core-sdk/factory"
	sdkhttp "github.com/cloud-idaas/idaas-go-core-sdk/http"
	"github.com/cloud-idaas/idaas-go-core-sdk/plugin"
)

func livePluginConfig(t *testing.T) (*config.IDaaSClientConfig, *config.ProxyConfiguration) {
	t.Helper()
	if os.Getenv("ALIBABA_CLOUD_ACCESS_KEY_ID") == "" || os.Getenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET") == "" {
		t.Skip("Alibaba Cloud credentials are required")
	}
	cfg, proxy := loadConfig(t)
	if err := validateIntegrationPluginConfig(cfg); err != nil {
		t.Fatal(err)
	}
	return cfg, proxy
}

func assertLiveToken(t *testing.T, token *credential.IDaaSTokenResponse) {
	t.Helper()
	if token == nil || strings.TrimSpace(token.AccessToken) == "" || token.TokenType != "Bearer" || token.ExpiresIn <= 0 {
		t.Fatal("EIAM must return a nonempty Bearer token with a positive lifetime")
	}
	if token.ReceivedAt.IsZero() || token.ReceivedAt.After(time.Now()) || token.ExpiresAt == nil || *token.ExpiresAt <= time.Now().Unix() {
		t.Fatal("EIAM token must have a normalized future expiration and receipt time")
	}
}

// These cases use real signing, serialization, TLS and EIAM responses.
// The resolver case deliberately gives the SDK a distinct OAuth client alias.
func TestIntegration_DirectProvider(t *testing.T) {
	cfg, proxy := livePluginConfig(t)
	factory.Reset()
	t.Cleanup(factory.Reset)
	for _, mode := range []string{"host", "https_url", "application_id_resolver", "caller_owned_transport"} {
		t.Run(mode, func(t *testing.T) {
			snapshot := cfg.Clone()
			p := NewCredentialProvider()
			var resolved bool
			switch mode {
			case "https_url":
				snapshot.OpenApiEndpoint = "https://" + strings.TrimPrefix(snapshot.OpenApiEndpoint, "https://")
			case "application_id_resolver":
				snapshot.ClientId = "integration-oauth-client-alias"
				p = NewCredentialProviderWithApplicationIDResolver(func(ctx context.Context, instance, client string) (string, error) {
					resolved = instance == cfg.InstanceId && client == snapshot.ClientId && ctx.Err() == nil
					return cfg.ClientId, nil
				})
			case "caller_owned_transport":
				client, err := sdkhttp.NewDefaultHttpClientWithProxy(snapshot.HttpConfiguration, proxy)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(client.CloseIdleConnections)
				p.WithHTTPClient(client)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			token, err := p.getIDaaSCredentialWithProxy(ctx, snapshot.Scope, snapshot, proxy)
			if err != nil {
				t.Fatalf("real EIAM request failed: %v", err)
			}
			assertLiveToken(t, token)
			if mode == "application_id_resolver" && !resolved {
				t.Fatal("resolver did not receive the invocation identity")
			}
		})
	}
}

// Count client construction without replacing the real OpenAPI client.
// No token inequality is required: EIAM may issue identical tokens in one second.
func TestIntegration_FactoryCacheRefreshAndReset(t *testing.T) {
	cfg, proxy := livePluginConfig(t)
	factory.Reset()
	registered, err := plugin.GetInstance().GetPlugin(PluginName)
	if err != nil {
		t.Fatal(err)
	}
	p := registered.(*CredentialProvider)
	original := p.newClient
	var calls int32
	p.newClient = func(c *openapi.Config) (eiamTokenClient, error) {
		atomic.AddInt32(&calls, 1)
		return defaultClientFactory(c)
	}
	t.Cleanup(func() { factory.Reset(); p.newClient = original })
	if err := factory.InitWithConfigAndProxy(cfg, proxy); err != nil {
		t.Fatal(err)
	}
	cached, err := factory.GetIDaaSCredentialProvider()
	if err != nil {
		t.Fatal(err)
	}
	first, err := cached.GetCredential()
	if err != nil || first == nil || first.GetAccessToken() == "" {
		t.Fatal("initial credential retrieval failed")
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatal("warmup and initial retrieval must share one EIAM request")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			token, err := cached.GetCredential()
			if err != nil || token == nil || token.GetAccessToken() != first.GetAccessToken() {
				t.Error("concurrent reads must return the cached token")
			}
		}()
	}
	wg.Wait()
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatal("cache reads unexpectedly contacted EIAM")
	}
	invalidator, ok := cached.(interface{ Invalidate() })
	if !ok {
		t.Fatal("Core provider does not support invalidation")
	}
	invalidator.Invalidate()
	refreshed, err := cached.GetCredential()
	if err != nil || refreshed == nil || refreshed.GetAccessToken() == "" || atomic.LoadInt32(&calls) != 2 {
		t.Fatal("invalidation must acquire a fresh credential through EIAM")
	}
	factory.Reset()
	if err := factory.InitWithConfigAndProxy(cfg, proxy); err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&calls) != 3 {
		t.Fatal("factory reinitialization must warm up through EIAM again")
	}
}

func TestIntegration_CancelledContext(t *testing.T) {
	cfg, proxy := livePluginConfig(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	token, err := NewCredentialProvider().getIDaaSCredentialWithProxy(ctx, cfg.Scope, cfg, proxy)
	if token != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("a canceled invocation must return context.Canceled without a token")
	}
}
