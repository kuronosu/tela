package ws

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// tape is a connection that has its bytes already, given in pieces of one size,
// and keeps what is written.
type tape struct {
	mu    sync.Mutex
	in    []byte
	piece int
	out   bytes.Buffer
}

func (t *tape) Read(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.in) == 0 {
		return 0, io.EOF
	}
	n := copy(p, t.in[:min(t.piece, len(t.in))])
	t.in = t.in[n:]
	return n, nil
}

func (t *tape) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.out.Write(p)
}

func (t *tape) Close() error { return nil }

func (t *tape) wrote() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return bytes.Clone(t.out.Bytes())
}

// all reads in until its end.
func all(in []byte, piece int, o Options) (msgs []string, wrote []byte, err error) {
	t := &tape{in: in, piece: piece}
	c := New(t, bufio.NewReader(t), o)
	defer func() { c.Drop(); wrote = t.wrote() }()
	for {
		b, err := c.Read()
		if err != nil {
			return msgs, nil, err
		}
		msgs = append(msgs, string(b))
	}
}

func unhex(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		panic(err)
	}
	return b
}

// The examples of RFC 6455, 5.7, and of its handshake, 1.3.
func TestExamplesOfTheRFC(t *testing.T) {
	const hello = "48656c6c6f"
	for in, client := range map[string]bool{
		"81 05 " + hello:                       true,
		"81 85 37 fa 21 3d 7f 9f 4d 51 58":     false,
		"01 03 48 65 6c 80 02 6c 6f":           true,
		"01 03 48 65 6c 89 00 80 02 6c 6f":     true, // with a ping between
		"8a 05 " + hello + " 81 05 " + hello:   true, // a pong nobody asked for
		"01 00 00 00 00 05 " + hello + "80 00": true, // empty parts
	} {
		for _, piece := range []int{1, 2, 3, 100} {
			got, _, err := all(unhex(in), piece, Options{Client: client, Limit: 5})
			if len(got) != 1 || got[0] != "Hello" || err != io.EOF {
				t.Errorf("%s by %d: %q, %v", in, piece, got, err)
			}
		}
	}
	if got := accept("dGhlIHNhbXBsZSBub25jZQ=="); got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Errorf("the answer to the key is %s", got)
	}
	for n, head := range map[int]string{5: "81 05", 125: "81 7d", 126: "81 7e 00 7e", 256: "81 7e 01 00", 65535: "81 7e ff ff", 65536: "81 7f 00 00 00 00 00 01 00 00"} {
		if got := appendFrame(nil, final|opText, make([]byte, n), false); !bytes.HasPrefix(got, unhex(head)) || len(got) != n+len(unhex(head)) {
			t.Errorf("%d bytes start with % x", n, got[:10])
		}
		for _, masked := range []bool{true, false} {
			msg := strings.Repeat("é", n/2) + strings.Repeat("x", n%2)
			b := appendFrame([]byte{}, final|opText, []byte(msg), masked)
			if got, _, err := all(b, 1000, Options{Client: !masked, Limit: int64(n)}); len(got) != 1 || got[0] != msg || err != io.EOF {
				t.Errorf("%d bytes, masked %v: %d messages, %v", n, masked, len(got), err)
			}
		}
	}
}

