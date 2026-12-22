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
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	"github.com/downlinklabs/downlink/operator/pkg/builder"
)

type RunsHandler struct {
	store     Store
	client    client.Client
	scheme    *runtime.Scheme
	builder   builder.WorkflowBuilder
	clusterID string
}

func NewRunsHandler(store Store, c client.Client, scheme *runtime.Scheme, b builder.WorkflowBuilder, clusterID string) *RunsHandler {
	return &RunsHandler{store: store, client: c, scheme: scheme, builder: b, clusterID: clusterID}
}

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

func (h *RunsHandler) Trigger(w http.ResponseWriter, r *http.Request) {
	namespace := chi.URLParam(r, "namespace")
	name := chi.URLParam(r, "name")
	ctx := r.Context()

	// builder.BuildWorkflow needs the full CRD struct, not the flattened Store view.
	var syntheticTest downlinkv1alpha1.SyntheticTest
	if err := h.client.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, &syntheticTest); err != nil {
		if client.IgnoreNotFound(err) == nil {
			writeError(w, http.StatusNotFound,
				fmt.Sprintf("SyntheticTest %s/%s not found", namespace, name), "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal error", "internal")
		return
	}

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

	if syntheticTest.Spec.Source.Type() == downlinkv1alpha1.SourceTypeGit && !downlinkv1alpha1.Schedulable(&syntheticTest) {
		writeSourceNotReady(w, &syntheticTest)
		return
	}

	workflow, err := h.builder.BuildWorkflow(ctx, &syntheticTest)
	if errors.Is(err, builder.ErrSourceNotReady) {
		writeSourceNotReady(w, &syntheticTest)
		return
	}
	if errors.Is(err, builder.ErrUnsupportedSource) {
		writeError(w, http.StatusBadRequest,
			fmt.Sprintf("SyntheticTest %s/%s uses source type %q, which this version cannot run yet",
				namespace, name, syntheticTest.Spec.Source.Type()), "unsupported_source")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error", "internal")
		return
	}
	workflow.Name = workflow.Name + "-" + randomHex(5)

	if err := h.client.Create(ctx, workflow); err != nil {
		writeError(w, http.StatusInternalServerError, "internal error", "internal")
		return
	}

	now := metav1.NewTime(time.Now().UTC())
	run := &downlinkv1alpha1.SyntheticTestRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:      workflow.Name,
			Namespace: namespace,
			Labels: map[string]string{
				"downlinklabs.io/synthetic-test": name,
			},
		},
		Spec: downlinkv1alpha1.SyntheticTestRunSpec{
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

const defaultSourceNotReadyMessage = "waiting for the fetcher to prepare this source"

func writeSourceNotReady(w http.ResponseWriter, test *downlinkv1alpha1.SyntheticTest) {
	message := defaultSourceNotReadyMessage
	for _, conditionType := range []string{downlinkv1alpha1.ConditionSourceReady, downlinkv1alpha1.ConditionSourceSupported} {
		if cond := meta.FindStatusCondition(test.Status.Conditions, conditionType); cond != nil &&
			cond.Status != metav1.ConditionTrue && cond.Message != "" {
			message = cond.Message
			break
		}
	}
	writeError(w, http.StatusConflict, "source not ready: "+message, "source_not_ready")
}
