//go:build !android

package audio

import (
	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/ffmpeg"
)

func init() { aac.SetSystem(ffmpeg.Sound) }
