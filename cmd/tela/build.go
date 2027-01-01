package main

import (
	"bytes"
	"cmp"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/kuronosu/tela/cmd/tela/internal/appbundle"
	"github.com/kuronosu/tela/cmd/tela/internal/appicon"
	"github.com/kuronosu/tela/cmd/tela/internal/pkgfmt"
)

const buildUsage = `Usage:

	tela build [-o path] [-id ID] [-name NAME] [-version V] [-icon file]
	           [-console] [-codecs] [-tags list] [-ldflags flags]
	           [-gcflags flags] [-trimpath] [-v] [pkg]
	tela build -web [-static[=false]] [-offline[=false]] [-codecs]
	                [-server os/arch|none] [-size] [-o path] [-name NAME]
	           [-version V] [-icon file] [build flags] [pkg]
	tela build -android [-o path] [-id ID] [-name NAME] [-version V]
	           [-icon file] [-key file.pem] [build flags] [pkg]
	tela build -ios [-o path] [-id ID] [-name NAME] [-version V] [-icon file]
	           [-key file.pem -profile file | -sign-cmd command]
	           [build flags] [pkg]

Builds the program of a package main (default ".") with CGO_ENABLED=0 for
the target GOOS and GOARCH of the environment, so GOOS=darwin
GOARCH=arm64 tela build works from Linux or Windows. -web builds it for the
browser, and -android and -ios, experimental, for a phone.

When the target is darwin, the program is wrapped in a macOS application
bundle, <Name>.app:

	<Name>.app/Contents/Info.plist
	<Name>.app/Contents/MacOS/<Name>
	<Name>.app/Contents/Resources/<name>.icns   (with an icon)

The Info.plist holds the app's ID (CFBundleIdentifier), name, version and
the system version Tela needs; macOS services that belong to an app (user
notifications, URL schemes and file types, the keychain) need it. The ID and
the name are read from the package's tela.App, without running it: AppID
and Title of the literal passed to tela.Main in func main, or of the
package-level var App. A literal, a constant or a concatenation of them
works, and so does an App that a function wraps, as in
tela.Main(desktop.SingleInstance(App)). The flags -id and -name replace
them; without an ID the command stops and says so. The name defaults to the
package's name. The version is the module's, when the build knows it, else
0.0.0.

When the target is windows, the program is a GUI program: it is linked with
-H=windowsgui, so Windows opens no console window next to it, and -console
keeps the console subsystem (for a command-line program; a GUI program has
no standard output, so Tela apps log to a file instead). The executable
also gets the app's icon and its version information, the ones Explorer, the
task bar and Task Manager show: the icon is icon.svg or icon.png (a square
of 512 px or more) in the package's folder, or the file of -icon, drawn at
16 to 256 px; the version information has the name (App.Title, or -name),
the publisher (App.Publisher), the description (App.Description) and the
version. A package without an icon gets the version information only. They
are added to the linked executable, so the package's folder is not touched;
a package that has resources of its own (a .syso file) keeps them and gets
none from tela.

With -web (or GOOS=js GOARCH=wasm) the output is a web app: a folder,
<package>-web or the one of -o, that any web host serves, from its root or
from a folder below it:

	index.html              the page: the app's first screen as HTML and CSS,
	                        and the loader of its program
	<path>/index.html       the same for each path of the app's router.Routes
	                        without parameters, and for each that the
	                        Prerender of a route with them lists
	404.html                the page without a screen, or the one of the
	                        route "*" on a site without a program, which static
	                        hosts (GitHub Pages) show for any other address
	app.<hash>.wasm         the program; its name changes with its content,
	                        so a host may let browsers keep it forever
	app.<hash>.wasm.br, .gz the program compressed, for hosts that serve such
	                        copies; on a host that compresses nothing the
	                        page fetches one and unpacks it
	tela.<hash>.*           the fonts and images that the pages show, and the
	                        script that plays the sound of an app with some
	manifest.webmanifest, icon.svg, icon-192.png, icon-512.png

The pages are real HTML, rendered on this machine from the package's var App:
text that search engines and screen readers find, and what a visitor sees
until the program has started. When nothing in them needs a program (no
handler, effect, timer or loading, no texture or video), the site is only
those pages, a few kilobytes each, and the command says so; otherwise it
names what needs the program. -static leaves the program out anyway, and
waits for what the pages load; -static=false always adds it. A package
without a var App gets an empty page.

An app that has a server, one whose main calls web.Main, becomes a single
program instead: the server, <package>-server or the file of -o, with the
site in it, for linux/amd64 or the platform of -server. It makes the pages
for each request, and the command says how to run it. The server opens no
window, so it is built with the tag telacpu beside yours: a static program.
With -server none it is the folder, for a server that you build yourself with
go build (with -tags telacpu for a static one):
<package> serve -site <folder>.

With -offline the site also has a service worker, tela-sw.js, which keeps the
files of this build in the visitor's browser, so that the app opens without a
network. The network comes first for the pages, so a new build shows at the
next load. Browsers have it on https and on localhost only. A site that stops:
build it once with -offline=false (or into the same folder without the flag),
which writes in its place a worker that removes the former one and what it
kept; publish that file for as long as former visitors may come back.

The title, the description and the icon are the App's (Title or -name,
Description, icon.svg or icon.png). The page has the background of
App.RootClass, in light and dark, until the first frame; without one it has
the browser's. The program is linked without its symbol table and debug
information (-ldflags="-s -w") and with -trimpath, which makes it a release
build. The .br copy needs the brotli command, and takes about a minute; it
is made again only when the program changed. The files of a former build in
the folder are replaced, and other files stay. A table shows what a visitor
downloads, and -size lists the packages with the most code in the program.

With Go 1.27 the program draws with WebAssembly's vector instructions
(GOEXPERIMENT=simd), which Chrome 91, Firefox 89 and Safari 16.4 have. For
older browsers, set GOEXPERIMENT=nosimd.

With -android (or GOOS=android) the output is <Name>.apk, an Android app,
experimental (ADR-393), for Android 12 and later: for arm64 phones, or with
GOARCH=amd64 for an emulator. The ID, the name, the icon and the version are
those of a bundle, and the permissions are those of App.Services (Camera,
Microphone, Location, Notifications; every app may use the network). Android's
IDs have two parts or more and no hyphens. The app draws with the phone's
GPU; -tags telacpu builds without it.

Without -key the APK is signed with a debug key that tela makes on this
computer, <user config>/tela/android-debug.pem, and the app is debuggable.
With -key, a PEM file with a private key and its certificate, it is signed
with that key and is not debuggable. A phone updates an app only with the key
that signed it.

It needs no JDK, Android SDK or C compiler. It needs Go 1.28 (when the go
command in PATH is older, tela tells it to use one, GOTOOLCHAIN, which it
downloads once) and LLVM's linker, ld.lld, from PATH or from an NDK. The first
build keeps a patched copy of github.com/ebitengine/purego in the user's cache
folder; the app's go.mod is not changed.

With -ios (or GOOS=ios) the output is <Name>.ipa, an app for iPhones and iPads
with iOS 15 or later, experimental (ADR-393), from any system: no Mac, Xcode or
C compiler, but Go 1.28 as above and LLVM's ld64.lld. The ID, the name, the
icon and the version are those of a bundle, and what App.Services declares
(Camera, Microphone, Location and the rest) is what iOS tells the user when it
asks. The app draws with the GPU here too, and -tags telacpu is the same.

An iPhone installs only signed apps, and tela asks for no Apple account: it
signs with files that you have. -key is a PEM file with the private key of a
development certificate, and -profile the provisioning profile (a
.mobileprovision file) that names the certificate, the app's ID and the
phones. -sign-cmd runs a command of yours on the app's folder instead ({} is
its path). Without either the .ipa is not signed, for a tool that signs as it
installs.

On any other target the output is the plain executable, like go build, and
-id and -name are ignored.

For linux and windows (amd64 and arm64) the program draws with the GPU, and
with the CPU where there is none (TELA_RENDERER=cpu|gpu chooses). On Linux
that program needs the C library, glibc; with -tags telacpu it has no GPU
renderer and is a static program, which also runs where there is no glibc.

Video plays with the decoders of the platform: the browser's, on https and on
localhost, or the system's. With -codecs the program also has Tela's of VP8,
VP9 and AV1, though the app imports none, for where the platform has none:
such as Linux without the ffmpeg program, a page over plain http, or VP8 on an
iPhone. They add about 2.3 MB to a desktop program and, compressed, 0.5 MB to a
web app, where they are too slow for 1080p.

The version of the app is the module's, as the go command stamps it from a
version control tag (v1.2.3, or a pseudo-version after it), or the one -version
gives (1.2.3, 1.2.3-rc.1), which tela writes into the program with the
linker's -X flag, merged into the flags of -ldflags (or GOFLAGS), so the
running program reports it (the update check reads it) and the Info.plist
and the Windows version information carry it.

The rest of App's declaration (Publisher, Description, Category, Schemes,
FileTypes, Services) is read the same way, from constants; a value that is
not a constant is an error that says which field and how to write it. A
bundle's Info.plist gets what tela package writes into it (see "tela help
package"): the icon (icon.svg or icon.png in the package's folder, or
-icon, drawn into an .icns file), the category, the usage descriptions of
the services, and the declared URL schemes and file types.

Rebuilding an existing bundle writes only what changed, so Launch Services
keeps seeing the same app, and it keeps what a running app added to the
Info.plist (URL schemes and file types it registered and the declaration
does not declare).

Signing: tela build does not run codesign. The Go linker ad-hoc signs
darwin/arm64 executables, and that signature covers the executable only,
not the Info.plist or the resources. The bundle is for the machine that
built it: it has no developer identity and is not notarized. Distribution
(signing, notarization, the zip and the dmg) is tela package's.

Flags:

	-o path        where to write. For a web app: its folder. For a bundle:
	               a folder to create <Name>.app in, or a path ending in .app
	               (default: the current folder). Otherwise the executable
	               file, or a folder to write it in (default: named after the
	               package, in the current folder). For a phone's app: a path
	               ending in .apk or .ipa, or a folder to write <Name>.apk or
	               <Name>.ipa in
	-static        (with -web) only the pages, without the program; =false:
	               with it also when no page needs it
	-offline       (with -web) a service worker, to open the app without a
	               network; =false: the worker that removes it
	-codecs        Tela's own VP8, VP9 and AV1 decoders in the program too, for
	               where the platform has none
	-id ID         the app's ID (CFBundleIdentifier): letters, digits,
	               hyphens and periods, such as com.example.notes
	-name NAME     the app's name (CFBundleName and the bundle's file name; the
	               product name of a Windows executable)
	-version V     the app's version, such as 1.2.3 or 1.2.3-rc.1, written
	               into the program (default: the module's version)
	-icon file     the icon, icon.svg or icon.png, of a bundle, a phone's app or a
	               Windows program (default: the one in the package's folder)
	-console       a Windows program keeps the console subsystem (default:
	               the GUI subsystem)
	-web           build a web app, as GOOS=js GOARCH=wasm does
	-android       build an Android app, as GOOS=android does
	-ios           build an iPhone app, as GOOS=ios does
	-key file      the PEM file of the key that signs a phone's app (default:
	               with -android this computer's debug key, with -ios none)
	-profile file  with -ios, the provisioning profile to sign with
	-sign-cmd cmd  with -ios, a command that signs the app's folder, {}
	-server os/arch  with -web, the platform of the app's server (default:
	               linux/amd64); none: write the site's folder without it
	-size          with -web, list the packages with the most code
	-tags list     build tags, comma-separated, as go build -tags
	-ldflags f     linker flags, as go build -ldflags; tela adds its own
	               (-X for the version, -H=windowsgui), and yours win for -H
	-gcflags f     compiler flags, as go build -gcflags
	-trimpath      remove file system paths from the program, as go build
	-v             say where the ID and the name came from, and the icon

The build uses go build's defaults otherwise: no -tags teladev, no stripping.
GOFLAGS applies as for any go command.
`

