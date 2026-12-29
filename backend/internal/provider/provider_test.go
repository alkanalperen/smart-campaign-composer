package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"smartcampaign/internal/contact"
)

var message = Message{Key: "1:email:2", Channel: contact.Email, To: "2@example.com", Subject: "Konu", Body: "Şu \"metin\""}

func TestSend(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/messages" {
			t.Errorf("request = %s %s, want POST /messages", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Idempotency-Key"); got != message.Key {
			t.Errorf("Idempotency-Key = %q, want %q", got, message.Key)
		}
		body, _ := io.ReadAll(r.Body)
		if want := `{"channel":"email","to":"2@example.com","subject":"Konu","body":"Şu \"metin\""}`; string(body) != want {
			t.Errorf("body = %s, want %s", body, want)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	if err := newClient(t, server.URL).Send(t.Context(), message); err != nil {
		t.Errorf("Send: %v", err)
	}
}

// Only 202 means that the provider took the message.
func TestSendReportsOtherAnswers(t *testing.T) {
	for _, code := range []int{http.StatusOK, http.StatusBadRequest, http.StatusTooManyRequests, http.StatusBadGateway} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		err := newClient(t, server.URL).Send(t.Context(), message)
		server.Close()
		if err == nil || !strings.Contains(err.Error(), http.StatusText(code)) {
			t.Errorf("Send returned %v for the code %d", err, code)
		}
	}
}

// The worker has to check consent again before it repeats a message, so Send must
// not repeat one by itself. Go does that when an open connection breaks off.
func TestSendDoesNotRepeatAfterLostConnection(t *testing.T) {
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) == 2 {
			panic(http.ErrAbortHandler) // Closes the connection without an answer.
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()
	client := newClient(t, server.URL)
	if err := client.Send(t.Context(), message); err != nil {
		t.Fatalf("first Send: %v", err)
	}

	if err := client.Send(t.Context(), message); err == nil {
		t.Error("Send reported no error for a lost connection")
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("the provider got %d requests for two calls of Send", got)
	}
}

func TestSendStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		// The server notices a closed connection only after it has read the body.
		_, _ = io.Copy(io.Discard, r.Body)
		cancel()
		<-r.Context().Done()
	}))
	defer server.Close()

	if err := newClient(t, server.URL).Send(ctx, message); !errors.Is(err, context.Canceled) {
		t.Errorf("Send returned %v, want %v", err, context.Canceled)
	}
}

func TestNewNeedsURL(t *testing.T) {
	if _, err := New(""); err == nil {
		t.Error("New accepted an empty url")
	}
}

func newClient(t *testing.T, url string) *Client {
	t.Helper()
	client, err := New(url)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return client
}
