package httpapi

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound is returned by Store methods when the requested resource does not exist.
var ErrNotFound = errors.New("not found")

// Store is the read-only data access seam. The clusterID parameter on every method
// is the multi-cluster identity seam per FR-007/FR-008: future CloudStore
// implementations will route to the correct tenant using this value.
type Store interface {
	ListTests(ctx context.Context, clusterID string) ([]SyntheticTestView, error)
	GetTest(ctx context.Context, clusterID, namespace, name string) (*SyntheticTestView, error)
	ListRuns(ctx context.Context, clusterID, namespace, testName string, limit int) ([]SyntheticTestRunView, error)
	GetRun(ctx context.Context, clusterID, namespace, name string) (*SyntheticTestRunView, error)
}

// SyntheticTestView is the flattened read projection of a SyntheticTest CR.
type SyntheticTestView struct {
	Cluster      string     `json:"cluster"`
	Namespace    string     `json:"namespace"`
	Name         string     `json:"name"`
	Schedule     string     `json:"schedule"`
	LastRunPhase *string    `json:"lastRunPhase"`
	LastRunAt    *time.Time `json:"lastRunAt"`
}

// SyntheticTestRunView is the flattened read projection of a SyntheticTestRun CR.
type SyntheticTestRunView struct {
	Cluster     string     `json:"cluster"`
	Namespace   string     `json:"namespace"`
	Name        string     `json:"name"`
	TestName    string     `json:"testName"`
	Phase       string     `json:"phase"`
	StartedAt   *time.Time `json:"startedAt"`
	FinishedAt  *time.Time `json:"finishedAt"`
	ArtifactURL *string    `json:"artifactUrl"`
	Message     *string    `json:"message"`
}

// TriggerResult is returned by the trigger endpoint.
type TriggerResult struct {
	Cluster   string `json:"cluster"`
	Namespace string `json:"namespace"`
	RunName   string `json:"runName"`
}

// ErrorResponse is the standard error shape for all error paths.
type ErrorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}
