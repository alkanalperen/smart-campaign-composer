// Package api is the HTTP interface used by the web application.
package api

import (
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/campaign"
	"smartcampaign/internal/llm"
)

const maxBodyBytes = 64 << 10

type server struct {
	pool  *pgxpool.Pool
	model llm.Model
}

// New returns the handler of all paths under /api/.
func New(pool *pgxpool.Pool, model llm.Model) http.Handler {
	s := server{pool, model}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/settings", s.settings)
	mux.HandleFunc("POST /api/campaigns", s.createCampaign)
	return mux
}

// settings tells the interface whether the texts come from the mock LLM.
func (s server) settings(w http.ResponseWriter, _ *http.Request) {
	_, mock := s.model.(llm.Mock)
	respond(w, http.StatusOK, map[string]bool{"mock_llm": mock})
}

func (s server) createCampaign(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Brief string `json:"brief"`
	}
	if err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, maxBodyBytes), &request); err != nil {
		respondError(w, http.StatusBadRequest, "invalid_request")
		return
	}

	created, err := campaign.Create(r.Context(), s.pool, s.model, request.Brief)
	var unsupported *campaign.UnsupportedError
	switch {
	case err == nil:
		respond(w, http.StatusCreated, created)
	case errors.As(err, &unsupported):
		respond(w, http.StatusUnprocessableEntity, map[string]any{
			"error": "unsupported", "unsupported": unsupported.Requests,
		})
	case errors.Is(err, campaign.ErrInvalidBrief):
		respondError(w, http.StatusBadRequest, "invalid_brief")
	case errors.Is(err, campaign.ErrModel):
		slog.Error("create campaign", "error", err)
		respondError(w, http.StatusBadGateway, "llm_failed")
	default:
		slog.Error("create campaign", "error", err)
		respondError(w, http.StatusInternalServerError, "internal")
	}
}

// respondError sends a code that the interface translates for the marketer. The
// cause goes to the log only.
func respondError(w http.ResponseWriter, status int, code string) {
	respond(w, status, map[string]string{"error": code})
}

func respond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.MarshalWrite(w, body); err != nil {
		slog.Warn("write response", "error", err)
	}
}
