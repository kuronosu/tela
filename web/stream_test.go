//go:build !js

package web

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type tick struct {
	Quiet  time.Duration // before each event
	Events int
}

var ticks = Stream[tick, int]("streamtest.ticks")

func init() {
	ticks.Handle(func(ctx context.Context, t tick, send func(int) error) error {
		for i := range t.Events {
			select {
			case <-time.After(t.Quiet):
			case <-ctx.Done():
				return ctx.Err()
			}
			if err := send(i); err != nil {
				return err
			}
		}
		if t.Events == 0 {
			if err := send(0); err != nil {
				return err
			}
			<-ctx.Done()
		}
		return ctx.Err()
	})
}

// quick makes a stream's heartbeat and patience those of a test.
func quick(t *testing.T, beat, patience time.Duration) {
	b, s := heartbeat, silence
	heartbeat, silence = beat, patience
	t.Cleanup(func() { heartbeat, silence = b, s })
}

func serverAt(t *testing.T, h http.Handler) {
	s := httptest.NewServer(h)
	t.Cleanup(s.Close) // it waits for its handlers
	if err := SetServer(s.URL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetServer("") })
}

func collect(ctx context.Context, req tick, max int, opts ...StreamOption) (got []int, err error) {
	for v, e := range ticks(ctx, req, opts...) {
		if e != nil {
			return got, e
		}
		if got = append(got, v); len(got) == max {
			break
		}
	}
	return got, nil
}

// Heartbeats keep a quiet stream open past the client's patience.
func TestStreamHeartbeat(t *testing.T) {
	quick(t, 20*time.Millisecond, 400*time.Millisecond)
	serverAt(t, Handler())
	if got, err := collect(t.Context(), tick{Quiet: 900 * time.Millisecond, Events: 1}, 0); !slices.Equal(got, []int{0}) || err != nil {
		t.Errorf("%v, %v", got, err)
	}
}

// A server that says nothing is lost, and so is a connection that is cut. The
// time that the loop itself takes is not the server's.
func TestStreamIsLost(t *testing.T) {
	quick(t, time.Hour, 100*time.Millisecond)
	for name, h := range map[string]http.HandlerFunc{
		"silent": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", streamType)
			_, _ = w.Write([]byte("{\"event\":7}\n"))
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
		},
		"cut": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", streamType)
			_, _ = w.Write([]byte("{\"event\":7}\n{\"eve"))
			_ = http.NewResponseController(w).Flush()
			panic(http.ErrAbortHandler)
		},
		"ends without its last message": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", streamType)
			_, _ = w.Write([]byte("{\"event\":7}\n"))
		},
	} {
		serverAt(t, h)
		got, err := []int(nil), error(nil)
		for v, e := range ticks(t.Context(), tick{}) {
			if err = e; e != nil {
				break
			}
			got = append(got, v)
			time.Sleep(200 * time.Millisecond) // more than its patience
		}
		if !slices.Equal(got, []int{7}) || !errors.Is(err, Unavailable) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}

var (
	guarded    = Stream[None, int]("streamtest.guarded")
	guardTakes time.Duration
)

func init() {
	Use("streamtest.guarded", func(ctx context.Context, _ string, next func(context.Context) error) error {
		time.Sleep(guardTakes)
		if err := SetCookie(ctx, &http.Cookie{Name: "a", Value: "b"}); err != nil {
			return err
		}
		return Unauthorized
	})
	guarded.Handle(func(context.Context, None, func(int) error) error { return nil })
}

// A middleware that takes long decides before the answer begins, unless the
// client gave up.
func TestStreamSlowMiddleware(t *testing.T) {
	for takes, want := range map[time.Duration]error{35 * time.Second: Unauthorized, time.Minute: Unavailable} {
		inBubble(t, Handler(), func(t *testing.T, _ *memNet) {
			guardTakes = takes
			for _, err := range guarded(t.Context(), None{}) {
				if !errors.Is(err, want) {
					t.Errorf("a middleware of %v: %v, want %v", takes, err, want)
				}
			}
			time.Sleep(takes)
		})
	}
}

// deafWriter takes the line that opens the stream and the first message, and then
// its connection is closed.
type deafWriter struct {
	http.ResponseWriter
	wrote bool
}

func (w *deafWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *deafWriter) Write(b []byte) (int, error) {
	if w.wrote {
		return 0, net.ErrClosed
	}
	w.wrote = len(b) > 1
	return w.ResponseWriter.Write(b)
}

