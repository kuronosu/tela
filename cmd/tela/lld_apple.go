package main

import (
	"debug/macho"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The linker of a program for iOS (ADR-420): LLVM's ld64.lld on any system,
// with nothing of Apple's. The program names its system functions in
// //go:cgo_import_dynamic lines, with the library of each, and tela writes the
// stub libraries that the linker wants from those lines.

const (
	iosMinVersion = "15.0"
	iosSDKVersion = "18.0" // the behavior UIKit gives the app
	libSystem     = "/usr/lib/libSystem.B.dylib"
)

// appleLink links the objects among args, those of a C compiler's driver.
func appleLink(cfg linkConfig, args []string, stdout, stderr io.Writer) error {
	var objects []string
	out := ""
	for i, a := range args {
		switch {
		case strings.HasSuffix(a, ".c"):
			return errors.New("unsupported") // the Go linker asks what a compiler can do
		case strings.HasSuffix(a, ".o"):
			objects = append(objects, a)
		case a == "-o" && i+1 < len(args):
			out = args[i+1]
		}
	}
	if len(objects) == 0 || out == "" {
		return fmt.Errorf("nothing to link in %q", args)
	}
	library, err := appleImports(cfg.AppleSources)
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
				return fmt.Errorf("no //go:cgo_import_dynamic line in the program's packages names the library of %s", strings.TrimPrefix(s, "_"))
			}
			symbols[lib] = append(symbols[lib], s)
		}
	}
	dir, err := os.MkdirTemp("", linkerName)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	cmd := []string{"-arch", "arm64", "-platform_version", "ios", iosMinVersion, iosSDKVersion, "-adhoc_codesign", "-S", "-o", out}
	cmd = append(cmd, objects...)
	for lib, names := range symbols {
		slices.Sort(names)
		stub := filepath.Join(dir, strings.ReplaceAll(lib, "/", "_")+".tbd")
		if err := os.WriteFile(stub, []byte(appleStub(lib, slices.Compact(names))), 0o600); err != nil {
			return err
		}
		cmd = append(cmd, stub)
	}
	ld := exec.Command(cfg.LLD, cmd...)
	ld.Stdout, ld.Stderr = stdout, stderr
	return ld.Run()
}

// appleStub is a text-based stub library (.tbd).
func appleStub(lib string, symbols []string) string {
	return fmt.Sprintf("--- !tapi-tbd\ntbd-version: 4\ntargets: [ arm64-ios ]\ninstall-name: '%s'\nexports:\n"+
		"  - targets: [ arm64-ios ]\n    symbols: [ '%s' ]\n...\n", lib, strings.Join(symbols, "', '"))
}

var (
	importPragma     = regexp.MustCompile(`(?m)^//go:cgo_import_dynamic\s+\S+\s+([^\s#]+)\S*\s+"(/[^"]+)"`)
	frameworkVersion = regexp.MustCompile(`/Versions/[A-Z]/`) // frameworks are flat on iOS
)

// appleImports maps the functions that the Go files in the folders import to
// their libraries. A folder may not be there.
func appleImports(dirs []string) (map[string]string, error) {
	library := map[string]string{}
	for _, dir := range dirs {
		files, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
				continue
			}
			src, err := os.ReadFile(filepath.Join(dir, f.Name()))
			if err != nil {
				return nil, err
			}
			for _, m := range importPragma.FindAllSubmatch(src, -1) {
				library[string(m[1])] = frameworkVersion.ReplaceAllString(string(m[2]), "/")
			}
		}
	}
	return library, nil
}