// What breaks the protocol, a limit or UTF-8, as a client gets it.
func TestViolations(t *testing.T) {
	for in, code := range map[string]int{
		"c1 00":                    ProtocolError, // a reserved bit
		"91 00":                    ProtocolError,
		"83 00":                    ProtocolError, // unknown kinds
		"8b 00":                    ProtocolError,
		"81 80 00 00 00 00":        ProtocolError, // a server that masks
		"09 00":                    ProtocolError, // a control frame in parts
		"89 7e 00 7e":              ProtocolError, // a long one
		"80 00":                    ProtocolError, // the rest of nothing
		"01 00 81 00":              ProtocolError, // a message in another
		"81 7e 00 7d":              ProtocolError, // lengths that are longer than they need
		"81 7f 00000000 0000ffff":  ProtocolError,
		"81 7f 80000000 00000000":  ProtocolError,
		"82 00":                    Unsupported,
		"81 02 c3 28":              BadData,
		"01 01 c3 80 01 28":        BadData,
		"81 0b":                    TooLarge,
		"81 7f 7fffffff ffffffff":  TooLarge,
		"01 06 414141414141 80 05": TooLarge,
		"88 01 03":                 ProtocolError,
		"88 02 03 ed":              ProtocolError, // 1005
		"88 02 00 00":              ProtocolError,
		"88 04 03 e8 c3 28":        BadData,
	} {
		_, _, err := all(unhex(in), 3, Options{Client: true, Limit: 10})
		if v, ok := errors.AsType[*Violation](err); !ok || v.Code != code {
			t.Errorf("%s: %v, want the code %d", in, err, code)
		}
	}
	// A client that does not mask.
	if _, _, err := all(unhex("81 05 48656c6c6f"), 3, Options{Limit: 10}); !strings.Contains(fmt.Sprint(err), "a client masks") {
		t.Error(err)
	}
}

func TestClose(t *testing.T) {
	for in, code := range map[string]int{
		"88 00":                         NoCode,
		"88 02 03 e8":                   Normal,
		"88 05 03 e9 62 79 65":          GoingAway,
		"88 02 0f a0":                   4000,
		"01 01 41 88 02 03 e8 80 01 42": Normal, // in a message
	} {
		_, wrote, err := all(unhex(in), 100, Options{Client: true, Limit: 10})
		// The client masks its answer.
		s := &tape{in: wrote, piece: 100}
		c := New(s, bufio.NewReader(s), Options{Limit: 10})
		_, back := c.Read()
		c.Drop()
		a, ok := errors.AsType[*Closed](err)
		b, ok2 := errors.AsType[*Closed](back)
		if !ok || !ok2 || a.Code != code || b.Code != code {
			t.Errorf("%s: %v, answered with %v", in, err, back)
		}
	}
}

// A length is not believed: memory comes with the bytes.
func TestLengthIsNotBelieved(t *testing.T) {
	var before, after runtime.MemStats
	in := append(unhex("81 7f 00000000 40000000"), make([]byte, 100)...)
	runtime.ReadMemStats(&before)
	_, _, err := all(in, 1000, Options{Client: true, Limit: 1 << 30})
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; err != io.EOF || n > 1<<20 {
		t.Errorf("%d bytes for 100 of a message, %v", n, err)
	}
}

// pair returns two ends of a connection in memory, which takes nothing that is
// not read.
func pair(client, server Options) (c, s *Conn) {
	a, b := net.Pipe()
	client.Client = true
	return New(a, bufio.NewReader(a), client), New(b, bufio.NewReader(b), server)
}

