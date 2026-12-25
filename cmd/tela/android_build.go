package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/cmd/tela/internal/apk"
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

// checkAndroidFlags refuses the flags that an Android app has no use for.
// command is "build", "run" or "dev".
func checkAndroidFlags(o *buildOptions, command string) error {
	if command != "build" && o.Key != "" {
		return fmt.Errorf("tela %s signs an Android app with this computer's debug key; -key is for tela build", command)
	}
	return checkPhoneFlags(o, "Android")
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

// androidApp compiles the program of opts for arch, with what it needs in the
// folder work, and describes its APK.
func androidApp(ctx context.Context, goBin string, opts buildOptions, arch, command, work string, stderr io.Writer) (apk.App, error) {
	none := apk.App{}
	on := androidArches[arch]
	lld, err := findLLD("ld.lld", androidSDKs())
	if err != nil {
		return none, err
	}
	b, err := newPhoneBuild(goBin, "android", arch, command+" -android", opts, work, stderr)
	if err != nil {
		return none, err
	}
	if err := checkAndroidID(b.app.ID); err != nil {
		return none, err
	}
	app := apk.App{ID: b.app.ID, Name: b.app.Name, Dex: shim.Dex()}
	app.Permissions, app.Features = androidPermissions(b.app.Services)
	if b.app.Icon != nil {
		if app.Icon, err = b.app.Icon.PNG(192); err != nil {
			return none, err
		}
	}
	stubs := filepath.Join(b.work, "stubs")
	if err := stubLibraries(lld, on.emulation, stubs, androidLibraries); err != nil {
		return none, err
	}
	lib := filepath.Join(b.work, "lib", on.abi, "libapp.so")
	if err := b.compile(ctx, lib, androidLinkConfig(lld, on, stubs), "-buildmode=c-shared"); err != nil {
		return none, err
	}
	app.Version = b.version(lib)
	app.Libs = map[string]string{on.abi: lib}
	return app, nil
}

// buildAndroid implements tela build -android and returns the path it wrote.
func buildAndroid(goBin string, opts buildOptions, stderr io.Writer) (string, error) {
	if err := checkAndroidFlags(&opts, "build"); err != nil {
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
	app, err := androidApp(context.Background(), goBin, opts, arch, "build", work, stderr)
	if err != nil {
		return "", err
	}
	app.Debuggable = debuggable
	out, err := phonePackagePath(opts.Out, app.Name, ".apk")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	return out, apk.Write(out, app, key)
}
