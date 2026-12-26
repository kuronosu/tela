package mf

import (
	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/convert"
)

// system is what the driver asks of Windows. The tests have one with cameras of
// their own, on every system.
type system interface {
	// cameras lists them, with an ID and a name.
	cameras() ([]device.Info, error)
	// open returns a camera, which is off. It may wait for the user.
	open(id string) (source, error)
	// watch calls changed when a camera comes or goes, until stop, which does not
	// wait for the calls there are. It returns nil when it cannot.
	watch(changed func()) (stop func())
}

// source is a camera that was opened, used by one goroutine.
type source interface {
	// modes lists what it has in the formats that Tela reads.
	modes() ([]convert.Mode, error)
	// choose sets one of them by its index, and returns what the pictures will be.
	choose(i int) (layout, error)
	// ask turns the camera on, the first time, and asks for one more picture, which
	// comes from arrived. It does not wait.
	ask() error
	// arrived gives one answer for each ask.
	arrived() <-chan answer
	// layout is what the pictures are now.
	layout() (layout, error)
	// shut turns the camera off, with the light. What was asked for may still come.
	shut()
	// free forgets the camera, after shut, when no picture of it is held.
	free()
}

// answer is what came of an ask: a picture, an error, or nothing yet.
type answer struct {
	picture picture // or nil
	changed bool    // the layout is another, from this picture on
	err     error
}

// layout is how the pictures of a camera are in memory: a convert.Picture without
// its planes, the stride of the rows that do not say theirs, and the size of the part to
// show, from the first pixel, 0 for all: the pictures of a decoder may have more rows.
type layout struct {
	convert.Picture
	stride               int
	shownWide, shownTall int
}

// picture is one in the memory of the system, used by one goroutine at a time.
type picture interface {
	// lock returns its memory, from the first byte of the first row in memory, until
	// free, and the bytes from a row to the next, negative if the first is the last
	// of the picture.
	lock(l *layout) (mem []byte, stride int, err error)
	// free gives it back to the camera.
	free()
}
