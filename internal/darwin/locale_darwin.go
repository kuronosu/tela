//go:build darwin

package darwin

import (
	"bytes"
	"fmt"
	"sync"
)

// The user's languages, from CoreFoundation's CFLocale. This file opens
// CoreFoundation on first use, on its own, not through Load: a program
// without a window (a server, a command) asks too, and needs neither AppKit
// nor the Objective-C runtime. The functions are thread-safe.

// The bound functions (CF objects are uintptr, CFIndex is int).
var loc struct {
	release          func(cf uintptr)
	preferred        func() uintptr
	current          func() uintptr
	identifier       func(locale uintptr) uintptr
	arrayCount       func(a uintptr) int
	arrayValue       func(a uintptr, i int) uintptr
	stringGetCString func(s uintptr, buf *byte, size int, encoding uint32) bool
}

var (
	locOnce sync.Once
	locErr  error
)

func loadLocale() error {
	locOnce.Do(func() {
		locErr = loadOptional(frameworkCF, func(lib uintptr) {
			bind(&loc.release, lib, "CFRelease")
			bind(&loc.preferred, lib, "CFLocaleCopyPreferredLanguages")
			bind(&loc.current, lib, "CFLocaleCopyCurrent")
			bind(&loc.identifier, lib, "CFLocaleGetIdentifier")
			bind(&loc.arrayCount, lib, "CFArrayGetCount")
			bind(&loc.arrayValue, lib, "CFArrayGetValueAtIndex")
			bind(&loc.stringGetCString, lib, "CFStringGetCString")
		})
		if locErr != nil {
			locErr = fmt.Errorf("darwin: the user's languages: %w", locErr)
		}
	})
	return locErr
}

// PreferredLanguages returns the languages the user prefers, the first
// first, as CoreFoundation writes them ("es-419", "zh-Hans-CN"):
// CFLocaleCopyPreferredLanguages. It is the user's own list, whatever the
// localizations that the app's bundle declares. When the list is empty, it
// returns the identifier of the current locale ("es_CO"). It returns nil
// when CoreFoundation does not open or says nothing.
func PreferredLanguages() []string {
	if loadLocale() != nil {
		return nil
	}
	var out []string
	if a := loc.preferred(); a != 0 {
		defer loc.release(a)
		for i := range loc.arrayCount(a) {
			// The array keeps its strings: they are not released here.
			if s := localeString(loc.arrayValue(a, i)); s != "" {
				out = append(out, s)
			}
		}
	}
	if len(out) == 0 {
		if s := currentLocale(); s != "" {
			out = []string{s}
		}
	}
	return out
}

// currentLocale returns the identifier of the user's current locale, after
// loadLocale.
func currentLocale() string {
	l := loc.current()
	if l == 0 {
		return ""
	}
	defer loc.release(l)
	// The locale keeps its identifier.
	return localeString(loc.identifier(l))
}

// localeString returns the text of the CFString s, a language or locale
// identifier ("" for NULL or one over 255 bytes).
func localeString(s uintptr) string {
	if s == 0 {
		return ""
	}
	var buf [256]byte
	if !loc.stringGetCString(s, &buf[0], len(buf), cfStringEncodingUTF8) {
		return ""
	}
	b, _, _ := bytes.Cut(buf[:], []byte{0})
	return string(b)
}
