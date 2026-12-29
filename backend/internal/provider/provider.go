// Package provider is the client of the SMS and email provider.
package provider

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"smartcampaign/internal/contact"
)

const (
	requestTimeout = 10 * time.Second

	// Go keeps only two idle connections per host by default. The workers send
	// more messages than that at the same time.
	idleConnections = 100
)

// Message is a message as the provider takes it.
type Message struct {
	// Key identifies the message. The provider delivers a key only once.
	Key     string          `json:"-"`
	Channel contact.Channel `json:"channel"`
	To      string          `json:"to"`
	Subject string          `json:"subject"`
	Body    string          `json:"body"`
}

// Client sends messages to the provider over HTTP.
type Client struct {
	url  string
	http *http.Client
}

// New returns a client for the provider at url.
func New(url string) (*Client, error) {
	if url == "" {
		return nil, errors.New("provider url is empty; set PROVIDER_URL")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = idleConnections
	return &Client{url, &http.Client{Transport: transport, Timeout: requestTimeout}}, nil
}

// Send hands a message over to the provider with a single request. An error does
// not mean that the message was not delivered: the answer may have been lost.
func (c *Client) Send(ctx context.Context, message Message) error {
	body, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("encode message: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url+"/messages", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create provider request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", message.Key)
	// With this header, Go repeats the request by itself when an open connection
	// breaks off. Without a way to read the body again it cannot, and the error
	// goes to the worker, which checks consent before it tries again.
	request.GetBody = nil

	response, err := c.http.Do(request)
	if err != nil {
		return fmt.Errorf("call provider: %w", err)
	}
	defer response.Body.Close()
	// The connection can be used again only after the body was read.
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))

	if response.StatusCode != http.StatusAccepted {
		return fmt.Errorf("provider answered %s", response.Status)
	}
	return nil
}
