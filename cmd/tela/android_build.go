package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/cmd/tela/internal/apk"
	"github.com/kuronosu/tela/cmd/tela/internal/appbundle"
	"github.com/kuronosu/tela/internal/platform/android/shim"
)

// tela build -android (ADR-420): the program as a shared library, built with
// cgo bindings and linked with lld, in an APK that Tela writes and signs
// itself. No JDK, Android SDK or C compiler is used.

// androidArch is what an architecture of Android is called.
type androidArch struct {
	abi       string // the folder of the APK, and ro.product.cpu.abi
	emulation string // lld's -m
	flags     []string
}

var androidArches = map[string]androidArch{
	"arm64": {"arm64-v8a", "aarch64linux", []string{"-EL", "--fix-cortex-a53-843419"}},
	"amd64": {"x86_64", "elf_x86_64", nil},
}

// androidLibraries are the system's libraries that the program names.
var androidLibraries = []string{"android", "aaudio", "mediandk", "log", "dl", "c"}

// androidLinkConfig is how lld links the program for arch, with the stub
// libraries in stubs: what a C compiler for Android would pass it, with pages
// of 16 KB, which phones may have, and without requiring the symbols of the
// system, which its loader finds.
func androidLinkConfig(lld string, arch androidArch, stubs string) linkConfig {
	before := append(slices.Clone(arch.flags),
		"-m", arch.emulation, "-z", "now", "-z", "relro", "--pack-dyn-relocs=android+relr",
		"--hash-style=gnu", "--build-id", "--eh-frame-hdr", "-L"+stubs)
	after := []string{"--no-as-needed"}
	for _, l := range androidLibraries {
		after = append(after, "-l"+l)
	}
	after = append(after, "--unresolved-symbols=ignore-all", "-z", "max-page-size=16384")
	return linkConfig{LLD: lld, Before: before, After: after}
}

// checkAndroidFlags refuses the flags that say nothing about an Android app.
func checkAndroidFlags(o *buildOptions) error {
	switch {
	case o.Web:
		return errors.New("-web and -android are two builds; give one")
	case o.Console:
		return errors.New("-console is for Windows programs; what an Android app prints goes to its log, which tela run -android shows")
	case o.Size:
		return errors.New("-size lists the packages of a web build; it says nothing about an Android app")
	case o.Static.set:
		return errors.New("-static is about the pages of a web build; an Android app has none")
	case o.Offline.set:
		return errors.New("-offline is about the pages of a web build; an Android app works without a network as it is")
	case o.Server != "":
		return errors.New("-server is about the server of a web build; an Android app has none")
	case o.Addr != "" || o.NoOpen:
		return errors.New("-addr and -no-open are about the server of a web build; an Android app has none")
	case len(o.Args) > 0:
		return fmt.Errorf("an Android app takes no arguments, and there are some after the package (%s); flags go before it", strings.Join(o.Args, " "))
	}
	return nil
}

// androidTargetArch is the architecture that tela build -android makes:
// arm64, a phone's, unless GOARCH says another.
func androidTargetArch() (string, error) {
	arch := os.Getenv("GOARCH")
	if arch == "" {
		return "arm64", nil
	}
	if _, ok := androidArches[arch]; !ok {
		return "", fmt.Errorf("GOARCH=%s: tela builds Android apps for arm64 (phones, the default) and amd64 (an emulator)", arch)
	}
	return arch, nil
}

// androidPermissions are what the declared services of the app ask of
// Android: the permissions, and the parts of a phone that the app can do
// without, which a permission would otherwise require. INTERNET and
// ACCESS_NETWORK_STATE are in every APK.
func androidPermissions(s tela.Services) (permissions, features []string) {
	may := func(names ...string) {
		for _, n := range names {
			permissions = append(permissions, "android.permission."+n)
		}
	}
	optional := func(names ...string) {
		for _, n := range names {
			features = append(features, "android.hardware."+n)
		}
	}
	if s.Camera != "" {
		may("CAMERA")
		optional("camera", "camera.autofocus")
	}
	if s.Microphone != "" {
		may("RECORD_AUDIO")
	}
	if s.Location != "" {
		may("ACCESS_COARSE_LOCATION", "ACCESS_FINE_LOCATION")
		optional("location", "location.gps", "location.network")
	}
	if s.Notifications {
		may("POST_NOTIFICATIONS")
	}
	return permissions, features
}

var androidID = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

// checkAndroidID checks the ID against Android's rule for package names,
// which is narrower than the one of a macOS bundle.
func checkAndroidID(id string) error {
	if androidID.MatchString(id) {
		return nil
	}
	return fmt.Errorf("%q is not an Android package name: it needs two parts or more with periods between them, each a letter followed by letters, digits or underscores (no hyphens), such as com.example.my_app; change tela.App.AppID, or pass -id", id)
}

// userConfigDir is os.UserConfigDir; tests replace it.
var userConfigDir = os.UserConfigDir

// androidKey is the key that signs the APK: the one of -key, or the debug key
// of this computer, whose apps are debuggable.
func androidKey(path string) (key *apk.Key, debuggable bool, err error) {
	if path != "" {
		key, err = apk.ReadKey(path)
		return key, false, err
	}
	config, err := userConfigDir()
	if err != nil {
		return nil, false, fmt.Errorf("no user config folder for the debug key (%v); set HOME (or XDG_CONFIG_HOME), or pass -key", err)
	}
	path = filepath.Join(config, "tela", "android-debug.pem")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, false, err
	}
	key, err = apk.DebugKey(path)
	return key, true, err
}

