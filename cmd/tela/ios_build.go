package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/kuronosu/tela/cmd/tela/internal/appbundle"
	"github.com/kuronosu/tela/cmd/tela/internal/appicon"
	"github.com/kuronosu/tela/cmd/tela/internal/ipa"
	"github.com/kuronosu/tela/cmd/tela/internal/pkgfmt"
	"github.com/kuronosu/tela/internal/plist"
)

// tela build -ios (ADR-420): the program, built with cgo bindings and linked
// with lld, in an .ipa that Tela writes and signs itself, on any system. No
// Mac, Xcode or C compiler is used, and no Apple account: the key and the
// provisioning profile are files of the user's.

// iosInfo is the Info.plist of app, whose version is version.
func iosInfo(app pkgfmt.App, version string) plist.Dict {
	version = pkgfmt.BundleVersion(version)
	d := plist.Dict{
		"CFBundleIdentifier":            app.ID,
		"CFBundleName":                  app.Name,
		"CFBundleDisplayName":           app.Name,
		"CFBundleExecutable":            iosProgram,
		"CFBundlePackageType":           "APPL",
		"CFBundleInfoDictionaryVersion": "6.0",
		"CFBundleDevelopmentRegion":     "en",
		// The system's words, as those of the edit menu, in the phone's
		// language.
		"CFBundleAllowMixedLocalizations": true,
		"CFBundleShortVersionString":      version,
		"CFBundleVersion":                 version,
		"CFBundleSupportedPlatforms":      plist.Array{"iPhoneOS"},
		"DTPlatformName":                  "iphoneos",
		"MinimumOSVersion":                iosMinVersion,
		"LSRequiresIPhoneOS":              true,
		"UIDeviceFamily":                  plist.Array{1, 2},
		"UIRequiredDeviceCapabilities":    plist.Array{"arm64"},
		"UILaunchScreen":                  plist.Dict{},
		// 120 pictures a second, where the screen has them.
		"CADisableMinimumFrameDurationOnPhone": true,
		"UISupportedInterfaceOrientations": plist.Array{"UIInterfaceOrientationPortrait",
			"UIInterfaceOrientationLandscapeLeft", "UIInterfaceOrientationLandscapeRight"},
		// The Files app and tela run show Documents/tela.log.
		"UIFileSharingEnabled":              true,
		"LSSupportsOpeningDocumentsInPlace": true,
	}
	// Of the declaration, what an iPhone has: not the schemes and the file
	// types, which would offer the app for links that it does not get yet.
	for k, v := range pkgfmt.BundleKeys(app) {
		if strings.HasSuffix(k, "UsageDescription") || k == "NSHumanReadableCopyright" {
			d[k] = v
		}
	}
	return d
}

// iosProgram is the file of the program in the app.
const iosProgram = "app"

// iosIcons are the pictures of the icon, for iPhones and iPads, and the keys
// of the Info.plist that name them. iOS cuts the corners itself and shows what
// is transparent in black, so they are drawn on white.
func iosIcons(icon *appicon.Source) (files map[string][]byte, keys plist.Dict, err error) {
	files = map[string][]byte{}
	for name, size := range map[string]int{
		"AppIcon60x60@2x.png": 120, "AppIcon60x60@3x.png": 180,
		"AppIcon76x76@2x~ipad.png": 152, "AppIcon83.5x83.5@2x~ipad.png": 167,
	} {
		img := image.NewRGBA(image.Rect(0, 0, size, size))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		draw.Draw(img, img.Bounds(), icon.Render(size), image.Point{}, draw.Over)
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			return nil, nil, err
		}
		files[name] = b.Bytes()
	}
	primary := func(names ...any) plist.Dict {
		return plist.Dict{"CFBundlePrimaryIcon": plist.Dict{"CFBundleIconFiles": plist.Array(names)}}
	}
	return files, plist.Dict{
		"CFBundleIcons":      primary("AppIcon60x60"),
		"CFBundleIcons~ipad": primary("AppIcon60x60", "AppIcon76x76", "AppIcon83.5x83.5"),
	}, nil
}

