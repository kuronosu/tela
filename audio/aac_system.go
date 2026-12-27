//go:build js || windows || (darwin && !ios) || (linux && !android) || ((ios || android) && cgobindings)

package audio

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/kuronosu/tela/internal/audio/pcm"
	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/media"
)

// openAAC opens an MP4 or ADTS file with the decoder of the browser (ADR-369) or
// of the system (ADR-398, ADR-415).
var openAAC = func(r io.Reader) (pcm.Decoder, error) {
	f, err := aac.OpenFile(r)
	if err != nil {
		return nil, aacError(err)
	}
	return aacDecoder{f}, nil
}

// aacError is an error of the packages of video as one of this package's.
func aacError(err error) error {
	var why media.ErrPlatform
	switch {
	case errors.As(err, &why):
		return fmt.Errorf("%w: AAC: %s; or %s", pcm.ErrUnsupported, why.Why, convert)
	case errors.Is(err, media.ErrUnsupported):
		return fmt.Errorf("%w: %s; %s", pcm.ErrUnsupported, strings.TrimPrefix(err.Error(), media.ErrUnsupported.Error()+": "), convert)
	case errors.Is(err, media.ErrFormat):
		return fmt.Errorf("%w: %w", pcm.ErrFormat, err)
	case errors.Is(err, media.ErrNoSeek):
		return fmt.Errorf("%w: %w", pcm.ErrNotSeekable, err)
	}
	return err
}

// aacDecoder is a pcm.Decoder of an aac.File.
type aacDecoder struct{ f *aac.File }

func (d aacDecoder) Format() pcm.Format { return pcm.Format{Rate: d.f.Rate, Channels: d.f.Channels} }
func (d aacDecoder) Length() int64      { return d.f.Length }
func (d aacDecoder) Close() error       { return d.f.Close() }

func (d aacDecoder) Read(dst []float32) (int, error) {
	n, err := d.f.Read(dst)
	if n > 0 || err == io.EOF {
		return n, err
	}
	return 0, aacError(err)
}

func (d aacDecoder) SeekFrame(frame int64) error {
	if err := d.f.SeekFrame(frame); err != nil {
		if errors.Is(err, media.ErrNoSeek) {
			return pcm.ErrNotSeekable
		}
		return aacError(err)
	}
	return nil
}

func (d aacDecoder) Tags() pcm.Tags {
	t := d.f.Tags
	track, _, _ := strings.Cut(t["track"], "/")
	n, _ := strconv.Atoi(track)
	return pcm.Tags{Title: t["title"], Artist: t["artist"], Album: t["album"], Track: n}
}
