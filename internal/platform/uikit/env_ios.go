//go:build cgobindings

package uikit

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ebitengine/purego/objc"
	"golang.org/x/sys/unix"
)

func init() {
	logOutput()
	exe, err := os.Executable()
	bundle := filepath.Dir(exe)
	if err == nil {
		setEnv(filepath.Join(bundle, "tela.env"))
	}
	if load() != nil {
		return // New reports it
	}
	// Go does not read the zone on iOS: time.Local would be UTC. The app
	// carries zoneinfo.zip; without it the offset of today has to do.
	if err == nil {
		_ = os.Setenv("ZONEINFO", filepath.Join(bundle, "zoneinfo.zip"))
	}
	// The language, where internal/text looks for it. iOS puts first the one
	// chosen for this app in the Settings.
	if os.Getenv("LANG") == "" {
		if l := goString(send(send(class("NSLocale"), "preferredLanguages"), "firstObject")); l != "" {
			_ = os.Setenv("LANG", l)
		}
	}
	zone := send(class("NSTimeZone"), "localTimeZone")
	name := goString(send(zone, "name"))
	if l, err := time.LoadLocation(name); err == nil && name != "" {
		time.Local = l
	} else {
		time.Local = time.FixedZone(goString(send(zone, "abbreviation")), objc.Send[int](zone, sel("secondsFromGMT")))
	}
}

// setEnv sets the environment variables of a file, a NAME=value to a line,
// which build.sh puts in the app of a test: a phone has no other way to give
// a program one.
func setEnv(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for line := range strings.Lines(string(b)) {
		if name, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok && name != "" {
			_ = os.Setenv(name, value)
		}
	}
}

// logOutput sends what the program prints, a panic included, to
// Documents/tela.log, and keeps the log of the run before.
func logOutput() {
	dir := filepath.Join(os.Getenv("HOME"), "Documents")
	path := filepath.Join(dir, "tela.log")
	_ = os.Rename(path, filepath.Join(dir, "tela.previous.log"))
	f, err := os.Create(path)
	if err != nil {
		return
	}
	defer f.Close()
	_ = unix.Dup2(int(f.Fd()), 1)
	_ = unix.Dup2(int(f.Fd()), 2)
}
