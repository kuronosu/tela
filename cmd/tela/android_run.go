package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kuronosu/tela/cmd/tela/internal/apk"
	"github.com/kuronosu/tela/internal/devloop"
)

// An Android phone for tela run and tela dev (ADR-452): what they build for it
// is of its architecture, they open the app themselves, and show its log until
// it ends or they stop it.

// androidActivity is the Activity of the Java shim.
const androidActivity = "dev.telaui.TelaActivity"

// logFilter are the lines of the app's log that are shown: what the program
// prints (the tag Tela, env_android.go), Go's panics (the runtime writes them
// under the tag Go), and the crashes of Java and of native code.
var logFilter = []string{"-s", "Tela", "Go", "AndroidRuntime:E", "libc:F"}

// The waits of a run; tests shorten them.
var (
	androidPoll    = 500 * time.Millisecond // between looks for the process
	androidStartup = 10 * time.Second       // for it to appear
	androidDrain   = 300 * time.Millisecond // for its last lines
)

// androidPhone is the chosen phone.
type androidPhone struct {
	adb    adbRunner
	serial string
}

func (p androidPhone) run(args ...string) (string, error) {
	return p.adb.run(append([]string{"-s", p.serial}, args...)...)
}

// shell runs a command on the phone, each argument as it is.
func (p androidPhone) shell(args ...string) (string, error) {
	line := []string{"shell"}
	for _, a := range args {
		line = append(line, shellQuote(a))
	}
	return p.run(line...)
}

func adbFailed(what, out string, err error) error {
	return fmt.Errorf("%s: %v\n%s", what, err, strings.TrimSpace(out))
}

// findPhone chooses the phone to use: the one of
// -device, else the one of ANDROID_SERIAL, as for adb, else the only one.
func findPhone(adb adbRunner, serial string) (androidPhone, androidDevice, error) {
	if serial == "" {
		serial = os.Getenv("ANDROID_SERIAL")
	}
	out, err := adb.run("devices", "-l")
	if err != nil {
		return androidPhone{}, androidDevice{}, adbFailed("adb devices", out, err)
	}
	d, err := pickDevice(parseDevices(out), serial)
	return androidPhone{adb, d.Serial}, d, err
}

// arch is the GOARCH of the phone.
func (p androidPhone) arch() (string, error) {
	out, err := p.shell("getprop", "ro.product.cpu.abi")
	if err != nil {
		return "", adbFailed("asking the phone for its architecture", out, err)
	}
	abi := strings.TrimSpace(out)
	for arch, on := range androidArches {
		if on.abi == abi {
			return arch, nil
		}
	}
	return "", fmt.Errorf("the phone's architecture is %q; tela builds Android apps for arm64-v8a and x86_64", abi)
}

// install installs the APK, over the app with the ID if it is there.
func (p androidPhone) install(path, id string) error {
	out, err := p.run("install", "-r", path)
	if err != nil || installFailure.MatchString(out) {
		return installError(out, p.serial, id)
	}
	return nil
}

// start opens the app anew, with the development switches, which its Activity
// takes from a debuggable app's intent (SWITCHES in TelaActivity.java).
func (p androidPhone) start(id string) error {
	args := []string{"am", "start", "-S", "-n", id + "/" + androidActivity}
	for _, s := range phoneSwitches() {
		name, value, _ := strings.Cut(s, "=")
		args = append(args, "--es", name, value)
	}
	out, err := p.shell(args...)
	if err != nil || strings.Contains(out, "Error:") || strings.Contains(out, "Exception") {
		if err == nil {
			err = errors.New("am start failed")
		}
		return adbFailed("opening the app", out, err)
	}
	return nil
}

// pid is the process of the app, 0 when it has none. pidof exits with 1 and
// says nothing then; anything it says otherwise is adb's trouble.
func (p androidPhone) pid(id string) (int, error) {
	out, err := p.shell("pidof", id)
	if fields := strings.Fields(out); len(fields) > 0 {
		if n, numeric := strconv.Atoi(fields[0]); numeric == nil && n > 0 {
			return n, nil
		}
		if err == nil {
			err = errors.New("pidof printed something else")
		}
		return 0, adbFailed("looking for the app on the phone", out, err)
	}
	return 0, nil
}

