package web

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/wire"
)

// The protocol, the same for the browser and a desktop client:
//
//	GET  <base>_tela/fn/<name>?q=<JSON>   a Query whose request fits in a URL
//	POST <base>_tela/fn/<name>            anything else; the JSON in the body
//
// and a Socket as socket.go says.
//
// An answer is the JSON of the result with status 200, or of an Error with the
// status of its code. A stream is a line of JSON per message, {"event": ...},
// a last {"end": true} or {"error": ...}, and an empty line now and then: the
// first one once the middleware let the caller in, before the handler runs.

// funcPath is where Handler serves the functions, under the base path.
const funcPath = "_tela/fn/"

// maxQuery is how long the q of a GET may be. Servers and proxies take 8 KB for
// the first line and the headers, cookies included.
const maxQuery = 2000

const jsonType = "application/json"
const streamType = "application/x-ndjson"

// heartbeat is how often a quiet stream sends an empty line; a client that hears
// nothing for silence takes the connection for lost. (Variables for the tests.)
var (
	heartbeat = 15 * time.Second
	silence   = 40 * time.Second
)

// message is one line of a stream.
type message struct {
	Event raw    `json:"event"`
	Error *Error `json:"error,omitempty"`
	End   bool   `json:"end,omitzero"`
}

// raw is a value encoded already.
type raw []byte

func (r raw) MarshalJSON() ([]byte, error) { return r, nil }
func (r *raw) UnmarshalJSON(b []byte) error {
	*r = append(raw(nil), b...)
	return nil
}

// server is what SetServer set.
var server atomic.Pointer[serverConfig]

type serverConfig struct {
	base   string // ends in a slash
	client any    // *http.Client, where there is one (client_http.go)
	memory bool   // CookiesInMemory
}

// serving: the program is the server that Main runs, which answers its own
// functions: SetServer is of the desktop app in the same main.
var serving atomic.Bool

// theServer returns what SetServer set, nil for nothing or in a server of Main.
func theServer() *serverConfig {
	if serving.Load() {
		return nil
	}
	return server.Load()
}

// ServerOption configures [SetServer].
type ServerOption func(*serverConfig)

// CookiesInMemory makes a desktop client keep the server's cookies until it
// ends and no longer, so that who uses it signs in again at each start: an app
// for a shared computer. In a browser the cookies are the browser's, and this
// says nothing.
func CookiesInMemory() ServerOption { return func(s *serverConfig) { s.memory = true } }

// SetServer makes the calls of this program go to a server: the client of an
// app whose data is elsewhere. rawURL is where its [Handler] is, with the base
// path if it has one: "https://notes.example.com" or
// "https://example.com/notes/". Use https; a session's cookies go there.
//
// A desktop client keeps the cookies of that origin between runs, so that who
// signed in stays signed in: in a file of [desktop.DataDir] that only the user
// can read, never sent to another origin. It is not encrypted, as a browser's
// is not on every system. As a browser does, it forgets a cookie when it
// expires or the server deletes it, and keeps one without an expiry only until
// the program ends ([Sessions] sets an expiry). [CookiesInMemory] keeps none,
// and so does a test binary without TELA_DESKTOP_DIR. Set App.AppID: it names
// the folder.
//
// Set it in main, or when the user says which server is theirs. It wins over
// the handlers that the program has itself; "" goes back to them. In a browser
// it is only for a page that another server gives, which must name that page's
// origin in [TrustOrigins]: by default the calls go where the page came from. A
// server that [Main] runs ignores it and answers itself, so that one main can
// say it for the desktop app.
//
// A handler that calls the functions of another server does it as the program,
// not as its visitor: no cookie of the visitor goes with the call, and none that
// comes back is kept. Give the other server what it needs in the request.
func SetServer(rawURL string, opts ...ServerOption) error {
	if rawURL == "" {
		server.Store(nil)
		return nil
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("web.SetServer(%q): it is not the URL of a server; write it whole, such as \"https://notes.example.com\"", rawURL)
	}
	if u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return fmt.Errorf("web.SetServer(%q): a server's URL has a scheme, a host and a base path only", rawURL)
	}
	s := &serverConfig{base: strings.TrimSuffix(u.String(), "/") + "/"}
	for _, o := range opts {
		o(s)
	}
	server.Store(s)
	return nil
}

