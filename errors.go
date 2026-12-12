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
	stderrors "errors"

	"github.com/alibabacloud-go/tea/dara"
	tea "github.com/alibabacloud-go/tea/tea"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
)

const (
	errCodeAlibabaCloudCredential  = "AlibabaCloudCredentialError"
	errCodeEIAMClient              = "EIAMClientError"
	errCodeGenerateOAuthToken      = "GenerateOAuthTokenError"
	errCodeInvalidTokenResponse    = "InvalidTokenResponse"
	errCodeUnsafeSDKDebug          = "UnsafeSDKDebugConfiguration"
	errCodeTLSVerificationRequired = "AlibabaCloudTlsVerificationRequired"
	errCodeApplicationID           = "ApplicationIdResolutionError"
)

func translateSDKError(err error, responseRequestID string) (result error) {
	defer func() { result = sdkerrors.CopyRetryMetadata(result, err) }()
	if err == nil {
		return nil
	}
	var cfgErr *sdkerrors.ConfigError
	if stderrors.As(err, &cfgErr) && cfgErr != nil {
		code := safeDiagnosticValue(cfgErr.ErrorCode())
		if code == "" {
			code = "InvalidConfiguration"
		}
		return sdkerrors.NewConfigError(code, "EIAM GenerateOauthToken request failed", safeErrorCause(err)).WithRequestId(safeDiagnosticValue(cfgErr.RequestId()))
	}
	var httpErr *sdkerrors.HttpError
	if stderrors.As(err, &httpErr) && httpErr != nil {
		code := safeDiagnosticValue(httpErr.ErrorCode())
		if code == "" {
			code = errCodeGenerateOAuthToken
		}
		return sdkerrors.NewHttpError(code, "EIAM GenerateOauthToken request failed", httpErr.StatusCode, safeErrorCause(err)).WithRequestId(safeDiagnosticValue(httpErr.RequestId()))
	}
	if cause := safeErrorCause(err); cause != nil {
		return cause
	}
	var credentialErr *sdkerrors.CredentialError
	if stderrors.As(err, &credentialErr) {
		return newCloudCredentialError(credentialErr)
	}
	code := errCodeGenerateOAuthToken
	statusCode := 0
	var data *string

	var daraErr *dara.SDKError
	if stderrors.As(err, &daraErr) {
		if daraErr.Code != nil && *daraErr.Code != "" {
			code = *daraErr.Code
		}
		if daraErr.StatusCode != nil {
			statusCode = *daraErr.StatusCode
		}
		data = daraErr.Data
	} else {
		var teaErr *tea.SDKError
		if stderrors.As(err, &teaErr) {
			if teaErr.Code != nil && *teaErr.Code != "" {
				code = *teaErr.Code
			}
			if teaErr.StatusCode != nil {
				statusCode = *teaErr.StatusCode
			}
			data = teaErr.Data
		}
	}

	if safeDiagnosticValue(code) == "" {
		code = errCodeGenerateOAuthToken
	}
	requestID := sdkErrorRequestID(data)
	if requestID == "" {
		requestID = responseRequestID
	}
	// Upstream messages and causes may contain credentials or response bodies.
	// Keep only bounded diagnostic fields and the public error classification.
	if statusCode >= 500 {
		return sdkerrors.NewServerError(code, "EIAM GenerateOauthToken request failed", statusCode, nil).WithRequestId(requestID)
	}
	if statusCode >= 400 {
		return sdkerrors.NewClientError(code, "EIAM GenerateOauthToken request failed", nil).WithRequestId(requestID)
	}
	return sdkerrors.NewHttpError(code, "EIAM GenerateOauthToken request failed", statusCode, nil).WithRequestId(requestID)
}

func newCloudCredentialError(err error) *sdkerrors.CredentialError {
	return sdkerrors.NewCredentialError(errCodeAlibabaCloudCredential, "failed to obtain an Alibaba Cloud credential", safeErrorCause(err))
}

func safeErrorCause(err error) error {
	switch {
	case stderrors.Is(err, context.Canceled):
		return context.Canceled
	case stderrors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return nil
	}
}

func sdkErrorRequestID(data *string) string {
	if data == nil || len(*data) > 64<<10 {
		return ""
	}
	var fields struct {
		RequestID string `json:"RequestId"`
	}
	if json.Unmarshal([]byte(*data), &fields) != nil {
		return ""
	}
	return safeDiagnosticValue(fields.RequestID)
}

func safeDiagnosticValue(value string) string {
	if len(value) > 128 {
		return ""
	}
	for _, c := range value {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-') {
			return ""
		}
	}
	return value
}
