package telatest

import "github.com/kuronosu/tela/internal/video/media"

// The frames of a video do not depend on the computer, where the app has the decoders of
// package video/codecs.
func init() { media.OwnFirst(true) }
