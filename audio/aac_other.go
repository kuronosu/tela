//go:build !js

package audio

import (
	"io"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// openAAC is nil: only a browser decodes AAC (ADR-369).
var openAAC func(io.Reader) (pcm.Decoder, error)
