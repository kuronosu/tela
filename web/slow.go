//go:build !js

package web

import (
	"errors"
	"io"
	"net/http"
	"time"
)

// Clients that are slow, and those that stopped: a connection whose other end
// neither sends nor takes anything would be held for good, whatever the limits
// of the http.Server, whose ReadTimeout and WriteTimeout are of a whole request
// and would cut a stream or a large file.

// slowTime is how long the server waits for a client to send some of its
// request, or to take some of the answer (nginx's client_body_timeout and
// send_timeout). (A variable for the tests.)
var slowTime = time.Minute

// slowRate is how many bytes a second pay for more: one byte a minute would
// hold a connection for years (the limit of ASP.NET's Kestrel).
const slowRate = 240

// pace is how a client did.
type pace struct {
	waited time.Duration // only what the server spent waiting for it
	moved  int64
}

// limit is when the next wait ends.
func (p *pace) limit() time.Time {
	d := min(slowTime, slowTime+time.Duration(p.moved/slowRate)*time.Second-p.waited)
	return time.Now().Add(max(d, 0))
}

func (p *pace) took(since time.Time, n int) {
	p.waited += time.Since(since)
	p.moved += int64(n)
}

// clientBody is the body of a request, with a limit for each part of it.
type clientBody struct {
	io.ReadCloser
	rc *http.ResponseController
	p  pace
	// err is how it ended. The deadline stays after a failure: net/http reads
	// what is left of a body before it answers.
	err error
}

// limitBody returns r with a limit on its body. It counts from now, also when
// nobody reads it.
func limitBody(w http.ResponseWriter, r *http.Request) *http.Request {
	if r.Body == nil || r.Body == http.NoBody {
		return r // a deadline would end the request of a slow handler
	}
	b := &clientBody{ReadCloser: r.Body, rc: http.NewResponseController(w)}
	_ = b.rc.SetReadDeadline(b.p.limit()) // a writer without deadlines has no slow client either
	r = r.WithContext(r.Context())
	r.Body = b
	return r
}

func (b *clientBody) Read(buf []byte) (int, error) {
	if b.err != nil {
		return 0, b.err
	}
	begin := time.Now()
	_ = b.rc.SetReadDeadline(b.p.limit())
	n, err := b.ReadCloser.Read(buf)
	b.p.took(begin, n)
	if b.err = err; errors.Is(err, io.EOF) {
		// From here on the server only listens for the client to leave.
		_ = b.rc.SetReadDeadline(time.Time{})
	}
	return n, err
}

// clientWriter is the answer to a request, with a limit for each part of it.
// net/http takes the last one away when the request ends.
type clientWriter struct {
	http.ResponseWriter
	rc    *http.ResponseController
	body  *clientBody // nil without one
	begun bool
	p     pace
}

// limitWriter returns w for the answer to r, a request of limitBody.
func limitWriter(w http.ResponseWriter, r *http.Request) *clientWriter {
	b, _ := r.Body.(*clientBody)
	return &clientWriter{ResponseWriter: w, rc: http.NewResponseController(w), body: b}
}

// Unwrap is for http.ResponseController.
func (w *clientWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *clientWriter) WriteHeader(status int) {
	if !w.begun && w.body != nil && w.body.err == nil {
		// net/http reads a body that nobody did, before it sends anything: in
		// less than the time to write, or the answer would be lost.
		_ = w.rc.SetReadDeadline(time.Now().Add(slowTime / 2))
	}
	w.begun = true
	_ = w.rc.SetWriteDeadline(w.p.limit())
	w.ResponseWriter.WriteHeader(status)
}

func (w *clientWriter) Write(b []byte) (n int, err error) {
	if !w.begun {
		w.WriteHeader(http.StatusOK)
	}
	for {
		part := b[n:min(n+32<<10, len(b))]
		begin := time.Now()
		_ = w.rc.SetWriteDeadline(w.p.limit())
		m, err := w.ResponseWriter.Write(part)
		w.p.took(begin, m)
		if n += m; err != nil || n >= len(b) {
			return n, err
		}
	}
}
