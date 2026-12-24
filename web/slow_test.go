//go:build !js

package web

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
)

var (
	slowEcho = Mutation[string, int]("slow.echo", MaxRequest(1<<20))
	slowBig  = Query[int, string]("slow.big")
	slowWork = Mutation[int, string]("slow.work")
)

func init() {
	slowEcho.Handle(func(_ context.Context, s string) (int, error) { return len(s), nil })
	slowBig.Handle(func(_ context.Context, n int) (string, error) { return strings.Repeat("x", n), nil })
	slowWork.Handle(func(ctx context.Context, ms int) (string, error) {
		select {
		case <-time.After(time.Duration(ms) * time.Millisecond):
			return "done", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	})
}

// A client that stops in the middle of a request, or of its answer, does not
// hold its connection; one that is slow gets its answer, and what takes the
// server long is not the client's fault.
func TestSlowClients(t *testing.T) {
	before := slowTime
	slowTime = time.Second
	t.Cleanup(func() { slowTime = before }) // once the subtests are over

	const big = 32 << 20 // more than the buffers of a connection
	site := fstest.MapFS{
		"index.html": {Data: []byte("<!DOCTYPE html><title>Slow</title>")},
		"big.bin":    {Data: bytes.Repeat([]byte{'x'}, big)},
	}
	hook := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			http.Error(w, "cut", http.StatusBadRequest)
		}
	})
	inner := Handler(Site(site), Pages(tela.App{Root: h.P(h.Text("a page"))}), Handle("POST /hook", hook))
	ended := map[string]chan bool{"a file": make(chan bool, 1), "a result": make(chan bool, 1)}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	over := make(chan error, 1)
	go func() {
		over <- serve(ctx, l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			inner.ServeHTTP(w, r)
			if c := ended[r.Header.Get("X-Test")]; c != nil {
				c <- true
			}
		}))
	}()
	t.Cleanup(func() {
		stop()
		if err := <-over; err != nil {
			t.Error(err)
		}
	})
	dial := func(t *testing.T, request string) net.Conn {
		c, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		_ = c.SetDeadline(time.Now().Add(20 * time.Second))
		if _, err := io.WriteString(c, request+"\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		return c
	}
	const length = " HTTP/1.1\r\nHost: localhost\r\nContent-Type: application/json\r\nContent-Length: 1000"

	for what, status := range map[string]int{
		"POST /_tela/fn/slow.echo": 400, "POST /_tela/fn/slow.nothing": 404, "POST /": 405, "POST /?form": 400, "GET /": 200, "GET /index.html": 200, "POST /hook": 400,
	} {
		for _, trickles := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s trickles=%v", what, trickles), func(t *testing.T) {
				t.Parallel()
				request := what + length
				if strings.HasSuffix(what, "?form") {
					request = strings.Replace(request, "json", "x-www-form-urlencoded\r\nOrigin: http://localhost", 1)
				}
				c := dial(t, request)
				if trickles {
					go func() {
						for range 900 {
							if _, err := io.WriteString(c, "x"); err != nil {
								return
							}
							time.Sleep(30 * time.Millisecond)
						}
					}()
				}
				b, err := io.ReadAll(c) // until the server closes the connection
				if n, isNet := err.(net.Error); isNet && n.Timeout() || !bytes.HasPrefix(b, fmt.Appendf(nil, "HTTP/1.1 %d ", status)) {
					t.Errorf("it ends with %v and %.200q", err, b)
				}
			})
		}
	}
	for what, line := range map[string]string{"a file": "GET /big.bin", "a result": fmt.Sprintf("GET /_tela/fn/slow.big?q=%d", big)} {
		t.Run(what+" that is not taken", func(t *testing.T) {
			t.Parallel()
			c := dial(t, line+" HTTP/1.1\r\nHost: localhost\r\nX-Test: "+what)
			_ = c.(*net.TCPConn).SetReadBuffer(4 << 10)
			select {
			case <-ended[what]:
			case <-time.After(15 * time.Second):
				t.Error("the server waits for the client")
			}
		})
		t.Run(what+" that is taken slowly", func(t *testing.T) {
			t.Parallel()
			c := dial(t, line+" HTTP/1.1\r\nHost: localhost\r\nConnection: close")
			got, buf := 0, make([]byte, 1<<20)
			r := bufio.NewReader(c)
			for {
				n, err := io.ReadFull(r, buf)
				if got += n; err != nil {
					break
				}
				time.Sleep(60 * time.Millisecond)
			}
			if got < big {
				t.Errorf("only %d bytes came", got)
			}
		})
	}
	t.Run("a request that comes slowly", func(t *testing.T) {
		t.Parallel()
		c := dial(t, strings.Replace("POST /_tela/fn/slow.echo"+length, "1000", "20002", 1))
		body := `"` + strings.Repeat("x", 20000) + `"`
		for len(body) > 0 {
			n := min(1000, len(body))
			if _, err := io.WriteString(c, body[:n]); err != nil {
				t.Fatal(err)
			}
			body = body[n:]
			time.Sleep(100 * time.Millisecond)
		}
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := io.ReadAll(resp.Body); resp.StatusCode != 200 || string(b) != "20000" {
			t.Errorf("%d %s", resp.StatusCode, b)
		}
	})
	t.Run("a function that takes long", func(t *testing.T) {
		t.Parallel()
		client := &http.Client{Transport: &http.Transport{MaxConnsPerHost: 1}} // the next request goes in the same connection
		defer client.CloseIdleConnections()
		for range 2 {
			resp, err := client.Post("http://"+l.Addr().String()+"/_tela/fn/slow.work", jsonType, strings.NewReader("1800"))
			if err != nil {
				t.Fatal(err)
			}
			if b, _ := io.ReadAll(resp.Body); resp.StatusCode != 200 || string(b) != `"done"` {
				t.Errorf("%d %s", resp.StatusCode, b)
			}
			resp.Body.Close()
		}
	})
	t.Run("a stream that is quiet", func(t *testing.T) {
		t.Parallel()
		c := dial(t, strings.Replace("POST /_tela/fn/streamtest.ticks"+length+"\r\nConnection: close", "1000", "31", 1))
		fmt.Fprintf(c, "%-31s", `{"Quiet":1800000000,"Events":2}`)
		b, err := io.ReadAll(c)
		if err != nil || !strings.Contains(string(b), `{"event":1}`) || !strings.Contains(string(b), `{"end":true}`) {
			t.Errorf("%v, %q", err, b)
		}
	})
}
