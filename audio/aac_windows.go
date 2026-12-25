package audio

import (
	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/mediafoundation"
)

func init() { aac.SetSystem(mediafoundation.Sound) }
