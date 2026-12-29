// Package mockprovider imitates an SMS and email provider. It keeps the messages
// in memory instead of delivering them, and forgets them when it restarts.
package mockprovider

import (
	"encoding/json/v2"
	"net/http"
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

// Provider accepts messages over HTTP.
type Provider struct {
	latency func() time.Duration

	mu       sync.Mutex
	known    map[string]bool
	messages []Message
}

// New returns a provider that takes as long as latency says for each message.
func New(latency func() time.Duration) *Provider {
	return &Provider{latency: latency, known: map[string]bool{}}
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

	select {
	case <-time.After(p.latency()):
	case <-r.Context().Done():
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	// A repeated key gets the same answer as the first time, but the message is
	// not delivered again.
	if !p.known[message.Key] {
		p.known[message.Key] = true
		p.messages = append(p.messages, message)
	}
	w.WriteHeader(http.StatusAccepted)
}

func (p *Provider) list(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.MarshalWrite(w, p.Messages())
}
