package main

import (
	"context"
	"errors"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"bytes"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/cmd/tela/internal/appicon"
	"github.com/kuronosu/tela/cmd/tela/internal/iphone"
	"github.com/kuronosu/tela/cmd/tela/internal/pkgfmt"
	"github.com/kuronosu/tela/internal/plist"
)

func TestIOSArguments(t *testing.T) {
	t.Setenv("GOOS", "")
	o, err := parseBuildArgs([]string{"-ios", "-key", "k.pem", "-profile", "p.mobileprovision", "./app"})
	if err != nil || !o.IOS || o.Android || o.Key != "k.pem" || o.Profile != "p.mobileprovision" || o.Pkg != "./app" {
		t.Fatalf("parseBuildArgs: %+v, %v", o, err)
	}
	r, err := parseRunArgs([]string{"-ios", "-key", "k.pem", "-device", "My iPhone", "./app"})
	if err != nil || !r.IOS || r.Device != "My iPhone" {
		t.Fatalf("parseRunArgs: %+v, %v", r, err)
	}
	build := func(args ...string) error { _, err := parseBuildArgs(args); return err }
	run := func(args ...string) error { _, err := parseRunArgs(args); return err }
	for _, tc := range []struct {
		parse func(...string) error
		args  []string
		want  string
	}{
		{build, []string{"-ios", "-android"}, "two builds"},
		{build, []string{"-ios", "-web"}, "two builds"},
		{build, []string{"-ios", "-key", "k"}, "add -profile"},
		{build, []string{"-ios", "-profile", "p"}, "add -key"},
		{build, []string{"-ios", "-sign-cmd", "go version", "-key", "k"}, "in place of -key"},
		{build, []string{"-ios", "-sign-cmd", "tela-no-such-program"}, "not found"},
		{build, []string{"-ios", "-sign-cmd", ""}, "names no command"},
		{build, []string{"-profile", "p"}, "add -ios"},
		{build, []string{"-android", "-sign-cmd", "go"}, "add -ios"},
		{run, []string{"-ios"}, "only signed apps"},
	} {
		if err := tc.parse(tc.args...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: %v, want %q", tc.args, err, tc.want)
		}
	}
	t.Setenv("GOOS", "ios")
	if o, err = parseBuildArgs(nil); err != nil || !o.IOS {
		t.Errorf("GOOS=ios: %+v, %v", o, err)
	}
	if o, err = parseBuildArgs([]string{"-android"}); err != nil || o.IOS {
		t.Errorf("GOOS=ios tela build -android: %+v, %v", o, err)
	}
}

func TestIOSInfo(t *testing.T) {
	d := iosInfo(pkgfmt.App{ID: "com.example.a", Name: "A & B", Schemes: []string{"a"},
		Services: tela.Services{Camera: "To <see>"}}, "v1.2.3-rc.1")
	for k, want := range map[string]any{
		"CFBundleIdentifier": "com.example.a", "CFBundleVersion": "1.2.3", "NSCameraUsageDescription": "To <see>",
		"NSMicrophoneUsageDescription": nil, "CFBundleURLTypes": nil, "LSApplicationCategoryType": nil,
	} {
		if d[k] != want {
			t.Errorf("%s: %v, want %v", k, d[k], want)
		}
	}
	if _, err := plist.Marshal(d); err != nil {
		t.Error(err)
	}
}

// TestIOSIcons: no part of a picture is transparent.
func TestIOSIcons(t *testing.T) {
	icon, err := appicon.Decode([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"><circle cx="4" cy="4" r="3" fill="#f00"/></svg>`), ".svg")
	if err != nil {
		t.Fatal(err)
	}
	files, keys, err := iosIcons(icon)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plist.Marshal(keys); err != nil {
		t.Error(err)
	}
	img, err := png.Decode(bytes.NewReader(files["AppIcon60x60@3x.png"]))
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, a := img.At(0, 0).RGBA(); r&g&b&a != 0xffff {
		t.Errorf("the corner is %x %x %x %x", r, g, b, a)
	}
	if r, g, _, a := img.At(90, 90).RGBA(); r&a != 0xffff || g != 0 || img.Bounds().Dx() != 180 {
		t.Errorf("the middle is %x %x %x, of %v", r, g, a, img.Bounds())
	}
}

func TestPickPhone(t *testing.T) {
	a, b := iphone.Phone{UDID: "A1", Name: "Ana"}, iphone.Phone{UDID: "B2", Name: "Bo"}
	for _, tc := range []struct {
		phones []iphone.Phone
		device string
		want   string // the UDID, or a part of the error
	}{
		{[]iphone.Phone{a}, "", "A1"},
		{[]iphone.Phone{a, b}, "Bo", "B2"},
		{[]iphone.Phone{a, b}, "a1", "A1"},
		{[]iphone.Phone{a, b}, "", "several iPhones"},
		{[]iphone.Phone{a}, "Bo", "connected:\n\tA1  Ana"},
	} {
		p, err := pickPhone(tc.phones, tc.device)
		if p.UDID != tc.want && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%v %q: %+v, %v", tc.phones, tc.device, p, err)
		}
	}
}

// fakeLogs is a phone whose log is another at each look.
type fakeLogs struct {
	looks []fakeLog
	stop  func()
}

type fakeLog struct {
	created int64
	text    string
	err     error
}

func (f *fakeLogs) ReadDocument(_ context.Context, _, _ string, offset int64) ([]byte, int64, time.Time, error) {
	if len(f.looks) == 0 {
		f.stop()
		return nil, 0, time.Time{}, context.Canceled
	}
	l := f.looks[0]
	f.looks = f.looks[1:]
	return []byte(l.text[min(offset, int64(len(l.text))):]), int64(len(l.text)), time.Unix(l.created, 0), l.err
}

func TestFollowLog(t *testing.T) {
	gone := fakeLog{err: errors.New("no answer")}
	none := fakeLog{err: os.ErrNotExist}
	for _, tc := range []struct {
		name  string
		looks []fakeLog
		want  string
		fails bool
	}{
		{"the first run", []fakeLog{none, {2, "a\n", nil}, {2, "a\nb\n", nil}, {2, "a\nb\n", nil}}, "a\nb\n", false},
		{"a log from before", []fakeLog{{1, "old\n", nil}, {1, "old\n", nil}, {2, "new one\n", nil}, {2, "new one\n", nil}}, "new one\n", false},
		{"opened twice", []fakeLog{{2, "a\n", nil}, {3, "b, longer\n", nil}, {3, "b, longer\n", nil}}, "a\nb, longer\n", false},
		{"a phone that comes back", []fakeLog{{2, "a\n", nil}, gone, gone, {2, "a\nb\n", nil}}, "a\nb\n", false},
		{"unplugged", []fakeLog{{2, "a\n", nil}, gone, gone, gone, gone, gone, gone, {2, "a\nb\n", nil}}, "a\n", true},
	} {
		ctx, stop := context.WithCancel(t.Context())
		var out strings.Builder
		err := followLog(ctx, &fakeLogs{tc.looks, stop}, "com.example.a", time.Unix(1, 0), time.Microsecond, &out)
		stop()
		if out.String() != tc.want || (err != nil) != tc.fails {
			t.Errorf("%s: %q, %v; want %q", tc.name, out.String(), err, tc.want)
		}
	}
}