const runUsage = `Usage:

	tela run [-id ID] [-name NAME] [-version V] [-codecs] [-tags list]
	         [-ldflags flags] [-gcflags flags] [-trimpath] [-v] [pkg [args...]]
	tela run -web [-addr host:port] [-no-open] [build flags] [pkg]
	tela run -android [-device serial] [build flags] [pkg]
	tela run -ios [-device name] [-key file.pem [-profile file] | -sign-cmd command]
	         [build flags] [pkg]

Builds the program of a package main (default ".") and runs it, like go
run, with CGO_ENABLED=0. Everything after pkg goes to the program as its
arguments. The program keeps the terminal: standard input, output and
error, and Ctrl+C. Its exit status is tela run's.

On macOS the program runs as an application bundle. tela run builds the
same <Name>.app as tela build, in the user's cache folder, under a folder
of the app's ID that stays the same from run to run, so Launch Services sees
one bundle per app:

	<user cache>/tela/run/<AppID>/<Name>.app

then runs the executable inside it directly, not through open. The bundle
is what makes NSBundle.mainBundle the app: notifications, URL schemes, the
keychain and the Dock name need it. The ID and the name come from the
package's tela.App or from -id and -name (see "tela help build"). A
rebuild writes only what changed.

On the other systems tela run builds the program in a temporary folder and
runs it; -id and -name are ignored. The target is always the machine's own:
tela run does not run a cross-built program. On Windows the program keeps the
console subsystem (tela run is a development command: its output stays in the
terminal), and it has no icon or version information: tela build adds them.

With -web (or GOOS=js GOARCH=wasm) the program is built for the browser and
served on this machine until Ctrl+C: tela run prints the address, and opens
it when its output is a terminal. The page is the one of tela build -web
without the compressed copies, and what the program prints goes to the
browser's console. An app that has a server (web.Main) is served by it.

With -android (or GOOS=android) the app is built for the architecture of a
phone connected by cable with USB debugging on, or of an emulator, installed
there with adb (from PATH, ANDROID_HOME or the SDK's usual folder), opened,
and its log copied to the terminal: what the program prints, and its panics
and crashes. tela run ends when the app's process does; Ctrl+C stops the app.
It is signed with this computer's debug key (see "tela help build"), and it
takes no arguments. A phone that has the app signed with another key does not
take it: tela says how to uninstall it, which deletes its data, and never does
it itself.

With -ios (or GOOS=ios) the app is built, signed and installed on an iPhone
connected by cable, unlocked and in developer mode, which trusts this computer
(on Linux the program usbmuxd talks to it, on Windows the Apple Devices app).
Then you open it, which tela cannot do, and its log comes to the terminal, each
time that you open it, until Ctrl+C. -key is the key of your development
certificate; without -profile tela takes from the phone the profile that fits
the key and the app's ID. An app keeps its data as long as its ID is the same.

An app on a phone gets these variables of tela run's environment: TELA_DEBUG,
TELA_RENDERER, TELA_GPU_DEVICE, TELA_GPU_TRACE and TELA_PRESENT.

Flags:

	-id ID         the app's ID (macOS and phones), such as com.example.notes
	-name NAME     the app's name (macOS and phones)
	-version V     the app's version, written into the program (see "tela
	               help build")
	-tags list     build tags, comma-separated, as go build -tags
	-ldflags f     linker flags, as go build -ldflags
	-gcflags f     compiler flags, as go build -gcflags
	-trimpath      remove file system paths from the program, as go build
	-v             say where the ID and the name came from, and where the
	               bundle is
	-web           run it in the browser
	-android       run it on an Android phone or an emulator
	-ios           run it on an iPhone
	-device name   which phone, when there are several: with -android the
	               serial that adb devices lists (default: ANDROID_SERIAL, or
	               the only one), with -ios the phone's name or UDID
	-key, -profile, -sign-cmd
	               with -ios, how to sign, as for tela build
	-addr h:p      with -web, the address to serve at, such as :8080 for
	               every network of this machine (default: localhost and the
	               first free port from 8080)
	-no-open       with -web, only print the address
	-codecs        Tela's own video decoders in the program too (see "tela help
	               build")

Flags go before pkg: after it, everything belongs to the program.
`

