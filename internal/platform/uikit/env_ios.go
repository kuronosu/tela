//go:build cgobindings

package uikit

import (
	"os"
	"path/filepath"
	"time"

	"github.com/ebitengine/purego/objc"
	"golang.org/x/sys/unix"
)

func init() {
	logOutput()
	if load() != nil {
		return // New reports it
	}
	// Go does not read the zone on iOS: time.Local would be UTC. The app
	// carries zoneinfo.zip; without it the offset of today has to do.
	if exe, err := os.Executable(); err == nil {
		_ = os.Setenv("ZONEINFO", filepath.Join(filepath.Dir(exe), "zoneinfo.zip"))
	}
	zone := send(class("NSTimeZone"), "localTimeZone")
	name := goString(send(zone, "name"))
	if l, err := time.LoadLocation(name); err == nil && name != "" {
		time.Local = l
	} else {
		time.Local = time.FixedZone(goString(send(zone, "abbreviation")), objc.Send[int](zone, sel("secondsFromGMT")))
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
