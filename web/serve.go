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
	"syscall"
	"time"
)

// shutdownTime is how long the calls in progress have to end when the server
// stops.
const shutdownTime = 15 * time.Second

// ListenAndServe serves an app's [Handler] on a TCP address, ":8080" for one,
// with the limits that an http.Server does not have by itself: 10 seconds for the
// headers of a request, of 64 KB at most, two minutes for a connection without
// one, and those of Handler for slow clients. It returns when it cannot listen, and nil after an interrupt (Ctrl+C)
// or a termination signal, once the calls in progress ended or 15 seconds passed.
//
// It speaks plain HTTP: put it behind a proxy that has the certificate. An app
// that serves more than this one handler makes its own http.Server.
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
	down := make(chan struct{})
	s := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		BaseContext: func(net.Listener) context.Context {
			return context.WithValue(context.Background(), stopping{}, (<-chan struct{})(down))
		},
	}
	failed := make(chan error, 1)
	go func() { failed <- s.Serve(l) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	close(down) // the streams end, which Shutdown would wait for
	end, cancel := context.WithTimeout(context.Background(), shutdownTime)
	defer cancel()
	if err := s.Shutdown(end); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return s.Close()
}
