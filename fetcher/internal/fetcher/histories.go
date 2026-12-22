package fetcher

import (
	"context"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

// ClientHistories reads prepared revisions from SyntheticTest status through a (cached) client.
type ClientHistories struct {
	Reader client.Reader
}

func (h ClientHistories) History(ctx context.Context, namespace, name string) ([]downlinkv1alpha1.SourceRevision, error) {
	test := &downlinkv1alpha1.SyntheticTest{}
	if err := h.Reader.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, test); err != nil {
		return nil, client.IgnoreNotFound(err)
	}
	if test.Status.Source == nil {
		return nil, nil
	}
	return test.Status.Source.History, nil
}
