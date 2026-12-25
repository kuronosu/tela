package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// What tela run -android asks of adb, and what its answers mean.

// adbRunner runs adb; tests fake it.
type adbRunner interface {
	// run runs adb and returns what it printed, to either output.
	run(args ...string) (string, error)
	// follow starts adb with its output to out. done gets its end; stop
	// ends it and waits for that.
	follow(out io.Writer, args ...string) (done <-chan error, stop func(), err error)
}

// adbProgram is the adb at a path.
type adbProgram string

func (a adbProgram) run(args ...string) (string, error) {
	out, err := exec.Command(string(a), args...).CombinedOutput()
	return string(out), err
}

func (a adbProgram) follow(out io.Writer, args ...string) (<-chan error, func(), error) {
	cmd := exec.Command(string(a), args...)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	done, ended := make(chan error, 1), make(chan struct{})
	go func() {
		done <- cmd.Wait()
		close(ended)
	}()
	return done, func() {
		_ = cmd.Process.Kill()
		<-ended
	}, nil
}

// androidSDKs are the folders where an Android SDK may be: ANDROID_HOME, else
// the usual ones of this system.
func androidSDKs() []string {
	var dirs []string
	for _, env := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT"} {
		if d := os.Getenv(env); d != "" {
			dirs = append(dirs, d)
		}
	}
	home, err := os.UserHomeDir()
	switch {
	case runtime.GOOS == "windows":
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			dirs = append(dirs, filepath.Join(local, "Android", "Sdk"))
		}
	case err != nil:
	case runtime.GOOS == "darwin":
		dirs = append(dirs, filepath.Join(home, "Library", "Android", "sdk"))
	default:
		dirs = append(dirs, filepath.Join(home, "Android", "Sdk"))
	}
	return dirs
}

// findADB finds adb: in PATH, else in the platform-tools of an SDK.
func findADB(sdks []string) (string, error) {
	if path, err := exec.LookPath("adb"); err == nil {
		return path, nil
	}
	name := "adb"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	var looked []string
	for _, sdk := range sdks {
		path := filepath.Join(sdk, "platform-tools", name)
		if st, err := os.Stat(path); err == nil && !st.IsDir() {
			return path, nil
		}
		looked = append(looked, filepath.Dir(path))
	}
	return "", fmt.Errorf("adb was not found in PATH nor in %s; install Android's platform tools (https://developer.android.com/tools/releases/platform-tools; Debian and Ubuntu: apt install adb; Arch: pacman -S android-tools; macOS: brew install android-platform-tools), or set ANDROID_HOME to your SDK", strings.Join(looked, " or "))
}

// androidDevice is a phone or an emulator that adb sees.
type androidDevice struct {
	Serial, State, Model string
}

func (d androidDevice) String() string {
	s := d.Serial + "  " + d.State
	if d.Model != "" {
		s += "  " + strings.ReplaceAll(d.Model, "_", " ")
	}
	return s
}

// parseDevices reads what adb devices -l prints.
func parseDevices(out string) []androidDevice {
	var devices []androidDevice
	listed := false
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "List of devices") {
			listed = true
			continue
		}
		fields := strings.Fields(line)
		if !listed || len(fields) < 2 || strings.HasPrefix(line, "*") {
			continue
		}
		d := androidDevice{Serial: fields[0], State: fields[1]}
		if d.State == "no" && len(fields) > 2 && fields[2] == "permissions" {
			d.State = "no permissions"
		}
		for _, f := range fields[2:] {
			if m, ok := strings.CutPrefix(f, "model:"); ok {
				d.Model = m
			}
		}
		devices = append(devices, d)
	}
	return devices
}

// pickDevice chooses the phone: the one with the serial of -device, or the
// only one there is.
func pickDevice(devices []androidDevice, serial string) (androidDevice, error) {
	list := func() string {
		var b strings.Builder
		for _, d := range devices {
			b.WriteString("\n\t" + d.String())
		}
		return b.String()
	}
	var d androidDevice
	switch {
	case len(devices) == 0:
		return d, errors.New("no phone: connect one by cable and turn USB debugging on (Settings > About phone, tap Build number seven times, then Developer options > USB debugging), or start an emulator")
	case serial != "":
		for _, have := range devices {
			if have.Serial == serial {
				d = have
			}
		}
		if d.Serial == "" {
			return d, fmt.Errorf("no phone has the serial %q; adb sees:%s", serial, list())
		}
	case len(devices) > 1:
		return d, fmt.Errorf("there are several phones; choose one with -device SERIAL:%s", list())
	default:
		d = devices[0]
	}
	switch d.State {
	case "device":
		return d, nil
	case "unauthorized", "authorizing":
		return d, fmt.Errorf("the phone %s has not authorized this computer: unlock it and accept \"Allow USB debugging?\" (if it does not ask, unplug the cable and plug it again)", d.Serial)
	case "no permissions":
		return d, fmt.Errorf("adb has no permission to use the phone %s: add the udev rules for it (the package android-udev, or android-sdk-platform-tools-common), then run adb kill-server", d.Serial)
	case "offline":
		return d, fmt.Errorf("the phone %s is offline: unplug it and connect it again, or run adb kill-server", d.Serial)
	}
	return d, fmt.Errorf("the phone %s is not ready: adb says %q", d.Serial, d.State)
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// shellQuote quotes s for the phone's shell: adb shell joins its arguments
// with spaces and runs the line.
func shellQuote(s string) string {
	if shellSafe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var installFailure = regexp.MustCompile(`INSTALL_[A-Z0-9_]+`)

// installError explains why the phone did not take the app with the ID, from
// what adb install printed. Tela never uninstalls: that deletes the app's
// data.
func installError(out string, serial, id string) error {
	out = strings.TrimSpace(out)
	uninstall := fmt.Sprintf("adb -s %s uninstall %s", shellQuote(serial), shellQuote(id))
	switch installFailure.FindString(out) {
	case "INSTALL_FAILED_UPDATE_INCOMPATIBLE":
		return fmt.Errorf("the phone has %s installed and signed with another key (another computer's debug key, or a release key), and Android updates an app only with its own key. To install this one, uninstall it first, which deletes its data:\n\t%s\n%s", id, uninstall, out)
	case "INSTALL_FAILED_VERSION_DOWNGRADE":
		return fmt.Errorf("the phone has a later version of %s; give one that is not earlier with -version, or uninstall the app, which deletes its data:\n\t%s\n%s", id, uninstall, out)
	case "INSTALL_FAILED_OLDER_SDK":
		return fmt.Errorf("the phone's Android is too old: Tela apps need Android 12 or later\n%s", out)
	case "INSTALL_FAILED_USER_RESTRICTED":
		return fmt.Errorf("the phone refused the installation: allow installing over USB in its Developer options (\"Install via USB\"), and accept what it asks\n%s", out)
	case "INSTALL_FAILED_INSUFFICIENT_STORAGE":
		return fmt.Errorf("the phone has no room for the app\n%s", out)
	}
	return fmt.Errorf("adb could not install the app:\n%s", out)
}
