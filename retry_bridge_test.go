package alibabacloud

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/aliyun/credentials-go/credentials"
	"github.com/cloud-idaas/idaas-go-core-sdk/cache"
	"github.com/cloud-idaas/idaas-go-core-sdk/config"
	"github.com/cloud-idaas/idaas-go-core-sdk/domain"
	"github.com/cloud-idaas/idaas-go-core-sdk/enums"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
	sdkhttp "github.com/cloud-idaas/idaas-go-core-sdk/http"
	"github.com/cloud-idaas/idaas-go-core-sdk/retry"
)

// Only the test transport redirects the signed request to a loopback fixture.
// The real Core HTTP client, bridge, signing and OpenAPI runtime still execute.
type loopbackRetryWire struct {
	sdkhttp.HttpClient
	endpoint string
	observe  func(retry.Metadata)
	mutate   func(*domain.HttpResponse)
}

func (w *loopbackRetryWire) execute(ctx context.Context, request *domain.HttpRequest) (*domain.HttpResponse, retry.Metadata, error) {
	routed := *request
	u, err := url.Parse(request.URL)
	if err != nil {
		return nil, retry.Metadata{}, err
	}
	routed.URL = w.endpoint + u.RequestURI()
	response, metadata, err := sdkhttp.ExecuteContextWithRetryMetadata(w.HttpClient, ctx, &routed)
	if w.observe != nil {
		w.observe(metadata)
	}
	if response != nil && w.mutate != nil {
		w.mutate(response)
	}
	return response, metadata, err
}

func (w *loopbackRetryWire) ExecuteContext(ctx context.Context, request *domain.HttpRequest) (*domain.HttpResponse, error) {
	response, _, err := w.execute(ctx, request)
	return response, err
}

type loopbackMetadataWire struct{ *loopbackRetryWire }

func (w *loopbackMetadataWire) ExecuteContextWithRetryMetadata(ctx context.Context, request *domain.HttpRequest) (*domain.HttpResponse, retry.Metadata, error) {
	return w.execute(ctx, request)
}

func newLoopbackRetryWire(t *testing.T, handler http.HandlerFunc) *loopbackRetryWire {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	disabled := false
	client, err := sdkhttp.NewDefaultHttpClientWithProxy(nil, &config.ProxyConfiguration{UseHttpsProxy: &disabled})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.CloseIdleConnections)
	return &loopbackRetryWire{HttpClient: client, endpoint: server.URL}
}

func newRetryBridgeProvider(t *testing.T, client sdkhttp.HttpClient) *CredentialProvider {
	t.Helper()
	return newCredentialProvider(func() (credentials.Credential, error) {
		return credentials.NewCredential(&credentials.Config{
			Type: dara.String("access_key"), AccessKeyId: dara.String("synthetic-id"), AccessKeySecret: dara.String("synthetic-secret"),
		})
	}, func(cfg *openapi.Config) (eiamTokenClient, error) {
		cfg.HttpClient.(*coreHTTPBridge).client = client
		return defaultClientFactory(cfg)
	}, time.Now)
}

