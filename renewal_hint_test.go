package alibabacloud

import (
	sdkerrors "github.com/cloud-idaas/idaas-go-core-sdk/errors"
	"github.com/cloud-idaas/idaas-go-core-sdk/retry"
	"testing"
)

func TestRenewalDependencyHintSurvivesSanitization(t *testing.T) {
	metadata := retry.Snapshot(503, map[string][]string{"Retry-After": {"120"}})
	source := sdkerrors.WithRetryMetadata(sdkerrors.NewHttpError("synthetic", "safe", 503, nil), metadata)
	got := translateSDKError(source, "")
	before, valid := retry.FromError(got).NotBefore()
	want, _ := metadata.NotBefore()
	if !valid || before != want || retry.FromError(got).HTTPStatus() != 503 {
		t.Fatalf("hint lost: %v", got)
	}
}