// buildOptions are the arguments of tela build and tela run.
type buildOptions struct {
	Pkg      string
	Out      string // build only
	ID, Name string
	Tags     string
	Ldflags  string
	Gcflags  string
	Trimpath bool
	Verbose  bool
	// Version is the version to write into the program (-version); empty
	// keeps the one the go command stamps.
	Version string
	// Icon and Console are build only: the icon source (-icon) and whether
	// a Windows program keeps the console subsystem (-console).
	Icon    string
	Console bool
	// Web builds for the browser (-web: GOOS=js GOARCH=wasm), and Size
	// lists the largest packages of that program (-size, build only).
	Web, Size bool
	// Server is the platform of the server that a web build makes (-server),
	// "none" for the site alone.
	Server string
	// Static asks for a site without a program, or for one with it
	// (-static); without it, the app says which.
	Static optBool
	// Offline asks a web build for a service worker that keeps the site, or
	// with -offline=false for the one that removes it.
	Offline optBool
	// Android and IOS build for a phone (-android, -ios: GOOS=android, ios).
	// Key is the file that signs the app (-key), Profile the provisioning
	// profile of an iPhone's (-profile), SignCmd a command that signs that one
	// (-sign-cmd), and Device the phone to run on (-device, run only).
	Android, IOS         bool
	Key, Profile, Device string
	SignCmd              []string
	// dev is the devloop.Phone of a phone's app that tela dev builds.
	dev string
	// NoTags says -tags "" was given: a phone's build then has not the tags of
	// GOFLAGS either.
	NoTags bool
	// Codecs puts Tela's video decoders in the program, though the app imports
	// none (-codecs, ADR-422).
	Codecs bool
	// Addr and NoOpen are of the server of tela run -web.
	Addr   string
	NoOpen bool
	// Args are the program's arguments (run only).
	Args []string
	// Overlay is go build's -overlay, a file ("" for none).
	Overlay string
	// Env is added to the go command's environment: tela package sets
	// GOOS and GOARCH for each target there.
	Env []string
	// resolveBuildTarget fills these: simd is added to the environment when the
	// target is js (simdEnv), and tagsWithCodecs, if there are any, take the
	// place of Tags (-codecs).
	simd           []string
	tagsWithCodecs string
	// base is the go command's environment in place of goEnv's, for a
	// target that another go command builds (bindingsTool).
	base []string
}

