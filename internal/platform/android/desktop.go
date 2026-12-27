package android

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/kuronosu/tela/internal/platform"
)

// A request is a text with its parts apart by NUL, the first of them what it
// is. Keep in step with Services.java:
//
//	open    URI
//	view    path
//	share   id, title, text, paths...
//	pick    id, folder, "1" for several files, extensions...
//	create  id, folder, name
//	write   id (of the create), path
//	ask     "1" to only look whether the user allows notifications
//	note    name, title, body, icon's path, ID and label of each action...
//	unnote  name
//	locate  id, "1" for the exact position
//	unlocate id
//	seal    id, what it is about, data (both in base 64)
//	unseal  the same
func request(parts ...string) []uint16 {
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(p, "\x00", "")
	}
	return utf16.Encode([]rune(strings.Join(parts, "\x00")))
}

// shareRequest is the request of s, which passes CheckShare. An Intent has one
// text, so the URL goes in it, and the Title is the subject of a mail, or the
// text when there is nothing else.
func shareRequest(id int32, s platform.Share) ([]uint16, error) {
	text := s.Text
	switch {
	case s.URL != "" && text != "":
		text += "\n" + s.URL
	case s.URL != "":
		text = s.URL
	case text == "" && len(s.Files) == 0:
		text = s.Title
	}
	parts := []string{"share", strconv.Itoa(int(id)), s.Title, text}
	for _, path := range s.Files {
		if err := checkFile("Share", path); err != nil {
			return nil, err
		}
		parts = append(parts, path)
	}
	return request(parts...), nil
}

// checkFile returns an error unless path is a file, which another app can be
// given: a folder of the app is nothing to them.
func checkFile(what, path string) error {
	fi, err := os.Stat(path)
	switch {
	case err != nil:
		return fmt.Errorf("android: %s: %w", what, err)
	case !fi.Mode().IsRegular():
		return fmt.Errorf("android: %s: %q is not a file, and Android opens and shares nothing else: %w", what, filepath.Clean(path), platform.ErrUnsupported)
	}
	return nil
}
