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

	"github.com/aliyun/credentials-go/credentials"
)

// Bound lookups left running by credential sources that cannot accept context.
// A canceled caller does not release its slot until the source actually returns.
var cloudCredentialSlots = make(chan struct{}, 32)

var errCloudCredentialLookup = errors.New("Alibaba Cloud credential lookup failed")

type contextCloudCredential struct {
	credentials.Credential
	ctx context.Context
}

func (c *contextCloudCredential) GetCredential() (*credentials.CredentialModel, error) {
	model, err := resolveCloudCredential(c.ctx, c.Credential, cloudCredentialSlots)
	if err != nil {
		if cause := safeErrorCause(err); cause != nil {
			return nil, cause
		}
		return nil, newCloudCredentialError(err)
	}
	return model, nil
}

func resolveCloudCredential(ctx context.Context, source credentials.Credential, slots chan struct{}) (*credentials.CredentialModel, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		<-slots
		return nil, err
	}
	type result struct {
		model *credentials.CredentialModel
		err   error
	}
	done := make(chan result, 1)
	go func() {
		r := result{err: errCloudCredentialLookup}
		defer func() {
			// Keep an upstream panic inside this worker without exposing its payload.
			// The default result also covers panic(nil) on Go 1.18.
			_ = recover()
			done <- r
			<-slots
		}()
		r.model, r.err = source.GetCredential()
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-done:
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return r.model, r.err
	}
}
