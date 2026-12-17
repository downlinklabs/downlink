package monitoring

import (
	"github.com/prometheus/client_golang/prometheus"
	ctrlmetrics "sigs.k8s.io/controller-runtime/pkg/metrics"
)

const (
	LabelTestName    = "test_name"
	LabelTestSuite   = "test_suite"
	LabelStatus      = "status"
	LabelEnvironment = "environment"
	LabelSourceType  = "source_type"
	LabelReason      = "reason"
)

var ProbeLabelNames = []string{LabelTestName, LabelTestSuite, LabelStatus, LabelEnvironment}

var FetchFailureLabelNames = []string{LabelTestName, LabelTestSuite, LabelEnvironment, LabelSourceType, LabelReason}

var probeHistogram = prometheus.NewHistogramVec(
	prometheus.HistogramOpts{
		Name:    "synthetic_test_duration_seconds",
		Help:    "End-to-end duration of synthetic test runs in seconds",
		Buckets: []float64{1, 5, 10, 30, 60, 120, 300},
	},
	ProbeLabelNames,
)

var fetchFailureCounter = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Name: "synthetic_source_fetch_failures_total",
		Help: "Synthetic test runs that ended because their test source could not be fetched",
	},
	FetchFailureLabelNames,
)

func init() {
	ctrlmetrics.Registry.MustRegister(probeHistogram, fetchFailureCounter)
}

func NewFetchFailureCounter() *prometheus.CounterVec {
	return fetchFailureCounter
}

func NewProbeHistogram() prometheus.ObserverVec {
	return probeHistogram
}
