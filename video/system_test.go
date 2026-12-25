//go:build !js

package video_test

import (
	sound "github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/media"
)

// The tests are of a system without decoders of its own, on all of them. Those of the
// system's set them.
func init() {
	media.SetPlatform(nil)
	sound.SetSystem(nil)
}
