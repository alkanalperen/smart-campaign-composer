package httpserver

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

func TestServeFinishesOpenRequestBeforeStopping(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	started, release := make(chan struct{}), make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusAccepted)
	})

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	stopped := make(chan error, 1)
	go func() { stopped <- serve(ctx, listener, handler) }()

	type result struct {
		code int
		err  error
	}
	response := make(chan result, 1)
	go func() {
		res, err := http.Get("http://" + listener.Addr().String())
		if err != nil {
			response <- result{err: err}
			return
		}
		res.Body.Close()
		response <- result{code: res.StatusCode}
	}()

	select {
	case <-started:
	case got := <-response:
		t.Fatalf("the request did not reach the handler: %+v", got)
	}

	stop()
	select {
	case err := <-stopped:
		t.Fatalf("the server stopped while a request was open: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	close(release)
	if got := <-response; got.err != nil || got.code != http.StatusAccepted {
		t.Errorf("open request got %+v, want code %d", got, http.StatusAccepted)
	}
	if err := <-stopped; err != nil {
		t.Errorf("serve: %v", err)
	}
}

// Docker kills a container 10 seconds after asking it to stop. A request that
// never ends must be cut off early enough for the process to exit by itself.
func TestServeCutsOffStuckRequest(t *testing.T) {
	const latestStop = 8 * time.Second

	synctest.Test(t, func(t *testing.T) {
		started, released := make(chan struct{}), make(chan struct{})
		client, stop := servePipe(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			close(started)
			<-r.Context().Done()
			close(released)
		}))
		defer client.Close()

		if _, err := io.WriteString(client, "GET / HTTP/1.1\r\nHost: test\r\n\r\n"); err != nil {
			t.Fatalf("send request: %v", err)
		}
		<-started

		begin := time.Now()
		if err := stop(); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("serve returned %v, want %v", err, context.DeadlineExceeded)
		}
		<-released
		if took := time.Since(begin); took > latestStop {
			t.Errorf("stopping took %v, want at most %v", took, latestStop)
		}
	})
}

func TestServeDropsUnfinishedHeader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, stop := servePipe(t, http.NotFoundHandler())
		defer client.Close()

		begin := time.Now()
		if _, err := io.WriteString(client, "GET / HTTP/1.1\r\n"); err != nil {
			t.Fatalf("send header: %v", err)
		}
		if _, err := client.Read(make([]byte, 1)); err != io.EOF {
			t.Errorf("read returned %v, want the server to close the connection", err)
		}
		if took := time.Since(begin); took != readHeaderTimeout {
			t.Errorf("connection closed after %v, want %v", took, readHeaderTimeout)
		}
		if err := stop(); err != nil {
			t.Errorf("serve: %v", err)
		}
	})
}

// servePipe runs serve on an in-memory connection, so that tests can use the
// fake clock of synctest. stop shuts the server down and returns its result.
func servePipe(t *testing.T, handler http.Handler) (client net.Conn, stop func() error) {
	client, conn := net.Pipe()
	listener := pipeListener{make(chan net.Conn, 1)}
	listener.conns <- conn

	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	go func() { stopped <- serve(ctx, listener, handler) }()

	return client, func() error {
		cancel()
		return <-stopped
	}
}

// pipeListener hands the connections in conns to the server.
type pipeListener struct{ conns chan net.Conn }

func (l pipeListener) Accept() (net.Conn, error) {
	conn, open := <-l.conns
	if !open {
		return nil, net.ErrClosed
	}
	return conn, nil
}

func (l pipeListener) Close() error {
	close(l.conns)
	return nil
}

func (l pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

func TestServeReportsListenerFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	listener.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := serve(ctx, listener, http.NotFoundHandler()); err == nil {
		t.Fatal("serve reported no error for a closed listener")
	}
}

func TestRunReportsAddressInUse(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()

	if err := Run(t.Context(), listener.Addr().String(), http.NotFoundHandler()); err == nil {
		t.Fatal("Run succeeded on an address that is already in use")
	}
}
