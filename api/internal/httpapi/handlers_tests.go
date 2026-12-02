package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// TestsHandler handles SyntheticTest endpoints.
type TestsHandler struct {
	store     Store
	clusterID string
}

// NewTestsHandler constructs a TestsHandler.
func NewTestsHandler(store Store, clusterID string) *TestsHandler {
	return &TestsHandler{store: store, clusterID: clusterID}
}

// List handles GET /api/v1/tests.
func (h *TestsHandler) List(w http.ResponseWriter, r *http.Request) {
	tests, err := h.store.ListTests(r.Context(), h.clusterID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error", "internal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tests": tests})
}

// Get handles GET /api/v1/tests/{namespace}/{name}.
func (h *TestsHandler) Get(w http.ResponseWriter, r *http.Request) {
	namespace := chi.URLParam(r, "namespace")
	name := chi.URLParam(r, "name")

	test, err := h.store.GetTest(r.Context(), h.clusterID, namespace, name)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound,
				fmt.Sprintf("SyntheticTest %s/%s not found", namespace, name), "not_found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal error", "internal")
		return
	}
	writeJSON(w, http.StatusOK, test)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg, code string) {
	writeJSON(w, status, ErrorResponse{Error: msg, Code: code})
}
