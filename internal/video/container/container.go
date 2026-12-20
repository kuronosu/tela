// Package container opens the video files of ADR-341 by what they hold,
// not by their name: Matroska and WebM (package matroska), ISO base media
// files such as MP4 (package mp4) and IVF (package ivf).
package container

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/kuronosu/tela/internal/video/container/ivf"
	"github.com/kuronosu/tela/internal/video/container/matroska"
	"github.com/kuronosu/tela/internal/video/container/mp4"
	"github.com/kuronosu/tela/internal/video/media"
)

// Format is a container format.
type Format int

const (
	Unknown Format = iota
	Matroska
	MP4
	IVF
)

func (f Format) String() string {
	switch f {
	case Matroska:
		return "Matroska"
	case MP4:
		return "MP4"
	case IVF:
		return "IVF"
	}
	return "unknown"
}

// Sniff tells the format from the first bytes of a file: the EBML magic
// 1A45DFA3, an ftyp box first, or the IVF signature DKIF. Twelve bytes are
// enough.
func Sniff(head []byte) Format {
	switch {
	case len(head) >= 4 && binary.BigEndian.Uint32(head) == 0x1A45DFA3:
		return Matroska
	case len(head) >= 4 && string(head[:4]) == "DKIF":
		return IVF
	case len(head) >= 8 && string(head[4:8]) == "ftyp":
		return MP4
	}
	return Unknown
}

// Open reads the start of src, from its current position, and opens it
// with the demuxer of its format; media.ErrFormat for any other file.
func Open(src media.Source) (media.Demuxer, error) {
	start, err := src.Seek(0, io.SeekCurrent)
	seekable := err == nil
	var head [12]byte
	n, err := io.ReadFull(src, head[:])
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return nil, err
	}
	f := Sniff(head[:n])
	if f == Unknown {
		return nil, fmt.Errorf("container: not a Matroska, MP4 or IVF file: %w", media.ErrFormat)
	}
	if seekable {
		if _, err := src.Seek(start, io.SeekStart); err != nil {
			seekable = false
		}
	}
	if !seekable {
		// The bytes read come first again.
		src = &replay{head: bytes.NewReader(head[:n]), src: src}
	}
	switch f {
	case Matroska:
		return matroska.Open(src)
	case MP4:
		return mp4.Open(src)
	default:
		return ivf.Open(src)
	}
}

// replay is a source that cannot seek, with the bytes the sniffing read put
// back in front.
type replay struct {
	head *bytes.Reader
	src  media.Source
}

func (r *replay) Read(p []byte) (int, error) {
	if r.head.Len() > 0 {
		return r.head.Read(p)
	}
	return r.src.Read(p)
}

func (r *replay) Seek(int64, int) (int64, error) { return 0, errNoSeek }

var errNoSeek = errors.New("container: the source cannot seek")
