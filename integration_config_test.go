//go:build integration

package alibabacloud

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloud-idaas/idaas-go-core-sdk/config"
	"github.com/cloud-idaas/idaas-go-core-sdk/enums"
)

// Exercise the actual acceptance test in a child process so its failure is
// observable without marking this regression test as failed.
func TestIntegrationRealAPIRejectsNonPluginConfiguration(t *testing.T) {
	var calls int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"synthetic-token","token_type":"Bearer","expires_in":3600}`))
	}))
	t.Cleanup(server.Close)
	body, err := json.Marshal(map[string]interface{}{
		"idaasInstanceId": "instance", "clientId": "client", "scope": "api.example.test|read",
		"issuer": server.URL, "tokenEndpoint": server.URL,
		"openApiEndpoint": "eiam.cn-hangzhou.aliyuncs.com",
		"authnConfiguration": map[string]interface{}{
			"identityType": "CLIENT", "authnMethod": "CLIENT_SECRET_POST",
			"clientSecretEnvVarName": "IDAAS_INTEGRATION_SYNTHETIC_SECRET",
		},
		"httpConfiguration": map[string]interface{}{"unsafeIgnoreSslCert": true, "useHttpsProxy": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "non-plugin.json")
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("IDAAS_CONFIG_FILE", path)
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_ID", "synthetic-id")
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", "synthetic-secret")
	t.Setenv("IDAAS_INTEGRATION_SYNTHETIC_SECRET", "synthetic-secret")
	t.Setenv("IDAAS_USE_HTTPS_PROXY", "false")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestIntegration_GetIDaaSCredential_RealAPI$", "-test.v")
	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("non-plugin configuration incorrectly passed EIAM acceptance (OAuth requests=%d)", atomic.LoadInt32(&calls))
	}
	if !strings.Contains(string(output), "EIAM integration requires") {
		t.Fatalf("acceptance failed for an unrelated reason: %s", output)
	}
	if atomic.LoadInt32(&calls) != 0 {
		t.Fatal("invalid authentication configuration reached the OAuth endpoint")
	}
}

func TestIntegrationPluginConfigurationValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cfg     *config.IDaaSClientConfig
		wantErr bool
	}{
		{name: "nil config", wantErr: true},
		{name: "missing authentication", cfg: &config.IDaaSClientConfig{}, wantErr: true},
		{name: "human identity", cfg: &config.IDaaSClientConfig{AuthnConfiguration: &config.IdentityAuthenticationConfiguration{IdentityType: enums.AuthenticationIdentityHuman, AuthnMethod: enums.TokenAuthnMethodPlugin, PluginName: PluginName}}, wantErr: true},
		{name: "other authentication", cfg: &config.IDaaSClientConfig{AuthnConfiguration: &config.IdentityAuthenticationConfiguration{AuthnMethod: enums.TokenAuthnMethodClientSecretPost, PluginName: PluginName}}, wantErr: true},
		{name: "other plugin", cfg: &config.IDaaSClientConfig{AuthnConfiguration: &config.IdentityAuthenticationConfiguration{AuthnMethod: enums.TokenAuthnMethodPlugin, PluginName: "other-plugin"}}, wantErr: true},
		{name: "missing plugin", cfg: &config.IDaaSClientConfig{AuthnConfiguration: &config.IdentityAuthenticationConfiguration{AuthnMethod: enums.TokenAuthnMethodPlugin}}, wantErr: true},
		{name: "default client identity", cfg: &config.IDaaSClientConfig{AuthnConfiguration: &config.IdentityAuthenticationConfiguration{AuthnMethod: enums.TokenAuthnMethodPlugin, PluginName: PluginName}}},
		{name: "explicit client identity", cfg: &config.IDaaSClientConfig{AuthnConfiguration: &config.IdentityAuthenticationConfiguration{IdentityType: enums.AuthenticationIdentityClient, AuthnMethod: enums.TokenAuthnMethodPlugin, PluginName: PluginName}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateIntegrationPluginConfig(tc.cfg)
			if (err != nil) != tc.wantErr {
				t.Fatalf("unexpected validation result: %v", err)
			}
		})
	}
}

// This offline regression exercises the same loader used by the real API tests.
func TestIntegrationConfigurationRetainsFileProxySettings(t *testing.T) {
	for _, tc := range []struct {
		name    string
		fields  string
		enabled bool
	}{
		{"proxy", `"useHttpsProxy":true,"httpsProxy":"http://file.example.test:3128"`, true},
		{"direct", `"useHttpsProxy":false,"httpsProxy":"http://file.example.test:3128"`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("IDAAS_USE_HTTPS_PROXY", "true")
			t.Setenv("HTTPS_PROXY", "http://environment.example.test:3128")
			path := filepath.Join(t.TempDir(), "integration.json")
			body := `{"clientId":"client","scope":"api.example.test|read","httpConfiguration":{` + tc.fields + `}}`
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("IDAAS_CONFIG_FILE", path)
			cfg, proxy := loadConfig(t)
			if cfg.ClientId != "client" || cfg.Scope != "api.example.test|read" {
				t.Fatal("client configuration was not preserved")
			}
			if proxy == nil || proxy.UseHttpsProxy == nil || *proxy.UseHttpsProxy != tc.enabled {
				t.Fatal("explicit file proxy switch was lost")
			}
			if proxy.HttpsProxy == nil || *proxy.HttpsProxy != "http://file.example.test:3128" {
				t.Fatal("file proxy address was lost or replaced by the environment")
			}
		})
	}
}
