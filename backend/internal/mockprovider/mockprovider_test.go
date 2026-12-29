package mockprovider

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const (
	first  = `{"channel":"sms","to":"+905000000001","subject":"","body":"Selam"}`
	second = `{"channel":"email","to":"1@example.com","subject":"Konu","body":"Metin"}`
)

func TestProviderDeliversEachKeyOnce(t *testing.T) {
	handler := New(always(Behavior{})).Handler()

	for _, request := range []struct{ key, body string }{{"a", first}, {"b", second}, {"a", first}} {
		if got := call(handler, http.MethodPost, request.key, request.body); got.Code != http.StatusAccepted {
			t.Errorf("code for the key %s = %d, want %d", request.key, got.Code, http.StatusAccepted)
		}
	}

	want := `[{"key":"a","channel":"sms","to":"+905000000001","subject":"","body":"Selam"},` +
		`{"key":"b","channel":"email","to":"1@example.com","subject":"Konu","body":"Metin"}]`
	if got := call(handler, http.MethodGet, "", "").Body.String(); got != want {
		t.Errorf("messages = %s\nwant       %s", got, want)
	}
}

func TestProviderRejectsIncompleteMessage(t *testing.T) {
	provider := New(always(Behavior{}))
	for name, request := range map[string]struct{ key, body string }{
		"no key":   {"", first},
		"no body":  {"a", `{"channel":"sms","to":"+905000000001"}`},
		"no to":    {"a", `{"channel":"sms","body":"Selam"}`},
		"not JSON": {"a", "Selam"},
	} {
		if got := call(provider.Handler(), http.MethodPost, request.key, request.body); got.Code != http.StatusBadRequest {
			t.Errorf("%s: code = %d, want %d", name, got.Code, http.StatusBadRequest)
		}
	}
	if got := provider.Messages(); len(got) != 0 {
		t.Errorf("messages = %+v, want none", got)
	}
}

// Both look like a message that was not delivered, but after a lost answer it was.
func TestProviderFails(t *testing.T) {
	tests := map[string]struct {
		failure       Failure
		wantAnswer    string
		wantDelivered bool
	}{
		"server error": {ServerError, "503 Service Unavailable", false},
		"lost answer":  {LostAnswer, "", true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			provider := New(always(Behavior{Failure: tt.failure}))
			server := httptest.NewServer(provider.Handler())
			defer server.Close()
			request, err := http.NewRequest(http.MethodPost, server.URL+"/messages", strings.NewReader(first))
			if err != nil {
				t.Fatalf("NewRequest: %v", err)
			}
			request.Header.Set("Idempotency-Key", "a")
			request.GetBody = nil // Otherwise Go repeats the request by itself.

			answer := ""
			if response, err := http.DefaultClient.Do(request); err == nil {
				answer = response.Status
				response.Body.Close()
			}
			if answer != tt.wantAnswer {
				t.Errorf("answer = %q, want %q", answer, tt.wantAnswer)
			}
			delivered := slices.ContainsFunc(provider.Messages(), func(m Message) bool { return m.Key == "a" })
			if delivered != tt.wantDelivered {
				t.Errorf("delivered = %v, want %v", delivered, tt.wantDelivered)
			}
		})
	}
}

func always(b Behavior) func(Message) Behavior { return func(Message) Behavior { return b } }

func call(handler http.Handler, method, key, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "/messages", strings.NewReader(body))
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
