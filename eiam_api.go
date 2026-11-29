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
	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	openapiutil "github.com/alibabacloud-go/darabonba-openapi/v2/utils"
	"github.com/alibabacloud-go/tea/dara"
)

type eiamTokenRequest struct {
	InstanceId    *string
	ApplicationId *string
	Audience      *string
	ScopeValues   []*string
}

type eiamTokenData struct {
	AccessToken     *string `json:"AccessToken,omitempty"`
	TokenType       *string `json:"TokenType,omitempty"`
	ExpiresIn       *int64  `json:"ExpiresIn,omitempty"`
	ExpiresAt       *int64  `json:"ExpiresAt,omitempty"`
	IssuedTokenType *string `json:"IssuedTokenType,omitempty"`
}

type eiamTokenBody struct {
	RequestId     *string        `json:"RequestId,omitempty"`
	TokenResponse *eiamTokenData `json:"TokenResponse,omitempty"`
}

type eiamTokenResponse struct {
	Headers    map[string]*string `json:"headers,omitempty"`
	StatusCode *int32             `json:"statusCode,omitempty"`
	Body       *eiamTokenBody     `json:"body,omitempty"`
}

type openAPITokenClient struct{ client *openapi.Client }

func newEIAMTokenClient(cfg *openapi.Config) (eiamTokenClient, error) {
	client, err := openapi.NewClient(cfg)
	if err != nil {
		return nil, err
	}
	return &openAPITokenClient{client: client}, nil
}

func (c *openAPITokenClient) GenerateOauthTokenWithOptions(request *eiamTokenRequest, runtime *dara.RuntimeOptions) (*eiamTokenResponse, error) {
	// Match EIAM's GenerateOauthToken RPC contract. The official OpenAPI runtime
	// owns request serialization, cloud credential lookup and signing.
	query := openapiutil.Query(map[string]interface{}{
		"InstanceId":    request.InstanceId,
		"ApplicationId": request.ApplicationId,
		"Audience":      request.Audience,
		"ScopeValues":   request.ScopeValues,
	})
	params := &openapiutil.Params{
		Action:      dara.String("GenerateOauthToken"),
		Version:     dara.String("2021-12-01"),
		Protocol:    dara.String("HTTPS"),
		Pathname:    dara.String("/"),
		Method:      dara.String("POST"),
		AuthType:    dara.String("AK"),
		Style:       dara.String("RPC"),
		ReqBodyType: dara.String("formData"),
		BodyType:    dara.String("json"),
	}
	body, err := c.client.CallApi(params, &openapiutil.OpenApiRequest{Query: query}, runtime)
	if err != nil {
		return nil, err
	}
	response := &eiamTokenResponse{}
	if err := dara.Convert(body, response); err != nil {
		return nil, err
	}
	return response, nil
}
