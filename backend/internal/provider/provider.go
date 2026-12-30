// Package provider is the client of the SMS and email provider.
package provider

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"smartcampaign/internal/contact"
)

const (
	requestTimeout = 10 * time.Second

	// connectTimeout is shorter, so a provider that nobody can reach is not mistaken
	// for one that does not answer.
	connectTimeout = 5 * time.Second

	// defaultRetryAfter is for a 429 that does not say how long to wait. No answer
	// makes us wait longer than maxRetryAfter: a wrong one would stop the channel for
	// good.
	defaultRetryAfter = time.Second
	maxRetryAfter     = time.Hour

	// Go keeps only two idle connections per host by default. The workers send
	// more messages than that at the same time.
	idleConnections = 100
)

var (
	// ErrRefused means that the provider does not want the message. It would give
	// the same answer again.
	ErrRefused = errors.New("provider refused the message")
	// ErrNotTaken means that the provider did not take the message this time, but
	// may do so later.
	ErrNotTaken = errors.New("provider did not take the message")
)

// BusyError is an ErrNotTaken with a time: the provider gets too many messages.
type BusyError struct {
	// RetryAfter is how long the provider wants to be left alone.
	RetryAfter time.Duration
}

func (e *BusyError) Error() string {
	return fmt.Sprintf("provider answered 429 Too Many Requests, busy for %s", e.RetryAfter)
}

func (e *BusyError) Unwrap() error { return ErrNotTaken }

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
	transport.DialContext = (&net.Dialer{Timeout: connectTimeout}).DialContext
	return &Client{url, &http.Client{
		Transport: transport,
		Timeout:   requestTimeout,
		// The answer to a redirected request would say nothing about the message.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

var requestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
	Name: "campaign_provider_request_duration_seconds",
	Help: "How long a request to the provider took. The outcome is accepted, busy, refused, no_connection, " +
		"or unclear if the message may have been delivered or not.",
}, []string{"channel", "outcome"})

// Send hands a message over to the provider with a single request. After an error
// other than ErrRefused and ErrNotTaken, the message may have been delivered all the
// same: the answer may have been lost.
func (c *Client) Send(ctx context.Context, message Message) error {
	began := time.Now()
	err := c.send(ctx, message)
	requestDuration.WithLabelValues(string(message.Channel), outcome(err)).Observe(time.Since(began).Seconds())
	return err
}

func outcome(err error) string {
	var busy *BusyError
	switch {
	case err == nil:
		return "accepted"
	case errors.As(err, &busy):
		return "busy"
	case errors.Is(err, ErrRefused):
		return "refused"
	case errors.Is(err, ErrNotTaken):
		return "no_connection"
	default:
		return "unclear"
	}
}

func (c *Client) send(ctx context.Context, message Message) error {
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
	var network *net.OpError
	if errors.As(err, &network) && network.Op == "dial" {
		return fmt.Errorf("%w: %w", ErrNotTaken, err) // There was no connection.
	}
	if err != nil {
		return fmt.Errorf("call provider: %w", err)
	}
	defer response.Body.Close()
	// The connection can be used again only after the body was read.
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))

	switch code := response.StatusCode; {
	case code == http.StatusAccepted:
		return nil
	case code == http.StatusTooManyRequests:
		return &BusyError{retryAfter(response.Header)}
	case code >= 400 && code < 500:
		return fmt.Errorf("%w: %s", ErrRefused, response.Status)
	default:
		return fmt.Errorf("provider answered %s", response.Status)
	}
}

// retryAfter reads the Retry-After header, which holds either seconds or a date.
func retryAfter(header http.Header) time.Duration {
	value := header.Get("Retry-After")
	var wait time.Duration
	if seconds, err := strconv.Atoi(value); err == nil {
		wait = time.Duration(min(max(seconds, 0), int(maxRetryAfter.Seconds()))) * time.Second
	} else if until, err := http.ParseTime(value); err == nil {
		// Our clock may differ from that of the provider.
		now, err := http.ParseTime(header.Get("Date"))
		if err != nil {
			now = time.Now()
		}
		wait = until.Sub(now)
	}
	if wait <= 0 {
		return defaultRetryAfter
	}
	return min(wait, maxRetryAfter)
}
