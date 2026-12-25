package iphone

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"github.com/kuronosu/tela/internal/plist"
)

type dict = map[string]any

// maxMessage is the longest message that is read, against a length that is
// garbage. The longest real ones are the provisioning profiles.
const maxMessage = 64 << 20

// link is a connection to usbmuxd, or through it to a port of the phone.
type link struct {
	conn net.Conn
	dead bool // it failed: what comes next on it has no meaning
}

func (l *link) close() {
	l.dead = true
	_ = l.conn.Close()
}

// errGone is that the connection ended.
var errGone = errors.New("the connection with the phone ended: check the cable, unlock the phone and try again")

// silentError is that the phone did not answer in time.
type silentError struct{ waited time.Duration }

func (e silentError) Error() string {
	return fmt.Sprintf("the phone did not answer in %v: unlock it, connect the cable again, and try again", e.waited)
}

// within runs an exchange, which gets at most the wait and ends with ctx. An
// exchange that fails leaves the link closed, as the rest of the answer may
// still come.
func (l *link) within(ctx context.Context, wait time.Duration, exchange func() error) error {
	if l.dead {
		return errGone
	}
	conn := l.conn // a handshake replaces it
	_ = conn.SetDeadline(time.Now().Add(wait))
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	err := exchange()
	if !stop() {
		l.close()
		return context.Cause(ctx)
	}
	if err == nil {
		return nil
	}
	l.close()
	switch {
	case errors.Is(err, os.ErrDeadlineExceeded):
		return silentError{wait}
	case lost(err):
		return errGone
	case errors.As(err, new(*net.OpError)):
		// An alert of TLS: with TLS 1.3 the phone refuses the certificate
		// after the handshake.
		return errKeys(err)
	}
	return err
}

// lost reports whether a connection failed because the other side ended it.
func lost(err error) bool {
	var op *net.OpError
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.As(err, &op) && (op.Op == "read" || op.Op == "write")
}

// send writes a property list after its length, as lockdownd and most
// services take them.
func (l *link) send(message dict) error {
	b, err := plist.Marshal(message)
	if err != nil {
		return err
	}
	_, err = l.conn.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...))
	return err
}

func (l *link) receive() (dict, error) {
	var head [4]byte
	if _, err := io.ReadFull(l.conn, head[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n > maxMessage {
		return nil, fmt.Errorf("the phone sent a message of %d bytes, which cannot be right: try again", n)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(l.conn, b); err != nil {
		return nil, err
	}
	return decodeDict(b)
}

// ask sends a request and returns its answer.
func (l *link) ask(ctx context.Context, wait time.Duration, request dict) (answer dict, err error) {
	err = l.within(ctx, wait, func() error {
		if err := l.send(request); err != nil {
			return err
		}
		answer, err = l.receive()
		return err
	})
	return answer, err
}

// decodeDict reads a property list in either format. The phone chooses: most
// services answer in the format they were asked in, some always in binary.
func decodeDict(b []byte) (dict, error) {
	decode := plist.Unmarshal
	if bytes.HasPrefix(b, []byte("bplist")) {
		decode = decodeBinary
	}
	v, err := decode(b)
	if err != nil {
		return nil, fmt.Errorf("an answer that cannot be read: %w", err)
	}
	d, ok := v.(dict)
	if !ok {
		return nil, errors.New("an answer that cannot be read: it is not a dictionary")
	}
	return d, nil
}

func text(v any) string {
	s, _ := v.(string)
	return s
}

func integer(v any) (int64, bool) {
	switch v := v.(type) {
	case int64:
		return v, true
	case float64:
		return int64(v), true
	}
	return 0, false
}
