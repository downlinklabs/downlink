package fetcher

import (
	"context"
	"encoding/json"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

// PatchSource writes status.source and nothing else. A nil source removes it. This is the fetcher's only
// write to a SyntheticTest.
func PatchSource(ctx context.Context, c client.Client, test *downlinkv1alpha1.SyntheticTest,
	source *downlinkv1alpha1.SourceStatus) error {
	body, err := sourceBody(source)
	if err != nil {
		return err
	}
	data, err := json.Marshal(map[string]any{"status": map[string]any{"source": body}})
	if err != nil {
		return err
	}
	return c.Status().Patch(ctx, test, client.RawPatch(types.MergePatchType, data))
}

func sourceBody(source *downlinkv1alpha1.SourceStatus) (map[string]any, error) {
	if source == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(source)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if err := json.Unmarshal(encoded, &body); err != nil {
		return nil, err
	}
	if source.LastError == nil {
		body["lastError"] = nil
	}
	return body, nil
}
