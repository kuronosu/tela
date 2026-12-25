package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeADB answers each command, without -s SERIAL, with the next of its
// answers, repeating the last.
type fakeADB struct {
	answers map[string][]adbAnswer
	calls   []string
	// log is what logcat prints as it is followed, and gone ends it at once,
	// as a phone that is unplugged.
	log  string
	gone bool
}

type adbAnswer struct {
	out string
	err error
}

func (f *fakeADB) run(args ...string) (string, error) {
	if len(args) > 1 && args[0] == "-s" {
		args = args[2:]
	}
	line := strings.Join(args, " ")
	f.calls = append(f.calls, line)
	for prefix, answers := range f.answers {
		if strings.HasPrefix(line, prefix) {
			if len(answers) > 1 {
				f.answers[prefix] = answers[1:]
			}
			return answers[0].out, answers[0].err
		}
	}
	return "", nil
}

func (f *fakeADB) follow(out io.Writer, args ...string) (<-chan error, func(), error) {
	f.calls = append(f.calls, strings.Join(args, " "))
	// In two pieces, as a pipe may.
	_, _ = io.WriteString(out, f.log[:len(f.log)/2])
	_, _ = io.WriteString(out, f.log[len(f.log)/2:])
	done := make(chan error, 1)
	if f.gone {
		done <- os.ErrClosed
	}
	return done, func() {}, nil
}

func said(out string) []adbAnswer { return []adbAnswer{{out: out}} }

// The answer of pidof for no process.
var noProcess = adbAnswer{err: os.ErrNotExist}

const oneDevice = `* daemon not running; starting now at tcp:5037
* daemon started successfully
List of devices attached
emulator-5554          device product:sdk model:sdk_gphone64 device:emu64xa transport_id:1

`

func TestParseDevices(t *testing.T) {
	got := parseDevices(oneDevice + "0123ABC unauthorized usb:1-1 transport_id:2\n????????  no permissions (missing udev rules?); see [http://x] usb:1-2\n")
	want := []androidDevice{{"emulator-5554", "device", "sdk_gphone64"}, {"0123ABC", "unauthorized", ""}, {"????????", "no permissions", ""}}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v", got)
	}
	if got := parseDevices("List of devices attached\n\n"); len(got) != 0 {
		t.Errorf("no device: %+v", got)
	}
}

func TestPickDevice(t *testing.T) {
	ready := androidDevice{"a", "device", "Pixel_8"}
	other := androidDevice{"b", "unauthorized", ""}
	for _, tc := range []struct {
		devices []androidDevice
		serial  string
		want    string // the serial, or a part of the error
		fails   bool
	}{
		{[]androidDevice{ready}, "", "a", false},
		{[]androidDevice{ready, other}, "a", "a", false},
		{nil, "", "no phone: connect one", true},
		{[]androidDevice{ready, other}, "", "several phones; choose one with -device SERIAL:\n\ta  device  Pixel 8\n\tb  unauthorized", true},
		{[]androidDevice{ready}, "z", `no phone has the serial "z"`, true},
		{[]androidDevice{other}, "", "has not authorized this computer", true},
		{[]androidDevice{{"c", "offline", ""}}, "", "is offline", true},
		{[]androidDevice{{"d", "no permissions", ""}}, "", "udev rules", true},
		{[]androidDevice{{"e", "recovery", ""}}, "", `adb says "recovery"`, true},
	} {
		d, err := pickDevice(tc.devices, tc.serial)
		if tc.fails {
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%+v %q: %v, want %q", tc.devices, tc.serial, err, tc.want)
			}
		} else if err != nil || d.Serial != tc.want {
			t.Errorf("%+v %q: %+v, %v", tc.devices, tc.serial, d, err)
		}
	}
}

