// Package ipa writes and signs iPhone apps in pure Go, with neither a Mac
// nor Apple's SDK (ADR-420): the .app folder, the .ipa that holds it, and
// the code signature that codesign would add.
//
// It signs with a private key and a provisioning profile that the user has
// as files. It never handles an Apple account and never uses the network.
//
// An app without a signature is written the same, byte by byte, for the same
// input.
package ipa

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/kuronosu/tela/internal/plist"
)

// App is what goes in the bundle.
type App struct {
	Name    string            // the folder: Payload/<Name>.app
	Info    plist.Dict        // Info.plist; CFBundleIdentifier and CFBundleExecutable must be there
	Program string            // path of the Mach-O arm64 executable
	Files   map[string][]byte // more files, by slash path inside the bundle
}

// The files of a bundle that this package writes itself.
const (
	infoName      = "Info.plist"
	profileName   = "embedded.mobileprovision"
	signatureDir  = "_CodeSignature"
	resourcesName = signatureDir + "/CodeResources"
)

// idPattern is what Apple accepts in a bundle ID.
var idPattern = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*$`)

// checkName rejects a name that is not that of one file or folder on every
// system that may hold the app.
func checkName(what, name string) error {
	if name == "" {
		return fmt.Errorf("ipa: the app has no %s", what)
	}
	if strings.ContainsAny(name, `/\:*?"<>|`) || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }) ||
		strings.HasPrefix(name, ".") || strings.TrimRight(name, " .") != name {
		return fmt.Errorf(`ipa: %q cannot be the %s: it is the name of a file, so leave out / \ : * ? " < > | and a dot at the start or the end`, name, what)
	}
	return nil
}

// bundleInfo returns the bundle ID and the executable's name of an Info.plist.
func bundleInfo(info plist.Dict) (id, executable string, err error) {
	id, _ = info["CFBundleIdentifier"].(string)
	if !idPattern.MatchString(id) {
		return "", "", fmt.Errorf("ipa: the CFBundleIdentifier %q of %s is not a bundle ID: use letters, digits and hyphens in parts joined by dots, such as \"com.example.notes\"", id, infoName)
	}
	executable, _ = info["CFBundleExecutable"].(string)
	if err := checkName("CFBundleExecutable of "+infoName, executable); err != nil {
		return "", "", err
	}
	return id, executable, nil
}

// WriteApp writes <dir>/<Name>.app and returns its path. An app that was
// there is replaced, once the new one is complete.
func WriteApp(dir string, app App) (string, error) {
	if err := checkName("name of the app", app.Name); err != nil {
		return "", err
	}
	_, executable, err := bundleInfo(app.Info)
	if err != nil {
		return "", err
	}
	info, err := plist.Marshal(app.Info)
	if err != nil {
		return "", fmt.Errorf("ipa: %s: %w", infoName, err)
	}
	program, err := os.ReadFile(app.Program)
	if err != nil {
		return "", fmt.Errorf("ipa: the executable: %w", err)
	}
	if _, err := parseMachO(program); err != nil {
		return "", fmt.Errorf("ipa: the executable %s %w", app.Program, err)
	}
	for name := range app.Files {
		first, _, _ := strings.Cut(name, "/")
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\\x00") {
			return "", fmt.Errorf("ipa: %q is not the path of a file in the app; write it with slashes and without \"..\", such as \"en.lproj/a.strings\"", name)
		}
		if name == infoName || name == profileName || first == executable || first == signatureDir {
			return "", fmt.Errorf("ipa: %q cannot be one of the files of the app: that place is taken", name)
		}
	}

	target := filepath.Join(dir, app.Name+".app")
	if _, err := os.Lstat(target); err == nil {
		// What is deleted has to be an app.
		if _, err := os.Stat(filepath.Join(target, infoName)); err != nil {
			return "", fmt.Errorf("ipa: %s is there and is not an app; move it away", target)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("ipa: %w", err)
	}
	work, err := os.MkdirTemp(dir, ".ipa-*")
	if err != nil {
		return "", fmt.Errorf("ipa: %w", err)
	}
	defer os.RemoveAll(work)
	bundle := filepath.Join(work, "app")
	put := func(name string, data []byte, mode fs.FileMode) {
		if err != nil {
			return
		}
		file := filepath.Join(bundle, filepath.FromSlash(name))
		if err = os.MkdirAll(filepath.Dir(file), 0o755); err == nil {
			err = os.WriteFile(file, data, mode)
		}
	}
	put(infoName, info, 0o644)
	put(executable, program, 0o755)
	for _, name := range slices.Sorted(maps.Keys(app.Files)) {
		put(name, app.Files[name], 0o644)
	}
	if err == nil {
		err = os.RemoveAll(target)
	}
	if err == nil {
		err = os.Rename(bundle, target)
	}
	if err != nil {
		return "", fmt.Errorf("ipa: writing %s: %w", target, err)
	}
	return target, nil
}

