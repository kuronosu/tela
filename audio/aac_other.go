//go:build !js && !windows && (!darwin || (ios && !cgobindings)) && (!linux || (android && !cgobindings))

package audio

import (
	"io"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// openAAC is nil: Tela has no decoder of AAC, and uses none of this system (ADR-415).
var openAAC func(io.Reader) (pcm.Decoder, error)
