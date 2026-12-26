//go:build linux

package xcursor

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/xcursor/xcursortest"
)

func TestDecode(t *testing.T) {
	file := xcursortest.File(
		xcursortest.Image{Nominal: 24, Width: 3, Height: 2, HotX: 1, HotY: 2, Delay: 50, Color: 0x80402010},
		xcursortest.Image{Nominal: 48, Width: 5, Height: 5, Delay: 30, Color: 1},
		xcursortest.Image{Nominal: 24, Width: 2, Height: 2, Delay: 70, Color: 2},
	)
	for size, want := range map[int]int{1: 24, 24: 24, 35: 24, 37: 48, 1000: 48} {
		frames, err := Decode(bytes.NewReader(file), size)
		if err != nil || frames[0].Nominal != want {
			t.Errorf("size %d: %+v, %v, want the images of %d", size, frames, err, want)
		}
	}
	frames, err := Decode(bytes.NewReader(file), 24)
	if err != nil || len(frames) != 2 {
		t.Fatalf("%+v, %v, want 2 frames", frames, err)
	}
	f := frames[0]
	if f.Width != 3 || f.Height != 2 || f.HotX != 1 || f.HotY != 2 || f.Delay != 50*time.Millisecond ||
		!bytes.Equal(f.Pix, bytes.Repeat([]byte{0x10, 0x20, 0x40, 0x80}, 6)) {
		t.Errorf("%+v", f)
	}
	if f := frames[1]; f.Width != 2 || f.Delay != 70*time.Millisecond {
		t.Errorf("second frame %+v", f)
	}
}

func TestDecodeBroken(t *testing.T) {
	good := xcursortest.File(xcursortest.Image{Nominal: 24, Width: 4, Height: 4, HotX: 1, HotY: 1, Color: 3})
	for n := range good {
		if _, err := Decode(bytes.NewReader(good[:n]), 24); err == nil {
			t.Errorf("no error with the first %d of %d bytes", n, len(good))
		}
	}
	const chunk = 28 // the header, the table's entry
	for name, at := range map[string]int{
		"magic": 0, "header": 4, "entries": 12, "type": 16, "position": 24,
		"chunk type": chunk + 4, "chunk size": chunk + 8, "width": chunk + 16, "height": chunk + 20,
		"hot x": chunk + 24, "hot y": chunk + 28,
	} {
		for _, v := range []uint32{0, 0xffffffff} {
			if v == 0 && (name == "hot x" || name == "hot y") {
				continue
			}
			bad := slices.Clone(good)
			binary.LittleEndian.PutUint32(bad[at:], v)
			if _, err := Decode(bytes.NewReader(bad), 24); err == nil {
				t.Errorf("no error with %s %#x", name, v)
			}
		}
	}
	// Animations whose entries are all the same image.
	le := binary.LittleEndian
	for _, bomb := range []struct{ side, frames int }{{maxSide, 1000}, {1, maxEntries}} {
		img := xcursortest.File(xcursortest.Image{Nominal: 24, Width: bomb.side, Height: bomb.side})
		file := le.AppendUint32(slices.Clone(img[:12]), uint32(bomb.frames))
		for range bomb.frames {
			file = le.AppendUint32(append(file, img[16:24]...), uint32(16+12*bomb.frames))
		}
		if _, err := Decode(bytes.NewReader(append(file, img[chunk:]...)), 24); err == nil {
			t.Errorf("no error with %+v", bomb)
		}
	}
}

// cursor is a file whose image has the nominal size 24 and the width w.
func cursor(w int) []byte {
	return xcursortest.File(xcursortest.Image{Nominal: 24, Width: w, Height: 1})
}