// env is the go command's environment for o.
func (o *buildOptions) env() []string {
	base := o.base
	if base == nil {
		base = goEnv()
	}
	env := append(base[:len(base):len(base)], o.Env...)
	if targetsJS(env) {
		env = append(env, o.simd...)
	}
	return env
}

// tags are the -tags of go build for o, "" for those of GOFLAGS.
func (o *buildOptions) tags() string { return cmp.Or(o.tagsWithCodecs, o.Tags) }

// forServer are the options of the server of a web app whose page is built with
// o: for another platform, without Tela's video decoders, which are the page's,
// and with cpuTag. goflags is the go command's GOFLAGS.
func (o buildOptions) forServer(goflags string, platform ...string) buildOptions {
	o.Env = slices.Concat(o.Env, platform)
	o.Tags, o.tagsWithCodecs = addTag(o.Tags, goflags, cpuTag), ""
	return o
}

// codecsTag is the build tag that puts Tela's video decoders in a program that
// uses package video (ADR-422).
const codecsTag = "telacodecs"

// cpuTag is the build tag that leaves the GPU renderer out of a program, which
// on Linux is then static (ADR-459). The server of a web app has it: it opens no
// window, and may run in an empty container.
const cpuTag = "telacpu"

// addTag are the build tags of a program with tag: tags, or without any those of
// goflags, which a -tags on the command line replaces, and tag.
func addTag(tags, goflags, tag string) string {
	user := tagsValue(tags)
	if tags == "" {
		user = goflagsTags(goflags)
	}
	if !slices.Contains(user, tag) {
		user = append(user, tag)
	}
	return strings.Join(user, ",")
}

// targetsJS reports whether a program built with env is one for a browser: the
// server of an app is built with the options of its page, for another target.
func targetsJS(env []string) bool {
	for _, v := range slices.Backward(env) {
		if goos, ok := strings.CutPrefix(v, "GOOS="); ok {
			return goos == "js"
		}
	}
	return false
}

// register adds the flags both commands take.
func (o *buildOptions) register(fs *flag.FlagSet) {
	fs.StringVar(&o.ID, "id", "", "")
	fs.StringVar(&o.Name, "name", "", "")
	fs.StringVar(&o.Tags, "tags", "", "")
	fs.StringVar(&o.Ldflags, "ldflags", "", "")
	fs.StringVar(&o.Gcflags, "gcflags", "", "")
	fs.StringVar(&o.Version, "version", "", "")
	fs.BoolVar(&o.Trimpath, "trimpath", false, "")
	fs.BoolVar(&o.Verbose, "v", false, "")
	fs.BoolVar(&o.Verbose, "verbose", false, "")
}

// registerPhone adds the flags of the apps for phones.
func (o *buildOptions) registerPhone(fs *flag.FlagSet) {
	fs.BoolVar(&o.Android, "android", false, "")
	fs.BoolVar(&o.IOS, "ios", false, "")
	fs.StringVar(&o.Key, "key", "", "")
	fs.StringVar(&o.Profile, "profile", "", "")
	fs.Func("sign-cmd", "", func(s string) error {
		if o.SignCmd = splitGoFlags(s); len(o.SignCmd) == 0 {
			return errors.New("it names no command")
		}
		return nil
	})
}

