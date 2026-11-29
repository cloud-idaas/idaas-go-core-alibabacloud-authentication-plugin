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
	"strings"
	"testing"

	"github.com/cloud-idaas/idaas-go-core-sdk/constants"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
)

func TestEndpointErrorDoesNotExposeURLPassword(t *testing.T) {
	t.Parallel()

	const password = "synthetic-url-password"
	for _, test := range []struct {
		name string
		url  string
	}{
		{"invalid port", "https://user:" + password + "@eiam.cn-hangzhou.aliyuncs.com:invalid"},
		{"invalid escape", "https://user:" + password + "@eiam.cn-hangzhou.aliyuncs.com/%QQ"},
		{"forbidden userinfo", "https://user:" + password + "@eiam.cn-hangzhou.aliyuncs.com"},
	} {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			cfg := parityConfig()
			cfg.OpenApiEndpoint = test.url
			_, err := NewCredentialProvider().GetIDaaSCredentialWithConfig(context.Background(), "a|read", cfg)
			var configErr *sdkerrors.ConfigError
			if !errors.As(err, &configErr) {
				t.Fatalf("expected ConfigError, got %T", err)
			}
			if configErr.ErrorCode() != constants.OpenApiEndpointNotFound {
				t.Errorf("unexpected error code: %s", configErr.ErrorCode())
			}
			for _, format := range []string{"%v", "%+v", "%#v"} {
				if strings.Contains(fmt.Sprintf(format, err), password) {
					t.Errorf("error format %s exposes the URL password", format)
				}
			}
			if errors.Unwrap(configErr) != nil || configErr.Cause != nil {
				t.Error("endpoint validation retained the rejected URL's cause")
			}
		})
	}
}

func TestParseAndValidateEndpoint(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "public host", input: "eiam.cn-hangzhou.aliyuncs.com", want: "eiam.cn-hangzhou.aliyuncs.com"},
		{name: "HTTPS URL", input: " https://EIAM.cn-hangzhou.aliyuncs.com ", want: "eiam.cn-hangzhou.aliyuncs.com"},
		{name: "VPC host", input: "eiam-vpc.cn-shanghai.aliyuncs.com", want: "eiam-vpc.cn-shanghai.aliyuncs.com"},
		{name: "explicit HTTPS port", input: "https://eiam.cn-hangzhou.aliyuncs.com:443", want: "eiam.cn-hangzhou.aliyuncs.com:443"},
		{name: "single-label region", input: "eiam.c.aliyuncs.com", want: "eiam.c.aliyuncs.com"},
		{name: "Hangzhou preproduction host", input: "eiam-pre.cn-hangzhou.aliyuncs.com", want: "eiam-pre.cn-hangzhou.aliyuncs.com"},
		{name: "Hangzhou preproduction HTTPS", input: "https://EIAM-PRE.cn-hangzhou.aliyuncs.com", want: "eiam-pre.cn-hangzhou.aliyuncs.com"},
		{name: "Hangzhou preproduction HTTPS port", input: "https://eiam-pre.cn-hangzhou.aliyuncs.com:443", want: "eiam-pre.cn-hangzhou.aliyuncs.com:443"},
		{name: "unverified preproduction region", input: "eiam-pre.cn-beijing.aliyuncs.com", wantErr: true},
		{name: "preproduction lookalike suffix", input: "eiam-pre.cn-hangzhou.aliyuncs.com.example.com", wantErr: true},
		{name: "preproduction lookalike prefix", input: "evil-eiam-pre.cn-hangzhou.aliyuncs.com", wantErr: true},
		{name: "preproduction HTTP", input: "http://eiam-pre.cn-hangzhou.aliyuncs.com", wantErr: true},
		{name: "preproduction userinfo", input: "https://user:synthetic@eiam-pre.cn-hangzhou.aliyuncs.com", wantErr: true},
		{name: "preproduction path", input: "https://eiam-pre.cn-hangzhou.aliyuncs.com/token", wantErr: true},
		{name: "preproduction query", input: "https://eiam-pre.cn-hangzhou.aliyuncs.com?x=1", wantErr: true},
		{name: "preproduction fragment", input: "https://eiam-pre.cn-hangzhou.aliyuncs.com#x", wantErr: true},
		{name: "preproduction unsupported port", input: "https://eiam-pre.cn-hangzhou.aliyuncs.com:8443", wantErr: true},
		{name: "empty", input: "", wantErr: true},
		{name: "HTTP", input: "http://eiam.cn-hangzhou.aliyuncs.com", wantErr: true},
		{name: "non EIAM domain", input: "https://example.com", wantErr: true},
		{name: "lookalike domain", input: "https://eiam.cn-hangzhou.aliyuncs.com.example.com", wantErr: true},
		{name: "IP literal", input: "https://127.0.0.1", wantErr: true},
		{name: "metadata IP", input: "https://169.254.169.254", wantErr: true},
		{name: "userinfo", input: "https://user@eiam.cn-hangzhou.aliyuncs.com", wantErr: true},
		{name: "path", input: "https://eiam.cn-hangzhou.aliyuncs.com/token", wantErr: true},
		{name: "root path", input: "https://eiam.cn-hangzhou.aliyuncs.com/", wantErr: true},
		{name: "query", input: "https://eiam.cn-hangzhou.aliyuncs.com?x=1", wantErr: true},
		{name: "fragment", input: "https://eiam.cn-hangzhou.aliyuncs.com#x", wantErr: true},
		{name: "unsupported port", input: "https://eiam.cn-hangzhou.aliyuncs.com:8443", wantErr: true},
		{name: "trailing hyphen region", input: "eiam.cn-hangzhou-.aliyuncs.com", wantErr: true},
	}

	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseAndValidateEndpoint(test.input)
			if test.wantErr {
				if err == nil {
					t.Fatalf("parseAndValidateEndpoint(%q) returned nil error", test.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseAndValidateEndpoint(%q) returned error: %v", test.input, err)
			}
			if got != test.want {
				t.Fatalf("parseAndValidateEndpoint(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}

func FuzzParseAndValidateEndpoint(f *testing.F) {
	for _, seed := range []string{
		"eiam.cn-hangzhou.aliyuncs.com",
		"https://eiam-vpc.cn-shanghai.aliyuncs.com",
		"https://eiam-pre.cn-hangzhou.aliyuncs.com",
		"http://127.0.0.1",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, input string) {
		_, _ = parseAndValidateEndpoint(input)
	})
}