// now is the phone's clock, in the form logcat -t takes.
func (p androidPhone) now() string {
	out, err := p.shell("date", "+%s")
	seconds := strings.TrimSpace(out)
	if _, numeric := strconv.ParseInt(seconds, 10, 64); err != nil || numeric != nil {
		return ""
	}
	return seconds + ".000"
}

// logText passes on the text of the lines that logcat -v tag prints, without
// the ones by which it says which of the system's buffers it reads.
//
// What Go's runtime prints, such as a panic, comes twice: from the runtime,
// under the tag Go, and through the program's standard error, under Tela,
// which may miss the end. Each line is passed on the first time it comes.
type logText struct {
	out    io.Writer
	line   []byte
	recent map[string][]string // the last lines of each of the two tags
}

func (l *logText) Write(b []byte) (int, error) {
	n := len(b)
	for {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			l.line = append(l.line, b...)
			return n, nil
		}
		l.line = append(l.line, b[:i]...)
		b = b[i+1:]
		l.flush()
	}
}

func (l *logText) flush() {
	s := strings.TrimSuffix(string(l.line), "\r")
	l.line = l.line[:0]
	if strings.HasPrefix(s, "--------- ") {
		return
	}
	tag, text, ok := strings.Cut(s, ": ") // I/Tela    : text
	if !ok || strings.TrimSpace(text) == "" {
		return
	}
	_, tag, _ = strings.Cut(strings.TrimSpace(tag), "/")
	if other := map[string]string{"Go": "Tela", "Tela": "Go"}[tag]; other != "" {
		if i := slices.Index(l.recent[other], text); i >= 0 {
			l.recent[other] = slices.Delete(l.recent[other], i, i+1)
			return
		}
		if l.recent == nil {
			l.recent = map[string][]string{}
		}
		mine := append(l.recent[tag], text)
		l.recent[tag] = mine[max(0, len(mine)-200):]
	}
	fmt.Fprintln(l.out, text)
}

// exitInfo is a process in dumpsys activity exit-info: its pid, why it ended
// (android.app.ApplicationExitInfo) and its status or signal.
var exitInfo = regexp.MustCompile(`\bpid=(\d+)\b[^#]*?\breason=(\d+) [^#]*?\bstatus=(\d+)`)

// ending is the exit status of the app's process pid as Android wrote it
// down, and that in words. A crash is 2, as a panic of a Go program is; an app
// that the user or the system closed did not fail.
func (p androidPhone) ending(id string, pid int) phoneEnd {
	ended := phoneEnd{0, "ended"}
	out, err := p.shell("dumpsys", "activity", "exit-info", id)
	if err != nil {
		return ended
	}
	for _, m := range exitInfo.FindAllStringSubmatch(out, -1) {
		if m[1] != strconv.Itoa(pid) {
			continue
		}
		switch m[2] {
		case "1": // EXIT_SELF
			if status, _ := strconv.Atoi(m[3]); status != 0 {
				return phoneEnd{status, "ended with status " + m[3]}
			}
		case "4", "5", "7": // CRASH, CRASH_NATIVE, INITIALIZATION_FAILURE
			return phoneEnd{phoneCrash, "crashed"}
		case "6": // ANR
			return phoneEnd{1, "did not respond, and Android closed it"}
		case "2": // SIGNALED
			return phoneEnd{1, "was killed by signal " + m[3]}
		case "3": // LOW_MEMORY
			return phoneEnd{1, "was closed by Android, which needed memory"}
		}
		break
	}
	return ended
}