func TestSilence(t *testing.T) {
	o := Options{Ping: 15 * time.Second, Silence: 40 * time.Second, Stall: time.Minute, Limit: 10}
	synctest.Test(t, func(t *testing.T) {
		// Two ends that are there stay, for a day.
		c, s := pair(Options{Silence: 40 * time.Second, Limit: -1}, o)
		ends := make(chan error, 2)
		for _, e := range []*Conn{c, s} {
			go func() {
				for {
					if _, err := e.Read(); err != nil {
						ends <- err
						return
					}
				}
			}()
		}
		time.Sleep(24 * time.Hour)
		select {
		case err := <-ends:
			t.Errorf("it ended: %v", err)
		default:
		}
		c.Drop()
		s.Drop()
		<-ends
		<-ends
	})
	synctest.Test(t, func(t *testing.T) {
		// A client that takes what comes and says nothing.
		a, b := net.Pipe()
		go io.Copy(io.Discard, a)
		s := New(b, bufio.NewReader(b), o)
		begin := time.Now()
		if _, err := s.Read(); err != ErrSilent || time.Since(begin) > time.Minute {
			t.Errorf("%v after %v", err, time.Since(begin))
		}
		s.Drop()
		a.Close()
	})
	synctest.Test(t, func(t *testing.T) {
		// One that takes nothing: the write ends, and the reading says why.
		_, b := net.Pipe()
		s := New(b, bufio.NewReader(b), o)
		wrote := make(chan error)
		begin := time.Now()
		go func() { wrote <- s.Write([]byte("hello")) }()
		if _, err := s.Read(); err != ErrSilent || time.Since(begin) > time.Minute {
			t.Errorf("%v after %v", err, time.Since(begin))
		}
		if err := <-wrote; err == nil {
			t.Error("the write ended well")
		}
		if err := s.Write([]byte("x")); err == nil {
			t.Error("a write after a failed one ended well")
		}
		s.Drop()
	})
	synctest.Test(t, func(t *testing.T) {
		// The time between two reads is not the other side's.
		c, s := pair(Options{Limit: -1}, o)
		go func() {
			_ = c.Write([]byte("a"))
			for {
				if _, err := c.Read(); err != nil {
					return
				}
			}
		}()
		if b, err := s.Read(); string(b) != "a" || err != nil {
			t.Fatal(string(b), err)
		}
		time.Sleep(10 * time.Minute)
		go func() { _ = c.Write([]byte("b")) }()
		if b, err := s.Read(); string(b) != "b" || err != nil {
			t.Errorf("after a long time: %q, %v", b, err)
		}
		c.Drop()
		s.Drop()
	})
}

// A Read that begins while the time passes is not one that waited for it.
func TestSilenceEndsAsReadBegins(t *testing.T) {
	a, b := net.Pipe()
	s := New(b, bufio.NewReader(b), Options{Limit: 10, Silence: time.Hour})
	defer a.Close()
	defer s.Drop()
	s.heard.Store(-int64(2 * time.Hour))
	// check stops at the lock, between what it looks at and what it does.
	s.mu.Lock()
	checked := make(chan struct{})
	go func() { s.check(); close(checked) }()
	time.Sleep(50 * time.Millisecond)
	read := make(chan error, 1)
	go func() { _, err := s.Read(); read <- err }()
	for !s.reading.Load() {
		time.Sleep(time.Millisecond)
	}
	s.mu.Unlock()
	<-checked
	go func() { _, _ = a.Write([]byte{final | opText, 0x80, 0, 0, 0, 0}) }()
	if err := <-read; err != nil {
		t.Errorf("a Read that had just begun: %v", err)
	}
}

// Many writers at once, on both sides, with pings between.
func TestAtOnce(t *testing.T) {
	c, s := pair(Options{Limit: 1000}, Options{Limit: 1000, Ping: time.Millisecond, Silence: time.Minute})
	defer c.Drop()
	defer s.Drop()
	var all sync.WaitGroup
	for _, e := range []*Conn{c, s} {
		for i := range 4 {
			all.Go(func() {
				for range 200 {
					if err := e.Write(bytes.Repeat([]byte{byte('a' + i)}, 300*i+1)); err != nil {
						t.Error(err)
						return
					}
				}
			})
		}
		all.Go(func() {
			for got := 0; got < 800; {
				b, err := e.Read()
				if err != nil {
					t.Error(err)
					return
				}
				if len(b) == 0 {
					continue
				}
				got++
				if n := int(b[0] - 'a'); len(b) != 300*n+1 || bytes.Count(b, b[:1]) != len(b) {
					t.Errorf("a message of %d %c", len(b), b[0])
				}
			}
		})
	}
	done := make(chan struct{})
	go func() { all.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the two sides wait for each other")
	}
}