// readInfo reads the Info.plist of an app folder.
func readInfo(appDir string) (raw []byte, id, executable string, err error) {
	raw, err = os.ReadFile(filepath.Join(appDir, infoName))
	if err != nil {
		return nil, "", "", fmt.Errorf("ipa: %s is not an iPhone app: %w", appDir, err)
	}
	info, err := plist.UnmarshalDict(raw)
	if err != nil {
		return nil, "", "", fmt.Errorf("ipa: %s of %s: %w", infoName, appDir, err)
	}
	id, executable, err = bundleInfo(info)
	return raw, id, executable, err
}

// walk calls f for each folder and file of the app, by slash path, in order.
func walk(appDir string, f func(name string, d fs.DirEntry) error) error {
	return filepath.WalkDir(appDir, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return fmt.Errorf("%s is a link or a special file; an app has only files and folders", file)
		}
		name, err := filepath.Rel(appDir, file)
		if err != nil {
			return err
		}
		return f(filepath.ToSlash(name), d)
	})
}

// zipTime is the time of every entry, the day that Apple counts from.
var zipTime = time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)

// Zip writes the .ipa of an app folder at path. It depends only on the
// names, the contents and the executable bits of the files.
func Zip(path, appDir string) error {
	_, _, executable, err := readInfo(appDir)
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(appDir)
	if err != nil {
		return fmt.Errorf("ipa: %w", err)
	}
	if !strings.HasSuffix(abs, ".app") {
		return fmt.Errorf("ipa: the folder %s has to be named <name>.app", abs)
	}
	return writeFile(path, 0o644, func(w io.Writer) error {
		return zipApp(w, abs, executable)
	})
}

func zipApp(out io.Writer, appDir, executable string) error {
	type entry struct {
		name string
		mode fs.FileMode
		file string // "" for a folder
	}
	root := "Payload/" + filepath.Base(appDir)
	entries := []entry{{name: "Payload/", mode: fs.ModeDir | 0o755}}
	err := walk(appDir, func(name string, d fs.DirEntry) error {
		e := entry{name: path.Join(root, name), mode: 0o644}
		if d.IsDir() {
			e.name += "/"
			e.mode = fs.ModeDir | 0o755
		} else {
			e.file = filepath.Join(appDir, filepath.FromSlash(name))
			info, err := d.Info()
			if err != nil {
				return err
			}
			// Windows has no such bit: the app's own program always gets it.
			if name == executable || info.Mode()&0o111 != 0 {
				e.mode = 0o755
			}
		}
		entries = append(entries, e)
		return nil
	})
	if err != nil {
		return err
	}
	slices.SortFunc(entries, func(a, b entry) int { return strings.Compare(a.name, b.name) })

	z := zip.NewWriter(out)
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(w, flate.DefaultCompression)
	})
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Modified: zipTime}
		h.SetMode(e.mode)
		var data []byte
		if e.file != "" {
			h.Method = zip.Deflate
			if data, err = os.ReadFile(e.file); err != nil {
				return err
			}
		}
		w, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	return z.Close()
}

// writeFile writes path through a temporary file beside it, so that it never
// holds half of the contents.
func writeFile(path string, mode fs.FileMode, write func(io.Writer) error) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".ipa-*")
	if err != nil {
		return fmt.Errorf("ipa: %w", err)
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
			err = fmt.Errorf("ipa: writing %s: %w", path, err)
		}
	}()
	if err = write(f); err != nil {
		return err
	}
	if err = f.Chmod(mode); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func writeBytes(path string, mode fs.FileMode, data []byte) error {
	return writeFile(path, mode, func(w io.Writer) error {
		_, err := io.Copy(w, bytes.NewReader(data))
		return err
	})
}