func TestOfficialRuntimePreservesHTTPRetryMetadata(t *testing.T) {
	for _, status := range []int{429, 503, 504} {
		for _, date := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/date=%t", status, date), func(t *testing.T) {
				wire := newLoopbackRetryWire(t, func(w http.ResponseWriter, _ *http.Request) {
					value := "120"
					if date {
						value = time.Now().Add(120 * time.Second).UTC().Format(http.TimeFormat)
					}
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Retry-After", value)
					w.Header().Set("X-Acs-Request-Id", "bridge-request")
					w.WriteHeader(status)
					_, _ = w.Write([]byte(`{"Code":"Throttling","Message":"synthetic-private-response"}`))
				})
				var received retry.Metadata
				wire.observe = func(metadata retry.Metadata) { received = metadata }
				// The immutable receive snapshot must survive even if a later
				// layer changes the response headers before SDK error conversion.
				wire.mutate = func(response *domain.HttpResponse) { delete(response.Headers, "Retry-After") }
				p := newRetryBridgeProvider(t, &loopbackMetadataWire{wire})
				_, err := p.GetIDaaSCredentialWithConfig(context.Background(), "a|read", parityConfig())
				if err == nil {
					t.Fatal("expected an EIAM response error")
				}
				got := retry.FromError(err)
				if _, valid := got.NotBefore(); !valid || got != received || got.HTTPStatus() != status {
					t.Fatal("official runtime lost or resampled the receive-time retry snapshot")
				}
				if !sdkerrors.HasCode(err, "Throttling") || sdkerrors.RequestIdOf(err) != "bridge-request" {
					t.Fatal("response classification or request ID changed")
				}
				for _, format := range []string{"%v", "%+v", "%#v"} {
					if strings.Contains(fmt.Sprintf(format, err), "synthetic-private-response") {
						t.Fatal("raw response retained in safe error")
					}
				}
			})
		}
	}
}

func TestOfficialRuntimeLegacyTransportRetryMetadata(t *testing.T) {
	wire := &errorResponseWire{
		status: 503, headers: http.Header{"Content-Type": {"application/json"}, "Retry-After": {"120"}},
		body: `{"Code":"Throttling","Message":"safe"}`,
	}
	p := newRetryBridgeProvider(t, wire)
	_, err := p.GetIDaaSCredentialWithConfig(context.Background(), "a|read", parityConfig())
	metadata := retry.FromError(err)
	if _, valid := metadata.NotBefore(); !valid || metadata.HTTPStatus() != 503 {
		t.Fatal("legacy response-return boundary lost retry metadata")
	}
}

func TestOfficialRuntimeBodyReadFailureRetryMetadata(t *testing.T) {
	wire := newLoopbackRetryWire(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", "256")
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(503)
		_, _ = w.Write([]byte(`{`))
	})
	var received retry.Metadata
	wire.observe = func(metadata retry.Metadata) { received = metadata }
	p := newRetryBridgeProvider(t, &loopbackMetadataWire{wire})
	_, err := p.GetIDaaSCredentialWithConfig(context.Background(), "a|read", parityConfig())
	if err == nil || retry.FromError(err) != received {
		t.Fatal("body read failure lost the original retry snapshot")
	}
	if _, valid := received.NotBefore(); !valid {
		t.Fatal("fixture did not receive a valid retry hint")
	}
}

type retryOutcomeWire struct {
	parityWire
	lastUserAgent string
	response      *domain.HttpResponse
	err           error
}

func (w *retryOutcomeWire) ExecuteContext(_ context.Context, req *domain.HttpRequest) (*domain.HttpResponse, error) {
	w.lastUserAgent = req.Headers["User-Agent"]
	return w.response, w.err
}

type retryOutcomeMetadataWire struct {
	*retryOutcomeWire
	metadata retry.Metadata
}

func (w *retryOutcomeMetadataWire) ExecuteContextWithRetryMetadata(context.Context, *domain.HttpRequest) (*domain.HttpResponse, retry.Metadata, error) {
	return w.response, w.metadata, w.err
}

func TestOfficialRuntimeRetrySnapshotPriority(t *testing.T) {
	previous := retry.Snapshot(503, http.Header{"Retry-After": {"120"}})
	for _, tc := range []struct {
		name     string
		metadata retry.Metadata
	}{
		{"missing overrides", retry.Snapshot(503, nil)},
		{"invalid overrides", retry.Snapshot(503, http.Header{"Retry-After": {"bad"}})},
		{"zero preserves", retry.Metadata{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire := &retryOutcomeMetadataWire{
				retryOutcomeWire: &retryOutcomeWire{err: sdkerrors.WithRetryMetadata(sdkerrors.NewHttpError("ReadTimeOut", "safe", 503, nil), previous)},
				metadata:         tc.metadata,
			}
			_, err := newRetryBridgeProvider(t, wire).GetIDaaSCredentialWithConfig(context.Background(), "a|read", parityConfig())
			want := tc.metadata
			if want == (retry.Metadata{}) {
				want = previous
			}
			if err == nil || retry.FromError(err) != want || !sdkerrors.HasCode(err, "ReadTimeOut") {
				t.Fatal("final snapshot priority changed or error classification lost")
			}
		})
	}
}

