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
	stderrors "errors"
	"strings"
	"testing"
	"time"

	"github.com/alibabacloud-go/tea/dara"
	"github.com/cloud-idaas/idaas-go-core-sdk/constants"
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
)

func TestMapTokenResponse(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	for _, tt := range []struct {
		name     string
		access   *string
		ttl      *int64
		kind     *string
		absolute *int64
		delay    time.Duration
		bad      bool
		deadline int64
	}{
		{name: "complete", access: dara.String("token"), ttl: dara.Int64(3600), kind: dara.String("bEaReR"), deadline: now.Unix() + 3600},
		{name: "latency", access: dara.String("token"), ttl: dara.Int64(3600), kind: dara.String("Bearer"), delay: 2500 * time.Millisecond, deadline: now.Unix() + 3597},
		{name: "earlier", access: dara.String("token"), ttl: dara.Int64(3600), kind: dara.String("Bearer"), absolute: dara.Int64(now.Unix() + 30), deadline: now.Unix() + 30},
		{name: "later", access: dara.String("token"), ttl: dara.Int64(30), kind: dara.String("Bearer"), absolute: dara.Int64(now.Unix() + 3600), deadline: now.Unix() + 30},
		{name: "short", access: dara.String("token"), ttl: dara.Int64(1), kind: dara.String("Bearer"), deadline: now.Unix() + 1},
		{name: "missing type", access: dara.String("token"), ttl: dara.Int64(3600), bad: true},
		{name: "DPoP", access: dara.String("token"), ttl: dara.Int64(3600), kind: dara.String("DPoP"), bad: true},
		{name: "blank access", access: dara.String(" "), ttl: dara.Int64(3600), kind: dara.String("Bearer"), bad: true},
		{name: "nil access", ttl: dara.Int64(3600), kind: dara.String("Bearer"), bad: true},
		{name: "nil TTL", access: dara.String("token"), kind: dara.String("Bearer"), bad: true},
		{name: "zero TTL", access: dara.String("token"), ttl: dara.Int64(0), kind: dara.String("Bearer"), bad: true},
		{name: "expired transit", access: dara.String("token"), ttl: dara.Int64(1), kind: dara.String("Bearer"), delay: time.Second, bad: true},
		{name: "expired absolute", access: dara.String("token"), ttl: dara.Int64(3600), kind: dara.String("Bearer"), absolute: dara.Int64(now.Unix()), bad: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			response := tokenResponse(tt.access, tt.ttl, tt.kind)
			response.Body.TokenResponse.ExpiresAt = tt.absolute
			response.Body.TokenResponse.IssuedTokenType = dara.String("issued")
			got, err := mapTokenResponse(response, now.Add(-tt.delay), now)
			if (err != nil) != tt.bad {
				t.Fatal(got, err)
			}
			if !tt.bad && (got.AccessToken != "token" || got.TokenType != "Bearer" || got.ExpiresIn != *tt.ttl || got.GetExpiresAt() != tt.deadline || got.IssuedTokenType != "issued" || !got.ReceivedAt.Equal(now)) {
				t.Fatalf("mapped %#v", got)
			}
		})
	}
	for _, r := range []*eiamTokenResponse{nil, {}, {Body: &eiamTokenBody{}}} {
		if _, e := mapTokenResponse(r, now, now); e == nil {
			t.Fatal("incomplete accepted")
		}
	}
}

func tokenResponse(
	accessToken *string,
	expiresIn *int64,
	tokenType *string,
) *eiamTokenResponse {
	return &eiamTokenResponse{
		Body: &eiamTokenBody{
			TokenResponse: &eiamTokenData{
				AccessToken: accessToken,
				ExpiresIn:   expiresIn,
				TokenType:   tokenType,
			},
		},
	}
}

