package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
)

func TestAndroidArguments(t *testing.T) {
	t.Setenv("GOOS", "")
	o, err := parseBuildArgs([]string{"-android", "-key", "k.pem", "-version", "1.2.3", "-o", "x.apk", "./app"})
	if err != nil || !o.Android || o.Key != "k.pem" || o.Out != "x.apk" || o.Pkg != "./app" || len(o.Env) != 0 {
		t.Fatalf("parseBuildArgs: %+v, %v", o, err)
	}
	r, err := parseRunArgs([]string{"-android", "-device", "emulator-5554", "-tags", "a", "./app"})
	if err != nil || !r.Android || r.Device != "emulator-5554" || r.Pkg != "./app" || r.NoTags {
		t.Fatalf("parseRunArgs: %+v, %v", r, err)
	}
	if o, err = parseBuildArgs([]string{"-android", "-tags="}); err != nil || !o.NoTags {
		t.Errorf("-tags=: %+v, %v", o, err)
	}

	build := func(args ...string) error { _, err := parseBuildArgs(args); return err }
	run := func(args ...string) error { _, err := parseRunArgs(args); return err }
	for _, tc := range []struct {
		parse func(...string) error
		args  []string
		want  string
	}{
		{build, []string{"-android", "-console"}, "-console is for Windows"},
		{build, []string{"-android", "-size"}, "-size lists"},
		{build, []string{"-android", "-static"}, "-static is about"},
		{build, []string{"-android", "-offline=false"}, "-offline is about"},
		{build, []string{"-android", "-server", "none"}, "-server is about"},
		{build, []string{"-android", "-web"}, "two builds"},
		{build, []string{"-key", "k.pem"}, "add -android"},
		{build, []string{"-android", "-device", "x"}, "not defined"},
		{run, []string{"-device", "x", "."}, "add -android"},
		{run, []string{"-android", "-addr", ":1", "."}, "-addr and -no-open"},
		{run, []string{"-android", "-no-open", "."}, "-addr and -no-open"},
		{run, []string{"-android", ".", "one", "two"}, "takes no arguments"},
		{run, []string{"-android", "-key", "k.pem", "."}, "is for tela build"},
	} {
		if err := tc.parse(tc.args...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: %v, want %q", tc.args, err, tc.want)
		}
	}

	t.Setenv("GOOS", "android")
	if o, err = parseBuildArgs(nil); err != nil || !o.Android {
		t.Errorf("GOOS=android: %+v, %v", o, err)
	}
	if r, err = parseRunArgs(nil); err != nil || !r.Android {
		t.Errorf("GOOS=android tela run: %+v, %v", r, err)
	}
}

func TestAndroidTargetArch(t *testing.T) {
	for goarch, want := range map[string]string{"": "arm64", "arm64": "arm64", "amd64": "amd64", "arm": "", "386": ""} {
		t.Setenv("GOARCH", goarch)
		if got, err := androidTargetArch(); got != want || (err == nil) != (want != "") {
			t.Errorf("GOARCH=%q: %q, %v", goarch, got, err)
		}
	}
}

func TestAndroidPermissions(t *testing.T) {
	p, f := androidPermissions(tela.Services{Network: true, Secrets: true, Contacts: "x"})
	if len(p) != 0 || len(f) != 0 {
		t.Errorf("services without a permission: %q %q", p, f)
	}
	p, f = androidPermissions(tela.Services{Camera: "c", Microphone: "m", Location: "l", Notifications: true})
	wantP := []string{"android.permission.CAMERA", "android.permission.RECORD_AUDIO", "android.permission.ACCESS_COARSE_LOCATION",
		"android.permission.ACCESS_FINE_LOCATION", "android.permission.POST_NOTIFICATIONS"}
	wantF := []string{"android.hardware.camera", "android.hardware.camera.autofocus", "android.hardware.location",
		"android.hardware.location.gps", "android.hardware.location.network"}
	if !slices.Equal(p, wantP) || !slices.Equal(f, wantF) {
		t.Errorf("got %q %q", p, f)
	}
}

