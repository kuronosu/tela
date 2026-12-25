// Package shim holds what tela build puts into an Android app that the Go
// compiler does not make (ADR-420): the Java classes of the Activity, compiled
// from the sources in dev/telaui. Only cmd/tela imports it.
//
// classes.dex is checked in: building an app needs no JDK and no Android SDK.
// After a change to the Java sources, make it again with
//
//	go generate ./internal/platform/android/shim
//
// which needs javac and the SDK's platform 36 and build tools 36.0.0.
package shim

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"slices"
)

//go:generate go run gen.go

//go:embed classes.dex
var dex []byte

// Dex returns classes.dex.
func Dex() []byte { return dex }

// SourcesHash is a hash of the Java sources under root, the folder of this
// package: of their names and their contents, with LF line ends. gen.go writes
// it beside classes.dex, and a test compares the two.
func SourcesHash(root fs.FS) (string, error) {
	names, err := fs.Glob(root, "dev/telaui/*.java")
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", fmt.Errorf("no Java sources in dev/telaui")
	}
	slices.Sort(names)
	h := sha256.New()
	for _, name := range names {
		src, err := fs.ReadFile(root, name)
		if err != nil {
			return "", err
		}
		src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
		fmt.Fprintf(h, "%s %d\n", name, len(src))
		h.Write(src)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
