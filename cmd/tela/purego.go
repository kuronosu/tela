package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"go/version"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// A build with cgo bindings needs a later purego than Tela's go.mod has, with
// a patch, until purego releases it (ADR-383). tela build keeps a patched copy
// in the user's cache and replaces the module with it through a go.work of
// its own, which leaves the app's go.mod as it is, and works in a workspace,
// where -modfile does not.

const (
	puregoModule = "github.com/ebitengine/purego"
	// puregoVersion is the version that puregoPatch is for: a later one than
	// go.mod's.
	puregoVersion = "v0.12.0-alpha.2.0.20261218143009-3285936baefd"
)

// puregoPatch is a unified diff, with the paths under a/ and b/.
//
//go:embed purego.patch
var puregoPatch []byte

// patchedPurego returns the folder of the copy of purego version with patch,
// making it the first time. Its path has the version and a hash of the patch,
// so it is the same from build to build, and the go command reuses what it
// compiled.
func patchedPurego(t *bindingsTool, version string, patch []byte, work string) (string, error) {
	cache, err := userCacheDir()
	if err != nil {
		return "", fmt.Errorf("no user cache folder for the copy of purego (%v); set HOME (or XDG_CACHE_HOME)", err)
	}
	sum := sha256.Sum256([]byte(strings.ReplaceAll(string(patch), "\r\n", "\n")))
	dir := filepath.Join(cache, "tela", "mod", "purego-"+version+"-"+hex.EncodeToString(sum[:6]))
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
		return dir, nil
	}
	var module struct{ Dir string }
	if err := t.json(work, []string{"GOWORK=off"}, &module, "mod", "download", "-json", puregoModule+"@"+version); err != nil {
		return "", fmt.Errorf("downloading %s: %w", puregoModule, err)
	}
	return dir, copyPatched(module.Dir, dir, patch)
}

// copyPatched copies the folder src, patched, to dst, which appears whole or
// not at all.
func copyPatched(src, dst string, patch []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dst), filepath.Base(dst)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	// The files of the module cache are read-only; CopyFS makes them
	// writable.
	if err := os.CopyFS(tmp, os.DirFS(src)); err != nil {
		return err
	}
	if err := applyPatch(tmp, patch); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		if _, have := os.Stat(filepath.Join(dst, "go.mod")); have == nil {
			return nil // another build made it meanwhile
		}
		return err
	}
	return nil
}

// goWork is what go work edit -json and go mod edit -json print of what is
// taken into another go.work.
type goWork struct {
	Go      string
	Godebug []struct{ Key, Value string }
	Use     []struct{ DiskPath string }
	Replace []struct {
		Old, New struct{ Path, Version string }
	}
}

// workspaceWith writes in dir a go.work that builds what the current folder
// builds, its workspace or else its module, with the module path replaced by
// the folder replacement. It returns the file, or "" outside a module, where
// the go command has its own error.
//
// The go and godebug lines are the workspace's, or else the module's: a
// workspace's decide the GODEBUG defaults of the programs built in it.
func workspaceWith(t *bindingsTool, dir, path, replacement string) (string, error) {
	var env struct{ GOMOD, GOWORK string }
	if err := t.json("", nil, &env, "env", "-json", "GOMOD", "GOWORK"); err != nil {
		return "", err
	}
	var work goWork
	var base, sum string // of the workspace's own go.work
	switch {
	case env.GOWORK != "" && env.GOWORK != "off":
		if err := t.json("", nil, &work, "work", "edit", "-json", env.GOWORK); err != nil {
			return "", err
		}
		base, sum = filepath.Dir(env.GOWORK), env.GOWORK+".sum"
	case env.GOMOD != "" && env.GOMOD != os.DevNull:
		if err := t.json("", nil, &work, "mod", "edit", "-json", env.GOMOD); err != nil {
			return "", err
		}
		// A module's replacements apply in a workspace as they are.
		work.Replace = nil
		work.Use = []struct{ DiskPath string }{{filepath.Dir(env.GOMOD)}}
	default:
		return "", nil
	}
	file := filepath.Join(dir, "go.work")
	if err := os.WriteFile(file, []byte(goWorkText(work, base, t.version, path, replacement)), 0o644); err != nil {
		return "", err
	}
	if data, err := os.ReadFile(sum); sum != "" && err == nil {
		if err := os.WriteFile(file+".sum", data, 0o644); err != nil {
			return "", err
		}
	}
	return file, nil
}

// workspaceEnv is env for the go commands that build with the workspace, ""
// for none. A workspace takes no -mod=mod, and ours has no vendor folder:
// where goflags, the GOFLAGS in force, ask for either, they ask for readonly.
func workspaceEnv(env []string, workspace, goflags string) []string {
	env = env[:len(env):len(env)]
	if workspace == "" {
		return env
	}
	env = append(env, "GOWORK="+workspace)
	flags := splitGoFlags(goflags)
	changed := false
	for i, f := range flags {
		if name, value, _ := goFlag(f); name == "mod" && value != "readonly" {
			flags[i], changed = "-mod=readonly", true
		}
		if strings.ContainsAny(flags[i], " \t") {
			flags[i] = "'" + flags[i] + "'"
		}
	}
	if changed {
		env = append(env, "GOFLAGS="+strings.Join(flags, " "))
	}
	return env
}

// goWorkText is work written for another folder: its relative paths, which
// were relative to base, made absolute, and path replaced by replacement. It
// names the toolchain, the GOVERSION that was found to build: the one of the
// module's own toolchain line is not read in a workspace.
func goWorkText(work goWork, base, goVersion, path, replacement string) string {
	abs := func(p string) string {
		if !filepath.IsAbs(p) {
			p = filepath.Join(base, p)
		}
		return strconv.Quote(p)
	}
	var b strings.Builder
	goLine := work.Go
	if goLine == "" {
		goLine = "1.21" // what a go.mod without the line means
	}
	fmt.Fprintf(&b, "go %s\n\n", goLine)
	if v, _, _ := strings.Cut(goVersion, " "); version.IsValid(v) {
		fmt.Fprintf(&b, "toolchain %s\n\n", v)
	}
	for _, d := range work.Godebug {
		fmt.Fprintf(&b, "godebug %s=%s\n", d.Key, d.Value)
	}
	for _, u := range work.Use {
		fmt.Fprintf(&b, "use %s\n", abs(u.DiskPath))
	}
	for _, r := range work.Replace {
		if r.Old.Path == path {
			continue
		}
		target := strconv.Quote(r.New.Path) + " " + r.New.Version
		if r.New.Version == "" { // a folder
			target = abs(r.New.Path)
		}
		fmt.Fprintf(&b, "replace %s %s => %s\n", r.Old.Path, r.Old.Version, target)
	}
	fmt.Fprintf(&b, "replace %s => %s\n", path, strconv.Quote(replacement))
	return b.String()
}