// iosApp compiles the program of opts, with what it needs in the folder work,
// and describes its bundle.
func iosApp(ctx context.Context, goBin string, opts buildOptions, command, work string, stderr io.Writer) (ipa.App, error) {
	none := ipa.App{}
	lld, err := findLLD("ld64.lld", androidSDKs())
	if err != nil {
		return none, err
	}
	b, err := newPhoneBuild(goBin, "ios", "arm64", command+" -ios", opts, work, stderr)
	if err != nil {
		return none, err
	}
	link := linkConfig{LLD: lld, AppleSources: []string{b.target.pkg.Dir}}
	for _, p := range b.target.deps {
		link.AppleSources = append(link.AppleSources, p.Dir)
	}
	// What the linker adds to a program that go list does not say.
	runtime := b.target.deps["runtime"].Dir
	link.AppleSources = append(link.AppleSources, filepath.Join(runtime, "cgo"))
	program := filepath.Join(b.work, iosProgram)
	if err := b.compile(ctx, program, link); err != nil {
		return none, err
	}
	app := ipa.App{Name: appbundle.FileName(b.app.Name), Program: program, Info: iosInfo(b.app, b.version(program)), Files: map[string][]byte{}}
	if b.app.Icon != nil {
		files, keys, err := iosIcons(b.app.Icon)
		if err != nil {
			return none, err
		}
		for k, v := range keys {
			app.Info[k] = v
		}
		app.Files = files
	}
	// Go does not read the time zones of iOS (internal/platform/uikit).
	zones, err := os.ReadFile(filepath.Join(runtime, "..", "..", "lib", "time", "zoneinfo.zip"))
	if err != nil {
		return none, fmt.Errorf("the time zones of Go's distribution: %v", err)
	}
	app.Files["zoneinfo.zip"] = zones
	return app, nil
}

// signIOS signs the app folder with id, or has the command of -sign-cmd do it.
// It does nothing without either.
func signIOS(dir string, id *ipa.Identity, command []string, stderr io.Writer) error {
	if len(command) > 0 {
		_, err := pkgfmt.CommandSigner{Args: command, Out: stderr}.Sign(dir, pkgfmt.SignBundle, pkgfmt.Target{OS: "ios", Arch: "arm64"})
		return err
	}
	if id != nil {
		return ipa.Sign(dir, id, time.Now())
	}
	return nil
}

// checkIOSFlags refuses the flags that an iPhone app has no use for, and the
// ways to sign that miss a part. command is "build", "run" or "dev".
func checkIOSFlags(o *buildOptions, command string) error {
	if err := checkPhoneFlags(o, "iPhone"); err != nil {
		return err
	}
	switch {
	case len(o.SignCmd) > 0 && (o.Key != "" || o.Profile != ""):
		return errors.New("-sign-cmd signs in place of -key and -profile; give one or the other")
	case o.Profile != "" && o.Key == "":
		return errors.New("-profile needs the key of one of its certificates; add -key")
	case command == "build" && o.Key != "" && o.Profile == "":
		return errors.New("-key needs the provisioning profile that names its certificate; add -profile")
	case command != "build" && o.Key == "" && len(o.SignCmd) == 0:
		return errors.New("an iPhone runs only signed apps; give -key, a PEM file with your development key, or -sign-cmd (see \"tela help build\")")
	}
	if len(o.SignCmd) > 0 {
		if _, err := exec.LookPath(o.SignCmd[0]); err != nil {
			return fmt.Errorf("-sign-cmd: %v", err)
		}
	}
	return nil
}

// buildIOS implements tela build -ios and returns the path it wrote.
func buildIOS(goBin string, opts buildOptions, stderr io.Writer) (string, error) {
	if err := checkIOSFlags(&opts, "build"); err != nil {
		return "", err
	}
	var id *ipa.Identity
	if opts.Key != "" {
		var err error
		if id, err = ipa.ReadIdentity(opts.Key, opts.Profile); err != nil {
			return "", err
		}
	}
	work, err := os.MkdirTemp("", "tela-ios-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	app, err := iosApp(context.Background(), goBin, opts, "build", work, stderr)
	if err != nil {
		return "", err
	}
	out, err := phonePackagePath(opts.Out, app.Name, ".ipa")
	if err != nil {
		return "", err
	}
	dir, err := ipa.WriteApp(work, app)
	if err != nil {
		return "", err
	}
	if err := signIOS(dir, id, opts.SignCmd, stderr); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	if err := ipa.Zip(out, dir); err != nil {
		return "", err
	}
	if id == nil && len(opts.SignCmd) == 0 {
		fmt.Fprintln(stderr, "the .ipa is not signed, and an iPhone installs only signed apps: give -key and -profile, or sign it with another tool")
	}
	return out, nil
}
