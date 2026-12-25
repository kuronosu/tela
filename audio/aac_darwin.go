//go:build !ios || cgobindings

package audio

import (
	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/audiotoolbox"
)

func init() { aac.SetSystem(audiotoolbox.Sound) }
