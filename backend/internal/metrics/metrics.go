// Package metrics serves the metrics of a process in the format of Prometheus. The
// metrics themselves are defined where they are measured.
package metrics

import (
	"log/slog"
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// requestsAtOnce is how many requests are answered at the same time. One of them may
// hold a database connection for as long as it counts, and others need those too.
const requestsAtOnce = 2

// Handler serves everything that the gatherer knows. A metric that cannot be read is
// logged and left out, because the others are needed most of all when something is
// broken. Requests above the limit get the status 503.
func Handler(gatherer prometheus.Gatherer) http.Handler {
	return promhttp.HandlerFor(gatherer, promhttp.HandlerOpts{
		ErrorHandling:       promhttp.ContinueOnError,
		ErrorLog:            slog.NewLogLogger(slog.Default().Handler(), slog.LevelError),
		MaxRequestsInFlight: requestsAtOnce,
	})
}
