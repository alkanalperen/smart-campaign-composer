package llm

import (
	"context"
	"errors"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// The two calls, as the metrics name them.
const (
	readBriefCall    = "read_brief"
	writeContentCall = "write_content"
)

var (
	answerDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name: "campaign_llm_answer_duration_seconds",
		Help: "How long the language model took for an answer. The outcome is accepted, rejected by the checks of the backend, " +
			"unavailable if there was no answer, or cancelled if nobody was waiting for it any more.",
		Buckets: []float64{0.5, 1, 2, 5, 10, 20, 30, 60, 120},
	}, []string{"call", "outcome"})

	tokens = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "campaign_llm_tokens_total",
		Help: "Tokens of Claude, which are what a call costs. An answer that breaks off counts with those it had told by then. " +
			"The mock LLM needs none.",
	}, []string{"call", "direction"})
)

// measure records an answer that the model started at began. A model that fails has no
// accepted answer.
func measure(call string, began time.Time, accepted bool, err error) {
	outcome := "rejected"
	switch {
	case accepted:
		outcome = "accepted"
	case errors.Is(err, context.Canceled):
		outcome = "cancelled"
	case errors.Is(err, ErrUnavailable):
		outcome = "unavailable"
	}
	answerDuration.WithLabelValues(call, outcome).Observe(time.Since(began).Seconds())
}

func countTokens(call string, input, output int64) {
	tokens.WithLabelValues(call, "input").Add(float64(input))
	tokens.WithLabelValues(call, "output").Add(float64(output))
}
