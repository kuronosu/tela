//go:build !telacodecs

package vp8

import (
	"fmt"

	"github.com/kuronosu/tela/internal/video/media"
)

func init() { media.LeftOut(media.VP8) }

// New returns an error: the program was built without the decoder.
func New(media.Track) (media.Decoder, error) {
	return nil, fmt.Errorf("video/vp8: %w: this program was built without tela build -web -codecs", media.ErrUnsupported)
}
