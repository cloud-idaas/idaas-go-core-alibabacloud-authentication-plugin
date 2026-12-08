package main

import (
	"context"
	"flag"
	"os"
	"path/filepath"
	"testing"

	alibabacloud "github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin"
	"github.com/cloud-idaas/idaas-go-core-sdk/config"
	"github.com/cloud-idaas/idaas-go-core-sdk/constants"
	"github.com/cloud-idaas/idaas-go-core-sdk/credential"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
	"github.com/cloud-idaas/idaas-go-core-sdk/factory"
	"github.com/cloud-idaas/idaas-go-core-sdk/plugin"
)

type offlineCredentialProvider struct {
	*alibabacloud.CredentialProvider
}

func (*offlineCredentialProvider) GetIDaaSCredentialWithConfig(context.Context, string, *config.IDaaSClientConfig) (*credential.IDaaSTokenResponse, error) {
	return &credential.IDaaSTokenResponse{AccessToken: "offline-fixture", TokenType: "Bearer", ExpiresIn: 3600}, nil
}

func TestSampleRunRegistersTheInjectedEIAMProvider(t *testing.T) {
	registry := plugin.GetInstance()
	original, err := registry.GetPlugin(alibabacloud.PluginName)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Unregister(alibabacloud.PluginName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		factory.Reset()
		_ = registry.Unregister(alibabacloud.PluginName)
		if err := registry.Register(original); err != nil {
			t.Error(err)
		}
	})
	if err := registry.Register(&offlineCredentialProvider{alibabacloud.NewCredentialProvider()}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("IDAAS_USE_HTTPS_PROXY", "false")
	path := filepath.Join(t.TempDir(), "client-config.json")
	payload := `{
		"clientId":"fixture","idaasInstanceId":"fixture","scope":"api.example.test|read",
		"issuer":"https://issuer.example.test","tokenEndpoint":"https://issuer.example.test/token",
		"openApiEndpoint":"https://eiam.invalid",
		"authnConfiguration":{"authnMethod":"plugin","pluginName":"alibabacloudPluginCredentialProvider"},
		"httpConfiguration":{"useHttpsProxy":false}
	}`
	if err := os.WriteFile(path, []byte(payload), 0600); err != nil {
		t.Fatal(err)
	}
	oldFlags, oldArgs := flag.CommandLine, os.Args
	t.Cleanup(func() { flag.CommandLine, os.Args = oldFlags, oldArgs })
	flag.CommandLine = flag.NewFlagSet("plugin_authentication", flag.ExitOnError)
	os.Args = []string{"plugin_authentication", "-config", path}
	main()

	if err := run(path+".missing", true); !sdkerrors.HasCode(err, constants.LoadConfigFileFailed) {
		t.Fatalf("expected shared transport setup to reject the missing config: %v", err)
	}
	// The shared path replaces the stub with the official plugin. Its endpoint
	// validation proves warmup reached that plugin without contacting EIAM.
	if err := run(path, true); !sdkerrors.HasCode(err, constants.OpenApiEndpointNotFound) {
		t.Fatalf("expected the official plugin to reject the offline endpoint: %v", err)
	}
}

func TestLoadSharedEIAMTransportResolvesRouteOnce(t *testing.T) {
	const environmentProxy = "http://environment.example.test:3128"
	const explicitProxy = "http://explicit.example.test:3128"
	for _, tc := range []struct {
		name   string
		fields string
		route  string
	}{
		{"explicit proxy", `,"useHttpsProxy":true,"httpsProxy":"` + explicitProxy + `"`, explicitProxy},
		{"explicit direct", `,"useHttpsProxy":false`, ""},
		{"environment fallback", "", environmentProxy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("IDAAS_USE_HTTPS_PROXY", "true")
			t.Setenv("HTTPS_PROXY", environmentProxy)
			path := filepath.Join(t.TempDir(), "client-config.json")
			config := `{"httpConfiguration":{"connectTimeout":2500,"readTimeout":2000` + tc.fields + `}}`
			if err := os.WriteFile(path, []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, transport, err := loadSharedEIAMTransport(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(transport.CloseIdleConnections)
			if cfg.HttpConfiguration.ConnectTimeout != 2500 || cfg.HttpConfiguration.ReadTimeout != 2000 {
				t.Fatalf("configuration timeouts were not retained: %+v", cfg.HttpConfiguration)
			}
			if err := transport.RequireVerifiedTLS(); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HTTPS_PROXY", "http://changed.example.test:3128")
			resolved := transport.ResolvedProxyConfig()
			if resolved == nil || resolved.UseHttpsProxy == nil || *resolved.UseHttpsProxy != (tc.route != "") {
				t.Fatal("shared transport chose the wrong proxy mode")
			}
			if tc.route != "" && (resolved.HttpsProxy == nil || *resolved.HttpsProxy != tc.route) {
				t.Fatal("shared transport did not retain the intended proxy route")
			}
		})
	}
}

func TestLoadSharedEIAMTransportRejectsUnsafeConfig(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config string
	}{
		{"missing file", ""},
		{"disabled TLS verification", `{"httpConfiguration":{"unsafeIgnoreSslCert":true}}`},
		{"invalid proxy", `{"httpConfiguration":{"useHttpsProxy":true,"httpsProxy":"socks5://proxy.example.test:3128"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "client-config.json")
			if tc.config != "" {
				if err := os.WriteFile(path, []byte(tc.config), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, transport, err := loadSharedEIAMTransport(path); err == nil || transport != nil {
				t.Fatal("expected configuration failure before any EIAM request")
			}
		})
	}
}
