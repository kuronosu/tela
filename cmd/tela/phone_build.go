package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kuronosu/tela/cmd/tela/internal/appbundle"
	"github.com/kuronosu/tela/cmd/tela/internal/pkgfmt"
)

// What the builds for Android and for iPhones share (ADR-452): Go 1.28's cgo
// bindings, a patched purego, tela as the linker, and the app's declaration.

// checkPhoneFlags refuses the flags that say nothing about an app for system,
// "Android" or "iPhone".
func checkPhoneFlags(o *buildOptions, system string) error {
	switch {
	case o.Web:
		return fmt.Errorf("-web and an %s app are two builds; give one", system)
	case o.Console:
		return errors.New("-console is for Windows programs; what a phone's app prints goes to its log, which tela run shows")
	case o.Size:
		return errors.New("-size lists the packages of a web build; it says nothing about a phone's app")
	case o.Static.set:
		return errors.New("-static is about the pages of a web build; a phone's app has none")
	case o.Offline.set:
		return errors.New("-offline is about the pages of a web build; a phone's app works without a network as it is")
	case o.Server != "":
		return errors.New("-server is about the server of a web build; a phone's app has none")
	case o.Addr != "" || o.NoOpen:
		return errors.New("-addr and -no-open are about the server of a web build; a phone's app has none")
	case len(o.Args) > 0:
		return fmt.Errorf("a phone's app takes no arguments, and there are some after the package (%s); flags go before it", strings.Join(o.Args, " "))
	}
	return nil
}

// phoneTags are the build tags: telagpu, so the app draws with the phone's
// GPU (ADR-394, ADR-395), and the user's, from -tags or else from GOFLAGS. -tags ""
// builds without any but that of -codecs. tela dev adds that of its runtime.
func phoneTags(opts buildOptions, goflags string) string {
	if opts.NoTags {
		if opts.Codecs {
			return codecsTag
		}
		return ""
	}
	user := tagsValue(opts.Tags)
	if opts.Tags == "" {
		for _, f := range splitGoFlags(goflags) {
			if name, value, ok := goFlag(f); ok && name == "tags" {
				user = tagsValue(value)
			}
		}
	}
	if !slices.Contains(user, "telagpu") {
		user = append([]string{"telagpu"}, user...)
	}
	if opts.Codecs && !slices.Contains(user, codecsTag) {
		user = append(user, codecsTag)
	}
	if opts.dev != "" {
		user = append([]string{devBuildTags}, user...)
	}
	return strings.Join(user, ",")
}

// phoneLdflags are the linker flags: without the symbol table and DWARF, as
// for any program that is downloaded, then the user's, and the external
// linker last, which is tela's.
func phoneLdflags(opts buildOptions, goflags, linker string) (string, error) {
	user := linkerFlags(opts, goflags, false)
	if user == "" {
		for _, f := range splitGoFlags(goflags) {
			if name, value, ok := goFlag(f); ok && name == "ldflags" {
				user = value
			}
		}
	}
	extld, err := extldFlag(linker)
	if err != nil {
		return "", err
	}
	if opts.dev != "" {
		user += " -X github.com/kuronosu/tela/internal/core.devPhone=" + opts.dev
	}
	return strings.Join(strings.Fields("-s -w "+user), " ") + " " + extld, nil
}

// phoneSwitches are Tela's development switches that tela run hands to the app
// on a phone, as NAME=value: a program on this computer has them from its
// environment.
func phoneSwitches() []string {
	var out []string
	for _, name := range []string{"TELA_DEBUG", "TELA_RENDERER", "TELA_GPU_DEVICE", "TELA_GPU_TRACE", "TELA_PRESENT"} {
		if v := os.Getenv(name); v != "" {
			out = append(out, name+"="+v)
		}
	}
	return out
}

// phoneBuild is a build for a phone that is ready to compile.
type phoneBuild struct {
	goBin  string
	opts   buildOptions // with the tags and the environment of the build
	target *buildTarget
	app    pkgfmt.App // the declaration, without the version
	work   string     // a temporary folder of the caller's
	stderr io.Writer
}