func TestOfficialRuntimeRetrySnapshotResetsBetweenCalls(t *testing.T) {
	for _, last := range []string{"missing", "invalid", "transport", "validation", "invalid user agent"} {
		t.Run(last, func(t *testing.T) {
			wire := &retryOutcomeWire{response: &domain.HttpResponse{StatusCode: 503,
				Headers: http.Header{"Content-Type": {"application/json"}, "Retry-After": {"120"}},
				Body:    []byte(`{"Code":"Throttling"}`)}}
			p := newRetryBridgeProvider(t, wire)
			factory := p.newClient
			p.newClient = func(cfg *openapi.Config) (eiamTokenClient, error) {
				client, err := factory(cfg)
				if err != nil {
					return nil, err
				}
				bridge := cfg.HttpClient.(*coreHTTPBridge)
				return &bridgeTokenClient{call: func(request *eiamTokenRequest, options *dara.RuntimeOptions) (*eiamTokenResponse, error) {
					if _, firstErr := client.GenerateOauthTokenWithOptions(request, options); firstErr == nil {
						t.Error("first response should fail")
					}
					delete(wire.response.Headers, "Retry-After")
					switch last {
					case "invalid":
						wire.response.Headers["Retry-After"] = []string{"bad"}
					case "transport":
						wire.response = nil
						wire.err = errors.New("synthetic transport failure")
					case "invalid user agent":
						req, reqErr := http.NewRequest(http.MethodPost, "https://eiam.cn-hangzhou.aliyuncs.com/", nil)
						if reqErr != nil {
							t.Fatal(reqErr)
						}
						req.Header["User-Agent"] = []string{"invalid\nvalue"}
						resp, callErr := bridge.Call(req, nil)
						if callErr != nil || resp == nil || resp.StatusCode != 503 || wire.lastUserAgent != bridge.fallbackUserAgent() || wire.lastUserAgent == "" {
							t.Fatal("invalid user agent did not fall back to the SDK value", callErr)
						}
						_ = resp.Body.Close()
						return nil, callErr
					case "validation":
						// Invalid user agents now use a fallback. An oversized body
						// exercises validation before the network boundary.
						req, reqErr := http.NewRequest(http.MethodPost, "https://eiam.cn-hangzhou.aliyuncs.com/", strings.NewReader(strings.Repeat("x", (4<<20)+1)))
						if reqErr != nil {
							t.Fatal(reqErr)
						}
						req.Header["User-Agent"] = []string{"invalid\nvalue"}
						_, callErr := bridge.Call(req, nil)
						return nil, callErr
					}
					return client.GenerateOauthTokenWithOptions(request, options)
				}}, nil
			}
			_, err := p.GetIDaaSCredentialWithConfig(context.Background(), "a|read", parityConfig())
			if err == nil {
				t.Fatal("last call should fail")
			}
			metadata := retry.FromError(err)
			if _, valid := metadata.NotBefore(); valid {
				t.Fatal("last call inherited a previous response deadline")
			}
			if (last == "missing" || last == "invalid" || last == "invalid user agent") && metadata.HTTPStatus() != 503 {
				t.Fatal("last response snapshot lost its status")
			}
			if (last == "transport" || last == "validation") && metadata != (retry.Metadata{}) {
				t.Fatal("a call without a response inherited the earlier snapshot")
			}
		})
	}
}

