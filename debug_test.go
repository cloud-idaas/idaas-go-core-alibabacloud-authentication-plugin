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
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/aliyun/credentials-go/credentials"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
)

func TestUnsafeSDKDebugIsRejectedBeforeCredentials(t *testing.T) {
	for _, value := range []string{"dara", "other,dara", "tea", "credential"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("DEBUG", value)
			p := newCredentialProvider(func() (credentials.Credential, error) {
				t.Fatal("unsafe debug mode reached credential source")
				return nil, nil
			}, defaultClientFactory, time.Now)
			_, err := p.GetIDaaSCredentialWithConfig(context.Background(), "a|read", parityConfig())
			var configErr *sdkerrors.ConfigError
			if !errors.As(err, &configErr) || configErr.ErrorCode() != "UnsafeSDKDebugConfiguration" {
				t.Fatal("unsafe debug mode was not rejected")
			}
		})
	}
}

func TestSDKDebugCredentialSafety(t *testing.T) {
	const token = "synthetic-debug-sts-token"
	if os.Getenv("IDAAS_DEBUG_GUARD_HELPER") == "1" {
		if os.Getenv("IDAAS_DEBUG_CLEAR_AFTER_INIT") == "1" {
			os.Unsetenv("DEBUG")
		}
		wire := &parityWire{}
		p := newCredentialProvider(func() (credentials.Credential, error) {
			return credentials.NewCredential(&credentials.Config{Type: dara.String("sts"), AccessKeyId: dara.String("synthetic-id"), AccessKeySecret: dara.String("synthetic-secret"), SecurityToken: dara.String(token)})
		}, func(cfg *openapi.Config) (eiamTokenClient, error) {
			cfg.HttpClient.(*coreHTTPBridge).client = wire
			return defaultClientFactory(cfg)
		}, time.Now)
		_, err := p.GetIDaaSCredentialWithConfig(context.Background(), "a|read", parityConfig())
		var configErr *sdkerrors.ConfigError
		if errors.As(err, &configErr) && configErr.ErrorCode() == "UnsafeSDKDebugConfiguration" && wire.request == nil {
			fmt.Println("RESULT_DENIED")
		} else if err == nil && wire.request != nil {
			fmt.Println("RESULT_SUCCESS")
		} else {
			t.Fatal("unexpected synthetic request outcome")
		}
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, debug, clear, want string
	}{
		{"off", "", "", "RESULT_SUCCESS"},
		{"other flag", "other", "", "RESULT_SUCCESS"},
		{"dara", "dara", "", "RESULT_DENIED"},
		{"tea", "tea", "", "RESULT_DENIED"},
		{"credential", "credential", "", "RESULT_DENIED"},
		{"multiple flags", "other,dara", "", "RESULT_DENIED"},
		{"cleared after init", "dara", "1", "RESULT_DENIED"},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, executable, "-test.run=^TestSDKDebugCredentialSafety$")
			for _, env := range os.Environ() {
				if !strings.HasPrefix(env, "ALIBABA_CLOUD_") && !strings.HasPrefix(env, "IDAAS_") && !strings.HasPrefix(env, "DEBUG=") {
					cmd.Env = append(cmd.Env, env)
				}
			}
			cmd.Env = append(cmd.Env, "DEBUG="+test.debug, "IDAAS_DEBUG_GUARD_HELPER=1", "IDAAS_DEBUG_CLEAR_AFTER_INIT="+test.clear)
			output, err := cmd.CombinedOutput()
			if err != nil || !strings.Contains(string(output), test.want) {
				t.Fatal("debug subprocess did not enforce expected credential policy")
			}
			if strings.Contains(string(output), token) {
				t.Fatal("debug output disclosed STS token")
			}
		})
	}
}