// request and response are what the transports take and give (transport, in
// client_js.go and client_http.go).
type request struct {
	method  string
	url     string
	headers map[string]string
	body    []byte
	stream  io.Reader // in place of body, for Fetch
	// cache is the cache mode of fetch: "" for the browser's own rules,
	// "no-cache" to ask the server regardless of an age.
	cache string
	// call: it is a call of a function, not a Fetch.
	call bool
	// lasts: it goes on after its answer began, as a Stream or a Socket.
	lasts bool
}

type response struct {
	status int
	header func(name string) string
	body   io.ReadCloser
}

// remote calls a Query or a Mutation on the server at base.
func (d *decl) remote(ctx context.Context, base string, body []byte, fresh bool) ([]byte, error) {
	r := request{method: "POST", url: base + funcPath + d.name, headers: map[string]string{"Accept": jsonType}, call: true}
	if d.kind == kindQuery {
		if q := url.QueryEscape(string(body)); len(q) <= maxQuery {
			r.method = "GET"
			if s := string(body); s != "{}" && s != "null" {
				r.url += "?q=" + q
			}
		}
		if fresh && d.maxAge > 0 {
			r.cache = "no-cache"
		}
	}
	if r.method == "POST" {
		r.body = body
		r.headers["Content-Type"] = jsonType
	}
	wait := backoff{first: 300 * time.Millisecond, max: 2 * time.Second}
	for try := 0; ; try++ {
		out, err := d.once(ctx, &r)
		// Only what changes nothing is sent again, and only when nobody
		// answered.
		if err == nil || d.kind != kindQuery || try == 2 || !errors.Is(err, Unavailable) || !wait.sleep(ctx) {
			return out, err
		}
	}
}

// grace is what a client waits for over the function's own limit: the server
// has the first word on it.
const grace = 10 * time.Second

func (d *decl) once(ctx context.Context, r *request) ([]byte, error) {
	if d.timeout > 0 {
		c, cancel := context.WithTimeout(ctx, d.timeout+grace)
		defer cancel()
		ctx = c
	}
	resp, err := transport(ctx, r)
	if err != nil {
		return nil, failed(ctx, err)
	}
	defer resp.body.Close()
	if err := d.answered(ctx, resp, r, jsonType); err != nil {
		return nil, err
	}
	out, err := readAll(resp)
	if err != nil {
		return nil, failed(ctx, err)
	}
	return out, nil
}

// failed is the error of a request that got no answer, or not all of it.
func failed(ctx context.Context, err error) error {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return &Error{Code: TimedOut, Message: TimedOut.Error()}
	case ctx.Err() != nil:
		return ctx.Err()
	}
	return unreached(ctx, err)
}

// unreached is an Unavailable error for want of an answer.
func unreached(ctx context.Context, cause error) error {
	// "connection refused", "Failed to fetch": of no use to a user.
	return remoteErrorOf(ctx, Unavailable, cause, core.DevNow())
}

// remoteError is a failure to talk to a server. The *Error in its chain, which
// goes to whoever called a handler, says no more than its code: the cause may
// name computers and paths that are nobody's business.
type remoteError struct {
	e     *Error
	cause error
	says  bool // Error has the cause too
}

// remoteErrorOf says the cause to the user of this program, if tell; in a
// handler, or in a page that a server makes, it goes to the log.
func remoteErrorOf(ctx context.Context, code Code, cause error, tell bool) error {
	if answering(ctx) {
		tell = false
		logWarn("web: "+code.Error(), "error", cause)
	}
	return &remoteError{&Error{Code: code, Message: code.Error()}, cause, tell}
}

func (r *remoteError) Error() string {
	if r.says {
		return r.e.Error() + " (" + r.cause.Error() + ")"
	}
	return r.e.Error()
}