// parseBuildArgs parses the arguments of tela build. Flags and the package
// may come in any order; the package defaults to ".".
func parseBuildArgs(args []string) (buildOptions, error) {
	var o buildOptions
	fs := flag.NewFlagSet("tela build", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	o.register(fs)
	fs.StringVar(&o.Out, "o", "", "")
	fs.StringVar(&o.Icon, "icon", "", "")
	fs.BoolVar(&o.Console, "console", false, "")
	fs.BoolVar(&o.Web, "web", false, "")
	o.registerPhone(fs)
	fs.BoolVar(&o.Size, "size", false, "")
	fs.Var(&o.Static, "static", "")
	fs.Var(&o.Offline, "offline", "")
	fs.BoolVar(&o.Codecs, "codecs", false, "")
	fs.StringVar(&o.Server, "server", "", "")
	pkgs, err := parsePositionals("build", fs, args)
	if err != nil {
		return o, err
	}
	switch len(pkgs) {
	case 0:
		o.Pkg = "."
	case 1:
		o.Pkg = pkgs[0]
	default:
		return o, fmt.Errorf("expected at most one <pkg>, got %d (%s)", len(pkgs), strings.Join(pkgs, ", "))
	}
	o.noteTags(fs)
	err = o.validate("build") // changes o
	return o, err
}

// parseRunArgs parses the arguments of tela run: flags, then the package,
// then the program's arguments, which are not parsed.
func parseRunArgs(args []string) (buildOptions, error) {
	var o buildOptions
	fs := flag.NewFlagSet("tela run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	o.register(fs)
	fs.BoolVar(&o.Web, "web", false, "")
	o.registerPhone(fs)
	fs.StringVar(&o.Device, "device", "", "")
	fs.BoolVar(&o.Codecs, "codecs", false, "")
	registerServe(fs, &o.Addr, &o.NoOpen)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return o, err
		}
		return o, fmt.Errorf("%v (see \"tela help run\")", err)
	}
	o.Pkg = "."
	if rest := fs.Args(); len(rest) > 0 {
		o.Pkg = rest[0]
		if len(rest) > 1 {
			o.Args = rest[1:]
		}
	}
	o.noteTags(fs)
	if goos := os.Getenv("GOOS"); !o.Android && !o.IOS && goos != "android" && goos != "ios" {
		if err := checkServe(o.Web || os.Getenv("GOOS") == "js", o.Addr, o.NoOpen); err != nil {
			return o, err
		}
	}
	err := o.validate("run") // changes o
	return o, err
}

func (o *buildOptions) validate(command string) error {
	if o.Pkg == "" {
		return fmt.Errorf("empty <pkg>: give a package path or a directory such as ./cmd/app, or leave it out for the current one")
	}
	if strings.HasPrefix(o.Pkg, "-") {
		return fmt.Errorf("%q looks like a flag, and flags go before the package (see \"tela help %s\")", o.Pkg, command)
	}
	if strings.ContainsAny(o.Version, " \t\r\n\"'\\") {
		return fmt.Errorf("-version %q has spaces or quotes; give a version such as 1.2.3 or 1.2.3-rc.1", o.Version)
	}
	// GOOS=android means -android, as GOOS=js means -web.
	if !o.Android && !o.IOS {
		o.Android, o.IOS = os.Getenv("GOOS") == "android", os.Getenv("GOOS") == "ios"
	}
	switch {
	case o.Android && o.IOS:
		return errors.New("-android and -ios are two builds; give one")
	case o.IOS:
		return checkIOSFlags(o, command)
	case o.Profile != "" || len(o.SignCmd) > 0:
		return errors.New("-profile and -sign-cmd sign an iPhone app; add -ios")
	case o.Android:
		return checkAndroidFlags(o, command)
	case o.Key != "":
		return errors.New("-key signs a phone's app; add -android or -ios")
	case o.Device != "":
		return errors.New("-device chooses a phone; add -android or -ios")
	}
	if o.Web {
		o.Env = append(o.Env, webEnv...)
	}
	return nil
}

// noteTags records that -tags was given empty, once fs has parsed the
// arguments.
func (o *buildOptions) noteTags(fs *flag.FlagSet) {
	fs.Visit(func(f *flag.Flag) { o.NoTags = o.NoTags || f.Name == "tags" && o.Tags == "" })
}

// runBuild implements tela build.
func runBuild(args []string, stdout, stderr io.Writer) int {
	opts, err := parseBuildArgs(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, buildUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "tela build: %v\n\n%s", err, buildUsage)
		return 2
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		fmt.Fprintln(stderr, "tela build: the go command was not found in PATH; install Go (https://go.dev/dl) and try again")
		return 1
	}
	out, err := buildProgram(goBin, opts, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "tela build: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "wrote %s\n", out)
	return 0
}

// runRun implements tela run.
func runRun(args []string, stdout, stderr io.Writer) int {
	opts, err := parseRunArgs(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, runUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "tela run: %v\n\n%s", err, runUsage)
		return 2
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		fmt.Fprintln(stderr, "tela run: the go command was not found in PATH; install Go (https://go.dev/dl) and try again")
		return 1
	}
	run := runProgram
	if opts.Android || opts.IOS {
		run = runPhone
	}
	code, err := run(goBin, opts, stdout, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "tela run: %v\n", err)
		if code == 0 {
			code = 1
		}
	}
	return code
}

// buildTarget is the package to build and the platform to build it for.
type buildTarget struct {
	goos, goarch string
	pkg          listedPackage
	// goflags is the GOFLAGS the go command applies.
	goflags string
	// deps are the packages go list printed besides pkg, by import path
	// (only when the app's source is read).
	deps map[string]listedPackage
	// serves says that the package is the app's server too (webSite).
	serves bool
}

// buildListFields are the fields of go list for a build.
const buildListFields = listFields + ",DepOnly,Imports"