// newPhoneBuild finds the go command and purego, and reads the app's
// declaration. command is for the messages, such as "build -android".
func newPhoneBuild(goBin, goos, arch, command string, opts buildOptions, work string, stderr io.Writer) (*phoneBuild, error) {
	work, err := filepath.Abs(work)
	if err != nil {
		return nil, err
	}
	tool, err := newBindingsTool(goBin, goos, arch, opts.Verbose, stderr)
	if err != nil {
		return nil, err
	}
	purego, err := patchedPurego(tool, puregoVersion, puregoPatch, work)
	if err != nil {
		return nil, err
	}
	// The program has the path of what replaces a module written in it: one
	// next to go.work says nothing of this computer's folders. Windows may not
	// allow the link.
	replacement := "./purego"
	if os.Symlink(purego, filepath.Join(work, replacement)) != nil {
		replacement = purego
	}
	workspace, err := workspaceWith(tool, work, puregoModule, replacement)
	if err != nil {
		return nil, err
	}
	if opts.Verbose {
		fmt.Fprintf(stderr, "purego %s\n", purego)
	}
	var goEnv struct{ GOFLAGS string }
	if err := tool.json("", nil, &goEnv, "env", "-json", "GOFLAGS"); err != nil {
		return nil, err
	}
	opts.Tags, opts.Codecs = phoneTags(opts, goEnv.GOFLAGS), false
	opts.base = workspaceEnv(tool.env, workspace, goEnv.GOFLAGS)
	t, err := resolveBuildTarget(goBin, &opts, "build")
	if err != nil {
		return nil, err
	}
	id, err := resolveIdentity(opts, t, command, stderr)
	if err != nil {
		return nil, err
	}
	app, err := bundleApp(opts, t, id, stderr)
	if err != nil {
		return nil, err
	}
	return &phoneBuild{goBin, opts, t, app, work, stderr}, nil
}

// errGoBuild is that the go command did not build the app, and said why.
var errGoBuild = errors.New("go build failed")

// compile builds the program into the file out, linked as link says. flags are
// more flags of go build.
func (b *phoneBuild) compile(ctx context.Context, out string, link linkConfig, flags ...string) error {
	if b.opts.Verbose {
		fmt.Fprintf(b.stderr, "linker %s\n", link.LLD)
	}
	linker, err := installLinker(b.work, link)
	if err != nil {
		return err
	}
	ldflags, err := phoneLdflags(b.opts, b.target.goflags, linker)
	if err != nil {
		return err
	}
	args := append([]string{"build"}, flags...)
	args = append(args, "-trimpath", "-tags="+b.opts.Tags, "-ldflags="+ldflags)
	if b.opts.Gcflags != "" {
		args = append(args, "-gcflags="+b.opts.Gcflags)
	}
	cmd := exec.CommandContext(ctx, b.goBin, append(args, "-o", out, "--", b.opts.Pkg)...)
	cmd.Env = b.opts.env()
	// As for the builds of tela dev (goBuilder).
	cmd.Cancel = func() error { return interruptProcess(cmd.Process) }
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdout, cmd.Stderr = b.stderr, b.stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %v", errGoBuild, err)
	}
	return nil
}

// version is the app's: the one written into the program at path, else the
// one the go command stamped, else "".
func (b *phoneBuild) version(path string) string {
	if b.opts.Version != "" {
		return b.opts.Version
	}
	return moduleVersion(path)
}

// phonePackagePath is where tela build writes the package, of the extension
// ext: out when it ends in ext, else <out>/<Name><ext> (out defaults to the
// current folder).
func phonePackagePath(out, name, ext string) (string, error) {
	if out == "" {
		out = "."
	}
	abs, err := filepath.Abs(out)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(abs), ext) {
		abs = filepath.Join(abs, appbundle.FileName(name)+ext)
	}
	if st, err := os.Stat(abs); err == nil && st.IsDir() {
		return "", fmt.Errorf("%s is a folder; remove it or choose another -o", abs)
	}
	return abs, nil
}
