package video

import (
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/mediafoundation"
)

func init() { media.SetPlatform(mediafoundation.Video()) }