func TestHandshake(t *testing.T) {
	good := http.Header{"Connection": {"keep-alive, upgrade"}, "Upgrade": {"WebSocket"}, "Sec-Websocket-Version": {"13"}, "Sec-Websocket-Key": {base64.StdEncoding.EncodeToString(make([]byte, 16))}}
	for name, c := range map[string]struct {
		change func(r *http.Request)
		status int
	}{
		"good":            {func(*http.Request) {}, 0},
		"POST":            {func(r *http.Request) { r.Method = "POST" }, 405},
		"HTTP/1.0":        {func(r *http.Request) { r.ProtoMinor = 0 }, 400},
		"HTTP/2":          {func(r *http.Request) { r.ProtoMajor, r.ProtoMinor = 2, 0 }, 400},
		"no Upgrade":      {func(r *http.Request) { r.Header.Del("Upgrade") }, 426},
		"another Upgrade": {func(r *http.Request) { r.Header.Set("Upgrade", "h2c") }, 426},
		"no Connection":   {func(r *http.Request) { r.Header.Set("Connection", "keep-alive") }, 426},
		"version 8":       {func(r *http.Request) { r.Header.Set("Sec-WebSocket-Version", "8") }, 426},
		"no key":          {func(r *http.Request) { r.Header.Del("Sec-WebSocket-Key") }, 400},
		"a short key":     {func(r *http.Request) { r.Header.Set("Sec-WebSocket-Key", "aaaa") }, 400},
		"two keys":        {func(r *http.Request) { r.Header.Add("Sec-WebSocket-Key", "aaaa") }, 400},
		"a body":          {func(r *http.Request) { r.ContentLength = 3 }, 400},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header = good.Clone()
		c.change(r)
		if status, err := Check(r); status != c.status || (err != nil) != (status != 0) {
			t.Errorf("%s: %d, %v", name, status, err)
		}
	}

	key := NewKey()
	answer := func(k, v string) func(string) string {
		h := http.Header{}
		h.Set("Upgrade", "websocket")
		h.Set("Sec-WebSocket-Accept", accept(key))
		h.Set(k, v)
		return h.Get
	}
	for _, h := range []func(string) string{answer("Upgrade", "h2c"), answer("Sec-WebSocket-Accept", accept("other")), answer("Sec-WebSocket-Extensions", "permessage-deflate")} {
		if _, err := Client(&tape{}, h, key, Options{}); err == nil {
			t.Error("a wrong answer is taken")
		}
	}
	if _, err := Client(io.NopCloser(strings.NewReader("")), answer("X", ""), key, Options{}); err == nil {
		t.Error("a body that cannot be written is taken")
	}
}

// Whatever comes, however it is cut: no panic, no message over the limit, and
// the same result.
func FuzzRead(f *testing.F) {
	for _, s := range []string{"81 05 48656c6c6f", "01 03 48656c 89 00 80 02 6c6f", "88 02 03e8", "81 7e 007e", "81 85 37fa213d 7f9f4d5158", "82 00", "81 7f 7fffffffffffffff"} {
		f.Add(unhex(s), uint8(1), true)
		f.Add(unhex(s), uint8(2), false)
	}
	f.Fuzz(func(t *testing.T, in []byte, piece uint8, client bool) {
		o := Options{Client: client, Limit: 200}
		msgs, _, err := all(in, 1<<20, o)
		again, _, err2 := all(in, int(piece)+1, o)
		if fmt.Sprintf("%q %v", msgs, err) != fmt.Sprintf("%q %v", again, err2) {
			t.Errorf("%q, %v whole, and %q, %v by %d", msgs, err, again, err2, piece)
		}
		for _, m := range msgs {
			if len(m) > 200 {
				t.Errorf("a message of %d bytes", len(m))
			}
		}
		if v, ok := errors.AsType[*Violation](err); ok && v.Code < 1000 {
			t.Errorf("a violation without a code: %v", v)
		}
	})
}
