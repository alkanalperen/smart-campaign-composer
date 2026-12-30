// Command mockprovider imitates an SMS and email provider. No real message is
// ever sent.
package main

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/health"
	"smartcampaign/internal/httpserver"
	"smartcampaign/internal/mockprovider"
)

const addr = ":8080"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health.Handler(func(context.Context) error { return nil }))
	mux.Handle("/messages", mockprovider.New(new(mood).behave).Handler())

	slog.Info("mock provider listening", "addr", addr)
	if err := httpserver.Run(ctx, addr, mux); err != nil {
		slog.Error("mock provider stopped", "error", err)
		os.Exit(1)
	}
}

// mood remembers how long the provider is busy. The zero value is not busy.
type mood struct {
	mu        sync.Mutex
	busyUntil map[contact.Channel]time.Time
}

// behave takes 20 to 100 ms for a message. One request in a hundred takes 2 seconds
// longer, and one in a hundred fails. Every now and then a channel is busy for 2 to
// 4 seconds and takes no message at all, as providers do when too much is going on.
func (m *mood) behave(message mockprovider.Message) mockprovider.Behavior {
	m.mu.Lock()
	defer m.mu.Unlock()
	behavior := mockprovider.Behavior{Latency: 20*time.Millisecond + rand.N(80*time.Millisecond)}
	switch rand.IntN(400) {
	case 0, 1, 2, 3:
		behavior.Latency += 2 * time.Second
	case 4, 5:
		behavior.Failure = mockprovider.ServerError
	case 6, 7:
		behavior.Failure = mockprovider.LostAnswer
	case 8:
		if m.busyUntil == nil {
			m.busyUntil = map[contact.Channel]time.Time{}
		}
		m.busyUntil[message.Channel] = time.Now().Add(2*time.Second + rand.N(2*time.Second))
	}
	if left := time.Until(m.busyUntil[message.Channel]); left > 0 {
		return mockprovider.Behavior{Failure: mockprovider.Busy, BusyFor: left}
	}
	return behavior
}