// androidTags are the build tags: telagpu, so the app draws with the phone's
// GPU (ADR-383), and the user's, from -tags or else from GOFLAGS. -tags ""
// builds without any.
func androidTags(opts buildOptions, goflags string) string {
	if opts.NoTags {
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
	return strings.Join(user, ",")
}

// androidLdflags are the linker flags: without the symbol table and DWARF, as
// for any program that is downloaded, then the user's, and the external
// linker last, which is tela's.
func androidLdflags(opts buildOptions, goflags, linker string) (string, error) {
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
	return strings.Join(strings.Fields("-s -w "+user), " ") + " " + extld, nil
}

// androidApp compiles the program of opts for arch, with what it needs in the
// folder work, and describes its APK.
func androidApp(goBin string, opts buildOptions, arch, command, work string, stderr io.Writer) (apk.App, error) {
	none := apk.App{}
	work, err := filepath.Abs(work)
	if err != nil {
		return none, err
	}
	on := androidArches[arch]
	lld, err := findLLD("ld.lld", androidSDKs())
	if err != nil {
		return none, err
	}
	tool, err := newBindingsTool(goBin, "android", arch, opts.Verbose, stderr)
	if err != nil {
		return none, err
	}
	purego, err := patchedPurego(tool, shim.PuregoVersion, shim.PuregoPatch(), work)
	if err != nil {
		return none, err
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
		return none, err
	}
	if opts.Verbose {
		fmt.Fprintf(stderr, "linker %s\npurego %s\n", lld, purego)
	}
	var goEnv struct{ GOFLAGS string }
	if err := tool.json("", nil, &goEnv, "env", "-json", "GOFLAGS"); err != nil {
		return none, err
	}
	opts.Tags = androidTags(opts, goEnv.GOFLAGS)
	opts.base = workspaceEnv(tool.env, workspace, goEnv.GOFLAGS)
	t, err := resolveBuildTarget(goBin, opts, "build")
	if err != nil {
		return none, err
	}
	id, err := resolveIdentity(opts, t, command+" -android", stderr)
	if err != nil {
		return none, err
	}
	if err := checkAndroidID(id.ID); err != nil {
		return none, err
	}
	declared, err := bundleApp(opts, t, id, stderr)
	if err != nil {
		return none, err
	}
	app := apk.App{ID: id.ID, Name: id.Name}
	app.Permissions, app.Features = androidPermissions(declared.Services)
	if declared.Icon != nil {
		if app.Icon, err = declared.Icon.PNG(192); err != nil {
			return none, err
		}
	}

	stubs := filepath.Join(work, "stubs")
	if err := stubLibraries(lld, on.emulation, stubs, androidLibraries); err != nil {
		return none, err
	}
	linker, err := installLinker(work, androidLinkConfig(lld, on, stubs))
	if err != nil {
		return none, err
	}
	ldflags, err := androidLdflags(opts, t.goflags, linker)
	if err != nil {
		return none, err
	}
	lib := filepath.Join(work, "lib", on.abi, "libapp.so")
	args := []string{"build", "-buildmode=c-shared", "-trimpath", "-tags=" + opts.Tags, "-ldflags=" + ldflags}
	if opts.Gcflags != "" {
		args = append(args, "-gcflags="+opts.Gcflags)
	}
	cmd := exec.Command(goBin, append(args, "-o", lib, "--", opts.Pkg)...)
	cmd.Env = opts.env()
	cmd.Stdout, cmd.Stderr = stderr, stderr
	if err := cmd.Run(); err != nil {
		return none, fmt.Errorf("go build failed: %v", err)
	}
	// The version written into the program, else the one the go command
	// stamped.
	app.Version = opts.Version
	if app.Version == "" {
		app.Version = moduleVersion(lib)
	}
	app.Dex = shim.Dex()
	app.Libs = map[string]string{on.abi: lib}
	return app, nil
}

// apkPath is where tela build writes the APK: out when it ends in .apk, else
// <out>/<Name>.apk (out defaults to the current folder).
func apkPath(out, name string) (string, error) {
	if out == "" {
		out = "."
	}
	abs, err := filepath.Abs(out)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(abs), ".apk") {
		abs = filepath.Join(abs, appbundle.FileName(name)+".apk")
	}
	if st, err := os.Stat(abs); err == nil && st.IsDir() {
		return "", fmt.Errorf("%s is a folder; remove it or choose another -o", abs)
	}
	return abs, nil
}

// buildAndroid implements tela build -android and returns the path it wrote.
func buildAndroid(goBin string, opts buildOptions, stderr io.Writer) (string, error) {
	if err := checkAndroidFlags(&opts); err != nil {
		return "", err
	}
	arch, err := androidTargetArch()
	if err != nil {
		return "", err
	}
	key, debuggable, err := androidKey(opts.Key)
	if err != nil {
		return "", err
	}
	work, err := os.MkdirTemp("", "tela-android-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	app, err := androidApp(goBin, opts, arch, "build", work, stderr)
	if err != nil {
		return "", err
	}
	app.Debuggable = debuggable
	out, err := apkPath(opts.Out, app.Name)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	return out, apk.Write(out, app, key)
}
