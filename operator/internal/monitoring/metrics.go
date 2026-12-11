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
)

var ProbeLabelNames = []string{LabelTestName, LabelTestSuite, LabelStatus, LabelEnvironment}

var probeHistogram = prometheus.NewHistogramVec(
	prometheus.HistogramOpts{
		Name:    "synthetic_test_duration_seconds",
		Help:    "End-to-end duration of synthetic test runs in seconds",
		Buckets: []float64{1, 5, 10, 30, 60, 120, 300},
	},
	ProbeLabelNames,
)

func init() {
	ctrlmetrics.Registry.MustRegister(probeHistogram)
}

func NewProbeHistogram() prometheus.ObserverVec {
	return probeHistogram
}
