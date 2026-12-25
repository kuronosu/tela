//go:build cgobindings

package audio

import (
	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/mediacodec"
)

func init() { aac.SetSystem(mediacodec.Sound) }
