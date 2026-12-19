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
	"fmt"

	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/cloud-idaas/idaas-go-core-sdk/domain"
	"github.com/cloud-idaas/idaas-go-core-sdk/enums"
	sdkhttp "github.com/cloud-idaas/idaas-go-core-sdk/http"
	"github.com/cloud-idaas/idaas-go-core-sdk/logger"
	"github.com/cloud-idaas/idaas-go-core-sdk/retry"
)

const maxPluginUserAgentLength = 512

func isValidPluginUserAgentHeader(raw string) (string, bool) {
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x20 || raw[i] > 0x7E {
			return "", false
		}
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > maxPluginUserAgentLength {
		return "", false
	}
	return trimmed, true
}

// Reuse Core request-local phase deadlines on the official SDK's actual wire path.
type coreHTTPBridge struct {
	ctx                   context.Context
	client                sdkhttp.HttpClient
	defaultUserAgent      string
	responseFailure       error
	responseRetryMetadata retry.Metadata
}

func (c *coreHTTPBridge) fallbackUserAgent() string {
	if c.defaultUserAgent != "" {
		return c.defaultUserAgent
	}
	if ua, err := sdkhttp.BuildUserAgentWithModule(nil, pluginModulePath, resolvePluginVersion()); err == nil && ua != "" {
		return ua
	}
	return sdkhttp.BuildUserAgent()
}

func (c *coreHTTPBridge) Call(request *http.Request, _ *http.Transport) (*http.Response, error) {
	c.responseFailure = nil
	c.responseRetryMetadata = retry.Metadata{}
	headers := make(map[string]string, len(request.Header))
	var uaKeys []string
	for key, values := range request.Header {
		if strings.EqualFold(key, "User-Agent") {
			uaKeys = append(uaKeys, key)
			continue
		}
		// The official SDK writes some lowercase keys directly. Header.Get
		// canonicalizes its lookup and loses those values; preserve the raw entry.
		value := ""
		if len(values) > 0 {
			value = values[0]
		}
		headers[key] = value
	}
	if len(uaKeys) > 0 {
		sort.Strings(uaKeys)
		targetKey := "user-agent"
		if len(uaKeys) == 1 {
			targetKey = uaKeys[0]
		}
		var chosen string
		hasValid := false
		hadInvalid := false
		for _, key := range uaKeys {
			values := request.Header[key]
			value := ""
			if len(values) > 0 {
				value = values[0]
			}
			if chosenCandidate, ok := isValidPluginUserAgentHeader(value); ok {
				chosen = chosenCandidate
				hasValid = true
			} else {
				hadInvalid = true
			}
		}
		if hadInvalid {
			ctx := c.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			logger.Default().Warn(ctx,
				"invalid User-Agent header in plugin HTTP bridge; falling back to default",
				"event", "plugin.http.invalidUserAgent",
			)
		}
		if hasValid {
			headers[targetKey] = chosen
		} else {
			headers[targetKey] = c.fallbackUserAgent()
		}
	}
	var body string
	if request.Body != nil {
		defer request.Body.Close()
		data, err := io.ReadAll(io.LimitReader(request.Body, (4<<20)+1))
		if err != nil {
			return nil, err
		}
		if len(data) > 4<<20 {
			return nil, fmt.Errorf("EIAM request body exceeds limit")
		}
		body = string(data)
	}
	response, metadata, err := sdkhttp.ExecuteContextWithRetryMetadata(c.client, c.ctx, &domain.HttpRequest{Method: enums.HttpMethod(request.Method), URL: request.URL.String(), Headers: headers, Body: body})
	// The official runtime rebuilds response errors without response headers.
	// Keep only this call's immutable snapshot across that conversion.
	c.responseRetryMetadata = metadata
	if err != nil {
		return nil, err
	}
	// The OpenAPI runtime may drop error fields, headers or a non-JSON body.
	// Keep only the sanitized classification, never the raw response.
	if response.IsEmbeddedPopUnauthorized("TokenResponse") {
		c.responseRetryMetadata = retry.Snapshot(http.StatusUnauthorized, nil)
		c.responseFailure = wireFailure(401, "401", response.RequestId())
	} else if response.StatusCode >= http.StatusBadRequest {
		var payload domain.ErrResponse
		_ = json.Unmarshal(response.Body, &payload)
		c.responseFailure = wireFailure(response.StatusCode, payload.GetErrorCode(), response.RequestId())
	}
	return &http.Response{StatusCode: response.StatusCode, Header: response.Headers, Body: io.NopCloser(strings.NewReader(string(response.Body))), Request: request}, nil
}
