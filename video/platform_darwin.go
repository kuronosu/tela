//go:build !ios || cgobindings

package video

import (
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/videotoolbox"
)

func init() { media.SetPlatform(videotoolbox.Video()) }