// resolveBuildTarget finds the package, checks it is a program and reads
// the target platform, and fills in what the builds of opts need for it. For a
// darwin target (the Info.plist), a js one (the page) or a build for windows
// (the executable's version information), it lists the dependencies too, for
// reading the App, as it does for tela package.
func resolveBuildTarget(goBin string, opts *buildOptions, command string) (*buildTarget, error) {
	t := &buildTarget{}
	cmd := exec.Command(goBin, "env", "-json", "GOOS", "GOARCH", "GOFLAGS", "GOVERSION", "GOEXPERIMENT")
	cmd.Env = opts.env()
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go env: %v", err)
	}
	var env struct{ GOOS, GOARCH, GOFLAGS, GOVERSION, GOEXPERIMENT string }
	if err := json.Unmarshal(out, &env); err != nil || env.GOOS == "" || env.GOARCH == "" {
		return nil, fmt.Errorf("go env -json GOOS GOARCH GOFLAGS printed %q", strings.TrimSpace(string(out)))
	}
	t.goos, t.goarch, t.goflags = env.GOOS, env.GOARCH, env.GOFLAGS
	if t.goos == "js" {
		opts.simd = simdEnv(env.GOVERSION, env.GOEXPERIMENT)
	}
	if opts.Codecs {
		opts.tagsWithCodecs = addTag(opts.Tags, t.goflags, codecsTag)
	}

	args := []string{"list", "-e", "-json=" + buildListFields}
	if t.goos == "darwin" || t.goos == "js" || t.goos == "android" || t.goos == "ios" || t.goos == "windows" && command == "build" || command == "package" {
		args = append(args, "-deps")
	}
	if tags := opts.tags(); tags != "" {
		args = append(args, "-tags", tags)
	}
	args = append(args, "--", opts.Pkg)
	cmd = exec.Command(goBin, args...)
	cmd.Env = opts.env()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("cannot find package %q: %s\nuse a package path or a relative directory such as ./cmd/app", opts.Pkg, msg)
	}
	var pkgs []listedPackage
	for dec := json.NewDecoder(&stdout); ; {
		var p listedPackage
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("unreadable go list output: %v", err)
		}
		pkgs = append(pkgs, p)
	}
	t.deps = map[string]listedPackage{}
	var targets []listedPackage
	for _, p := range pkgs {
		if p.DepOnly {
			t.deps[p.ImportPath] = p
		} else {
			targets = append(targets, p)
		}
	}
	if len(targets) != 1 {
		return nil, fmt.Errorf("%q does not name exactly one package (go list printed %d); give a single package, without wildcards", opts.Pkg, len(targets))
	}
	t.pkg = targets[0]
	if t.pkg.Error != nil && t.pkg.Name == "" {
		return nil, fmt.Errorf("cannot find package %q: %s\nuse a package path or a relative directory such as ./cmd/app", opts.Pkg, strings.TrimSpace(t.pkg.Error.Err))
	}
	if t.pkg.Name != "main" {
		return nil, fmt.Errorf("package %s (%s) is not a package main, so there is no program to %s; put func main (calling tela.Main) in a package main, or use \"tela dev %s\" to run its screen", t.pkg.Name, opts.Pkg, command, opts.Pkg)
	}
	return t, nil
}

// identity is the ID and name of a bundle.
type identity struct {
	ID, Name string
}

// resolveIdentity decides the ID and the name of the bundle, from the flags
// and the package's App.
func resolveIdentity(opts buildOptions, t *buildTarget, command string, log io.Writer) (identity, error) {
	var src appSource
	if opts.ID == "" || opts.Name == "" {
		var err error
		if src, err = readAppSource(t.pkg, t.deps); err != nil {
			return identity{}, err
		}
	}
	needs := "macOS services (notifications, URL schemes and file types, the keychain) need the app's ID"
	switch t.goos {
	case "android":
		needs = "Android installs every app under its ID"
	case "ios":
		needs = "an iPhone installs every app under its ID"
	}
	var id identity
	from := "-id"
	id.ID = opts.ID
	if id.ID == "" {
		from = "App.AppID"
		switch {
		case src.IDErr != nil:
			return identity{}, fmt.Errorf("%v\npass the ID with -id instead: tela %s -id com.example.app %s", src.IDErr, command, opts.Pkg)
		case src.ID == "" && !src.Found:
			return identity{}, fmt.Errorf("package %s has no app ID: %s, and tela found no tela.App to read it from (it looks at the argument of tela.Main in func main, and at the package-level var App); set AppID in your tela.App, for example AppID: \"com.example.notes\", or pass -id", t.pkg.ImportPath, needs)
		case src.ID == "":
			return identity{}, fmt.Errorf("package %s has no app ID: %s, so set tela.App.AppID, for example AppID: \"com.example.notes\", or pass -id", t.pkg.ImportPath, needs)
		}
		id.ID = src.ID
	}
	if err := appbundle.ValidID(id.ID); err != nil {
		return identity{}, fmt.Errorf("%v (from %s)", err, from)
	}
	nameFrom := "-name"
	id.Name = opts.Name
	if id.Name == "" {
		nameFrom = "App.Title"
		id.Name = strings.TrimSpace(src.Title)
	}
	if id.Name == "" {
		nameFrom = "the package name"
		id.Name = packageBaseName(t.pkg)
	}
	if opts.Verbose {
		fmt.Fprintf(log, "app ID %q (from %s), name %q (from %s)\n", id.ID, from, id.Name, nameFrom)
	}
	return id, nil
}

var majorSuffix = regexp.MustCompile(`^v[0-9]+$`)

// packageBaseName names a package main for the executable and the bundle
// by its import path, as go build does: the last element, but not a /vN
// major version suffix.
func packageBaseName(p listedPackage) string {
	elems := strings.Split(p.ImportPath, "/")
	name := elems[len(elems)-1]
	if len(elems) > 1 && majorSuffix.MatchString(name) {
		name = elems[len(elems)-2]
	}
	if name == "" || name == "." || strings.ContainsAny(name, " \t") {
		name = filepath.Base(p.Dir)
	}
	return name
}

