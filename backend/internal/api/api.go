// Package api is the HTTP interface used by the web application.
package api

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/campaign"
	"smartcampaign/internal/contact"
	"smartcampaign/internal/content"
	"smartcampaign/internal/llm"
	"smartcampaign/internal/sending"
)

const (
	maxBodyBytes = 64 << 10

	// progressInterval is how often an open dashboard gets new numbers.
	progressInterval = 500 * time.Millisecond
)

type server struct {
	pool     *pgxpool.Pool
	queue    *sending.Queue
	model    llm.Model
	stopping <-chan struct{}
}

// New returns the handler of all paths under /api/. Closing stopping ends the
// streams of open dashboards, which would otherwise hold up the shutdown.
func New(pool *pgxpool.Pool, queue *sending.Queue, model llm.Model, stopping <-chan struct{}) http.Handler {
	s := server{pool, queue, model, stopping}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/settings", s.settings)
	mux.HandleFunc("POST /api/campaigns", s.createCampaign)
	mux.HandleFunc("GET /api/campaigns/{id}", s.loadCampaign)
	mux.HandleFunc("POST /api/campaigns/{id}/content", s.writeContent)
	mux.HandleFunc("PUT /api/campaigns/{id}/content", s.saveContent)
	mux.HandleFunc("POST /api/campaigns/{id}/approval", s.approve)
	mux.HandleFunc("GET /api/campaigns/{id}/progress", s.progress)
	mux.HandleFunc("PUT /api/users/{id}/consents/{channel}", s.setConsent)

	// Without a login, any website that the marketer visits could otherwise start
	// campaigns from their browser, and Claude costs money.
	protection := http.NewCrossOriginProtection()
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		respondError(w, http.StatusForbidden, "other_origin")
	}))
	return protection.Handler(mux)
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
	default:
		status, code := explain(err)
		respondError(w, status, code)
	}
}

// loadCampaign brings a campaign back after the page was reloaded.
func (s server) loadCampaign(w http.ResponseWriter, r *http.Request) {
	saved, err := campaign.Load(r.Context(), s.pool, r.PathValue("id"))
	if err != nil {
		status, code := explain(err)
		respondError(w, status, code)
		return
	}
	respond(w, http.StatusOK, saved)
}

// writeContent streams the texts while the model writes them. Each "text" event
// carries everything written so far. The last event is "done" with the review or
// "error" with a code. A failure before the first text is a normal response.
func (s server) writeContent(w http.ResponseWriter, r *http.Request) {
	events := eventStream{w: w}
	review, err := campaign.WriteContent(r.Context(), s.pool, s.model, r.PathValue("id"),
		func(soFar content.Content) { events.send("text", soFar) })
	if err == nil {
		events.send("done", review)
		return
	}

	status, code := explain(err)
	if events.started {
		events.send("error", map[string]string{"error": code})
		return
	}
	respondError(w, status, code)
}

func (s server) saveContent(w http.ResponseWriter, r *http.Request) {
	var edited content.Content
	if err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, maxBodyBytes), &edited); err != nil {
		respondError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	review, err := campaign.SaveContent(r.Context(), s.pool, r.PathValue("id"), edited)
	if err != nil {
		status, code := explain(err)
		respondError(w, status, code)
		return
	}
	respond(w, http.StatusOK, review)
}

func (s server) approve(w http.ResponseWriter, r *http.Request) {
	var approval campaign.Approval
	if err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, maxBodyBytes), &approval); err != nil {
		respondError(w, http.StatusBadRequest, "invalid_request")
		return
	}

	err := campaign.Approve(r.Context(), s.pool, s.queue, r.PathValue("id"), approval)
	var changed *campaign.AudienceChangedError
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.As(err, &changed):
		respond(w, http.StatusConflict, map[string]any{"error": "audience_changed", "counts": changed.Counts})
	default:
		status, code := explain(err)
		respondError(w, status, code)
	}
}

// progress streams how far the sending is, until no message is waiting. If the
// stream breaks off, the interface opens a new one and gets the current numbers.
func (s server) progress(w http.ResponseWriter, r *http.Request) {
	ticker := time.NewTicker(progressInterval)
	defer ticker.Stop()

	events := eventStream{w: w}
	for {
		progress, err := sending.ReadProgress(r.Context(), s.pool, r.PathValue("id"))
		if err != nil {
			status, code := explain(err)
			if !events.started {
				respondError(w, status, code)
			}
			return
		}
		events.send("progress", progress)
		if sending.Finished(progress) {
			return
		}

		select {
		case <-ticker.C:
		case <-r.Context().Done():
			return
		case <-s.stopping:
			return
		}
	}
}

// setConsent records whether a user agrees to a channel. It is the only way to
// change that (decision 7).
func (s server) setConsent(w http.ResponseWriter, r *http.Request) {
	var request struct {
		// A pointer, because a missing answer is not a refusal.
		Consent *bool `json:"consent"`
	}
	err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, maxBodyBytes), &request)
	if err != nil || request.Consent == nil {
		respondError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	userID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		respondError(w, http.StatusNotFound, "not_found")
		return
	}

	err = contact.SetConsent(r.Context(), s.pool, userID, contact.Channel(r.PathValue("channel")), *request.Consent)
	if err != nil {
		status, code := explain(err)
		respondError(w, status, code)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// explain returns the status and the code for an error, and logs the errors that
// are not the caller's fault.
func explain(err error) (status int, code string) {
	switch {
	case errors.Is(err, context.Canceled):
		// The caller gave up. Nobody reads this response.
		return http.StatusServiceUnavailable, "cancelled"
	case errors.Is(err, campaign.ErrInvalidBrief):
		return http.StatusBadRequest, "invalid_brief"
	case errors.Is(err, campaign.ErrNotFound), errors.Is(err, sending.ErrNotFound), errors.Is(err, contact.ErrNotFound):
		return http.StatusNotFound, "not_found"
	case errors.Is(err, campaign.ErrApproved):
		return http.StatusConflict, "already_approved"
	case errors.Is(err, campaign.ErrInvalidContent):
		return http.StatusUnprocessableEntity, "invalid_content"
	case errors.Is(err, campaign.ErrEmptyAudience):
		return http.StatusConflict, "empty_audience"
	case errors.Is(err, llm.ErrUnavailable):
		slog.Error("language model", "error", err)
		return http.StatusBadGateway, "llm_unavailable"
	case errors.Is(err, campaign.ErrModel):
		slog.Error("language model", "error", err)
		return http.StatusBadGateway, "llm_failed"
	default:
		slog.Error("request failed", "error", err)
		return http.StatusInternalServerError, "internal"
	}
}

// eventStream writes server-sent events.
type eventStream struct {
	w       http.ResponseWriter
	started bool
}

func (s *eventStream) send(event string, data any) {
	if !s.started {
		s.started = true
		s.w.Header().Set("Content-Type", "text/event-stream")
		s.w.Header().Set("Cache-Control", "no-store")
		// nginx would otherwise collect the events and pass them on together.
		s.w.Header().Set("X-Accel-Buffering", "no")
	}

	// The JSON is a single line, so it fits into one data field.
	encoded, err := json.Marshal(data)
	if err == nil {
		_, err = fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, encoded)
	}
	if err == nil {
		err = http.NewResponseController(s.w).Flush()
	}
	if err != nil {
		// If the client is gone, the request context ends the work.
		slog.Warn("write event", "event", event, "error", err)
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