func TestMapTokenResponseValidationRetainsRequestID(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	for _, tt := range []struct {
		name      string
		response  *eiamTokenResponse
		causeCode string
	}{
		{name: "missing token", response: &eiamTokenResponse{Body: &eiamTokenBody{}}},
		{name: "empty token", response: tokenResponse(dara.String(""), dara.Int64(60), dara.String("Bearer"))},
		{name: "missing lifetime", response: tokenResponse(dara.String("token"), nil, dara.String("Bearer"))},
		{name: "invalid type", response: tokenResponse(dara.String("token"), dara.Int64(60), dara.String("DPoP")), causeCode: constants.InvalidTokenType},
		{name: "expired token", response: tokenResponse(dara.String("token"), dara.Int64(1), dara.String("Bearer")), causeCode: constants.InvalidExpiresAt},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.response.Body.RequestId = dara.String("synthetic-request-id")
			got, err := mapTokenResponse(tt.response, now, now.Add(time.Second))
			if got != nil || err == nil {
				t.Fatal("expected response validation failure")
			}
			var outer *sdkerrors.CredentialError
			if !stderrors.As(err, &outer) || outer.ErrorCode() != errCodeInvalidTokenResponse || outer.RequestId() != "synthetic-request-id" {
				t.Fatalf("validation metadata not retained: %v", err)
			}
			if tt.causeCode != "" {
				if !sdkerrors.HasCode(stderrors.Unwrap(err), tt.causeCode) {
					t.Fatalf("original cause not retained: %v", err)
				}
			} else if stderrors.Unwrap(err) != nil {
				t.Fatal("unexpected new cause")
			}
		})
	}
}

func TestMapTokenResponseRequestIDSources(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	for _, tt := range []struct {
		name    string
		bodyID  *string
		headers map[string]*string
		nilBody bool
		want    string
	}{
		{name: "body preferred", bodyID: dara.String("body-id"), headers: map[string]*string{"x-acs-request-id": dara.String("header-id")}, want: "body-id"},
		{name: "acs header", headers: map[string]*string{"X-Acs-Request-Id": dara.String("header-id")}, want: "header-id"},
		{name: "request header", headers: map[string]*string{"x-request-id": dara.String("request-id")}, want: "request-id"},
		{name: "ca header", headers: map[string]*string{"X-CA-REQUEST-ID": dara.String("ca-id")}, want: "ca-id"},
		{name: "header without body", nilBody: true, headers: map[string]*string{"x-acs-request-id": dara.String("header-id")}, want: "header-id"},
		{name: "empty body id", bodyID: dara.String(""), headers: map[string]*string{"x-request-id": dara.String("request-id")}, want: "request-id"},
		{name: "oversized body id falls back", bodyID: dara.String(strings.Repeat("q", 129)), headers: map[string]*string{"x-acs-request-id": dara.String("header-id")}, want: "header-id"},
		{name: "invalid header falls back", headers: map[string]*string{"x-acs-request-id": dara.String("invalid id"), "x-request-id": dara.String("request-id")}, want: "request-id"},
		{name: "oversized header omitted", headers: map[string]*string{"x-acs-request-id": dara.String(strings.Repeat("q", 129))}},
		{name: "empty headers", headers: map[string]*string{"x-acs-request-id": nil, "x-request-id": dara.String(""), "other": dara.String("unrelated")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			response := tokenResponse(dara.String("token"), dara.Int64(60), dara.String("DPoP"))
			response.Headers = tt.headers
			response.Body.RequestId = tt.bodyID
			if tt.nilBody {
				response.Body = nil
			}
			_, err := mapTokenResponse(response, now, now)
			e, ok := sdkerrors.AsIDaaSError(err)
			if !ok || e.ErrorCode() != errCodeInvalidTokenResponse || e.RequestId() != tt.want {
				t.Fatalf("unexpected response metadata: %v", err)
			}
		})
	}
	_, err := mapTokenResponse(nil, now, now)
	e, ok := sdkerrors.AsIDaaSError(err)
	if !ok || e.RequestId() != "" {
		t.Fatal("nil response must not invent a request ID")
	}
}