// goBuild runs go build for opts into the file out.
func goBuild(goBin string, opts buildOptions, out string, stderr io.Writer) error {
	args := []string{"build", "-o", out}
	if tags := opts.tags(); tags != "" {
		args = append(args, "-tags", tags)
	}
	if opts.Ldflags != "" {
		args = append(args, "-ldflags", opts.Ldflags)
	}
	if opts.Gcflags != "" {
		args = append(args, "-gcflags", opts.Gcflags)
	}
	if opts.Trimpath {
		args = append(args, "-trimpath")
	}
	if opts.Overlay != "" {
		args = append(args, "-overlay", opts.Overlay)
	}
	args = append(args, "--", opts.Pkg)
	cmd := exec.Command(goBin, args...)
	cmd.Env = opts.env()
	cmd.Stdout, cmd.Stderr = stderr, stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go build failed: %v", err)
	}
	return nil
}

var versionCore = regexp.MustCompile(`^v?([0-9]+\.[0-9]+\.[0-9]+)`)

// moduleVersion returns the numeric version (1.2.3) of the main module of
// the Go program at path, as the build recorded it (a tag, or the tag a
// pseudo-version starts from), and "" when the build did not know one
// ("(devel)"). It reads the build information from the file, so it works
// for programs of other platforms.
func moduleVersion(path string) string {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return ""
	}
	return numericVersion(info.Main.Version)
}

// numericVersion returns the X.Y.Z at the start of a module version, which
// is all CFBundleShortVersionString takes ("v1.2.3" and
// "v1.2.4-0.2026...-abc+dirty" give 1.2.3 and 1.2.4), or "".
func numericVersion(v string) string {
	if m := versionCore.FindStringSubmatch(v); m != nil {
		return m[1]
	}
	return ""
}

// bundleApp reads the rest of the declaration (ADR-294) for the bundle's
// Info.plist, checks it as tela package does, and loads the icon (-icon,
// else icon.svg or icon.png in the package's folder; none is fine).
func bundleApp(opts buildOptions, t *buildTarget, id identity, log io.Writer) (pkgfmt.App, error) {
	src, err := readAppSource(t.pkg, t.deps)
	if err != nil {
		return pkgfmt.App{}, err
	}
	if err := src.DeclarationErr(); err != nil {
		return pkgfmt.App{}, fmt.Errorf("%v\nmake it a constant: the app's package is written from it", err)
	}
	app := pkgfmt.App{
		ID: id.ID, Name: id.Name, Package: pkgfmt.PackageName(id.ID, id.Name),
		Publisher:   strings.TrimSpace(src.Publisher),
		Description: strings.TrimSpace(src.Description),
		Category:    strings.TrimSpace(src.Category),
		Schemes:     src.Schemes,
		FileTypes:   src.FileTypes,
		Services:    src.Services,
	}
	if err := checkDeclaration(app); err != nil {
		return app, err
	}
	iconPath := opts.Icon
	if iconPath == "" {
		iconPath = appicon.Find(t.pkg.Dir)
	}
	if iconPath != "" {
		if app.Icon, err = appicon.Load(iconPath); err != nil {
			return app, err
		}
		if opts.Verbose {
			fmt.Fprintf(log, "icon %s\n", iconPath)
		}
	} else if opts.Verbose {
		fmt.Fprintf(log, "no icon: put an icon.svg or an icon.png (512 px or more) in %s, or pass -icon\n", t.pkg.Dir)
	}
	return app, nil
}

// stageBundle builds the program of t into a temporary folder and writes
// the bundle at bundlePath from it. It returns the executable inside.
func stageBundle(goBin string, opts buildOptions, t *buildTarget, id identity, bundlePath string, stderr io.Writer) (appbundle.Result, error) {
	app, err := bundleApp(opts, t, id, stderr)
	if err != nil {
		return appbundle.Result{}, err
	}
	stage, err := os.MkdirTemp("", "tela-bundle-")
	if err != nil {
		return appbundle.Result{}, err
	}
	defer os.RemoveAll(stage)
	exe := filepath.Join(stage, "program")
	opts.Ldflags = linkerFlags(opts, t.goflags, false)
	if err := goBuild(goBin, opts, exe, stderr); err != nil {
		return appbundle.Result{}, err
	}
	// The Info.plist's version is the one written into the program, else
	// the one the go command stamped.
	app.Version = numericVersion(opts.Version)
	if app.Version == "" {
		app.Version = moduleVersion(exe)
	}
	return pkgfmt.WriteBundle(bundlePath, app, exe, stage)
}

// buildProgram implements tela build and returns the path it wrote.
func buildProgram(goBin string, opts buildOptions, stderr io.Writer) (string, error) {
	// Another go command may build it: this one is not asked for the target
	// of a phone.
	switch {
	case opts.Android:
		return buildAndroid(goBin, opts, stderr)
	case opts.IOS:
		return buildIOS(goBin, opts, stderr)
	}
	t, err := resolveBuildTarget(goBin, &opts, "build")
	if err != nil {
		return "", err
	}
	if t.goos == "js" {
		if err := checkWebFlags(opts); err != nil {
			return "", err
		}
		return buildWeb(goBin, opts, t, stderr)
	}
	if opts.Size {
		return "", errors.New("-size lists the packages of a web build; add -web")
	}
	if opts.Static.set {
		return "", errors.New("-static is about the pages of a web build; add -web")
	}
	if opts.Offline.set {
		return "", errors.New("-offline is about the pages of a web build; add -web")
	}
	if opts.Server != "" {
		return "", errors.New("-server is about the server of a web build; add -web")
	}
	switch t.goos { // go env -w GOOS=android
	case "android":
		return buildAndroid(goBin, opts, stderr)
	case "ios":
		return buildIOS(goBin, opts, stderr)
	}
	if t.goos != "darwin" {
		return buildPlain(goBin, opts, t, stderr)
	}
	id, err := resolveIdentity(opts, t, "build", stderr)
	if err != nil {
		return "", err
	}
	bundle, err := bundlePath(opts.Out, id.Name)
	if err != nil {
		return "", err
	}
	if _, err := stageBundle(goBin, opts, t, id, bundle, stderr); err != nil {
		return "", err
	}
	return bundle, nil
}

