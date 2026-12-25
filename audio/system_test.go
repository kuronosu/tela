//go:build !js

package audio_test

import "github.com/kuronosu/tela/internal/video/aac"

// The tests are of a system without a decoder of AAC, on all of them. Those of the
// system's set it.
func init() { aac.SetSystem(nil) }
