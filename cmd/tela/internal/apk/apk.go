// Package apk writes and signs Android packages in pure Go, with neither the
// Android SDK nor a JDK (ADR-420): the binary manifest and the resource
// table that aapt2 would compile, the aligned zip that zipalign would leave
// and the APK Signature Scheme v2 that apksigner would add.
//
// The manifest is that of the Java shim
// (internal/platform/android/shim/AndroidManifest.xml); the package asks for
// Android 12 (API 31) or later, so it carries no v1 (JAR) signature.
//
// The bytes before the signature depend only on the inputs, and an RSA
// signature does too.
package apk

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The API levels of the package: the oldest one that the shim supports, and
// the one whose behavior it is written for.
const (
	minSDK    = 31
	targetSDK = 36
)

// maxID is the longest package name the resource table has room for.
const maxID = 127

// libAlign is the alignment of the libraries in the package: the system maps
// them from it, in pages that are 16 KiB on new phones.
const libAlign = 16384

// App is what goes in the package.
type App struct {
	ID, Name    string            // package and label
	Version     string            // versionName, "" is "0.1"
	Code        int               // versionCode, 0 is 1
	Debuggable  bool              // lets a debugger and run-as into the app
	Permissions []string          // full names, "android.permission.CAMERA"
	Features    []string          // <uses-feature android:required="false">
	Icon        []byte            // a square PNG, nil for the system's icon
	Dex         []byte            // classes.dex
	Libs        map[string]string // ABI ("arm64-v8a") -> path of its libapp.so
}

var idPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

var abis = []string{"arm64-v8a", "armeabi-v7a", "riscv64", "x86", "x86_64"}

// check rejects what Android would only reject when the package is installed,
// or not at all.
func (a *App) check() error {
	if !idPattern.MatchString(a.ID) {
		return fmt.Errorf("apk: %q is not a package name Android accepts: use two or more parts joined by dots, each of letters, digits and \"_\" starting with a letter (no hyphens), such as \"com.example.notes\"", a.ID)
	}
	if len(a.ID) > maxID {
		return fmt.Errorf("apk: the package name %q has %d characters; use %d at most", a.ID, len(a.ID), maxID)
	}
	if a.Code < 0 || a.Code > math.MaxInt32 {
		return fmt.Errorf("apk: version code %d is out of range; use a number from 1 to %d", a.Code, math.MaxInt32)
	}
	for _, p := range a.Permissions {
		if !strings.Contains(p, ".") || strings.ContainsAny(p, " \t\r\n") {
			return fmt.Errorf("apk: %q is not the full name of a permission; write it as \"android.permission.CAMERA\"", p)
		}
	}
	for _, f := range a.Features {
		if !strings.Contains(f, ".") || strings.ContainsAny(f, " \t\r\n") {
			return fmt.Errorf("apk: %q is not the full name of a feature; write it as \"android.hardware.camera\"", f)
		}
	}
	if len(a.Dex) == 0 {
		return errors.New("apk: there is no classes.dex; the app's activity is in it")
	}
	if len(a.Libs) == 0 {
		return errors.New("apk: there is no library; give a libapp.so for at least one ABI, such as \"arm64-v8a\"")
	}
	for abi := range a.Libs {
		if !slices.Contains(abis, abi) {
			return fmt.Errorf("apk: %q is not an Android ABI; use one of %s", abi, strings.Join(abis, ", "))
		}
	}
	return nil
}

// files returns the entries of the package, in their order in it.
func (a *App) files() ([]file, error) {
	var icon []byte
	if a.Icon != nil {
		var err error
		if icon, err = launcherIcon(a.Icon); err != nil {
			return nil, err
		}
	}
	files := []file{
		{name: "AndroidManifest.xml", data: manifest(a), deflate: true},
		// Android 11 and later want the table stored and aligned.
		{name: "resources.arsc", data: resourceTable(a.ID, icon != nil), align: 4},
	}
	if icon != nil {
		files = append(files, file{name: iconPath, data: icon, align: 4})
	}
	// Stored, so that the system maps it and does not keep a copy.
	files = append(files, file{name: "classes.dex", data: a.Dex, align: 4})
	for _, abi := range abis {
		path, ok := a.Libs[abi]
		if !ok {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("apk: the library for %s: %w", abi, err)
		}
		files = append(files, file{name: "lib/" + abi + "/libapp.so", data: data, align: libAlign})
	}
	return files, nil
}

// Write writes the aligned, signed APK of app at path, through a temporary
// file beside it, so that path never holds half a package. A nil key leaves
// it unsigned, which no phone installs.
func Write(path string, app App, key *Key) error {
	if err := app.check(); err != nil {
		return err
	}
	var alg uint32
	if key != nil {
		var err error
		if alg, err = key.algorithm(); err != nil {
			return err
		}
	}
	files, err := app.files()
	if err != nil {
		return err
	}
	z, err := buildZip(files)
	if err != nil {
		return err
	}
	var block []byte
	if key != nil {
		// The signature covers the end record as it is without the block.
		if block, err = signingBlock(key, alg, z.entries, z.directory, z.end(len(z.entries))); err != nil {
			return err
		}
	}
	return writeFile(path, z.entries, block, z.directory, z.end(len(z.entries)+len(block)))
}

// writeFile writes the parts to path, replacing it at once.
func writeFile(path string, parts ...[]byte) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".apk-*")
	if err != nil {
		return fmt.Errorf("apk: %w", err)
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
			err = fmt.Errorf("apk: writing %s: %w", path, err)
		}
	}()
	for _, p := range parts {
		if _, err = f.Write(p); err != nil {
			return err
		}
	}
	if err = f.Chmod(0o644); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
