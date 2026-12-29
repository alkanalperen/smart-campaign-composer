package mockprovider

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	first  = `{"channel":"sms","to":"+905000000001","subject":"","body":"Selam"}`
	second = `{"channel":"email","to":"1@example.com","subject":"Konu","body":"Metin"}`
)

func TestProviderDeliversEachKeyOnce(t *testing.T) {
	handler := New(func() time.Duration { return 0 }).Handler()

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
	provider := New(func() time.Duration { return 0 })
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

func call(handler http.Handler, method, key, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "/messages", strings.NewReader(body))
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
