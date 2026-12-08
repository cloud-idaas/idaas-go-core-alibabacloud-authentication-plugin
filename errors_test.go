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
	stderrors "errors"
	"fmt"
	"strings"
	"testing"

	"github.com/alibabacloud-go/tea/dara"
	tea "github.com/alibabacloud-go/tea/tea"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
)

func TestTranslateSDKError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		input      error
		wantCode   string
		wantServer bool
		wantHTTP   bool
	}{
		{
			name:     "Dara 4xx",
			input:    &dara.SDKError{Code: dara.String("Forbidden"), StatusCode: dara.Int(403)},
			wantCode: "Forbidden",
		},
		{
			name:       "Dara 5xx",
			input:      &dara.SDKError{Code: dara.String("InternalError"), StatusCode: dara.Int(503)},
			wantCode:   "InternalError",
			wantServer: true,
		},
		{
			name:     "Tea 4xx",
			input:    &tea.SDKError{Code: dara.String("BadRequest"), StatusCode: dara.Int(400)},
			wantCode: "BadRequest",
		},
		{
			name:     "generic error",
			input:    stderrors.New("network unavailable"),
			wantCode: errCodeGenerateOAuthToken,
			wantHTTP: true,
		},
	}

	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := translateSDKError(test.input, "")
			if stderrors.Unwrap(got) != nil {
				t.Fatal("translated error retains an unsafe upstream cause")
			}
			if test.wantServer {
				var typed *sdkerrors.ServerError
				if !stderrors.As(got, &typed) {
					t.Fatalf("error = %T, want *errors.ServerError", got)
				}
				if typed.ErrorCode() != test.wantCode {
					t.Fatalf("error code = %q, want %q", typed.ErrorCode(), test.wantCode)
				}
				return
			}
			if test.wantHTTP {
				var typed *sdkerrors.HttpError
				if !stderrors.As(got, &typed) {
					t.Fatalf("error = %T, want *errors.HttpError", got)
				}
				if typed.ErrorCode() != test.wantCode {
					t.Fatalf("error code = %q, want %q", typed.ErrorCode(), test.wantCode)
				}
				return
			}

			var typed *sdkerrors.ClientError
			if !stderrors.As(got, &typed) {
				t.Fatalf("error = %T, want *errors.ClientError", got)
			}
			if typed.ErrorCode() != test.wantCode {
				t.Fatalf("error code = %q, want %q", typed.ErrorCode(), test.wantCode)
			}
		})
	}
}

func TestTranslateSDKErrorKeepsSafeDiagnosticsOnly(t *testing.T) {
	for _, test := range []struct {
		name, data, code, wantID, wantCode string
	}{
		{"Dara request ID", `{"RequestId":"request-123","AccessToken":"synthetic-secret"}`, "Forbidden", "request-123", "Forbidden"},
		{"lowercase request ID", `{"requestId":"request-456"}`, "Forbidden", "request-456", "Forbidden"},
		{"malformed data", `{`, "Forbidden", "", "Forbidden"},
		{"unsafe request ID", `{"RequestId":"secret=synthetic-secret"}`, "Forbidden", "", "Forbidden"},
		{"unsafe code", `{}`, "secret=synthetic-secret", "", errCodeGenerateOAuthToken},
		{"oversized code", `{}`, strings.Repeat("x", 129), "", errCodeGenerateOAuthToken},
		{"oversized data", strings.Repeat("x", (64<<10)+1), "Forbidden", "", "Forbidden"},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, teaError := range []bool{false, true} {
				var upstream error = &dara.SDKError{Code: dara.String(test.code), StatusCode: dara.Int(403), Data: dara.String(test.data), Message: dara.String("synthetic-secret")}
				if teaError {
					upstream = &tea.SDKError{Code: dara.String(test.code), StatusCode: dara.Int(403), Data: dara.String(test.data), Message: dara.String("synthetic-secret")}
				}
				got := translateSDKError(upstream, "")
				var typed *sdkerrors.ClientError
				if !stderrors.As(got, &typed) || typed.ErrorCode() != test.wantCode || typed.RequestId() != test.wantID || stderrors.Unwrap(got) != nil {
					t.Fatal("unsafe or missing diagnostic fields")
				}
				for _, format := range []string{"%v", "%+v", "%#v"} {
					if strings.Contains(fmt.Sprintf(format, got), "synthetic-secret") {
						t.Fatal("upstream error material remains reachable")
					}
				}
			}
		})
	}
	if translateSDKError(nil, "") != nil {
		t.Fatal("nil input produced an error")
	}
	for _, sentinel := range []error{context.Canceled, context.DeadlineExceeded} {
		wrapped := fmt.Errorf("synthetic-secret: %w", sentinel)
		if translateSDKError(wrapped, "") != sentinel || safeErrorCause(wrapped) != sentinel {
			t.Fatal("safe context identity was not preserved")
		}
	}
}

func TestTranslateCredentialErrorPreservesClassificationAndRedactsCause(t *testing.T) {
	input := sdkerrors.NewCredentialError("unsafe-code", "synthetic-secret", stderrors.New("synthetic-secret"))
	err := translateSDKError(fmt.Errorf("synthetic-secret: %w", input), "")
	var got *sdkerrors.CredentialError
	if !stderrors.As(err, &got) || got.ErrorCode() != "AlibabaCloudCredentialError" || stderrors.Unwrap(err) != nil {
		t.Fatal("credential error classification or safe cause policy lost")
	}
	for _, format := range []string{"%v", "%+v", "%#v"} {
		if strings.Contains(fmt.Sprintf(format, err), "synthetic-secret") {
			t.Fatal("translated credential error exposes upstream material")
		}
	}
}
