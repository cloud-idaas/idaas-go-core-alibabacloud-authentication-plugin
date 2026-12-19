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
	"encoding/json"
	"errors"
	"fmt"
	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/aliyun/credentials-go/credentials"
	"github.com/cloud-idaas/idaas-go-core-sdk/domain"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type errorResponseWire struct {
	parityWire
	status  int
	headers http.Header
	body    string
}

func (w *errorResponseWire) ExecuteContext(ctx context.Context, r *domain.HttpRequest) (*domain.HttpResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &domain.HttpResponse{StatusCode: w.status, Headers: w.headers, Body: []byte(w.body)}, nil
}

func TestInsecureTLSIsRejectedBeforeCredentialLookup(t *testing.T) {
	for _, field := range []string{"unsafeIgnoreSslCert", "unsafeIgnoreSSLCert"} {
		t.Run(field, func(t *testing.T) {
			cfg := parityConfig()
			if err := json.Unmarshal([]byte(`{"`+field+`":true}`), cfg.HttpConfiguration); err != nil {
				t.Fatal(err)
			}
			provider := newCredentialProvider(func() (credentials.Credential, error) {
				t.Fatal("insecure TLS configuration reached the cloud credential lookup")
				return nil, nil
			}, defaultClientFactory, time.Now)

			_, err := provider.GetIDaaSCredentialWithConfig(context.Background(), "a|read", cfg)
			var configErr *sdkerrors.ConfigError
			if !errors.As(err, &configErr) || configErr.ErrorCode() != "AlibabaCloudTlsVerificationRequired" {
				t.Fatalf("expected a TLS verification configuration error, got %v", err)
			}
		})
	}
}

func TestPreciseWireFailure(t *testing.T) {
	for _, c := range []struct {
		status         int
		body, code, id string
		kind           sdkerrors.ErrorKind
	}{
		{200, `{"code":"401","request_id":"reqpre_body:1"}`, "401", "reqpre_body:1", sdkerrors.ErrorKindAuthDenied},
		{400, `{"error_code":"Throttling.User","Code":"IAM.0003","requestId":"reqpre_body:2"}`, "Throttling.User", "reqpre_body:2", sdkerrors.ErrorKindThrottling},
		{503, `{"error":"IAM.0003"}`, "IAM.0003", "reqpre_head", sdkerrors.ErrorKindAuthDenied},
		{503, "<html>secret response</html>", errCodeGenerateOAuthToken, "reqpre_head", sdkerrors.ErrorKindTransient},
	} {
		wire := &errorResponseWire{status: c.status, body: c.body, headers: http.Header{"X-IDaaS-Request-Id": {"reqpre_head"}, "X-Acs-Request-Id": {"ignore"}}}
		_, err := newRetryBridgeProvider(t, wire).GetIDaaSCredentialWithConfig(context.Background(), "a|read", parityConfig())
		got := sdkerrors.Classify(err)
		status := c.status
		if status == 200 {
			status = 401
		}
		if got.StatusCode != status || got.Kind != c.kind || got.ErrorCode != c.code || got.RequestId != c.id {
			t.Errorf("%d: %+v", status, got)
		}
	}
}

func TestOfficialSDKErrorsRedactCredentialsAndKeepRequestID(t *testing.T) {
	const marker = "synthetic-review-sensitive-token"
	for _, status := range []int{403, 503} {
		for _, tc := range []struct {
			name, bodyID, headerID, want string
		}{
			{"body wins", "review-body-id", "review-header-id", "review-body-id"},
			{"header only", "", "review-header-id", "review-header-id"},
			{"invalid body falls back", "token=" + marker, "review-header-id", "review-header-id"},
			{"unsafe header ignored", "", "token=" + marker, ""},
		} {
			t.Run(fmt.Sprintf("%d/%s", status, tc.name), func(t *testing.T) {
				data := map[string]string{"Code": "InvalidParameter", "Message": "access_token=" + marker, "DiagnosticToken": marker}
				if tc.bodyID != "" {
					data["RequestId"] = tc.bodyID
				}
				body, _ := json.Marshal(data)
				wire := &errorResponseWire{
					status:  status,
					headers: http.Header{"Content-Type": {"application/json"}, "X-Acs-Request-Id": {tc.headerID}},
					body:    string(body),
				}
				p := newCredentialProvider(func() (credentials.Credential, error) {
					return credentials.NewCredential(&credentials.Config{Type: dara.String("access_key"), AccessKeyId: dara.String("synthetic-id"), AccessKeySecret: dara.String("synthetic-secret")})
				}, func(cfg *openapi.Config) (eiamTokenClient, error) {
					cfg.HttpClient.(*coreHTTPBridge).client = wire
					return defaultClientFactory(cfg)
				}, time.Now)
				_, err := p.GetIDaaSCredentialWithConfig(context.Background(), "a|read", parityConfig())
				if !sdkerrors.HasCode(err, "InvalidParameter") || sdkerrors.RequestIdOf(err) != tc.want {
					t.Fatal("structured error code or request ID lost")
				}
				for _, format := range []string{"%v", "%+v", "%#v"} {
					if strings.Contains(fmt.Sprintf(format, err), marker) {
						t.Errorf("credential marker disclosed via format %s", format)
					}
				}
				for cause := errors.Unwrap(err); cause != nil; cause = errors.Unwrap(cause) {
					if strings.Contains(cause.Error(), marker) {
						t.Error("cause retains credential marker")
						break
					}
				}
			})
		}
	}
}
func TestCredentialFactoryErrorRedactsCredentials(t *testing.T) {
	marker := "synthetic-review-sensitive-secret"
	p := newCredentialProvider(func() (credentials.Credential, error) { return nil, errors.New("secret=" + marker) }, defaultClientFactory, time.Now)
	_, err := p.GetIDaaSCredentialWithConfig(context.Background(), "a|read", parityConfig())
	if err == nil {
		t.Fatal("expected credential source failure")
	}
	if strings.Contains(err.Error(), marker) {
		t.Fatal("credential factory error exposes credential marker")
	}
}

