//go:build cgobindings

package video

import (
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/mediacodec"
)

func init() { media.SetPlatform(mediacodec.Video()) }
