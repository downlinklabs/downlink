package httpapi

import (
	"context"
	"sort"

	"sigs.k8s.io/controller-runtime/pkg/client"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

type k8sStore struct {
	client    client.Client
	clusterID string
}

func NewK8sStore(c client.Client, clusterID string) Store {
	return &k8sStore{client: c, clusterID: clusterID}
}

func (s *k8sStore) ListTests(ctx context.Context, clusterID string) ([]SyntheticTestView, error) {
	var list downlinkv1alpha1.SyntheticTestList
	if err := s.client.List(ctx, &list); err != nil {
		return nil, err
	}
	views := make([]SyntheticTestView, 0, len(list.Items))
	for i := range list.Items {
		views = append(views, s.projectTest(clusterID, &list.Items[i]))
	}
	return views, nil
}

func (s *k8sStore) GetTest(ctx context.Context, clusterID, namespace, name string) (*SyntheticTestView, error) {
	var test downlinkv1alpha1.SyntheticTest
	if err := s.client.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, &test); err != nil {
		if client.IgnoreNotFound(err) == nil {
			return nil, ErrNotFound
		}
		return nil, err
	}
	v := s.projectTest(clusterID, &test)
	return &v, nil
}

func (s *k8sStore) ListRuns(ctx context.Context, clusterID, namespace, testName string, limit int) ([]SyntheticTestRunView, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}

	var list downlinkv1alpha1.SyntheticTestRunList
	if err := s.client.List(ctx, &list,
		client.InNamespace(namespace),
		client.MatchingFields{"spec.name": testName},
	); err != nil {
		return nil, err
	}

	// Sort descending by StartedAt; runs with nil StartedAt sort last.
	sort.Slice(list.Items, func(i, j int) bool {
		ti := list.Items[i].Spec.StartedAt
		tj := list.Items[j].Spec.StartedAt
		if ti == nil {
			return false
		}
		if tj == nil {
			return true
		}
		return ti.After(tj.Time)
	})

	if len(list.Items) > limit {
		list.Items = list.Items[:limit]
	}

	views := make([]SyntheticTestRunView, 0, len(list.Items))
	for i := range list.Items {
		views = append(views, s.projectRun(clusterID, &list.Items[i]))
	}
	return views, nil
}

func (s *k8sStore) GetRun(ctx context.Context, clusterID, namespace, name string) (*SyntheticTestRunView, error) {
	var run downlinkv1alpha1.SyntheticTestRun
	if err := s.client.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, &run); err != nil {
		if client.IgnoreNotFound(err) == nil {
			return nil, ErrNotFound
		}
		return nil, err
	}
	v := s.projectRun(clusterID, &run)
	return &v, nil
}

func (s *k8sStore) projectTest(clusterID string, t *downlinkv1alpha1.SyntheticTest) SyntheticTestView {
	v := SyntheticTestView{
		Cluster:   clusterID,
		Namespace: t.Namespace,
		Name:      t.Name,
		Schedule:  t.Spec.Schedule,
	}
	if t.Status.LastRunPhase != "" {
		phase := t.Status.LastRunPhase
		v.LastRunPhase = &phase
	}
	if t.Status.LastRunAt != nil && !t.Status.LastRunAt.IsZero() {
		ts := t.Status.LastRunAt.Time
		v.LastRunAt = &ts
	}
	return v
}

func (s *k8sStore) projectRun(clusterID string, r *downlinkv1alpha1.SyntheticTestRun) SyntheticTestRunView {
	v := SyntheticTestRunView{
		Cluster:   clusterID,
		Namespace: r.Namespace,
		Name:      r.Name,
		TestName:  r.Spec.Name,
		Phase:     r.Status.Phase,
	}
	if r.Spec.StartedAt != nil {
		ts := r.Spec.StartedAt.Time
		v.StartedAt = &ts
	}
	if r.Status.FinishedAt != nil {
		ts := r.Status.FinishedAt.Time
		v.FinishedAt = &ts
	}
	if r.Status.ArtifactURL != "" {
		url := r.Status.ArtifactURL
		v.ArtifactURL = &url
	}
	if r.Status.Message != "" {
		msg := r.Status.Message
		v.Message = &msg
	}
	if r.Status.Source != nil {
		sourceType := string(r.Status.Source.Type)
		v.SourceType = &sourceType
		if r.Status.Source.Revision != "" {
			revision := r.Status.Source.Revision
			v.SourceRevision = &revision
		}
	}
	if r.Status.FetchFailure != nil {
		reason := string(r.Status.FetchFailure.Reason)
		v.FetchFailureReason = &reason
		if r.Status.FetchFailure.Message != "" {
			message := r.Status.FetchFailure.Message
			v.FetchFailureMessage = &message
		}
	}
	return v
}
