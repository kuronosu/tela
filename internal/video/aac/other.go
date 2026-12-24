//go:build !js

package aac

import "github.com/kuronosu/tela/internal/video/media"

// Check returns nil when the browser decodes the track, and else why not.
func Check(media.Track) error { return media.ErrUnsupported }

// New makes the decoder of a track.
func New(media.Track) (Decoder, error) { return nil, media.ErrUnsupported }

// whole is the samples of a file.
type whole struct {
	rate, channels int
	length         int64
}

func decodeWhole([]byte, int) (*whole, error) { return nil, media.ErrUnsupported }
func (*whole) read([]float32, int64) error    { return media.ErrUnsupported }
