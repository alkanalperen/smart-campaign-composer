package metrics

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// Without the database, nobody can count the messages. Everything else is needed
// most of all then.
func TestHandlerShowsTheRestWhenOneMetricFails(t *testing.T) {
	registry := prometheus.NewRegistry()
	works := prometheus.NewCounter(prometheus.CounterOpts{Name: "works_total", Help: "Works."})
	works.Inc()
	registry.MustRegister(works, broken{})
	response := httptest.NewRecorder()

	Handler(registry).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	if got := response.Body.String(); response.Code != http.StatusOK || !strings.Contains(got, "\nworks_total 1\n") {
		t.Errorf("code = %d, body = %s, want the metric that works", response.Code, got)
	}
	if strings.Contains(response.Body.String(), "secret detail") {
		t.Error("the cause of the failure belongs into the log")
	}
}

type broken struct{}

func (broken) Describe(descriptions chan<- *prometheus.Desc) {
	descriptions <- prometheus.NewDesc("broken", "Fails.", nil, nil)
}

func (broken) Collect(metrics chan<- prometheus.Metric) {
	metrics <- prometheus.NewInvalidMetric(prometheus.NewDesc("broken", "Fails.", nil, nil), errors.New("secret detail"))
}
