package fetcher

import (
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestMetricsNamesAndLabels(t *testing.T) {
	registry := prometheus.NewRegistry()
	metrics := NewMetrics(registry)
	metrics.checks.WithLabelValues("git", "unchanged").Inc()
	metrics.pulls.WithLabelValues("git", "success").Inc()

	expected := `
# HELP downlink_fetcher_checks_total Checks of a distinct source for a new revision, by source type and outcome.
# TYPE downlink_fetcher_checks_total counter
downlink_fetcher_checks_total{outcome="unchanged",source_type="git"} 1
# HELP downlink_fetcher_pulls_total Content downloads from a source host, by source type and outcome.
# TYPE downlink_fetcher_pulls_total counter
downlink_fetcher_pulls_total{outcome="success",source_type="git"} 1
`
	if err := testutil.GatherAndCompare(registry, strings.NewReader(expected),
		"downlink_fetcher_checks_total", "downlink_fetcher_pulls_total"); err != nil {
		t.Error(err)
	}
}

func TestRevisionAgeGrowsUntilTheNextSuccess(t *testing.T) {
	registry := prometheus.NewRegistry()
	metrics := NewMetrics(registry)
	now := time.Unix(1_000, 0)
	metrics.Now = func() time.Time { return now }

	metrics.CheckSucceeded(testNamespace, testName)
	now = now.Add(10 * time.Minute)
	expected := `
# HELP downlink_fetcher_revision_age_seconds Seconds since the source of a SyntheticTest was last checked successfully.
# TYPE downlink_fetcher_revision_age_seconds gauge
downlink_fetcher_revision_age_seconds{namespace="team-a",test_name="probe"} 600
`
	if err := testutil.GatherAndCompare(registry, strings.NewReader(expected), "downlink_fetcher_revision_age_seconds"); err != nil {
		t.Error(err)
	}

	metrics.Forget(testNamespace, testName)
	if n, _ := testutil.GatherAndCount(registry, "downlink_fetcher_revision_age_seconds"); n != 0 {
		t.Errorf("%d age series after Forget, want 0", n)
	}
}

func TestDownloadAndStoreMetrics(t *testing.T) {
	registry := prometheus.NewRegistry()
	metrics := NewMetrics(registry)
	store := &Store{Dir: t.TempDir()}
	metrics.Store = store
	digest, _ := store.Put([]byte("12345"))

	for _, code := range []int{200, 403, 403, 404} {
		metrics.Download(code)
	}
	if got := testutil.ToFloat64(metrics.downloads.WithLabelValues("403")); got != 2 {
		t.Errorf("403 downloads = %v, want 2", got)
	}
	expected := `
# HELP downlink_fetcher_store_bytes Total size of prepared archives held by the fetcher.
# TYPE downlink_fetcher_store_bytes gauge
downlink_fetcher_store_bytes 5
`
	if err := testutil.GatherAndCompare(registry, strings.NewReader(expected), "downlink_fetcher_store_bytes"); err != nil {
		t.Error(err)
	}
	_ = store.Delete(digest)
	if err := testutil.GatherAndCompare(registry, strings.NewReader(strings.Replace(expected, " 5\n", " 0\n", 1)),
		"downlink_fetcher_store_bytes"); err != nil {
		t.Error(err)
	}
}
