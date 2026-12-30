package metrics

import (
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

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

// Nobody has to log in, and each request counts all messages. Without a limit, a few
// requests at once would take every database connection of the API. synctest runs on a
// fake clock, so all requests arrive before the first one is finished.
func TestHandlerRefusesTooManyRequestsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		registry := prometheus.NewRegistry()
		registry.MustRegister(slow{})
		handler := Handler(registry)
		get := func() int {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
			return response.Code
		}

		codes := make(chan int)
		for range 5 {
			go func() { codes <- get() }()
		}
		got := map[int]int{}
		for range 5 {
			got[<-codes]++
		}

		if want := map[int]int{http.StatusOK: 2, http.StatusServiceUnavailable: 3}; !maps.Equal(got, want) {
			t.Errorf("answers = %v, want %v", got, want)
		}
		if code := get(); code != http.StatusOK {
			t.Errorf("code = %d after the others were finished, want %d", code, http.StatusOK)
		}
	})
}

// slow is a metric that takes a second to read.
type slow struct{}

var slowMetric = prometheus.NewDesc("slow", "Takes a second.", nil, nil)

func (slow) Describe(descriptions chan<- *prometheus.Desc) { descriptions <- slowMetric }

func (slow) Collect(metrics chan<- prometheus.Metric) {
	time.Sleep(time.Second)
	metrics <- prometheus.MustNewConstMetric(slowMetric, prometheus.GaugeValue, 1)
}
