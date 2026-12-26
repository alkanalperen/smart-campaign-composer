package health

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
)

// synctest runs the timeout on a fake clock, so the test does not wait for it.
func TestHandlerGivesUpOnSlowCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		handler := Handler(func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		})
		rec := httptest.NewRecorder()

		handler(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("code = %d, want %d", rec.Code, http.StatusServiceUnavailable)
		}
	})
}

func TestHandler(t *testing.T) {
	tests := map[string]struct {
		err      error
		wantCode int
		wantBody string
	}{
		"check passes": {nil, http.StatusOK, `{"status":"ok"}`},
		"check fails":  {errors.New("no database"), http.StatusServiceUnavailable, `{"status":"unavailable"}`},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			handler := Handler(func(context.Context) error { return tt.err })
			rec := httptest.NewRecorder()

			handler(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

			if rec.Code != tt.wantCode {
				t.Errorf("code = %d, want %d", rec.Code, tt.wantCode)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
		})
	}
}
