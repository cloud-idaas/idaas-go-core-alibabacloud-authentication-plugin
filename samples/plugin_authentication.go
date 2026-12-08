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

// Sample: PLUGIN authentication entry point.
//
// Obtains an OAuth2 token via the Alibaba Cloud EIAM OpenAPI
// GenerateOauthToken operation.
//
// Prerequisites:
//  1. Configure an Alibaba Cloud credential (environment variables
//     ALIBABA_CLOUD_ACCESS_KEY_ID / ALIBABA_CLOUD_ACCESS_KEY_SECRET)
//  2. Prepare an IDaaS config file (authnMethod=plugin,
//     pluginName=alibabacloudPluginCredentialProvider)
//
// Usage:
//
//	go run samples/plugin_authentication.go -config ~/.cloud_idaas/plugin-config.json
package main

import (
	"flag"
	"fmt"
	"log"

	alibabacloud "github.com/cloud-idaas/idaas-go-core-alibabacloud-authentication-plugin"
	"github.com/cloud-idaas/idaas-go-core-sdk/config"
	"github.com/cloud-idaas/idaas-go-core-sdk/factory"
	sdkhttp "github.com/cloud-idaas/idaas-go-core-sdk/http"
	"github.com/cloud-idaas/idaas-go-core-sdk/plugin"
)

func main() {
	configPath := flag.String("config", "", "path to IDaaS client config file")
	reuseTransport := flag.Bool("reuse-eiam-transport", false, "use one EIAM HTTP client for warmup and refresh")
	flag.Parse()
	if err := run(*configPath, *reuseTransport); err != nil {
		log.Fatal(err)
	}
}

func run(configPath string, reuseTransport bool) error {
	if reuseTransport {
		cfg, transport, err := loadSharedEIAMTransport(configPath)
		if err != nil {
			return err
		}
		defer transport.CloseIdleConnections()

		registry := plugin.GetInstance()
		if err := registry.Unregister(alibabacloud.PluginName); err != nil {
			return err
		}
		if err := registry.Register(alibabacloud.NewCredentialProvider().WithHTTPClient(transport)); err != nil {
			return err
		}
		if err := factory.InitWithConfigAndProxy(cfg, transport.ResolvedProxyConfig()); err != nil {
			return err
		}
	} else if err := factory.Init(configPath); err != nil {
		return err
	}

	defer factory.Reset()

	provider, err := factory.GetIDaaSCredentialProvider()
	if err != nil {
		return err
	}

	cred, err := provider.GetCredential()
	if err != nil {
		return err
	}

	fmt.Println("✅ Access Token obtained successfully!")
	fmt.Printf("   Token Type: %s\n", cred.GetTokenType())
	fmt.Printf("   Expires In: %d seconds\n", cred.GetExpiresIn())
	if scope := cred.GetScope(); scope != "" {
		fmt.Printf("   Scope:      %s\n", scope)
	}
	return nil
}

func loadSharedEIAMTransport(configPath string) (*config.IDaaSClientConfig, *sdkhttp.DefaultHttpClient, error) {
	cfg, proxy, err := config.NewConfigReader().LoadWithPriorityWithProxy(configPath)
	if err != nil {
		return nil, nil, err
	}
	if cfg.HttpConfiguration != nil && cfg.HttpConfiguration.UnsafeIgnoreSSLCert {
		return nil, nil, fmt.Errorf("EIAM requires TLS certificate verification")
	}
	// Honor an explicit file-level disable even when Core beta.0 would fall back to the environment.
	if proxy != nil && proxy.UseHttpsProxy != nil && !*proxy.UseHttpsProxy {
		proxy = &config.ProxyConfiguration{UseHttpsProxy: proxy.UseHttpsProxy}
	}
	transport, err := sdkhttp.NewDefaultHttpClientWithProxy(cfg.HttpConfiguration, proxy)
	if err != nil {
		return nil, nil, err
	}
	return cfg, transport, nil
}
