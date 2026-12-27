package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestWorkspaceEnv(t *testing.T) {
	env := []string{"A=1"}
	for _, tc := range []struct {
		workspace, goflags string
		want               []string
	}{
		{"", "-mod=mod", []string{"A=1"}},
		{"/w/go.work", "-trimpath -mod=readonly", []string{"A=1", "GOWORK=/w/go.work"}},
		{"/w/go.work", "-mod=mod '-ldflags=-s -w'", []string{"A=1", "GOWORK=/w/go.work", "GOFLAGS=-mod=readonly '-ldflags=-s -w'"}},
		{"/w/go.work", "-mod=vendor", []string{"A=1", "GOWORK=/w/go.work", "GOFLAGS=-mod=readonly"}},
	} {
		if got := workspaceEnv(env, tc.workspace, tc.goflags); !slices.Equal(got, tc.want) {
			t.Errorf("%q %q: %q", tc.workspace, tc.goflags, got)
		}
	}
}

// TestWorkspaceWith writes the go.work of a module and of a workspace with
// the go command of this computer, which needs no network for it.
func TestWorkspaceWith(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip(err) // under Wine there is no Go
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(root, "app")
	write(t, filepath.Join(app, "go.mod"), "module example.com/app\n\ngo 1.22\n\ngodebug netdns=go\n\nreplace example.com/dep => ../dep\n")
	env := append(withoutEnv(withoutEnv(os.Environ(), "GOWORK"), "GOFLAGS"), "GOFLAGS=", "GOTOOLCHAIN=local")
	tool := &bindingsTool{goBin: goBin, env: env, version: "go1.28rc1"}
	read := func() string {
		t.Helper()
		out := t.TempDir()
		file, err := workspaceWith(tool, out, puregoModule, "/cache/purego copy")
		if err != nil {
			t.Fatal(err)
		}
		if file == "" {
			return ""
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	replaced := "replace " + puregoModule + " => " + strconv.Quote("/cache/purego copy") + "\n"

	t.Chdir(app)
	got := read()
	// The module's go and godebug lines, and not its replacements, which
	// apply as they are.
	for _, want := range []string{"go 1.22\n", "toolchain go1.28rc1\n", "godebug netdns=go\n", "use " + strconv.Quote(app) + "\n", replaced} {
		if !strings.Contains(got, want) {
			t.Errorf("a module: no %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "example.com/dep") {
		t.Errorf("a module's replace was copied:\n%s", got)
	}

	write(t, filepath.Join(root, "go.work"), "go 1.23\n\nuse ./app\n\nreplace (\n\texample.com/dep => ./dep\n\texample.com/other v1.0.0 => example.com/fork v1.1.0\n\t"+puregoModule+" => ./mine\n)\n")
	write(t, filepath.Join(root, "go.work.sum"), "")
	got = read()
	for _, want := range []string{"go 1.23\n", "use " + strconv.Quote(app) + "\n",
		"replace example.com/dep  => " + strconv.Quote(filepath.Join(root, "dep")) + "\n",
		`replace example.com/other v1.0.0 => "example.com/fork" v1.1.0` + "\n", replaced} {
		if !strings.Contains(got, want) {
			t.Errorf("a workspace: no %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "mine") {
		t.Errorf("the workspace's own purego was kept:\n%s", got)
	}

	// Without modules: the temporary folder may be inside one.
	tool.env = append(env, "GO111MODULE=off")
	t.Chdir(t.TempDir())
	if got := read(); got != "" {
		t.Errorf("outside a module:\n%s", got)
	}
}