func TestAndroidID(t *testing.T) {
	for id, ok := range map[string]bool{
		"com.example.app": true, "dev.telaui.notes": true, "a.b_2": true,
		"app": false, "com.example.my-app": false, "com.1x": false, "com..x": false, "com.x'; rm": false,
	} {
		if err := checkAndroidID(id); (err == nil) != ok {
			t.Errorf("%q: %v", id, err)
		}
	}
}

func TestAndroidTagsAndLdflags(t *testing.T) {
	for _, tc := range []struct {
		opts    buildOptions
		goflags string
		want    string
	}{
		{buildOptions{}, "", ""}, // with the GPU, which needs no tag
		{buildOptions{Tags: "a,b"}, "-tags=c", "a,b"},
		{buildOptions{}, "-mod=mod -tags=c", "c"},
		{buildOptions{Tags: "telacpu"}, "", "telacpu"},
		{buildOptions{}, "-tags=telacpu", "telacpu"},
		{buildOptions{NoTags: true}, "-tags=c", ""},
		{buildOptions{Codecs: true, Tags: "a"}, "", "a,telacodecs"},
		{buildOptions{Codecs: true, NoTags: true}, "-tags=c", "telacodecs"},
		{buildOptions{dev: "x"}, "", "teladev"},
		{buildOptions{dev: "x"}, "-tags=c", "teladev,c"},
	} {
		if got := phoneTags(tc.opts, tc.goflags); got != tc.want {
			t.Errorf("%+v %q: %q, want %q", tc.opts, tc.goflags, got, tc.want)
		}
	}
	x := "-X " + appverVersion + "=1.0.0"
	for _, tc := range []struct {
		opts    buildOptions
		goflags string
		want    string
	}{
		{buildOptions{}, "", "-s -w -extld=/t/tela-extld"},
		{buildOptions{Version: "1.0.0"}, "", "-s -w " + x + " -extld=/t/tela-extld"},
		{buildOptions{}, "-ldflags=-v", "-s -w -v -extld=/t/tela-extld"},
		{buildOptions{Ldflags: "-X main.a=b"}, "-ldflags=-v", "-s -w -X main.a=b -extld=/t/tela-extld"},
	} {
		if got, err := phoneLdflags(tc.opts, tc.goflags, "/t/tela-extld"); err != nil || got != tc.want {
			t.Errorf("%+v %q: %q, %v, want %q", tc.opts, tc.goflags, got, err, tc.want)
		}
	}
}

func TestAPKPath(t *testing.T) {
	dir := t.TempDir()
	for out, want := range map[string]string{
		filepath.Join(dir, "a.apk"): filepath.Join(dir, "a.apk"),
		dir:                         filepath.Join(dir, "My App.apk"),
		filepath.Join(dir, "new"):   filepath.Join(dir, "new", "My App.apk"),
	} {
		if got, err := phonePackagePath(out, "My App", ".apk"); err != nil || got != want {
			t.Errorf("-o %s: %q, %v, want %q", out, got, err, want)
		}
	}
}

func TestAndroidKey(t *testing.T) {
	config := t.TempDir()
	old := userConfigDir
	userConfigDir = func() (string, error) { return config, nil }
	t.Cleanup(func() { userConfigDir = old })
	if _, debuggable, err := androidKey(""); err != nil || !debuggable {
		t.Fatalf("debug key: debuggable %v, %v", debuggable, err)
	}
	if _, err := os.Stat(filepath.Join(config, "tela")); err != nil {
		t.Errorf("no folder for the debug key: %v", err)
	}
}

// TestAndroidNeedsAnID: the message of a package without an ID speaks of
// Android.
func TestAndroidNeedsAnID(t *testing.T) {
	target := &buildTarget{goos: "android", pkg: listedPackage{ImportPath: "example.com/x", Dir: t.TempDir(), Name: "main"}}
	_, err := resolveIdentity(buildOptions{Pkg: "."}, target, "run -android", os.Stderr)
	if err == nil || !strings.Contains(err.Error(), "Android installs every app under its ID") || strings.Contains(err.Error(), "macOS") {
		t.Errorf("got %v", err)
	}
}
