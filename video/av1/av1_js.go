//go:build !telacodecs

package av1

import (
	"fmt"

	"github.com/kuronosu/tela/internal/video/media"
)

func init() { media.LeftOut(media.AV1) }

// New returns an error: the program was built without the decoder.
func New(media.Track) (media.Decoder, error) {
	return nil, fmt.Errorf("video/av1: %w: this program was built without tela build -web -codecs", media.ErrUnsupported)
}
