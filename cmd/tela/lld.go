package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// The external linker of a build without C (ADR-452). The Go linker hands a
// c-shared program to -extld with the arguments of a C compiler's driver, and
// tela is that program: it translates them for LLVM's lld. -extld takes a
// program and no arguments of ours, so tela puts a link to itself in a
// temporary folder under linkerName, with a linkConfig beside it, and knows
// the call by the name.

const linkerName = "tela-extld"

// linkConfig is what the call reads beside itself.
type linkConfig struct {
	// LLD is the linker to run.
	LLD string
	// Before and After go around the arguments of the Go linker.
	Before, After []string
	// AppleSources, for a program of iOS, are the folders of its packages
	// (appleLink).
	AppleSources []string
}

// isLinkerCall reports whether argv0 names tela's linker.
func isLinkerCall(argv0 string) bool {
	name := filepath.Base(argv0)
	if ext := filepath.Ext(name); strings.EqualFold(ext, ".exe") {
		name = strings.TrimSuffix(name, ext)
	}
	return name == linkerName
}

// installLinker puts in dir the linker that reads cfg, and returns it.
func installLinker(dir string, cfg linkConfig) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, linkerName+".json"), data, 0o600); err != nil {
		return "", err
	}
	path := filepath.Join(dir, linkerName)
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	// A symbolic link, else (Windows asks a privilege for one) a hard link,
	// else a copy.
	if os.Symlink(self, path) == nil || os.Link(self, path) == nil {
		return path, nil
	}
	exe, err := os.ReadFile(self)
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, exe, 0o755)
}

// runLinkerCall is tela run as the external linker; argv is os.Args.
func runLinkerCall(argv []string, stdout, stderr io.Writer) int {
	err := func() error {
		data, err := os.ReadFile(filepath.Join(filepath.Dir(argv[0]), linkerName+".json"))
		if err != nil {
			return err
		}
		var cfg linkConfig
		if err := json.Unmarshal(data, &cfg); err != nil {
			return err
		}
		if len(cfg.AppleSources) > 0 {
			return appleLink(cfg, argv[1:], stdout, stderr)
		}
		if probe, supported := linkerProbe(argv[1:]); probe {
			if !supported {
				return errors.New("unsupported")
			}
			return nil
		}
		args, err := lldArgs(cfg, argv[1:])
		if err != nil {
			return err
		}
		cmd := exec.Command(cfg.LLD, args...)
		cmd.Stdout, cmd.Stderr = stdout, stderr
		return cmd.Run()
	}()
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", linkerName, err)
		return 1
	}
	return 0
}

// linkerProbe recognizes the calls by which the Go linker asks whether a flag
// is supported, each with a C program to compile. There is no C compiler
// here: the answer is yes for the flags that lld takes and that change the
// program, and no for the rest, which the Go linker then leaves out.
func linkerProbe(args []string) (probe, supported bool) {
	for _, a := range args {
		if strings.HasSuffix(a, ".c") {
			probe = true
		}
		if strings.HasPrefix(a, "-Wl,--build-id=") {
			supported = true
		}
	}
	return probe, probe && supported
}

// lldArgs translates the arguments of a C compiler's driver, as the Go linker
// writes them, into lld's.
func lldArgs(cfg linkConfig, args []string) ([]string, error) {
	out := slices.Clone(cfg.Before)
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-o" || a == "-L":
			if i+1 == len(args) {
				return nil, fmt.Errorf("%s without its value", a)
			}
			out = append(out, a, args[i+1])
			i++
		case !strings.HasPrefix(a, "-"), a == "-s", a == "-shared",
			strings.HasPrefix(a, "-l"), strings.HasPrefix(a, "-L"):
			out = append(out, a)
		case strings.HasPrefix(a, "-Wl,"):
			out = append(out, strings.Split(a, ",")[1:]...)
		case a == "-rdynamic":
			out = append(out, "--export-dynamic")
		case a == "-Qunused-arguments", a == "-pthread", a == "-nostdlib", a == "-m64",
			strings.HasPrefix(a, "-fuse-ld="):
			// The driver's own.
		default:
			return nil, fmt.Errorf("tela does not know the argument %q of the linker: report it, with the version of Go", a)
		}
	}
	return append(out, cfg.After...), nil
}

// stubLibraries writes in dir an empty shared library for each name, which
// stands for the system's: the linker writes its name down, and the system's
// loader finds the symbols.
func stubLibraries(lld, emulation, dir string, names []string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// An empty linker script: lld wants an input.
	empty := filepath.Join(dir, "empty.ld")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		return err
	}
	for _, name := range names {
		lib := "lib" + name + ".so"
		cmd := exec.Command(lld, "-m", emulation, "-shared", "-soname", lib, "-o", filepath.Join(dir, lib), empty)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %v\n%s", lld, err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// extldFlag is the linker flag that names path as the external linker. It is
// quoted twice where it has to be: the go command splits -ldflags into flags,
// and the linker splits -extld into a program and its arguments.
func extldFlag(path string) (string, error) {
	quote := func(s string) (string, error) {
		switch {
		case !strings.ContainsAny(s, " \t\r\n") && !strings.HasPrefix(s, "'") && !strings.HasPrefix(s, `"`):
			return s, nil
		case !strings.Contains(s, "'"):
			return "'" + s + "'", nil
		case !strings.Contains(s, `"`):
			return `"` + s + `"`, nil
		}
		return "", fmt.Errorf("the temporary folder %s has spaces and both kinds of quotes; set TMPDIR to another", s)
	}
	inner, err := quote(path)
	if err != nil {
		return "", err
	}
	return quote("-extld=" + inner)
}

// findLLD finds LLVM's linker by the name it has for a system (ld.lld for
// ELF, ld64.lld for Apple's): in PATH, also with the version at its end, as
// Debian and Ubuntu call Apple's (ld64.lld-18), else in the newest NDK of the
// Android SDKs.
func findLLD(name string, sdks []string) (string, error) {
	if path, err := exec.LookPath(name); err == nil {
		return filepath.Abs(path)
	}
	newest, versioned := 0, ""
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		found, _ := filepath.Glob(filepath.Join(dir, name+"-*"))
		for _, path := range found {
			version, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(path), name+"-"))
			if err != nil || version <= newest {
				continue
			}
			if path, err = exec.LookPath(path); err == nil {
				newest, versioned = version, path
			}
		}
	}
	if versioned != "" {
		return filepath.Abs(versioned)
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, sdk := range sdks {
		ndks, err := os.ReadDir(filepath.Join(sdk, "ndk"))
		if err != nil {
			continue
		}
		slices.SortFunc(ndks, func(a, b fs.DirEntry) int { return compareDotted(b.Name(), a.Name()) })
		for _, ndk := range ndks {
			found, _ := filepath.Glob(filepath.Join(sdk, "ndk", ndk.Name(), "toolchains", "llvm", "prebuilt", "*", "bin", name))
			if len(found) > 0 {
				return found[0], nil
			}
		}
	}
	return "", fmt.Errorf("LLVM's linker %s was not found in PATH nor in an NDK of the Android SDK; install LLVM's lld (Debian, Ubuntu and Fedora: the package lld; Arch: pacman -S lld; macOS: brew install lld; Windows: winget install LLVM.LLVM)", name)
}

// compareDotted compares versions such as 27.0.12077973 by their numbers.
func compareDotted(a, b string) int {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(x), len(y)) {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if c := cmp.Compare(m, n); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(x), len(y))
}
