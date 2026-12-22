package fetcher

import (
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/downlinklabs/downlink/fetcher/internal/git"
	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

const sourceTypeGit = string(downlinkv1alpha1.SourceTypeGit)

// Metrics are the fetcher's Prometheus metrics. Labels never carry revisions, URLs, refs, paths or messages.
type Metrics struct {
	Now   func() time.Time
	Store *Store

	checks    *prometheus.CounterVec
	pulls     *prometheus.CounterVec
	downloads *prometheus.CounterVec

	mu          sync.Mutex
	lastSuccess map[[2]string]time.Time
}

var (
	revisionAgeDesc = prometheus.NewDesc("downlink_fetcher_revision_age_seconds",
		"Seconds since the source of a SyntheticTest was last checked successfully.", []string{"namespace", "test_name"}, nil)
	storeBytesDesc = prometheus.NewDesc("downlink_fetcher_store_bytes",
		"Total size of prepared archives held by the fetcher.", nil, nil)
)

// NewMetrics creates the fetcher metrics and registers them with registerer.
func NewMetrics(registerer prometheus.Registerer) *Metrics {
	m := &Metrics{
		Now:         time.Now,
		lastSuccess: map[[2]string]time.Time{},
		downloads: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "downlink_fetcher_download_requests_total",
			Help: "Requests to the download API, by HTTP status code.",
		}, []string{"code"}),
		checks: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "downlink_fetcher_checks_total",
			Help: "Checks of a distinct source for a new revision, by source type and outcome.",
		}, []string{"source_type", "outcome"}),
		pulls: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "downlink_fetcher_pulls_total",
			Help: "Content downloads from a source host, by source type and outcome.",
		}, []string{"source_type", "outcome"}),
	}
	registerer.MustRegister(m.checks, m.pulls, m.downloads, m)
	return m
}

// Describe implements prometheus.Collector for the scrape-time gauges.
func (m *Metrics) Describe(ch chan<- *prometheus.Desc) {
	ch <- revisionAgeDesc
	ch <- storeBytesDesc
}

// Collect implements prometheus.Collector for the scrape-time gauges.
func (m *Metrics) Collect(ch chan<- prometheus.Metric) {
	now := m.Now()
	m.mu.Lock()
	for key, at := range m.lastSuccess {
		ch <- prometheus.MustNewConstMetric(revisionAgeDesc, prometheus.GaugeValue, now.Sub(at).Seconds(), key[0], key[1])
	}
	m.mu.Unlock()
	if m.Store != nil {
		if size, err := m.Store.Size(); err == nil {
			ch <- prometheus.MustNewConstMetric(storeBytesDesc, prometheus.GaugeValue, float64(size))
		}
	}
}

// CheckSucceeded records a successful check of a SyntheticTest's source.
func (m *Metrics) CheckSucceeded(namespace, name string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastSuccess[[2]string{namespace, name}] = m.Now()
}

// Forget drops the revision age of a SyntheticTest that is gone or no longer uses an external source.
func (m *Metrics) Forget(namespace, name string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.lastSuccess, [2]string{namespace, name})
}

// Download records one request to the download API.
func (m *Metrics) Download(code int) {
	if m != nil {
		m.downloads.WithLabelValues(strconv.Itoa(code)).Inc()
	}
}

func outcomeOf(err error) string {
	var gitErr *git.Error
	if errors.As(err, &gitErr) {
		return string(gitErr.Reason)
	}
	return string(downlinkv1alpha1.FetchFailureUnknown)
}

func (m *Metrics) check(outcome string) {
	if m != nil {
		m.checks.WithLabelValues(sourceTypeGit, outcome).Inc()
	}
}

func (m *Metrics) pull(err error) {
	if m == nil {
		return
	}
	outcome := "success"
	if err != nil {
		outcome = outcomeOf(err)
	}
	m.pulls.WithLabelValues(sourceTypeGit, outcome).Inc()
}
