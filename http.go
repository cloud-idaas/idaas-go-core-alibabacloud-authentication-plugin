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
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/cloud-idaas/idaas-go-core-sdk/config"
	"github.com/cloud-idaas/idaas-go-core-sdk/domain"
	"github.com/cloud-idaas/idaas-go-core-sdk/enums"
	sdkhttp "github.com/cloud-idaas/idaas-go-core-sdk/http"
	"github.com/cloud-idaas/idaas-go-core-sdk/retry"
)

// Reuse Core request-local phase deadlines on the official SDK's actual wire path.
type coreHTTPBridge struct {
	ctx                   context.Context
	client                sdkhttp.HttpClient
	responseRequestID     string
	responseRetryMetadata retry.Metadata
}

func (c *coreHTTPBridge) Call(request *http.Request, _ *http.Transport) (*http.Response, error) {
	c.responseRequestID = ""
	c.responseRetryMetadata = retry.Metadata{}
	headers := make(map[string]string, len(request.Header))
	for key, values := range request.Header {
		// The official SDK writes some lowercase keys directly. Header.Get
		// canonicalizes its lookup and loses those values; preserve the raw entry.
		value := ""
		if len(values) > 0 {
			value = values[0]
		}
		if strings.EqualFold(key, "User-Agent") {
			if err := config.ValidateUserAgentValue(value); err != nil {
				return nil, err
			}
		}
		headers[key] = value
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
	if response.StatusCode >= http.StatusBadRequest {
		// The OpenAPI runtime does not include these headers in its error.
		diagnostics := domain.HttpResponse{Headers: response.Headers}
		c.responseRequestID = diagnostics.RequestIdMatching(func(value string) bool {
			return safeDiagnosticValue(value) != ""
		}, "X-Acs-Request-Id")
	}
	return &http.Response{StatusCode: response.StatusCode, Header: response.Headers, Body: io.NopCloser(strings.NewReader(string(response.Body))), Request: request}, nil
}
