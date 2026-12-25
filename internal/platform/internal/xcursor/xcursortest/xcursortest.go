// Package xcursortest makes Xcursor files and themes for tests.
package xcursortest

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// Image is an image of one color.
type Image struct {
	Nominal, Width, Height, HotX, HotY int
	Delay                              int // ms
	Color                              uint32
}

// File returns a file with the images.
func File(images ...Image) []byte {
	le := binary.LittleEndian
	words := func(b []byte, vs ...int) []byte {
		for _, v := range vs {
			b = le.AppendUint32(b, uint32(v))
		}
		return b
	}
	const imageType = 0xfffd0002
	file := words([]byte("Xcur"), 16, 0x10000, len(images))
	at := 16 + 12*len(images)
	var chunks []byte
	for _, m := range images {
		file = words(file, imageType, m.Nominal, at+len(chunks))
		chunks = words(chunks, 36, imageType, m.Nominal, 1, m.Width, m.Height, m.HotX, m.HotY, m.Delay)
		for range m.Width * m.Height {
			chunks = le.AppendUint32(chunks, m.Color)
		}
	}
	return append(file, chunks...)
}

// Theme writes a theme in the folder dir, with an index.theme if inherits is
// not empty.
func Theme(t testing.TB, dir, name, inherits string, cursors map[string][]byte) {
	t.Helper()
	write := func(path string, data []byte) {
		path = filepath.Join(dir, name, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if inherits != "" {
		write("index.theme", []byte("[Icon Theme]\nName=x\nInherits="+inherits+"\n"))
	}
	for c, data := range cursors {
		write("cursors/"+c, data)
	}
}