// bundlePath is where tela build writes the bundle: out when it ends in
// .app, else <out>/<Name>.app (out defaults to the current folder).
func bundlePath(out, name string) (string, error) {
	if out == "" {
		out = "."
	}
	abs, err := filepath.Abs(out)
	if err != nil {
		return "", err
	}
	if !strings.HasSuffix(abs, ".app") {
		abs = filepath.Join(abs, appbundle.FileName(name)+".app")
	}
	if st, err := os.Stat(abs); err == nil && !st.IsDir() {
		return "", fmt.Errorf("%s exists and is not a folder; remove it or choose another -o", abs)
	}
	return abs, nil
}

// buildPlain builds the executable for a target that has no bundle.
func buildPlain(goBin string, opts buildOptions, t *buildTarget, stderr io.Writer) (string, error) {
	name := packageBaseName(t.pkg)
	if t.goos == "windows" {
		name += ".exe"
	}
	out := opts.Out
	if out == "" {
		out = name
	}
	abs, err := filepath.Abs(out)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(abs); err == nil && st.IsDir() {
		abs = filepath.Join(abs, name)
	}
	gui := t.goos == "windows" && !opts.Console
	opts.Ldflags = linkerFlags(opts, t.goflags, gui)
	var res *winResources
	if t.goos == "windows" {
		var err error
		if res, err = newWinResources(opts, t, filepath.Base(abs), stderr); err != nil {
			return "", err
		}
	}
	if err := goBuild(goBin, opts, abs, stderr); err != nil {
		return "", err
	}
	if res != nil {
		if err := res.apply(abs, stderr); err != nil {
			return "", err
		}
	}
	return abs, nil
}

// runProgram implements tela run and returns the program's exit status.
func runProgram(goBin string, opts buildOptions, stdout, stderr io.Writer) (int, error) {
	probe, err := resolveBuildTarget(goBin, &opts, "run")
	if err != nil {
		return 1, err
	}
	if probe.goos == "js" {
		return runWeb(goBin, opts, probe, stdout, stderr)
	}
	if probe.goos != runtime.GOOS || probe.goarch != runtime.GOARCH {
		return 1, fmt.Errorf("the target %s/%s is not this machine (%s/%s), and tela run runs the program here; unset GOOS and GOARCH, or use tela build", probe.goos, probe.goarch, runtime.GOOS, runtime.GOARCH)
	}
	var exe string
	if probe.goos == "darwin" {
		id, err := resolveIdentity(opts, probe, "run", stderr)
		if err != nil {
			return 1, err
		}
		bundle, err := runBundlePath(id)
		if err != nil {
			return 1, err
		}
		res, err := stageBundle(goBin, opts, probe, id, bundle, stderr)
		if err != nil {
			return 1, err
		}
		removeOtherBundles(filepath.Dir(bundle), bundle)
		if opts.Verbose {
			fmt.Fprintf(stderr, "bundle %s (created %v, Info.plist written %v, executable written %v)\n", bundle, res.Created, res.InfoChanged, res.ExeChanged)
		}
		exe = res.Exe
	} else {
		dir, err := os.MkdirTemp("", "tela-run-")
		if err != nil {
			return 1, err
		}
		defer os.RemoveAll(dir)
		exe = filepath.Join(dir, packageBaseName(probe.pkg))
		if probe.goos == "windows" {
			exe += ".exe"
		}
		// A development command: the console subsystem and no resources.
		opts.Ldflags = linkerFlags(opts, probe.goflags, false)
		if err := goBuild(goBin, opts, exe, stderr); err != nil {
			return 1, err
		}
	}
	cmd := exec.Command(exe, opts.Args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, stderr
	return runChild(cmd), nil
}

// userCacheDir is os.UserCacheDir; tests replace it.
var userCacheDir = os.UserCacheDir

// runBundlePath is the bundle tela run keeps for an app: a folder named by
// the app's ID in the user's cache, so one app has one bundle there.
func runBundlePath(id identity) (string, error) {
	cache, err := userCacheDir()
	if err != nil {
		return "", fmt.Errorf("no user cache folder for the bundle (%v); set HOME (or XDG_CACHE_HOME), or use tela build", err)
	}
	return filepath.Join(cache, "tela", "run", id.ID, appbundle.FileName(id.Name)+".app"), nil
}

// removeOtherBundles deletes the bundles in dir other than keep: the app was
// renamed, and Launch Services must see one bundle for its ID.
func removeOtherBundles(dir, keep string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if p != keep && strings.HasSuffix(e.Name(), ".app") {
			os.RemoveAll(p)
		}
	}
}

// runChild runs cmd as the user's program: Ctrl+C reaches it through the
// terminal (it is in the same process group), a SIGTERM or SIGHUP sent to
// tela run is forwarded, and its exit status is the result.
func runChild(cmd *exec.Cmd) int {
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(cmd.Stderr, "tela run: starting %s: %v\n", cmd.Path, err)
		return 1
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for {
		select {
		case s := <-sigs:
			if s != os.Interrupt {
				cmd.Process.Signal(s)
			}
		case err := <-done:
			return exitStatus(err)
		}
	}
}

// exitStatus is the exit code for the result of Wait: the program's code,
// or 128 plus the signal that ended it, as a shell reports it.
func exitStatus(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		if c := ee.ExitCode(); c >= 0 {
			return c
		}
	}
	return 1
}
