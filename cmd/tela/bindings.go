package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/version"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// The go command that builds a program for a system whose libraries are C's
// without a C compiler (ADR-382): Go 1.28 has its runtime/cgo in Go and
// assembly, with CGO_ENABLED=bindings and GOEXPERIMENT=cgobindings. Android
// is built with it, and iOS will be.

const (
	// bindingsRelease is the first release of Go with cgo bindings.
	bindingsRelease = "go1.28"
	// bindingsGo is the toolchain that the go command is asked for when the
	// one of PATH is older.
	bindingsGo = "go1.28rc1"
	// noCompiler stands for CC: there is no C to compile, and a compiler
	// that the go command cannot find says so if that stops being true.
	noCompiler = "no-c-compiler"
)

// bindingsTool is the go command for such a build.
type bindingsTool struct {
	goBin string
	// env is the whole environment of its go commands.
	env []string
	// version is its GOVERSION.
	version string
}

// readGoVersion asks the go command for GOVERSION and GOMODCACHE in the
// current folder; tests replace it.
var readGoVersion = func(goBin string, env []string) (goVersion, modCache string, err error) {
	var v struct{ GOVERSION, GOMODCACHE string }
	err = goJSON(goBin, env, "", &v, "env", "-json", "GOVERSION", "GOMODCACHE")
	return v.GOVERSION, v.GOMODCACHE, err
}

// goJSON runs the go command in dir with env and decodes what it prints. Its
// error has what the command said.
func goJSON(goBin string, env []string, dir string, into any, args ...string) error {
	cmd := exec.Command(goBin, args...)
	cmd.Env, cmd.Dir = env, dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		// go mod download -json says what failed in its output.
		msg := strings.TrimSpace(stderr.String() + "\n" + stdout.String())
		return fmt.Errorf("go %s: %v\n%s", strings.Join(args, " "), err, msg)
	}
	if err := json.Unmarshal(stdout.Bytes(), into); err != nil {
		return fmt.Errorf("go %s printed %q", strings.Join(args, " "), strings.TrimSpace(stdout.String()))
	}
	return nil
}

// withoutEnv is env without the variable name. Names are compared without
// case, as Windows does.
func withoutEnv(env []string, name string) []string {
	out := make([]string, 0, len(env))
	for _, v := range env {
		if k, _, _ := strings.Cut(v, "="); !strings.EqualFold(k, name) {
			out = append(out, v)
		}
	}
	return out
}

// bindingsEnv is env with what a build for goos and goarch without C sets.
func bindingsEnv(env []string, goos, goarch string) []string {
	experiments := "cgobindings"
	for _, v := range env {
		if e, ok := strings.CutPrefix(v, "GOEXPERIMENT="); ok && e != "" {
			experiments = e + ",cgobindings"
		}
	}
	return append(env[:len(env):len(env)],
		"GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=bindings", "GOEXPERIMENT="+experiments, "CC="+noCompiler)
}

// hasBindings reports whether a go command of this GOVERSION has cgo
// bindings. A development version is newer than every release.
func hasBindings(goVersion string) bool {
	if strings.HasPrefix(goVersion, "devel") {
		return true
	}
	v, _, _ := strings.Cut(goVersion, " ")
	return version.Compare(version.Lang(v), bindingsRelease) >= 0
}

// newBindingsTool is goBin when it is Go 1.28 or later, and otherwise goBin
// told to run bindingsGo (GOTOOLCHAIN), which it downloads the first time.
//
// GOROOT is taken out of the environment: version managers export it, and a
// go command of another version then finds no standard library ("package ...
// is not in std").
func newBindingsTool(goBin, goos, goarch string, verbose bool, log io.Writer) (*bindingsTool, error) {
	env := withoutEnv(os.Environ(), "GOROOT")
	have, modCache, err := readGoVersion(goBin, env)
	if err != nil {
		return nil, err
	}
	if !hasBindings(have) {
		older := have
		env = append(withoutEnv(env, "GOTOOLCHAIN"), "GOTOOLCHAIN="+bindingsGo)
		if verbose || !toolchainPresent(modCache) {
			fmt.Fprintf(log, "building for %s needs Go 1.28, and the go command in PATH is %s: using GOTOOLCHAIN=%s, which the go command downloads the first time\n", goos, older, bindingsGo)
		}
		if have, _, err = readGoVersion(goBin, env); err != nil {
			return nil, fmt.Errorf("building for %s needs Go 1.28, and %s, the go command in PATH, could not get %s: %v\ncheck the network and GOPROXY, or install Go 1.28 (https://go.dev/dl) and put it first in PATH", goos, older, bindingsGo, err)
		}
		if !hasBindings(have) {
			return nil, fmt.Errorf("building for %s needs Go 1.28, and the go command in PATH (%s) does not fetch other toolchains; install Go 1.28 (https://go.dev/dl) and put it first in PATH", goos, older)
		}
	}
	if verbose {
		fmt.Fprintf(log, "go command %s\n", have)
	}
	return &bindingsTool{goBin: goBin, env: bindingsEnv(env, goos, goarch), version: have}, nil
}

// toolchainPresent reports whether the go command has bindingsGo already: in
// PATH by that name, or in its module cache.
func toolchainPresent(modCache string) bool {
	if _, err := exec.LookPath(bindingsGo); err == nil {
		return true
	}
	if modCache == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(modCache, "golang.org", "toolchain@v0.0.1-"+bindingsGo+"."+runtime.GOOS+"-"+runtime.GOARCH))
	return err == nil
}

// json runs a go command that prints JSON.
func (t *bindingsTool) json(dir string, env []string, into any, args ...string) error {
	return goJSON(t.goBin, append(t.env[:len(t.env):len(t.env)], env...), dir, into, args...)
}