func TestLoad(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	t.Setenv("XCURSOR_PATH", a+":relative:"+b)
	theme := func(dir, name, inherits string, cursors map[string][]byte) {
		xcursortest.Theme(t, dir, name, inherits, cursors)
	}
	theme(a, "mine", "loop, ../mine;old", map[string][]byte{"text": cursor(1), "wait": []byte("Xcur")})
	theme(b, "mine", "never", map[string][]byte{"text": cursor(2), "help": cursor(3)})
	theme(b, "loop", "mine", map[string][]byte{"wait": cursor(4)})
	theme(b, "old", "new", map[string][]byte{"left_ptr": cursor(5)})
	theme(b, "new", "", map[string][]byte{"default": cursor(6), "copy": cursor(7)})
	theme(b, "never", "", map[string][]byte{"alias": cursor(8)})
	theme(a, "default", "", map[string][]byte{"cell": cursor(9)})
	if err := unix.Mkfifo(filepath.Join(a, "mine", "cursors", "move"), 0o600); err != nil {
		t.Fatal(err)
	}

	for c, want := range map[platform.Cursor]int{
		platform.CursorText:    1, // the first folder's
		platform.CursorHelp:    3, // the same theme in another folder
		platform.CursorWait:    4, // a broken file is passed over
		platform.CursorDefault: 5, // the old name in a nearer theme
		platform.CursorCopy:    7, // through two themes
		platform.CursorCell:    9, // the theme "default"
	} {
		frames, err := Load("mine", Names(c), 24)
		if err != nil || frames[0].Width != want {
			t.Errorf("%v: %+v, %v, want the image %d", c, frames, err, want)
		}
	}
	if _, err := Load("mine", Names(platform.CursorAlias), 24); err != ErrNotFound {
		t.Errorf("a theme of the second index.theme: %v", err)
	}
	if _, err := Load("mine", Names(platform.CursorMove), 24); err == nil || err == ErrNotFound {
		t.Errorf("a pipe: %v, want its own error", err)
	}
	if err := os.WriteFile(filepath.Join(a, "default", "cursors", "grab"), []byte("no"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load("none", Names(platform.CursorGrab), 24); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("only a broken file: %v, want its own error", err)
	}
	if _, err := Load("../"+filepath.Base(a)+"/mine", Names(platform.CursorText), 24); err != ErrNotFound {
		t.Errorf("a path as the name of the theme: %v", err)
	}
}

func TestSearchPath(t *testing.T) {
	t.Setenv("HOME", "/h")
	t.Setenv("XCURSOR_PATH", "")
	t.Setenv("XDG_DATA_HOME", "/d")
	want := []string{"/d/icons", "/h/.local/share/icons", "/h/.icons", "/usr/share/icons", "/usr/share/pixmaps"}
	if got := searchPath(); !slices.Equal(cleaned(got), want) {
		t.Errorf("%q, want %q", got, want)
	}
	t.Setenv("XCURSOR_PATH", "~/x:/y")
	if got := searchPath(); !slices.Equal(cleaned(got), []string{"/h/x", "/y"}) {
		t.Errorf("XCURSOR_PATH: %q", got)
	}
}

func cleaned(paths []string) (out []string) {
	for _, p := range paths {
		out = append(out, filepath.Clean(p))
	}
	return out
}

func TestLoadFrames(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XCURSOR_PATH", dir)
	frame := func(delay int) xcursortest.Image {
		return xcursortest.Image{Nominal: 24, Width: 1, Height: 1, Delay: delay}
	}
	xcursortest.Theme(t, dir, "mine", "", map[string][]byte{
		"wait": xcursortest.File(frame(50), frame(0)),
		"text": xcursortest.File(frame(0), frame(0)),
	})
	for c, want := range map[platform.Cursor][]time.Duration{
		platform.CursorWait: {50 * time.Millisecond, minDelay},
		platform.CursorText: {0},
	} {
		frames, err := Load("mine", Names(c), 24)
		var got []time.Duration
		for _, f := range frames {
			got = append(got, f.Delay)
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%v: delays %v, %v, want %v", c, got, err, want)
		}
	}
}

func TestUser(t *testing.T) {
	for _, tc := range []struct {
		envTheme, envSize, theme string
		size                     int
		wantTheme                string
		wantSize                 int
	}{
		{"", "", "", 0, DefaultTheme, DefaultSize},
		{"", "", "Yaru", 32, "Yaru", 32},
		{"Mine", "48", "Yaru", 32, "Mine", 48},
		{"", "-1", "", -3, DefaultTheme, DefaultSize},
		{"", "big", "", 5000, DefaultTheme, maxSize},
	} {
		t.Setenv("XCURSOR_THEME", tc.envTheme)
		t.Setenv("XCURSOR_SIZE", tc.envSize)
		if theme, size := User(tc.theme, tc.size); theme != tc.wantTheme || size != tc.wantSize {
			t.Errorf("%+v: %q, %d", tc, theme, size)
		}
	}
}