// Who leaves while a message is written to them is not an error of the server.
func TestStreamLeftInAWrite(t *testing.T) {
	var said bytes.Buffer
	before := slog.Default()
	t.Cleanup(func() { slog.SetDefault(before) })
	slog.SetDefault(slog.New(slog.NewTextHandler(&said, nil)))

	real, served := Handler(), make(chan struct{})
	serverAt(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(served)
		real.ServeHTTP(&deafWriter{ResponseWriter: w}, r)
	}))
	got, err := collect(t.Context(), tick{Events: 3}, 0)
	if !slices.Equal(got, []int{0}) || !errors.Is(err, Unavailable) {
		t.Errorf("%v, %v", got, err)
	}
	<-served
	if said.Len() > 0 {
		t.Errorf("the server logged: %s", &said)
	}
}

func TestReconnect(t *testing.T) {
	var calls atomic.Int32
	real := Handler()
	serverAt(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Type", streamType)
			_, _ = w.Write([]byte("{\"event\":7}\n"))
			_ = http.NewResponseController(w).Flush()
			panic(http.ErrAbortHandler)
		}
		real.ServeHTTP(w, r)
	}))
	var dropped []error
	got, err := collect(t.Context(), tick{Events: 2}, 0, Reconnect(func(err error) { dropped = append(dropped, err) }))
	if !slices.Equal(got, []int{7, 0, 1}) || err != nil || len(dropped) != 1 || !errors.Is(dropped[0], Unavailable) {
		t.Errorf("%v, %v, dropped %v", got, err, dropped)
	}

	// Leaving while it waits to call again.
	calls.Store(0)
	ctx, cancel := context.WithCancel(t.Context())
	start := time.Now()
	if got, err := collect(ctx, tick{}, 0, Reconnect(func(error) { cancel() })); len(got) != 1 || err != nil || time.Since(start) > 400*time.Millisecond {
		t.Errorf("%v, %v after %v", got, err, time.Since(start))
	}
}

// A server that takes a call and never answers is called less and less often.
func TestReconnectToASilentServer(t *testing.T) {
	quietLog(t)
	for name, call := range map[string]func(context.Context, StreamOption) error{
		"stream": func(ctx context.Context, o StreamOption) error {
			_, err := collect(ctx, tick{}, 0, o)
			return err
		},
		"socket": func(ctx context.Context, o StreamOption) error { return talk(ctx, hello{}, nothing, o) },
	} {
		inBubble(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body) // or the server does not see that the client left
			<-r.Context().Done()
		}), func(t *testing.T, _ *memNet) {
			ctx, cancel := context.WithCancel(t.Context())
			var lost []time.Time
			_ = call(ctx, Reconnect(func(error) {
				if lost = append(lost, time.Now()); len(lost) == 6 {
					cancel()
				}
			}))
			if waited := lost[5].Sub(lost[4]) - silence; waited < 8*time.Second {
				t.Errorf("%s: the fifth wait is %v", name, waited)
			}
		})
	}
}

func TestBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := backoff{first: time.Second, max: 30 * time.Second}
		for _, most := range []time.Duration{1, 2, 4, 8, 16, 30, 30} {
			most *= time.Second
			start := time.Now()
			if !b.sleep(t.Context()) {
				t.Fatal("it does not wait")
			}
			if d := time.Since(start); d < most/2 || d > most {
				t.Errorf("it waited %v, want up to %v", d, most)
			}
		}
		b.reset()
		start := time.Now()
		b.sleep(t.Context())
		if d := time.Since(start); d > time.Second {
			t.Errorf("after a reset it waited %v", d)
		}
	})
}

// A server that stops ends its streams, whose clients see it as a lost
// connection, and the calls in progress.
func TestServeStops(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := SetServer("http://" + l.Addr().String()); err != nil {
		t.Fatal(err)
	}
	defer SetServer("")
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	served := make(chan error, 1)
	go func() { served <- serve(ctx, l, Handler()) }()

	calling := make(chan error, 1)
	go func() { _, err := slowQuery(t.Context(), None{}); calling <- err }()
	var last error
	for _, err := range ticks(t.Context(), tick{}) {
		if last = err; err == nil {
			<-slowBegan
			stop()
		}
	}
	if !errors.Is(last, Unavailable) || !strings.Contains(last.Error(), "restarting") {
		t.Errorf("the stream ends with %v", last)
	}
	if err := <-calling; err != nil {
		t.Errorf("the call in progress: %v", err)
	}
	select {
	case err := <-served:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the server does not stop")
	}
}

var (
	slowQuery = Query[None, int]("streamtest.slow")
	slowBegan = make(chan bool)
)

func init() {
	slowQuery.Handle(func(context.Context, None) (int, error) {
		slowBegan <- true
		time.Sleep(200 * time.Millisecond)
		return 1, nil
	})
}
