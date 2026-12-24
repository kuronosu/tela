// Command iosld links a Go program for iOS on any system, as the external
// linker (-extld) of `go build`. It needs LLVM's ld64.lld and nothing of
// Apple's: the program names its system functions in //go:cgo_import_dynamic
// lines, with the library of each, and iosld writes the stub libraries the
// linker wants from those lines.
//
// IOSLD_SOURCES lists the folders with the lines, as a PATH does.
package main

import (
	"debug/macho"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	minVersion = "15.0"
	sdkVersion = "18.0" // the behavior UIKit gives the app
	libSystem  = "/usr/lib/libSystem.B.dylib"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "iosld:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	var objects []string
	out := ""
	for i, a := range args {
		switch {
		case strings.HasSuffix(a, ".c"):
			return fmt.Errorf("no C: %s", a) // the go command asks what a compiler can do
		case strings.HasSuffix(a, ".o"):
			objects = append(objects, a)
		case a == "-o" && i+1 < len(args):
			out = args[i+1]
		}
	}
	if len(objects) == 0 || out == "" {
		return fmt.Errorf("nothing to link in %q", args)
	}
	library, err := imports(filepath.SplitList(os.Getenv("IOSLD_SOURCES")))
	if err != nil {
		return err
	}
	symbols := map[string][]string{libSystem: {"dyld_stub_binder"}}
	for _, o := range objects {
		f, err := macho.Open(o)
		if err != nil {
			return err
		}
		names, err := f.ImportedSymbols()
		_ = f.Close()
		if err != nil {
			return err
		}
		for _, s := range names {
			lib, ok := library[strings.TrimPrefix(s, "_")]
			if !ok {
				return fmt.Errorf("no //go:cgo_import_dynamic line names the library of %s", s)
			}
			symbols[lib] = append(symbols[lib], s)
		}
	}
	dir, err := os.MkdirTemp("", "iosld")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	cmd := []string{"-arch", "arm64", "-platform_version", "ios", minVersion, sdkVersion, "-adhoc_codesign", "-S", "-o", out}
	cmd = append(cmd, objects...)
	for lib, names := range symbols {
		slices.Sort(names)
		stub := filepath.Join(dir, strings.ReplaceAll(lib, "/", "_")+".tbd")
		if err := os.WriteFile(stub, []byte(tbd(lib, slices.Compact(names))), 0o600); err != nil {
			return err
		}
		cmd = append(cmd, stub)
	}
	ld := exec.Command("ld64.lld", cmd...)
	ld.Stdout, ld.Stderr = os.Stdout, os.Stderr
	return ld.Run()
}

func tbd(lib string, symbols []string) string {
	return fmt.Sprintf("--- !tapi-tbd\ntbd-version: 4\ntargets: [ arm64-ios ]\ninstall-name: '%s'\nexports:\n"+
		"  - targets: [ arm64-ios ]\n    symbols: [ '%s' ]\n...\n", lib, strings.Join(symbols, "', '"))
}

var (
	pragma  = regexp.MustCompile(`(?m)^//go:cgo_import_dynamic\s+\S+\s+([^\s#]+)\S*\s+"(/[^"]+)"`)
	version = regexp.MustCompile(`/Versions/[A-Z]/`) // frameworks are flat on iOS
)

// imports maps the functions that the folders' Go files import to libraries.
func imports(dirs []string) (map[string]string, error) {
	library := map[string]string{}
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			src, err := os.ReadFile(path)
			for _, m := range pragma.FindAllSubmatch(src, -1) {
				library[string(m[1])] = version.ReplaceAllString(string(m[2]), "/")
			}
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return library, nil
}
