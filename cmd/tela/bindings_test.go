package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestBindingsEnv(t *testing.T) {
	env := bindingsEnv(withoutEnv([]string{"A=1", "GoRoot=/x", "GOROOT=/y", "GOROOT_FINAL=/z", "GOEXPERIMENT=simd"}, "GOROOT"), "android", "arm64")
	want := []string{"A=1", "GOROOT_FINAL=/z", "GOEXPERIMENT=simd", "GOOS=android", "GOARCH=arm64",
		"CGO_ENABLED=bindings", "GOEXPERIMENT=simd,cgobindings", "CC=no-c-compiler"}
	if !slices.Equal(env, want) {
		t.Errorf("got %q", env)
	}
}

func TestHasBindings(t *testing.T) {
	for v, want := range map[string]bool{
		"go1.27.5": false, "go1.28rc1": true, "go1.28": true, "go1.28.3 X:cgobindings": true, "go1.29": true,
		"devel go1.29-abc123 Mon": true, "": false,
	} {
		if got := hasBindings(v); got != want {
			t.Errorf("%q: %v", v, got)
		}
	}
}

// fakeGoVersion answers go env as a go command of version have, which
// fetches fetched when GOTOOLCHAIN asks for it.
func fakeGoVersion(t *testing.T, have, fetched string, fetchErr error) {
	old := readGoVersion
	t.Cleanup(func() { readGoVersion = old })
	readGoVersion = func(_ string, env []string) (string, string, error) {
		for _, v := range env {
			if strings.HasPrefix(v, "GOROOT=") {
				t.Errorf("GOROOT is in the environment of the go command")
			}
		}
		if slices.Contains(env, "GOTOOLCHAIN="+bindingsGo) {
			return fetched, "", fetchErr
		}
		return have, t.TempDir(), nil
	}
}

func TestBindingsToolchain(t *testing.T) {
	t.Setenv("GOROOT", "/some/other/go")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("PATH", t.TempDir())

	fakeGoVersion(t, "go1.28.0", "", nil)
	var log strings.Builder
	tool, err := newBindingsTool("go", "android", "arm64", false, &log)
	if err != nil || tool.version != "go1.28.0" || slices.Contains(tool.env, "GOTOOLCHAIN="+bindingsGo) || log.Len() != 0 {
		t.Fatalf("Go 1.28 in PATH: %+v, %v, %q", tool, err, log.String())
	}

	fakeGoVersion(t, "go1.27.5", bindingsGo, nil)
	tool, err = newBindingsTool("go", "android", "arm64", false, &log)
	if err != nil || tool.version != bindingsGo || !slices.Contains(tool.env, "GOTOOLCHAIN="+bindingsGo) ||
		slices.Contains(tool.env, "GOTOOLCHAIN=local") || !strings.Contains(log.String(), "go1.27.5: using GOTOOLCHAIN="+bindingsGo) {
		t.Fatalf("an older go: %+v, %v, %q", tool, err, log.String())
	}

	fakeGoVersion(t, "go1.27.5", "", errors.New("no network"))
	if _, err = newBindingsTool("go", "android", "arm64", false, &log); err == nil || !strings.Contains(err.Error(), "no network") {
		t.Errorf("a toolchain that cannot be fetched: %v", err)
	}
	fakeGoVersion(t, "go1.20", "go1.20", nil)
	if _, err = newBindingsTool("go", "android", "arm64", false, &log); err == nil || !strings.Contains(err.Error(), "does not fetch") {
		t.Errorf("a go without toolchains: %v", err)
	}
}
