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
	"github.com/cloud-idaas/idaas-go-core-sdk/domain"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
	"github.com/cloud-idaas/idaas-go-core-sdk/retry"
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

	requestID := responseRequestID
	if data != nil && len(*data) <= 64<<10 {
		response := domain.HttpResponse{Body: []byte(*data)}
		if id := response.RequestId(); id != "" {
			requestID = id
		}
		var payload domain.ErrResponse
		if json.Unmarshal(response.Body, &payload) == nil && payload.GetErrorCode() != "" {
			code = payload.GetErrorCode()
		}
	}
	failure := wireFailure(statusCode, code, requestID)
	if statusCode == 0 {
		return failure
	}
	return sdkerrors.WithRetryMetadata(failure, retry.Snapshot(statusCode, nil))
}

func wireFailure(statusCode int, code, requestID string) error {
	if !sdkerrors.IsBoundedErrorCode(code) {
		code = errCodeGenerateOAuthToken
	}
	requestID = safeDiagnosticValue(requestID)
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

func safeDiagnosticValue(value string) string {
	if sdkerrors.IsValidRequestId(value) {
		return value
	}
	return ""
}
