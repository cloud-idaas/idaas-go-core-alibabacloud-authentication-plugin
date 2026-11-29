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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aliyun/credentials-go/credentials"
)

type credentialSourceFunc struct {
	fakeCloudCredential
	get func() (*credentials.CredentialModel, error)
}

func (c credentialSourceFunc) GetCredential() (*credentials.CredentialModel, error) {
	return c.get()
}

func TestCloudCredentialCancellationKeepsWorkerBound(t *testing.T) {
	slots := make(chan struct{}, 1)
	entered, release, returned := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	var calls int32
	source := credentialSourceFunc{get: func() (*credentials.CredentialModel, error) {
		atomic.AddInt32(&calls, 1)
		close(entered)
		<-release
		close(returned)
		return &credentials.CredentialModel{}, nil
	}}
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(release) })
		select {
		case <-returned:
		case <-time.After(time.Second):
			t.Error("credential source did not finish after release")
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := resolveCloudCredential(ctx, source, slots); done <- err }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("credential source did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("caller cancellation identity lost")
		}
	case <-time.After(time.Second):
		t.Fatal("canceled caller still waiting for source")
	}
	if len(slots) != 1 {
		t.Fatal("canceled lookup released capacity before source returned")
	}
	waitCtx, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	if _, err := resolveCloudCredential(waitCtx, source, slots); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("waiting for capacity must honor deadline")
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatal("capacity exhausted but another source call started")
	}
	releaseOnce.Do(func() { close(release) })
	readyCtx, stopReady := context.WithTimeout(context.Background(), time.Second)
	defer stopReady()
	want := &credentials.CredentialModel{}
	got, err := resolveCloudCredential(readyCtx, credentialSourceFunc{get: func() (*credentials.CredentialModel, error) {
		return want, nil
	}}, slots)
	if err != nil || got != want {
		t.Fatal("finished lookup did not release capacity for the next caller")
	}
}

func TestCloudCredentialResultsAndCancellation(t *testing.T) {
	want := &credentials.CredentialModel{}
	wantErr := errors.New("synthetic credential source failure")
	for _, test := range []struct {
		name  string
		model *credentials.CredentialModel
		err   error
	}{
		{name: "credential", model: want},
		{name: "source error", err: wantErr},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := resolveCloudCredential(context.Background(), credentialSourceFunc{get: func() (*credentials.CredentialModel, error) {
				return test.model, test.err
			}}, make(chan struct{}, 1))
			if got != test.model || err != test.err {
				t.Fatal("source result was changed")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	source := credentialSourceFunc{get: func() (*credentials.CredentialModel, error) {
		t.Error("already canceled lookup must not call source")
		return nil, nil
	}}
	if _, err := resolveCloudCredential(ctx, source, make(chan struct{}, 1)); !errors.Is(err, context.Canceled) {
		t.Fatal("already canceled lookup lost its context error")
	}
}

func TestCloudCredentialWorkerContainsUpstreamPanic(t *testing.T) {
	for _, payload := range []interface{}{"synthetic-sensitive-panic", nil} {
		slots := make(chan struct{}, 1)
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		got, err := resolveCloudCredential(ctx, credentialSourceFunc{get: func() (*credentials.CredentialModel, error) {
			panic(payload)
		}}, slots)
		if got != nil || err != errCloudCredentialLookup {
			cancel()
			t.Fatal("upstream panic escaped or did not produce a safe error")
		}
		want := &credentials.CredentialModel{}
		got, err = resolveCloudCredential(ctx, credentialSourceFunc{get: func() (*credentials.CredentialModel, error) {
			return want, nil
		}}, slots)
		cancel()
		if err != nil || got != want {
			t.Fatal("upstream panic left lookup capacity occupied")
		}
	}
}
