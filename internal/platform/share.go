package platform

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
)

// Share is what the user gives to another program or person with the system's
// share sheet ([ShareDesktop]).
type Share struct {
	// Parent, if not nil, is the window the request comes from.
	Parent Window
	// Title names what is shared: a mail's subject, the sheet's header. The
	// program the user chooses may leave it out.
	Title string
	Text  string
	// URL is absolute, with a scheme.
	URL string
	// Files are absolute paths.
	Files []string
}

// ShareDesktop is a [Desktop] with a share sheet (contract v22, ADR-370). It is
// optional: a Desktop that does not implement it has none, and one that does
// may answer [ErrUnsupported] still.
//
// The web backend has navigator.share, and macOS NSSharingServicePicker, at the
// pointer or in the middle of the window (ADR-375); a service that does not tell
// how it ended is answered when the next sheet opens. Windows has the
// DataTransferManager of a window (IDataTransferManagerInterop), and Linux
// nothing: no portal shares. iOS has UIActivityViewController, and Android its
// chooser, which tells the app that the user chose and not what became of it
// there.
type ShareDesktop interface {
	// Share shows the share sheet for s, which passes CheckShare. done is
	// called once, on the UI thread, with whether the user shared it, as far as
	// the system tells, and false without an error when the user canceled. It is
	// not called when Share returns an error. A file that does not open is an
	// error of either, and no sheet shows. UI thread, in the handler of the
	// user's click or key: browsers refuse it elsewhere.
	Share(s Share, done func(shared bool, err error)) error
}

// CheckShare returns what is wrong with s: nothing in it, a URL without a scheme
// (CheckURI), a file whose path is not absolute. What is shared is data, so it is
// an error and not a panic. Backends call it first.
func CheckShare(s Share) error {
	switch {
	case s.Title == "" && s.Text == "" && s.URL == "" && len(s.Files) == 0:
		return errors.New("platform: Share: there is nothing to share: give a Title, a Text, a URL or Files")
	case slices.ContainsFunc(s.Files, func(p string) bool { return !filepath.IsAbs(p) }):
		return fmt.Errorf("platform: Share: the paths of the Files %q must be absolute: %w", s.Files, fs.ErrInvalid)
	case s.URL != "":
		return CheckURI(s.URL)
	}
	return nil
}
