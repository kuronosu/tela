package mp4

import (
	"fmt"
	"io"
	"slices"

	"github.com/kuronosu/tela/internal/video/container/internal/cio"
	"github.com/kuronosu/tela/internal/video/media"
)

// maxLate is the most media that is kept in memory until the movie box that follows it
// comes, from a source that cannot seek.
const maxLate = 64 << 20

// late is the media boxes of such a file, in order.
type late struct {
	parts []latePart
	size  int64
}

type latePart struct {
	at int64
	b  []byte
}

var errLate = fmt.Errorf("mp4: the movie box follows the media, in a source that cannot be sought; ffmpeg's -movflags +faststart puts it first: %w", media.ErrNoSeek)

// add reads the media box of a header.
func (l *late) add(r *cio.Reader, h header) error {
	n := h.end() - h.data
	if n > maxLate-l.size {
		return errLate
	}
	b, err := r.Bytes(n, maxLate)
	if err != nil {
		return err
	}
	l.parts = append(l.parts, latePart{h.data, b})
	l.size += n
	return nil
}

// reader reads the file up to pos, where what is not media is missing.
func (l *late) reader(pos int64) *cio.Reader {
	return cio.NewReader(io.NewSectionReader(l, 0, pos))
}

func (l *late) ReadAt(p []byte, off int64) (int, error) {
	i, ok := slices.BinarySearchFunc(l.parts, off, func(x latePart, off int64) int {
		if x.at+int64(len(x.b)) <= off {
			return -1
		} else if x.at > off {
			return 1
		}
		return 0
	})
	if !ok {
		return 0, io.EOF
	}
	n := copy(p, l.parts[i].b[off-l.parts[i].at:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}
