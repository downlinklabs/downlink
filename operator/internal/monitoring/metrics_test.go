package monitoring_test

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	ctrlmetrics "sigs.k8s.io/controller-runtime/pkg/metrics"

	"github.com/downlinklabs/downlink/operator/internal/monitoring"
)

func TestProbeHistogramRegistration(t *testing.T) {
	h := monitoring.NewProbeHistogram()

	// Verify descriptor is lint-clean (uses Describe(), no observations needed)
	problems, err := testutil.CollectAndLint(h, "synthetic_test_duration_seconds")
	if err != nil {
		t.Fatalf("CollectAndLint: %v", err)
	}
	for _, p := range problems {
		t.Errorf("metric lint problem: %s", p.Text)
	}

	// Verify init() registered the histogram with ctrlmetrics.Registry:
	// a second Register call must return AlreadyRegisteredError, not succeed.
	if err := ctrlmetrics.Registry.Register(h); err == nil {
		t.Error("expected re-registration to fail; synthetic_test_duration_seconds must already be registered via init()")
	}
}
