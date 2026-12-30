package provider

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/metrics/metricstest"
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

func TestSendReadsRetryAfter(t *testing.T) {
	// The clock of this provider is a day behind. Only the difference counts.
	now := time.Now().Add(-24 * time.Hour).UTC().Truncate(time.Second)
	for name, tt := range map[string]struct {
		header string
		want   time.Duration
	}{
		"far below zero":      {"-10000000000", time.Second},
		"seconds":             {"7", 7 * time.Second},
		"a date":              {now.Add(7 * time.Second).Format(http.TimeFormat), 7 * time.Second},
		"no header":           {"", time.Second},
		"neither":             {"soon", time.Second},
		"zero":                {"0", time.Second},
		"negative":            {"-5", time.Second},
		"a date in the past":  {now.Add(-time.Minute).Format(http.TimeFormat), time.Second},
		"too many seconds":    {"9000000000", time.Hour},
		"a date far too late": {"Fri, 01 Jan 2100 00:00:00 GMT", time.Hour},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Date", now.Format(http.TimeFormat))
			if tt.header != "" {
				w.Header().Set("Retry-After", tt.header)
			}
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		err := newClient(t, server.URL).Send(t.Context(), message)
		server.Close()
		var busy *BusyError
		if !errors.As(err, &busy) || busy.RetryAfter != tt.want {
			t.Errorf("%s: Send returned %v, want busy for %v", name, err, tt.want)
		}
	}
}

// An answer does not have to carry a date. Then only our own clock is left.
func TestSendReadsRetryAfterWithoutDate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header()["Date"] = nil
		w.Header().Set("Retry-After", time.Now().Add(time.Minute).UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	err := newClient(t, server.URL).Send(t.Context(), message)
	var busy *BusyError
	if !errors.As(err, &busy) || busy.RetryAfter < 50*time.Second || busy.RetryAfter > time.Minute {
		t.Errorf("Send returned %v, want busy for about a minute", err)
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

func TestSendMeasuresRequests(t *testing.T) {
	for want, code := range map[string]int{
		"accepted":      http.StatusAccepted,
		"busy":          http.StatusTooManyRequests,
		"refused":       http.StatusBadRequest,
		"unclear":       http.StatusServiceUnavailable,
		"no_connection": 0,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		if code == 0 {
			server.Close()
		}
		count := func() float64 {
			count, _ := metricstest.Read(t, "campaign_provider_request_duration_seconds", string(message.Channel), want)
			return count
		}
		before := count()
		_ = newClient(t, server.URL).Send(t.Context(), message)
		server.Close()
		if got := count() - before; got != 1 {
			t.Errorf("%s: %v requests were counted, want 1", want, got)
		}
	}
}

// synctest runs on a fake clock, so the time is exact.
func TestSendMeasuresTheTimeOfARequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := newClient(t, "http://provider.example")
		client.http.Transport = slowTransport(3 * time.Second)
		_, before := metricstest.Read(t, "campaign_provider_request_duration_seconds", string(message.Channel), "accepted")

		if err := client.Send(t.Context(), message); err != nil {
			t.Fatalf("Send: %v", err)
		}

		_, after := metricstest.Read(t, "campaign_provider_request_duration_seconds", string(message.Channel), "accepted")
		if took := after - before; math.Abs(took-3) > 0.001 {
			t.Errorf("measured %v seconds, want 3", took)
		}
	})
}

// slowTransport accepts every message after this time, without a network.
type slowTransport time.Duration

func (s slowTransport) RoundTrip(*http.Request) (*http.Response, error) {
	time.Sleep(time.Duration(s))
	return &http.Response{StatusCode: http.StatusAccepted, Body: http.NoBody}, nil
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
