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
	"time"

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

// Only 202 means that the provider took the message, and only 4xx that it did not.
// After anything else the message may have been delivered.
func TestSendReportsOtherAnswers(t *testing.T) {
	for code, want := range map[int]error{
		http.StatusOK:                  nil,
		http.StatusSeeOther:            nil,
		http.StatusBadRequest:          ErrRefused,
		http.StatusNotFound:            ErrRefused,
		http.StatusTooManyRequests:     ErrNotTaken,
		http.StatusInternalServerError: nil,
		http.StatusServiceUnavailable:  nil,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "http://127.0.0.1:1") // Nobody answers there.
			w.WriteHeader(code)
		}))
		err := newClient(t, server.URL).Send(t.Context(), message)
		server.Close()
		if err == nil || !strings.Contains(err.Error(), http.StatusText(code)) || meaning(err) != want {
			t.Errorf("Send returned %v for the code %d, want %v", err, code, want)
		}
	}
}

// Without a connection, the provider cannot have taken the message.
func TestSendReportsMissingProvider(t *testing.T) {
	server := httptest.NewServer(nil)
	server.Close()
	if err := newClient(t, server.URL).Send(t.Context(), message); meaning(err) != ErrNotTaken {
		t.Errorf("Send returned %v, want %v", err, ErrNotTaken)
	}
}

// meaning returns the known error in err, or nil if the outcome is open.
func meaning(err error) error {
	for _, known := range []error{ErrRefused, ErrNotTaken} {
		if errors.Is(err, known) {
			return known
		}
	}
	return nil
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

	if err := client.Send(t.Context(), message); err == nil || meaning(err) != nil {
		t.Errorf("Send returned %v for a lost connection, want an open outcome", err)
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("the provider got %d requests for two calls of Send", got)
	}
}

// The provider has the message and does not answer. Whoever stops waiting does not
// know whether it was delivered.
func TestSendStopsWaiting(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		// The server notices a closed connection only after it has read the body.
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer server.Close()
	client := newClient(t, server.URL)

	cancelled, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	timedOut, cancelTimeout := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancelTimeout()
	for want, ctx := range map[error]context.Context{context.Canceled: cancelled, context.DeadlineExceeded: timedOut} {
		if err := client.Send(ctx, message); !errors.Is(err, want) || meaning(err) != nil {
			t.Errorf("Send returned %v, want %v and an open outcome", err, want)
		}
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
