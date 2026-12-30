// Package mockprovider imitates an SMS and email provider. It keeps the messages
// in memory instead of delivering them, and forgets them when it restarts.
package mockprovider

import (
	"encoding/json/v2"
	"net/http"
	"strconv"
	"sync"
	"time"

	"smartcampaign/internal/contact"
)

const maxBodyBytes = 64 << 10

// Message is a message that the provider accepted.
type Message struct {
	Key     string          `json:"key"`
	Channel contact.Channel `json:"channel"`
	To      string          `json:"to"`
	Subject string          `json:"subject"`
	Body    string          `json:"body"`
}

// Behavior is how the provider treats a request. The zero value takes the message
// at once.
type Behavior struct {
	Latency time.Duration
	Failure Failure
	BusyFor time.Duration // Used by Busy.
}

// Failure is what goes wrong with a request.
type Failure int

const (
	None Failure = iota
	// ServerError answers with 503 and does not take the message.
	ServerError
	// LostAnswer takes the message, but the connection breaks before the answer.
	LostAnswer
	// Busy answers with 429 and does not take the message.
	Busy
)

// Provider accepts messages over HTTP.
type Provider struct {
	behave func(Message) Behavior

	mu       sync.Mutex
	known    map[string]bool
	messages []Message
	busy     int // How often the provider was busy.
}

// New returns a provider that treats each request as behave says.
func New(behave func(Message) Behavior) *Provider {
	return &Provider{behave: behave, known: map[string]bool{}}
}

// Handler returns the HTTP interface of the provider:
//
//	POST /messages takes a message. The Idempotency-Key header is required.
//	GET  /messages lists the accepted messages, for tests and curious developers.
func (p *Provider) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /messages", p.accept)
	mux.HandleFunc("GET /messages", p.list)
	return mux
}

// Messages returns the accepted messages in the order of their arrival.
func (p *Provider) Messages() []Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Message{}, p.messages...)
}

func (p *Provider) accept(w http.ResponseWriter, r *http.Request) {
	var message Message
	if err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, maxBodyBytes), &message); err != nil {
		http.Error(w, "the body is not a message", http.StatusBadRequest)
		return
	}
	message.Key = r.Header.Get("Idempotency-Key")
	if message.Key == "" || message.To == "" || message.Body == "" {
		http.Error(w, "Idempotency-Key, to and body are required", http.StatusBadRequest)
		return
	}

	behavior := p.behave(message)
	select {
	case <-time.After(behavior.Latency):
	case <-r.Context().Done():
		return
	}
	switch behavior.Failure {
	case ServerError:
		http.Error(w, "try again later", http.StatusServiceUnavailable)
		return
	case Busy:
		w.Header().Set("Retry-After", p.retryAfter(behavior.BusyFor))
		http.Error(w, "too many messages", http.StatusTooManyRequests)
		return
	}
	p.deliver(message)
	if behavior.Failure == LostAnswer {
		panic(http.ErrAbortHandler) // Closes the connection without an answer.
	}
	w.WriteHeader(http.StatusAccepted)
}

// retryAfter uses both formats of the header in turn: seconds and a date. Neither
// knows fractions of a second, so both are rounded up.
func (p *Provider) retryAfter(wait time.Duration) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.busy++
	if p.busy%2 == 0 {
		return time.Now().Add(wait + time.Second - 1).UTC().Truncate(time.Second).Format(http.TimeFormat)
	}
	return strconv.Itoa(int((wait + time.Second - 1) / time.Second))
}

// deliver ignores a key that it knows. The sender gets the same answer as the first
// time, but the message is not delivered again.
func (p *Provider) deliver(message Message) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.known[message.Key] {
		p.known[message.Key] = true
		p.messages = append(p.messages, message)
	}
}

func (p *Provider) list(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.MarshalWrite(w, p.Messages())
}
