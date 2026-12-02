package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	gridv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	"github.com/downlinklabs/downlink/operator/pkg/builder"
)

// RunsHandler handles SyntheticTestRun endpoints.
type RunsHandler struct {
	store     Store
	client    client.Client
	scheme    *runtime.Scheme
	builder   builder.WorkflowBuilder
	clusterID string
}

// NewRunsHandler constructs a RunsHandler.
func NewRunsHandler(store Store, c client.Client, scheme *runtime.Scheme, b builder.WorkflowBuilder, clusterID string) *RunsHandler {
	return &RunsHandler{store: store, client: c, scheme: scheme, builder: b, clusterID: clusterID}
}

// List handles GET /api/v1/tests/{namespace}/{name}/runs.
func (h *RunsHandler) List(w http.ResponseWriter, r *http.Request) {
	namespace := chi.URLParam(r, "namespace")
	name := chi.URLParam(r, "name")

	limit := 20
	if lstr := r.URL.Query().Get("limit"); lstr != "" {
		if v, err := strconv.Atoi(lstr); err == nil && v > 0 {
			limit = v
		}
	}
	if limit > 100 {
		limit = 100
	}

	// Verify parent test exists first.
	if _, err := h.store.GetTest(r.Context(), h.clusterID, namespace, name); err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound,
				fmt.Sprintf("SyntheticTest %s/%s not found", namespace, name), "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal error", "internal")
		return
	}

	runs, err := h.store.ListRuns(r.Context(), h.clusterID, namespace, name, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error", "internal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

// Get handles GET /api/v1/runs/{namespace}/{name}.
func (h *RunsHandler) Get(w http.ResponseWriter, r *http.Request) {
	namespace := chi.URLParam(r, "namespace")
	name := chi.URLParam(r, "name")

	run, err := h.store.GetRun(r.Context(), h.clusterID, namespace, name)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound,
				fmt.Sprintf("SyntheticTestRun %s/%s not found", namespace, name), "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal error", "internal")
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// Trigger handles POST /api/v1/tests/{namespace}/{name}/trigger.
func (h *RunsHandler) Trigger(w http.ResponseWriter, r *http.Request) {
	namespace := chi.URLParam(r, "namespace")
	name := chi.URLParam(r, "name")
	ctx := r.Context()

	// 1. Fetch the full SyntheticTest CR (builder needs the CRD object).
	var syntheticTest gridv1alpha1.SyntheticTest
	if err := h.client.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, &syntheticTest); err != nil {
		if client.IgnoreNotFound(err) == nil {
			writeError(w, http.StatusNotFound,
				fmt.Sprintf("SyntheticTest %s/%s not found", namespace, name), "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal error", "internal")
		return
	}

	// 2. Check for an in-progress run.
	runs, err := h.store.ListRuns(ctx, h.clusterID, namespace, name, 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error", "internal")
		return
	}
	for _, run := range runs {
		if run.Phase == "Running" {
			writeError(w, http.StatusConflict,
				fmt.Sprintf("a run for %s is already in progress", name), "conflict")
			return
		}
	}

	// 3. Build the Argo Workflow with a unique name suffix to avoid collisions.
	workflow, err := h.builder.BuildWorkflow(ctx, &syntheticTest)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error", "internal")
		return
	}
	workflow.Name = workflow.Name + "-" + randomHex(5)

	// 4. Create the Workflow.
	if err := h.client.Create(ctx, workflow); err != nil {
		writeError(w, http.StatusInternalServerError, "internal error", "internal")
		return
	}

	// 5. Create the SyntheticTestRun CR.
	now := metav1.NewTime(time.Now().UTC())
	run := &gridv1alpha1.SyntheticTestRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:      workflow.Name,
			Namespace: namespace,
			Labels: map[string]string{
				"downlinklabs.io/synthetic-test": name,
			},
		},
		Spec: gridv1alpha1.SyntheticTestRunSpec{
			Name:         name,
			WorkflowName: workflow.Name,
			StartedAt:    &now,
		},
	}
	if err := controllerutil.SetControllerReference(&syntheticTest, run, h.scheme); err != nil {
		writeError(w, http.StatusInternalServerError, "internal error", "internal")
		return
	}
	if err := h.client.Create(ctx, run); err != nil {
		writeError(w, http.StatusInternalServerError, "internal error", "internal")
		return
	}

	// 6. Return the trigger result.
	writeJSON(w, http.StatusAccepted, TriggerResult{
		Cluster:   h.clusterID,
		Namespace: namespace,
		RunName:   workflow.Name,
	})
}

func randomHex(n int) string {
	b := make([]byte, (n+1)/2)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)[:n]
}
