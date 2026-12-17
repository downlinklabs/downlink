package monitoring_test

import (
	"strings"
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

func TestFetchFailureCounterRegistration(t *testing.T) {
	c := monitoring.NewFetchFailureCounter()
	c.WithLabelValues("t", "s", "e", "git", "NotFound").Inc()

	problems, err := testutil.CollectAndLint(c, "synthetic_source_fetch_failures_total")
	if err != nil {
		t.Fatalf("CollectAndLint: %v", err)
	}
	for _, p := range problems {
		t.Errorf("metric lint problem: %s", p.Text)
	}

	want := `
# HELP synthetic_source_fetch_failures_total Synthetic test runs that ended because their test source could not be fetched
# TYPE synthetic_source_fetch_failures_total counter
synthetic_source_fetch_failures_total{environment="e",reason="NotFound",source_type="git",test_name="t",test_suite="s"} 1
`
	if err := testutil.CollectAndCompare(c, strings.NewReader(want), "synthetic_source_fetch_failures_total"); err != nil {
		t.Error(err)
	}

	if err := ctrlmetrics.Registry.Register(c); err == nil {
		t.Error("expected re-registration to fail; synthetic_source_fetch_failures_total must already be registered via init()")
	}
}
