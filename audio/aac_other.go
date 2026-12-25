//go:build !js && !ios && !(android && cgobindings)

package audio

import (
	"io"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// openAAC is nil: only a browser and a phone decode AAC (ADR-369, ADR-387).
var openAAC func(io.Reader) (pcm.Decoder, error)