func TestOfficialRuntimeRetrySnapshotConcurrentIsolation(t *testing.T) {
	const count = 8
	wire := newLoopbackRetryWire(t, func(w http.ResponseWriter, r *http.Request) {
		audience := r.URL.Query().Get("Audience")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "120")
		w.Header().Set("X-Acs-Request-Id", audience)
		w.WriteHeader(503)
		_, _ = w.Write([]byte(`{"Code":"Throttling"}`))
	})
	var mu sync.Mutex
	expected := make(map[string]retry.Metadata)
	p := newRetryBridgeProvider(t, wire)
	p.newClient = func(cfg *openapi.Config) (eiamTokenClient, error) {
		var captured retry.Metadata
		local := &loopbackRetryWire{HttpClient: wire.HttpClient, endpoint: wire.endpoint,
			observe: func(metadata retry.Metadata) { captured = metadata },
			mutate: func(response *domain.HttpResponse) {
				id := http.Header(response.Headers).Get("X-Acs-Request-Id")
				mu.Lock()
				expected[id] = captured
				mu.Unlock()
			}}
		cfg.HttpClient.(*coreHTTPBridge).client = &loopbackMetadataWire{local}
		return defaultClientFactory(cfg)
	}
	type result struct {
		audience string
		err      error
	}
	start := make(chan struct{})
	results := make(chan result, count)
	for i := 0; i < count; i++ {
		audience := fmt.Sprintf("call-%d", i)
		go func() {
			<-start
			_, err := p.GetIDaaSCredentialWithConfig(context.Background(), audience+"|read", parityConfig())
			results <- result{audience, err}
		}()
	}
	close(start)
	for i := 0; i < count; i++ {
		got := <-results
		mu.Lock()
		want, ok := expected[got.audience]
		mu.Unlock()
		if !ok || got.err == nil || retry.FromError(got.err) != want || sdkerrors.RequestIdOf(got.err) != got.audience {
			t.Error("concurrent requests mixed their response snapshots or request IDs")
		}
	}
}

func TestOfficialRuntimeRetryMetadataSuccessAndCancellation(t *testing.T) {
	var calls int32
	wire := newLoopbackRetryWire(t, func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "120")
		_, _ = w.Write([]byte(`{"TokenResponse":{"AccessToken":"synthetic-token","TokenType":"Bearer","ExpiresIn":60,"IssuedTokenType":"issued"}}`))
	})
	p := newRetryBridgeProvider(t, &loopbackMetadataWire{wire})
	if response, err := p.GetIDaaSCredentialWithConfig(context.Background(), "a|read", parityConfig()); err != nil || response == nil {
		t.Fatal("success response changed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.GetIDaaSCredentialWithConfig(ctx, "a|read", parityConfig()); !errors.Is(err, context.Canceled) {
		t.Fatal("caller cancellation changed")
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatal("canceled request reached the transport")
	}
}

func TestPluginRetryAfterControlsCoreCooldown(t *testing.T) {
	var calls int32
	wire := newLoopbackRetryWire(t, func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(503)
		_, _ = w.Write([]byte(`{"Code":"Throttling"}`))
	})
	p := newRetryBridgeProvider(t, &loopbackMetadataWire{wire})
	supplier := cache.NewCachedResultSupplier(func(ctx context.Context) (*cache.RefreshResult[string], error) {
		_, err := p.GetIDaaSCredentialWithConfig(ctx, "a|read", parityConfig())
		return nil, err
	}, enums.StaleValueBehaviorBlock)
	defer supplier.Close()
	if _, err := supplier.Get(); err == nil {
		t.Fatal("initial refresh should fail")
	}
	// The published Core clock option cannot advance its independent retry
	// clock. Cross the first local 5–6s cooldown without waiting the server's 120s.
	time.Sleep(7 * time.Second)
	_, err := supplier.Get()
	if !errors.Is(err, cache.ErrRefreshInBackoff) || atomic.LoadInt32(&calls) != 1 {
		t.Fatal("Core retried before the server's Retry-After deadline")
	}
}
