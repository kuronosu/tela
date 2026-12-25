package main

import (
	"context"
	"runtime"

	"github.com/kuronosu/tela"
)

// Mode says who draws the scene.
type Mode string

const (
	// Auto is the GPU that draws Tela's windows (Texture.Device); software
	// where Tela draws with the CPU.
	Auto Mode = "auto"
	// Other is a GPU that does not draw Tela's windows.
	Other Mode = "other"
	// Software is the CPU.
	Software Mode = "software"
)

// painter draws frames of the scene and submits them. One goroutine uses it.
type painter interface {
	// paint draws the scene and submits it as a frame, waiting for a free
	// buffer (until ctx is done).
	paint(ctx context.Context, u *uniforms) error
	// about says what it draws with, and limit how wide and high its frames
	// may be.
	about() string
	limit() int
	// returned tells that Tela let go of a buffer. trim frees those that are
	// not of the size of the last frame.
	returned() <-chan struct{}
	trim()
	// close frees what it has, once Tela let go of all of it: while its last
	// frame is on screen it waits for another painter's, or for the texture
	// to close.
	close()
}

// openPainter returns the painter of a mode, for a texture that a device
// shows, and a note when it is not the one the mode asks for.
func openPainter(tex *tela.Texture, dev tela.TextureDevice, mode Mode) (painter, string) {
	switch {
	case mode == Software:
		return newSoftware(tex), ""
	case mode == Auto && dev.Name == "":
		return newSoftware(tex), noGPU()
	}
	p, err := newGPU(tex, dev, mode == Other)
	if err != nil {
		return newSoftware(tex), softwareNote(err)
	}
	return p, ""
}

// noGPU says why Tela draws with the CPU, and what to do about it.
func noGPU() string {
	if runtime.GOOS == "js" {
		return "Tela draws with the CPU: the browser gives this page no WebGPU (it needs https or localhost)"
	}
	return "Tela draws with the CPU (build with -tags telagpu)"
}

func softwareNote(err error) string { return "Drawn in software: " + err.Error() }
