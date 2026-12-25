//go:build !js

package web

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

// shutdownTime is how long the calls in progress have to end when the server
// stops.
const shutdownTime = 15 * time.Second

// ListenAndServe serves an app's [Handler] on a TCP address, ":8080" for one,
// with the limits that an http.Server does not have by itself: 10 seconds for the
// headers of a request, of 64 KB at most, two minutes for a connection without
// one, and those of Handler for slow clients. It returns when it cannot listen,
// and nil after an interrupt (Ctrl+C) or a termination signal, once the calls in
// progress ended or 15 seconds passed.
//
// It speaks plain HTTP: put it behind a proxy that has the certificate. An app
// that serves more than this one handler makes its own http.Server, whose Shutdown
// waits for a [Stream] to end by itself, and does not know of a [Socket].
func ListenAndServe(addr string, opts ...HandlerOption) error {
	h := Handler(opts...)
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if devKey.Load() == nil {
		slog.Info("web: serving on http://" + l.Addr().String())
	} else {
		// tela dev says where the app is, and holds the other end of the
		// standard input until this server is to end, or ends itself.
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			stop()
		}()
	}
	return serve(ctx, l, h)
}

func serve(ctx context.Context, l net.Listener, h http.Handler) error {
	stopped, stop := context.WithCancel(context.Background())
	defer stop()
	// Shutdown does not know of the connections that became sockets.
	var calls sync.WaitGroup
	s := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			defer calls.Done()
			h.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		BaseContext: func(net.Listener) context.Context {
			return context.WithValue(context.Background(), stopping{}, stopped)
		},
	}
	failed := make(chan error, 1)
	go func() { failed <- s.Serve(l) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	stop() // the streams end, which Shutdown would wait for, and the sockets
	end, cancel := context.WithTimeout(context.Background(), shutdownTime)
	defer cancel()
	if err := s.Shutdown(end); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	ended := make(chan struct{})
	go func() { calls.Wait(); close(ended) }()
	select {
	case <-ended:
	case <-end.Done():
	}
	return s.Close()
}
