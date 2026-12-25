//go:build android && cgobindings

package android

import (
	"bufio"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// environment are the variables the Activity sets: the app's folders, and
// Tela's development switches from the intent of a debuggable app (SWITCHES
// in TelaActivity.java).
var environment = []string{"HOME", "TMPDIR", "XDG_CACHE_HOME", "TELA_BACKEND", "TELA_DEBUG",
	"TELA_RENDERER", "TELA_GPU_DEVICE", "TELA_GPU_TRACE", "TELA_PRESENT"}

func init() {
	for _, k := range environment {
		if v := getenv(k); v != "" {
			_ = os.Setenv(k, v)
		}
	}
	// Go does not read the zone on Android: time.Local would be UTC.
	if l, err := time.LoadLocation(getenv("TZ")); err == nil {
		time.Local = l
	}
	if len(os.Args) == 0 {
		os.Args = []string{"app"}
	}
	// Android starts every app in the mode of a setuid program, where Go sets
	// GOTRACEBACK to none and a panic says nothing of where it was.
	debug.SetTraceback("single")
	logOutput()
}

// logOutput sends what the program prints to logcat, under the tag Tela:
// an app's standard output goes nowhere.
func logOutput() {
	r, w, err := os.Pipe()
	if err != nil {
		return
	}
	_ = unix.Dup3(int(w.Fd()), 1, 0)
	_ = unix.Dup3(int(w.Fd()), 2, 0)
	go func() {
		const info = 4
		tag := cstr("Tela")
		s := bufio.NewReader(r)
		for {
			line, err := s.ReadString('\n')
			if line = strings.TrimRight(line, "\n"); line != "" {
				aLog(info, tag, cstr(line))
			}
			if err != nil {
				return
			}
		}
	}()
}