type blockingCloudCredential struct {
	fakeCloudCredential
	entered chan struct{}
	release chan struct{}
}

func (c *blockingCloudCredential) GetCredential() (*credentials.CredentialModel, error) {
	close(c.entered)
	<-c.release
	return nil, errors.New("synthetic source unavailable")
}
func TestCancellationDuringCloudCredentialResolution(t *testing.T) {
	c := &blockingCloudCredential{entered: make(chan struct{}), release: make(chan struct{})}
	defer close(c.release)
	p := newCredentialProvider(func() (credentials.Credential, error) { return c, nil }, defaultClientFactory, time.Now)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := p.GetIDaaSCredentialWithConfig(ctx, "a|read", parityConfig()); done <- err }()
	select {
	case <-c.entered:
	case <-time.After(time.Second):
		t.Fatal("credential source not invoked")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Error("caller cancellation identity lost")
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("canceled invocation remains blocked in credential resolution")
	}
}

func isolateCredentialURI(t *testing.T, url string) {
	t.Helper()
	for _, item := range os.Environ() {
		key := strings.SplitN(item, "=", 2)[0]
		if strings.HasPrefix(key, "ALIBABA_CLOUD_") {
			t.Setenv(key, "")
		}
	}
	t.Setenv("ALIBABA_CLOUD_CLI_PROFILE_DISABLED", "true")
	t.Setenv("ALIBABA_CLOUD_ECS_METADATA_DISABLED", "true")
	t.Setenv("ALIBABA_CLOUD_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "missing-profile"))
	t.Setenv("ALIBABA_CLOUD_CREDENTIALS_URI", url)
}

func TestDefaultCredentialChainRedactsMalformedResponse(t *testing.T) {
	const secret = "synthetic-native-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Missing Expiration makes the real credential provider include the
		// response body in its error. That body must not escape this plugin.
		fmt.Fprintf(w, `{"AccessKeyId":"synthetic-id","AccessKeySecret":%q,"SecurityToken":"synthetic-sts"}`, secret)
	}))
	defer server.Close()
	isolateCredentialURI(t, server.URL)
	_, err := NewCredentialProvider().GetIDaaSCredentialWithConfig(context.Background(), "a|read", parityConfig())
	if err == nil {
		t.Fatal("expected malformed credential response error")
	}
	for _, format := range []string{"%v", "%+v", "%#v"} {
		if strings.Contains(fmt.Sprintf(format, err), secret) {
			t.Fatal("default credential chain error exposes secret")
		}
	}
	if errors.Unwrap(err) != nil {
		t.Fatal("default chain retains unsafe raw cause")
	}
}

func TestDefaultCredentialChainHonorsCancellation(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		fmt.Fprint(w, `{}`)
	}))
	defer server.Close()
	defer close(release)
	isolateCredentialURI(t, server.URL)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := NewCredentialProvider().GetIDaaSCredentialWithConfig(ctx, "a|read", parityConfig())
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("local credential source was not called")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("native credential chain lost cancellation identity")
		}
	case <-time.After(time.Second):
		t.Fatal("native credential chain blocks canceled caller")
	}
}

func TestDefaultCredentialChainFailureClassification(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
	}{
		{"missing expiration", 200, `{"AccessKeyId":"synthetic-id","AccessKeySecret":"synthetic-secret","SecurityToken":"synthetic-sts"}`},
		{"invalid JSON", 200, `{`},
		{"source unavailable", 503, "synthetic-secret"},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				fmt.Fprint(w, test.body)
			}))
			defer server.Close()
			isolateCredentialURI(t, server.URL)
			_, err := NewCredentialProvider().GetIDaaSCredentialWithConfig(context.Background(), "a|read", parityConfig())
			var credentialErr *sdkerrors.CredentialError
			if !errors.As(err, &credentialErr) || credentialErr.ErrorCode() != "AlibabaCloudCredentialError" {
				t.Fatalf("default credential source failure has type %T, want CredentialError", err)
			}
			if errors.Unwrap(err) != nil || strings.Contains(err.Error(), "synthetic-secret") {
				t.Fatal("credential classification exposes unsafe upstream error material")
			}
		})
	}
}
