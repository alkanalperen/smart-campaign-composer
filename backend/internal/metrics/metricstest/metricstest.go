// Package metricstest reads metrics in tests.
package metricstest

import (
	"slices"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// Read returns a counter as sum, or how many values a histogram has and their sum,
// for the given label values. The metrics of a process are shared by all of its
// tests, so only the difference between two calls says something.
func Read(t *testing.T, name string, labels ...string) (count, sum float64) {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("read the metrics: %v", err)
	}
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, metric := range family.GetMetric() {
			var values []string
			for _, label := range metric.GetLabel() {
				values = append(values, label.GetValue())
			}
			if slices.Equal(values, labels) {
				histogram := metric.GetHistogram()
				return float64(histogram.GetSampleCount()), histogram.GetSampleSum() + metric.GetCounter().GetValue()
			}
		}
	}
	return 0, 0
}