// open starts the app and copies its log to stdout until the app's process
// ends, or ctx does, which stops the app.
func (p androidPhone) open(ctx context.Context, id string, stdout io.Writer) (phoneEnd, error) {
	since := p.now()
	if err := p.start(id); err != nil {
		return phoneEnd{}, err
	}
	stopApp := func() (phoneEnd, error) {
		if out, err := p.shell("am", "force-stop", id); err != nil {
			return phoneEnd{}, adbFailed("stopping the app", out, err)
		}
		return phoneEnd{}, nil
	}

	var pid int
	for waited := time.Duration(0); ; waited += androidPoll {
		var err error
		if pid, err = p.pid(id); err != nil {
			return phoneEnd{}, err
		}
		if pid != 0 {
			break
		}
		if waited >= androidStartup {
			// It ended before it was seen: its crash is in the log still.
			if since != "" {
				out, _ := p.run(append([]string{"logcat", "-d", "-v", "tag", "-t", since}, logFilter...)...)
				text := &logText{out: stdout}
				_, _ = io.WriteString(text, out)
				text.flush()
			}
			return phoneEnd{status: phoneCrash}, fmt.Errorf("%s ended as it started, or did not start; adb -s %s logcat shows the whole log", id, shellQuote(p.serial))
		}
		select {
		case <-ctx.Done():
			return stopApp()
		case <-time.After(androidPoll):
		}
	}

	text := &logText{out: stdout}
	defer text.flush()
	args := append([]string{"-s", p.serial, "logcat", "-v", "tag", "--pid=" + strconv.Itoa(pid)}, logFilter...)
	done, end, err := p.adb.follow(text, args...)
	if err != nil {
		return phoneEnd{}, err
	}
	defer end()
	tick := time.NewTicker(androidPoll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return stopApp()
		case err := <-done:
			// Ctrl+C reaches adb too, maybe before it reaches tela.
			select {
			case <-ctx.Done():
				return stopApp()
			case <-time.After(androidDrain):
			}
			return phoneEnd{}, fmt.Errorf("the log of the app ended (%v): is the phone still connected?", err)
		case <-tick.C:
			now, err := p.pid(id)
			if err != nil {
				return phoneEnd{}, err
			}
			if now != pid {
				time.Sleep(androidDrain)
				end()
				text.flush()
				return p.ending(id, pid), nil
			}
		}
	}
}

// androidTarget is an Android phone as a phoneDevice.
type androidTarget struct {
	androidPhone
	model      string
	goarch     string
	key        *apk.Key
	debuggable bool
	forwarded  string // the port of this computer that reaches the app's socket
}

func connectAndroid(opts buildOptions) (*androidTarget, error) {
	path, err := findADB(androidSDKs())
	if err != nil {
		return nil, err
	}
	t := &androidTarget{}
	var device androidDevice
	if t.androidPhone, device, err = findPhone(adbProgram(path), opts.Device); err != nil {
		return nil, err
	}
	t.model = strings.ReplaceAll(device.Model, "_", " ")
	if t.goarch, err = t.arch(); err != nil {
		return nil, err
	}
	t.key, t.debuggable, err = androidKey("")
	return t, err
}

func (t *androidTarget) name() string {
	if t.model != "" {
		return t.model + " (" + t.serial + ")"
	}
	return t.serial
}

func (t *androidTarget) opens() bool { return true }

func (t *androidTarget) pack(ctx context.Context, goBin string, opts buildOptions, command, work string, stderr io.Writer) (phonePackage, error) {
	app, err := androidApp(ctx, goBin, opts, t.goarch, command, work, stderr)
	if err != nil {
		return phonePackage{}, err
	}
	app.Debuggable = t.debuggable
	p := phonePackage{file: filepath.Join(work, "app.apk"), id: app.ID, name: app.Name}
	return p, apk.Write(p.file, app, t.key)
}

func (t *androidTarget) install(_ context.Context, p phonePackage) error {
	return t.androidPhone.install(p.file, p.id)
}

func (t *androidTarget) follow(ctx context.Context, p phonePackage, stdout io.Writer) (phoneEnd, error) {
	return t.open(ctx, p.id, stdout)
}

func (t *androidTarget) devPort() int { return 0 }

func (t *androidTarget) dial(ctx context.Context, p devloop.Phone) (net.Conn, error) {
	if t.forwarded == "" {
		out, err := t.run("forward", "tcp:0", "localabstract:"+p.Socket())
		port := strings.TrimSpace(out)
		if _, numeric := strconv.Atoi(port); err != nil || numeric != nil {
			return nil, adbFailed("reaching the app through adb", out, err)
		}
		t.forwarded = port
	}
	c, err := new(net.Dialer).DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", t.forwarded))
	if err != nil {
		t.close() // adb forgets it when the phone goes away
	}
	return c, err
}

func (t *androidTarget) close() {
	if t.forwarded != "" {
		_, _ = t.run("forward", "--remove", "tcp:"+t.forwarded)
		t.forwarded = ""
	}
}
