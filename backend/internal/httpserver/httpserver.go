// Package httpserver runs an HTTP server with graceful shutdown.
package httpserver

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

const (
	readHeaderTimeout = 5 * time.Second

	// Docker kills a container 10 seconds after asking it to stop, so shutdown
	// has to end well before that.
	shutdownTimeout = 5 * time.Second
)

// Run serves handler on addr until ctx is cancelled, then waits for open
// requests to finish. Requests still open after shutdownTimeout are cut off.
func Run(ctx context.Context, addr string, handler http.Handler) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return serve(ctx, listener, handler)
}

func serve(ctx context.Context, listener net.Listener, handler http.Handler) error {
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
	}

	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	// ctx is already cancelled, so shutdown needs a context of its own.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		// Closing the connections cancels the stuck requests, so they release
		// what they hold, such as database connections, and the process can exit.
		return errors.Join(err, server.Close())
	}
	return nil
}