func (r *remoteError) Unwrap() []error { return []error{r.e, r.cause} }

// answered returns the error that an answer is, nil for a result of type want.
func (d *decl) answered(ctx context.Context, resp *response, r *request, want string) error {
	ctype, _, _ := strings.Cut(resp.header("Content-Type"), ";")
	if resp.status == 200 && ctype == want {
		return nil
	}
	if ctype == jsonType {
		// The start is enough for an error, and a server that is not ours could
		// send any amount.
		b, _ := io.ReadAll(io.LimitReader(resp.body, 1<<20))
		e := new(Error)
		if wire.Unmarshal(b, e) == nil && e.Code != "" {
			return e
		}
	}
	code := codeOfStatus(resp.status)
	if code == TimedOut && d.kind.lasts() {
		// Of a gateway whose server does not answer, as in a restart: a Stream
		// and a Socket have no limit of their own.
		code = Unavailable
	}
	where, _, _ := strings.Cut(r.url, "?")
	var cause error
	switch {
	case resp.status >= 300 && resp.status < 400:
		cause = fmt.Errorf("%s sends to another URL, %s; give the final one to web.SetServer", where, resp.header("Location"))
	case resp.status < 300:
		cause = fmt.Errorf("%s answered %q and not a result: web.Handler does not serve that URL", where, ctype)
	case code == Unimplemented:
		cause = fmt.Errorf("%s answered %d: web.Handler does not serve that URL", where, resp.status)
	default:
		return &Error{Code: code, Message: code.Error()}
	}
	return remoteErrorOf(ctx, Unimplemented, cause, true)
}

// remoteStream listens to a Stream of the server at base until it ends (nil),
// got returns an error, which it returns, or the connection is lost. opened is
// told that the server let it in.
func (d *decl) remoteStream(ctx context.Context, base string, body []byte, opened func(), got func([]byte) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// A computer that slept, or a network that went, says nothing: the
	// heartbeats stop.
	var quiet atomic.Bool
	watch := time.AfterFunc(silence, func() { quiet.Store(true); cancel() })
	defer watch.Stop()
	lost := func(err error) error {
		if quiet.Load() {
			return unreached(ctx, errors.New("the server went silent"))
		}
		return failed(ctx, err)
	}

	r := request{method: "POST", url: base + funcPath + d.name, body: body, call: true, lasts: true,
		headers: map[string]string{"Accept": streamType, "Content-Type": jsonType}}
	resp, err := transport(ctx, &r)
	if err != nil {
		return lost(err)
	}
	defer resp.body.Close()
	if err := d.answered(ctx, resp, &r, streamType); err != nil {
		return err
	}
	opened()
	lines := bufio.NewReaderSize(resp.body, 4096)
	for {
		line, err := lines.ReadBytes('\n')
		if err != nil {
			return lost(err) // an end without its message is a cut
		}
		watch.Reset(silence)
		if line = bytes.TrimSpace(line); len(line) == 0 {
			continue
		}
		var m message
		if err := wire.Unmarshal(line, &m); err != nil {
			return fmt.Errorf("web: %s: the stream cannot be read: %w", d.name, err)
		}
		switch {
		case m.Error != nil:
			return m.Error
		case m.End:
			return nil
		}
		if m.Event == nil {
			m.Event = raw("null") // an event that is nil
		}
		// The time that the loop's body takes is not the server's silence.
		watch.Stop()
		if err := got(m.Event); err != nil {
			return err
		}
		watch.Reset(silence)
	}
}

// backoff waits longer after each failure, with some chance in it, so that the
// clients of a server that comes back do not all arrive at once.
type backoff struct {
	first, max, next time.Duration
}

func (b *backoff) reset() { b.next = 0 }

// sleep waits, and reports whether ctx is still wanted.
func (b *backoff) sleep(ctx context.Context) bool {
	if b.next == 0 {
		b.next = b.first
	}
	d := b.next/2 + rand.N(b.next/2+1)
	b.next = min(b.next*2, b.max)
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
