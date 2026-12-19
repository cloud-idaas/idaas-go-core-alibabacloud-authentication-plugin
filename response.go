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
	"strings"
	"time"

	"github.com/cloud-idaas/idaas-go-core-sdk/credential"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
)

func mapTokenResponse(response *eiamTokenResponse, requestedAt, receivedAt time.Time) (*credential.IDaaSTokenResponse, error) {
	requestID := tokenResponseRequestID(response)
	if response == nil || response.Body == nil || response.Body.TokenResponse == nil {
		return nil, sdkerrors.NewCredentialError(
			errCodeInvalidTokenResponse,
			"EIAM returned an incomplete token response",
			nil,
		).WithRequestId(requestID)
	}

	token := response.Body.TokenResponse
	if token.AccessToken == nil || strings.TrimSpace(*token.AccessToken) == "" {
		return nil, sdkerrors.NewCredentialError(
			errCodeInvalidTokenResponse,
			"EIAM returned an empty access token",
			nil,
		).WithRequestId(requestID)
	}
	if token.ExpiresIn == nil || *token.ExpiresIn <= 0 {
		return nil, sdkerrors.NewCredentialError(
			errCodeInvalidTokenResponse,
			"EIAM returned an invalid token lifetime",
			nil,
		).WithRequestId(requestID)
	}
	result := &credential.IDaaSTokenResponse{
		AccessToken: *token.AccessToken,
		ExpiresIn:   *token.ExpiresIn,
		ExpiresAt:   token.ExpiresAt,
		ReceivedAt:  receivedAt,
	}
	if token.TokenType != nil {
		result.TokenType = *token.TokenType
	}
	if token.IssuedTokenType != nil {
		result.IssuedTokenType = *token.IssuedTokenType
	}
	if err := result.Normalize(requestedAt, receivedAt); err != nil {
		return nil, sdkerrors.NewCredentialError(errCodeInvalidTokenResponse, "EIAM returned an invalid token response", err).WithRequestId(requestID)
	}
	return result, nil
}

// tokenResponseRequestID prefers a valid service response field, then valid HTTP headers.
func tokenResponseRequestID(response *eiamTokenResponse) string {
	if response == nil {
		return ""
	}
	if response.Body != nil && response.Body.RequestId != nil {
		if id := safeDiagnosticValue(*response.Body.RequestId); id != "" {
			return id
		}
	}
	for _, name := range []string{"x-idaas-request-id", "x-acs-request-id", "x-request-id", "x-ca-request-id"} {
		for key, value := range response.Headers {
			if value != nil && strings.EqualFold(key, name) {
				if id := safeDiagnosticValue(*value); id != "" {
					return id
				}
			}
		}
	}
	return ""
}