func TestFindPhoneAndArch(t *testing.T) {
	t.Setenv("ANDROID_SERIAL", "")
	adb := &fakeADB{answers: map[string][]adbAnswer{
		"devices -l": said(oneDevice),
		"shell getprop ro.product.cpu.abi": {{out: "x86_64\r\n"}, {out: "arm64-v8a\n"},
			{out: "armeabi-v7a\n"}},
	}}
	phone, device, err := findPhone(adb, "")
	if err != nil || phone.serial != "emulator-5554" || device.Model != "sdk_gphone64" {
		t.Fatalf("findPhone: %+v %+v %v", phone, device, err)
	}
	for _, want := range []string{"amd64", "arm64", ""} {
		if got, err := phone.arch(); got != want || (err == nil) != (want != "") {
			t.Errorf("arch: %q, %v, want %q", got, err, want)
		}
	}
	t.Setenv("ANDROID_SERIAL", "nothing")
	if _, _, err := findPhone(adb, ""); err == nil || !strings.Contains(err.Error(), `"nothing"`) {
		t.Errorf("ANDROID_SERIAL: %v", err)
	}
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{
		"com.example.app/dev.telaui.TelaActivity": "com.example.app/dev.telaui.TelaActivity",
		"+%s":    "+%s",
		"":       "''",
		"a b":    "'a b'",
		"x;rm y": "'x;rm y'",
		"it's":   `'it'\''s'`,
		"$HOME":  "'$HOME'",
	} {
		if got := shellQuote(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
	adb := &fakeADB{}
	_, _ = androidPhone{adb, "s"}.shell("am", "start", "a; reboot")
	if adb.calls[0] != "shell am start 'a; reboot'" {
		t.Errorf("the line of adb shell: %q", adb.calls[0])
	}
}

func TestInstall(t *testing.T) {
	for _, tc := range []struct {
		out  string
		err  error
		want []string // nothing: it installed
	}{
		{"Performing Streamed Install\nSuccess\n", nil, nil},
		{"adb: failed to install a.apk: Failure [INSTALL_FAILED_UPDATE_INCOMPATIBLE: signatures do not match]", os.ErrInvalid,
			[]string{"another key", "deletes its data", "adb -s emulator-5554 uninstall com.example.a"}},
		{"Failure [INSTALL_FAILED_VERSION_DOWNGRADE]", nil, []string{"later version", "-version"}},
		{"Failure [INSTALL_FAILED_OLDER_SDK]", os.ErrInvalid, []string{"Android 12"}},
		{"Failure [INSTALL_FAILED_USER_RESTRICTED]", os.ErrInvalid, []string{"Install via USB"}},
		{"adb: error: connect failed", os.ErrInvalid, []string{"could not install", "connect failed"}},
	} {
		adb := &fakeADB{answers: map[string][]adbAnswer{"install -r": {{tc.out, tc.err}}}}
		err := androidPhone{adb, "emulator-5554"}.install("/tmp/a b.apk", "com.example.a")
		if (err == nil) != (len(tc.want) == 0) {
			t.Errorf("%q: %v", tc.out, err)
		}
		for _, w := range tc.want {
			if err != nil && !strings.Contains(err.Error(), w) {
				t.Errorf("%q: no %q in %v", tc.out, w, err)
			}
		}
		if slices.ContainsFunc(adb.calls, func(c string) bool { return strings.Contains(c, "uninstall") }) {
			t.Errorf("tela uninstalled the app")
		}
	}
}

// openApp runs open against adb, with stop sent after a while when it is not
// 0.
func openApp(t *testing.T, adb *fakeADB, stopAfter time.Duration) (stdout, stderr string, err error) {
	t.Helper()
	poll, startup, drain := androidPoll, androidStartup, androidDrain
	androidPoll, androidStartup, androidDrain = time.Millisecond, 20*time.Millisecond, time.Millisecond
	t.Cleanup(func() { androidPoll, androidStartup, androidDrain = poll, startup, drain })
	stop := make(chan os.Signal, 1)
	if stopAfter > 0 {
		time.AfterFunc(stopAfter, func() { stop <- syscall.SIGINT })
	}
	var out, errs strings.Builder
	status, err := androidPhone{adb, "s1"}.open("com.example.a", &out, &errs, stop)
	if status != 0 && err == nil {
		fmt.Fprintf(&errs, "status %d", status)
	}
	return out.String(), errs.String(), err
}

func TestOpenApp(t *testing.T) {
	// What Go's runtime prints comes under Go, and through standard error under
	// Tela, in any order, without its end.
	const log = "--------- beginning of main\nI/Tela    : hello\r\nI/Tela    : hello\n--------- beginning of crash\n" +
		"E/Go      : panic: boom\nI/Tela    : panic: boom\nE/Go      : \nI/Tela    : goroutine 1 [running]:\n" +
		"E/Go      : goroutine 1 [running]:\nE/Go      : main.main()\nF/libc    : Fatal signal 6"
	const text = "hello\nhello\npanic: boom\ngoroutine 1 [running]:\nmain.main()\nFatal signal 6\n"
	const start = "shell am start -S -n com.example.a/dev.telaui.TelaActivity"

	// It starts, prints and ends.
	adb := &fakeADB{log: log, answers: map[string][]adbAnswer{
		"shell pidof": {noProcess, {out: "42\n"}, {out: "42\n"}, noProcess},
	}}
	out, errs, err := openApp(t, adb, 0)
	if err != nil || out != text || !strings.Contains(errs, "com.example.a ended") {
		t.Fatalf("out %q, errs %q, %v", out, errs, err)
	}
	if !slices.Contains(adb.calls, start) || !slices.Contains(adb.calls, "-s s1 logcat -v tag --pid=42 -s Tela Go AndroidRuntime:E libc:F") {
		t.Errorf("calls %q", adb.calls)
	}
	if slices.ContainsFunc(adb.calls, func(c string) bool { return strings.Contains(c, "force-stop") }) {
		t.Errorf("an app that ended was stopped")
	}

	// How it ended is Android's to say, of this process and not of an older
	// one.
	for _, tt := range []struct{ info, want string }{
		{"pid=42 realUid=1 reason=1 (EXIT_SELF) subreason=0 (UNKNOWN) status=0", "com.example.a ended\n"},
		{"pid=42 realUid=1 reason=1 (EXIT_SELF) subreason=0 (UNKNOWN) status=3", "com.example.a ended with status 3\nstatus 3"},
		{"pid=42 realUid=1 reason=5 (APP CRASH(NATIVE)) subreason=0 (UNKNOWN) status=6", "com.example.a crashed\nstatus 2"},
		{"pid=42 realUid=1 reason=2 (SIGNALED) subreason=0 (UNKNOWN) status=9", "com.example.a was killed by signal 9\nstatus 1"},
		{"pid=42 realUid=1 reason=10 (USER REQUESTED) subreason=0 (UNKNOWN) status=0", "com.example.a ended\n"},
		{"pid=41 realUid=1 reason=5 (APP CRASH(NATIVE)) subreason=0 (UNKNOWN) status=6", "com.example.a ended\n"},
	} {
		adb := &fakeADB{answers: map[string][]adbAnswer{
			"shell pidof":                      {{out: "42\n"}, noProcess},
			"shell dumpsys activity exit-info": said("ApplicationExitInfo #0:\n timestamp=1 " + tt.info + "\nApplicationExitInfo #1:\n pid=7 reason=4 (CRASH) status=0\n"),
		}}
		if _, errs, err := openApp(t, adb, 0); err != nil || errs != tt.want {
			t.Errorf("%s: %q, %v; want %q", tt.info, errs, err, tt.want)
		}
	}

	// Ctrl+C stops it.
	adb = &fakeADB{log: "I/Tela    : hello\n", answers: map[string][]adbAnswer{"shell pidof": said("42")}}
	out, _, err = openApp(t, adb, 10*time.Millisecond)
	if err != nil || out != "hello\n" || adb.calls[len(adb.calls)-1] != "shell am force-stop com.example.a" {
		t.Errorf("Ctrl+C: out %q, %v, calls %q", out, err, adb.calls)
	}

	// The phone goes away.
	adb = &fakeADB{gone: true, answers: map[string][]adbAnswer{"shell pidof": said("42")}}
	if _, _, err = openApp(t, adb, 0); err == nil || !strings.Contains(err.Error(), "still connected") {
		t.Errorf("unplugged: %v", err)
	}
	adb = &fakeADB{answers: map[string][]adbAnswer{
		"shell pidof": {{out: "42"}, {out: "adb: device 's1' not found\n", err: os.ErrClosed}},
	}}
	if _, _, err = openApp(t, adb, 0); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("pidof without the phone: %v", err)
	}

	// It ends before it is seen: what the log kept of it.
	adb = &fakeADB{answers: map[string][]adbAnswer{
		"shell date": said("1800000000\n"), "shell pidof": {noProcess},
		"logcat -d -v tag -t 1800000000.000": said("--------- beginning of crash\nE/AndroidRuntime: FATAL EXCEPTION: main\n"),
	}}
	out, _, err = openApp(t, adb, 0)
	if err == nil || !strings.Contains(err.Error(), "ended as it started") || out != "FATAL EXCEPTION: main\n" {
		t.Errorf("a crash at the start: out %q, %v", out, err)
	}

	// The activity is not there.
	adb = &fakeADB{answers: map[string][]adbAnswer{"shell am start": said("Error: Activity class does not exist.")}}
	if _, _, err = openApp(t, adb, 0); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("am start: %v", err)
	}
}

func TestFindADB(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	name := "adb"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	sdk := t.TempDir()
	if _, err := findADB([]string{sdk}); err == nil || !strings.Contains(err.Error(), "platform tools") || !strings.Contains(err.Error(), sdk) {
		t.Errorf("no adb: %v", err)
	}
	path := filepath.Join(sdk, "platform-tools", name)
	write(t, path, "")
	if got, err := findADB([]string{t.TempDir(), sdk}); err != nil || got != path {
		t.Errorf("got %q, %v", got, err)
	}
	t.Setenv("ANDROID_HOME", sdk)
	if dirs := androidSDKs(); dirs[0] != sdk {
		t.Errorf("ANDROID_HOME is not looked at first: %q", dirs)
	}
}
