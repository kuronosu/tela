//go:build linux

package xcursor

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

const (
	// DefaultTheme and DefaultSize are for who chose none.
	DefaultTheme = "default"
	DefaultSize  = 24

	maxSize   = 256
	minDelay  = 10 * time.Millisecond
	maxThemes = 64      // looked at for one cursor
	maxIndex  = 1 << 20 // bytes read of an index.theme
)

// ErrNotFound is Load's error when no theme has the cursor.
var ErrNotFound = errors.New("xcursor: no theme has the cursor")

// User returns the user's theme and size: the environment's, else the given
// ones, which the desktop told, else the defaults. "" and 0 are unknown.
func User(theme string, size int) (string, int) {
	theme = cmp.Or(os.Getenv("XCURSOR_THEME"), theme, DefaultTheme)
	if n, err := strconv.Atoi(os.Getenv("XCURSOR_SIZE")); err == nil && n > 0 {
		size = n
	}
	if size <= 0 {
		size = DefaultSize
	}
	return theme, min(size, maxSize)
}

// Names returns the names that c has in a theme, the best first: CSS's, which
// today's themes have, then those of X and of older versions of GTK and Qt
// (GTK's gdkcursor-wayland.c, the crate cursor-icon that winit uses).
func Names(c platform.Cursor) []string {
	return append([]string{c.String()}, legacyNames[c]...)
}

var legacyNames = map[platform.Cursor][]string{
	platform.CursorDefault:      {"left_ptr", "arrow", "top_left_arrow"},
	platform.CursorHelp:         {"question_arrow", "whats_this"},
	platform.CursorPointer:      {"hand2", "hand1", "hand", "pointing_hand"},
	platform.CursorProgress:     {"left_ptr_watch", "half-busy"},
	platform.CursorWait:         {"watch"},
	platform.CursorCell:         {"plus"},
	platform.CursorCrosshair:    {"cross", "tcross"},
	platform.CursorText:         {"xterm", "ibeam"},
	platform.CursorVerticalText: {"xterm", "ibeam"},
	platform.CursorAlias:        {"link", "dnd-link"},
	platform.CursorCopy:         {"dnd-copy"},
	platform.CursorMove:         {"dnd-move", "fleur"},
	platform.CursorNoDrop:       {"dnd-none", "circle"},
	platform.CursorNotAllowed:   {"crossed_circle", "forbidden", "circle"},
	platform.CursorGrab:         {"openhand", "hand1"},
	platform.CursorGrabbing:     {"closedhand", "fleur"},
	platform.CursorEResize:      {"right_side"},
	platform.CursorNResize:      {"top_side"},
	platform.CursorNEResize:     {"top_right_corner"},
	platform.CursorNWResize:     {"top_left_corner"},
	platform.CursorSResize:      {"bottom_side"},
	platform.CursorSEResize:     {"bottom_right_corner"},
	platform.CursorSWResize:     {"bottom_left_corner"},
	platform.CursorWResize:      {"left_side"},
	platform.CursorEWResize:     {"sb_h_double_arrow", "h_double_arrow", "size_hor"},
	platform.CursorNSResize:     {"sb_v_double_arrow", "v_double_arrow", "size_ver"},
	platform.CursorNESWResize:   {"fd_double_arrow", "size_bdiag", "top_right_corner"},
	platform.CursorNWSEResize:   {"bd_double_arrow", "size_fdiag", "top_left_corner"},
	platform.CursorColResize:    {"split_h", "sb_h_double_arrow", "h_double_arrow"},
	platform.CursorRowResize:    {"split_v", "sb_v_double_arrow", "v_double_arrow"},
	platform.CursorAllScroll:    {"size_all", "fleur"},
}

// Load returns the frames, at the size nearest to size, of the first of names
// that theme has, else a theme it inherits from, else the theme "default".
//
// A theme is asked for all the names before the next one: with an old theme
// that has only left_ptr, the arrow is its own and not the "default" of the
// theme it inherits from. A file that cannot be read is passed over, and is the
// error when nothing else is found.
//
// Images without a delay are not an animation: only the first is returned. The
// delays of one have a minimum, as a file could ask for no rest.
func Load(theme string, names []string, size int) ([]Image, error) {
	l := loader{path: searchPath(), names: names, size: size, err: ErrNotFound}
	for _, t := range []string{theme, DefaultTheme} {
		if frames := l.theme(t); frames != nil {
			return frames, nil
		}
	}
	return nil, l.err
}

type loader struct {
	path  []string
	names []string
	size  int
	seen  []string // themes looked at
	err   error
}

func (l *loader) theme(name string) []Image {
	// The name comes from a file or the environment: it is no path.
	if name == "" || name == "." || name == ".." || strings.ContainsRune(name, '/') ||
		slices.Contains(l.seen, name) || len(l.seen) == maxThemes {
		return nil
	}
	l.seen = append(l.seen, name)
	for _, n := range l.names {
		for _, dir := range l.path {
			frames, err := decodeFile(filepath.Join(dir, name, "cursors", n), l.size)
			if err == nil {
				return frames
			}
			if !errors.Is(err, os.ErrNotExist) {
				l.err = err
			}
		}
	}
	for _, dir := range l.path {
		if parents := inherits(filepath.Join(dir, name, "index.theme")); parents != nil {
			for _, p := range parents {
				if frames := l.theme(p); frames != nil {
					return frames
				}
			}
			break
		}
	}
	return nil
}

func decodeFile(path string, size int) ([]Image, error) {
	f, err := openRegular(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	frames, err := Decode(f, size)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if !slices.ContainsFunc(frames, func(img Image) bool { return img.Delay > 0 }) {
		return frames[:1], nil
	}
	for i := range frames {
		frames[i].Delay = max(frames[i].Delay, minDelay)
	}
	return frames, nil
}

// openRegular opens a file, but not what would block the caller, as a pipe.
func openRegular(path string) (*os.File, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("xcursor: %s is not a file", path)
	}
	return os.Open(path)
}

// inherits returns the themes of the Inherits line of an index.theme, nil
// without one.
func inherits(path string) []string {
	f, err := openRegular(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	lines := bufio.NewScanner(io.LimitReader(f, maxIndex))
	for lines.Scan() {
		key, value, ok := strings.Cut(lines.Text(), "=")
		if ok && strings.TrimSpace(key) == "Inherits" {
			return strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune(",;: \t\r", r) })
		}
	}
	return nil
}

// searchPath returns the folders of the themes.
func searchPath() []string {
	path := filepath.SplitList(os.Getenv("XCURSOR_PATH"))
	if len(path) == 0 {
		path = []string{"~/.local/share/icons", "~/.icons", "/usr/share/icons", "/usr/share/pixmaps"}
		if data := os.Getenv("XDG_DATA_HOME"); data != "" {
			path = append([]string{filepath.Join(data, "icons")}, path...)
		}
	}
	home, _ := os.UserHomeDir()
	var dirs []string
	for _, dir := range path {
		if rest, ok := strings.CutPrefix(dir, "~"); ok && home != "" {
			dir = home + "/" + rest
		}
		if filepath.IsAbs(dir) && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}
