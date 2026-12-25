package iphone

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"
)

// AFC is the protocol for the files of the phone: packets with a header of 40
// bytes (a magic word, the length of the packet, the length without the
// payload, a number that the answer repeats, and the operation), all of it
// little-endian. Paths and names end with a zero byte.

const (
	afcMagic  = "CFA6LPAA"
	afcHeader = 40
	afcChunk  = 1 << 20 // the most that one packet reads or writes
)

type afcOperation uint64

const (
	afcStatus     afcOperation = 0x01
	afcData       afcOperation = 0x02
	afcRemove     afcOperation = 0x08
	afcMakeDir    afcOperation = 0x09
	afcFileInfo   afcOperation = 0x0a
	afcOpen       afcOperation = 0x0d
	afcOpenResult afcOperation = 0x0e
	afcRead       afcOperation = 0x0f
	afcWrite      afcOperation = 0x10
	afcSeek       afcOperation = 0x11
	afcClose      afcOperation = 0x14
)

const (
	afcReadOnly  = 1
	afcWriteOnly = 3 // creates the file and empties it
)

// afcError is the status with which the phone refuses an operation.
type afcError uint64

const (
	afcNotFound  afcError = 8
	afcDenied    afcError = 10
	afcEndOfData afcError = 14
	afcExists    afcError = 16
	afcNoSpace   afcError = 18
)

func (e afcError) Error() string {
	switch e {
	case afcNotFound:
		return "the phone has no such file"
	case afcDenied:
		return "the phone does not allow access to the file: unlock it and try again"
	case afcNoSpace:
		return "the phone is full: delete something from it and try again"
	}
	return fmt.Sprintf("the phone could not do it with the file (AFC status %d): try again", uint64(e))
}

// afc is a connection to the files of the phone.
type afc struct {
	*link
	packets uint64
}

// do does an operation: what it takes, and the payload of a write.
func (a *afc) do(ctx context.Context, op afcOperation, takes, payload []byte) (answer []byte, err error) {
	a.packets++
	packet := append(make([]byte, 0, afcHeader+len(takes)+len(payload)), afcMagic...)
	for _, v := range []uint64{uint64(afcHeader + len(takes) + len(payload)), uint64(afcHeader + len(takes)), a.packets, uint64(op)} {
		packet = binary.LittleEndian.AppendUint64(packet, v)
	}
	packet = append(append(packet, takes...), payload...)
	var got afcOperation
	err = a.within(ctx, answerWait, func() error {
		if _, err := a.conn.Write(packet); err != nil {
			return err
		}
		var head [afcHeader]byte
		if _, err := io.ReadFull(a.conn, head[:]); err != nil {
			return err
		}
		n := binary.LittleEndian.Uint64(head[8:])
		if string(head[:8]) != afcMagic || n < afcHeader || n > maxMessage || binary.LittleEndian.Uint64(head[24:]) != a.packets {
			return errors.New("the phone answered something else than expected about a file: try again")
		}
		got = afcOperation(binary.LittleEndian.Uint64(head[32:]))
		answer = make([]byte, n-afcHeader)
		_, err := io.ReadFull(a.conn, answer)
		return err
	})
	if err != nil {
		return nil, err
	}
	if got == afcStatus {
		if len(answer) < 8 {
			return nil, errors.New("the phone answered without a status about a file: try again")
		}
		if status := binary.LittleEndian.Uint64(answer); status != 0 {
			return nil, afcError(status)
		}
		return nil, nil
	}
	return answer, nil
}

func afcPath(path string) []byte { return append([]byte(path), 0) }

// words are the numbers that an operation takes.
func words(v ...uint64) []byte {
	var b []byte
	for _, w := range v {
		b = binary.LittleEndian.AppendUint64(b, w)
	}
	return b
}

// fileInfo is what the phone says of a file; birth is zero if it does not.
type fileInfo struct {
	size            int64
	birth, modified time.Time
}

func (a *afc) info(ctx context.Context, path string) (fileInfo, error) {
	var info fileInfo
	answer, err := a.do(ctx, afcFileInfo, afcPath(path), nil)
	if err != nil {
		return info, err
	}
	// Names and values by turns, the times in nanoseconds.
	fields := bytes.Split(answer, []byte{0})
	sized := false
	for i := 0; i+1 < len(fields); i += 2 {
		n, err := strconv.ParseInt(string(fields[i+1]), 10, 64)
		if err != nil {
			continue
		}
		switch string(fields[i]) {
		case "st_size":
			info.size, sized = n, true
		case "st_birthtime":
			if n > 0 {
				info.birth = time.Unix(0, n)
			}
		case "st_mtime":
			info.modified = time.Unix(0, n)
		}
	}
	if !sized {
		return info, errors.New("the phone did not tell the size of a file: try again")
	}
	return info, nil
}

func (a *afc) open(ctx context.Context, path string, mode uint64) (handle uint64, err error) {
	answer, err := a.do(ctx, afcOpen, append(words(mode), afcPath(path)...), nil)
	if err != nil {
		return 0, err
	}
	if len(answer) < 8 {
		return 0, errors.New("the phone did not open a file: try again")
	}
	return binary.LittleEndian.Uint64(answer), nil
}

func (a *afc) closeFile(ctx context.Context, handle uint64) error {
	_, err := a.do(ctx, afcClose, words(handle), nil)
	return err
}

// readAt reads up to n bytes of an open file, fewer if it ends before.
func (a *afc) readAt(ctx context.Context, handle uint64, offset, n int64) ([]byte, error) {
	const fromStart = 0
	if _, err := a.do(ctx, afcSeek, words(handle, fromStart, uint64(offset)), nil); err != nil {
		return nil, err
	}
	var data []byte
	for int64(len(data)) < n {
		b, err := a.do(ctx, afcRead, words(handle, uint64(min(n-int64(len(data)), afcChunk))), nil)
		if err != nil && !errors.Is(err, afcEndOfData) {
			return nil, err
		}
		if len(b) == 0 {
			break
		}
		data = append(data, b...)
	}
	return data, nil
}
