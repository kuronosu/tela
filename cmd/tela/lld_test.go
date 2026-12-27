package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// goLinkArgs are what the linker of Go 1.28rc1 passes to -extld for an
// Android library built with -s -w.
var goLinkArgs = []string{"-s", "-Wl,-z,relro", "-shared", "-Wl,-z,nodelete", "-Wl,-Bsymbolic", "-Wl,--build-id=0x9064",
	"-o", "a.out", "-rdynamic", "/tmp/go-link/go.o", "-ldl", "-llog"}

func TestLLDArgs(t *testing.T) {
	cfg := androidLinkConfig("ld.lld", androidArches["arm64"], "/stubs")
	got, err := lldArgs(cfg, goLinkArgs)
	if err != nil {
		t.Fatal(err)
	}
	want := "-EL --fix-cortex-a53-843419 -m aarch64linux -z now -z relro --pack-dyn-relocs=android+relr " +
		"--hash-style=gnu --build-id --eh-frame-hdr -L/stubs " +
		"-s -z relro -shared -z nodelete -Bsymbolic --build-id=0x9064 -o a.out --export-dynamic /tmp/go-link/go.o -ldl -llog " +
		"--no-as-needed -landroid -laaudio -lmediandk -llog -ldl -lc --unresolved-symbols=ignore-all -z max-page-size=16384"
	if strings.Join(got, " ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
	x86 := androidLinkConfig("ld.lld", androidArches["amd64"], "/stubs")
	if got, err = lldArgs(x86, []string{"-m64", "-fuse-ld=lld", "-Qunused-arguments", "go.o"}); err != nil ||
		slices.Contains(got, "-EL") || !slices.Contains(got, "elf_x86_64") || slices.Contains(got, "-m64") {
		t.Errorf("amd64: %q, %v", got, err)
	}
	for _, args := range [][]string{{"-mwindows"}, {"-o"}} {
		if _, err := lldArgs(cfg, args); err == nil {
			t.Errorf("%q was accepted", args)
		}
	}
}

func TestLinkerCall(t *testing.T) {
	for argv0, want := range map[string]bool{
		"/tmp/x/tela-extld": true, "tela-extld.EXE": true, "/usr/bin/tela": false, "tela-extld-2": false,
	} {
		if isLinkerCall(argv0) != want {
			t.Errorf("isLinkerCall(%q) is %v", argv0, !want)
		}
	}
	dir := t.TempDir()
	linker, err := installLinker(dir, linkConfig{LLD: filepath.Join(dir, "none")})
	if err != nil {
		t.Fatal(err)
	}
	if !isLinkerCall(linker) {
		t.Errorf("%s is not known as the linker", linker)
	}
	// The probes of the Go linker, which need no lld.
	var out, errs strings.Builder
	probe := func(flag string) int {
		return runLinkerCall([]string{linker, "-o", "a.out", flag, "/tmp/trivial.c"}, &out, &errs)
	}
	if code := probe("-Wl,--build-id=0x1234"); code != 0 {
		t.Errorf("--build-id is not supported: %s", errs.String())
	}
	for _, flag := range []string{"-Qunused-arguments", "-Wl,--compress-debug-sections=zlib", "-no-pie"} {
		if probe(flag) == 0 {
			t.Errorf("%s is said to be supported", flag)
		}
	}
	errs.Reset()
	if runLinkerCall([]string{linker, "go.o"}, &out, &errs) != 1 || !strings.HasPrefix(errs.String(), linkerName+": ") {
		t.Errorf("an lld that is not there: %q", errs.String())
	}
}

func TestExtldFlag(t *testing.T) {
	for path, want := range map[string]string{
		"/tmp/a/tela-extld":   "-extld=/tmp/a/tela-extld",
		`C:\Users\A B\ld.exe`: `"-extld='C:\Users\A B\ld.exe'"`,
		"/tmp/o'brien x/ld":   "",
		"/tmp/o'brien/ld":     "-extld=/tmp/o'brien/ld",
	} {
		got, err := extldFlag(path)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, %v, want %q", path, got, err, want)
		}
	}
}

func TestFindLLDWithAVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a name of Debian's and Ubuntu's packages")
	}
	first, second := t.TempDir(), t.TempDir()
	t.Setenv("PATH", first+string(filepath.ListSeparator)+second)
	want := filepath.Join(second, "ld64.lld-20")
	for path, mode := range map[string]os.FileMode{
		filepath.Join(first, "ld64.lld-9"):    0o755,
		filepath.Join(first, "ld64.lld-18"):   0o755,
		filepath.Join(first, "ld64.lld-21"):   0o644, // not a program
		filepath.Join(first, "ld64.lld-next"): 0o755,
		filepath.Join(first, "ld.lld-22"):     0o755,
		want:                                  0o755,
	} {
		if err := os.WriteFile(path, nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := findLLD("ld64.lld", nil); err != nil || got != want {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
	plain := filepath.Join(second, "ld64.lld")
	if err := os.WriteFile(plain, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := findLLD("ld64.lld", nil); err != nil || got != plain {
		t.Errorf("got %q, %v, want the one without a version", got, err)
	}
}

func TestFindLLDInTheNDK(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	name := "ld.lld"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	sdk := t.TempDir()
	if _, err := findLLD("ld.lld", []string{sdk}); err == nil || !strings.Contains(err.Error(), "install LLVM's lld") {
		t.Errorf("no linker: %v", err)
	}
	var want string
	for _, version := range []string{"9.0.1", "27.0.12077973", "26.3.1"} {
		path := filepath.Join(sdk, "ndk", version, "toolchains", "llvm", "prebuilt", "host", "bin", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(version, "27") {
			want = path
		}
	}
	if got, err := findLLD("ld.lld", []string{t.TempDir(), sdk}); err != nil || got != want {
		t.Errorf("got %q, %v, want the newest NDK's %q", got, err, want)
	}
}
