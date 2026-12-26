// Package health provides the health check endpoint shared by the services.
package health

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

const checkTimeout = 2 * time.Second

// Handler responds 200 when check succeeds and 503 when it fails or times out.
// The cause goes to the log, not to the caller.
func Handler(check func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), checkTimeout)
		defer cancel()

		code, status := http.StatusOK, "ok"
		if err := check(ctx); err != nil {
			slog.Error("health check failed", "error", err)
			code, status = http.StatusServiceUnavailable, "unavailable"
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"status": status})
	}
}
