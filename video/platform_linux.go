//go:build !android

package video

import (
	"github.com/kuronosu/tela/internal/video/ffmpeg"
	"github.com/kuronosu/tela/internal/video/media"
)

func init() { media.SetPlatform(ffmpeg.Video()) }
