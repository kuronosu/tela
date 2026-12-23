package ws

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// handshakeTime is how long the answer of a handshake may take to be sent.
const handshakeTime = 10 * time.Second

// Asked reports whether r asks for a WebSocket, rightly or not.
func Asked(r *http.Request) bool { return has(r.Header, "Upgrade", "websocket") }

// Check returns what is wrong with a request for a WebSocket, and the status to
// refuse it with.
func Check(r *http.Request) (status int, err error) {
	key, _ := base64.StdEncoding.DecodeString(r.Header.Get("Sec-WebSocket-Key"))
	switch {
	case r.ProtoMajor != 1 || r.ProtoMinor < 1:
		return http.StatusBadRequest, fmt.Errorf("a WebSocket opens over HTTP/1.1, and not over %s", r.Proto)
	case r.Method != http.MethodGet:
		return http.StatusMethodNotAllowed, errors.New("a WebSocket opens with GET")
	case !Asked(r) || !has(r.Header, "Connection", "Upgrade"):
		return http.StatusUpgradeRequired, errors.New("the request does not ask for a WebSocket")
	case r.Header.Get("Sec-WebSocket-Version") != "13":
		return http.StatusUpgradeRequired, errors.New("the version of WebSocket is not 13")
	case len(r.Header["Sec-Websocket-Key"]) != 1 || len(key) != 16:
		return http.StatusBadRequest, errors.New("the Sec-WebSocket-Key is not 16 bytes in base64")
	case r.ContentLength != 0:
		return http.StatusBadRequest, errors.New("the request for a WebSocket has a body")
	}
	return 0, nil
}

// has reports whether a header that is a list has word.
func has(h http.Header, name, word string) bool {
	for _, v := range h.Values(name) {
		for part := range strings.SplitSeq(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), word) {
				return true
			}
		}
	}
	return false
}

// Accept answers a request that Check passed, with the headers that w has, and
// takes its connection.
func Accept(w http.ResponseWriter, r *http.Request, o Options) (*Conn, error) {
	conn, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.WriteString("HTTP/1.1 101 Switching Protocols\r\n")
	h := w.Header().Clone()
	h.Set("Upgrade", "websocket")
	h.Set("Connection", "Upgrade")
	h.Set("Sec-WebSocket-Accept", accept(r.Header.Get("Sec-WebSocket-Key")))
	_ = h.Write(&b) // a Buffer takes everything
	b.WriteString("\r\n")
	_ = conn.SetDeadline(time.Now().Add(handshakeTime))
	if _, err := conn.Write(b.Bytes()); err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	under := conn
	if t, ok := conn.(*tls.Conn); ok {
		under = t.NetConn()
	}
	if t, ok := under.(*net.TCPConn); ok {
		// What waits for a slow client is little, and news does not grow old
		// behind it. (Linux takes twice what it is told.)
		_ = t.SetWriteBuffer(inFlight / 2)
	}
	return New(conn, rw.Reader, o), nil
}

// NewKey returns the Sec-WebSocket-Key of a request.
func NewKey() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // it never fails
	return base64.StdEncoding.EncodeToString(b[:])
}

func accept(key string) string {
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// Headers are those of a client's request with the key.
func Headers(key string) map[string]string {
	return map[string]string{"Upgrade": "websocket", "Connection": "Upgrade", "Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": key}
}

// Client returns the client's end after an answer with the status 101 to a
// request with the key: body is that of the *http.Response, and header gives
// its headers.
func Client(body io.ReadCloser, header func(name string) string, key string, o Options) (*Conn, error) {
	rwc, ok := body.(io.ReadWriteCloser)
	if !ok {
		return nil, errors.New("the http.Client's transport gives no way to write after the answer 101")
	}
	switch {
	case !strings.EqualFold(header("Upgrade"), "websocket"), header("Sec-WebSocket-Accept") != accept(key):
		return nil, errors.New("the answer 101 is not to this request")
	case header("Sec-WebSocket-Extensions") != "", header("Sec-WebSocket-Protocol") != "":
		return nil, errors.New("the server chose an extension or a protocol that was not offered")
	}
	o.Client = true
	return New(rwc, bufio.NewReader(rwc), o), nil
}
