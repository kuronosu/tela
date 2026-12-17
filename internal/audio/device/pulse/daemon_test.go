//go:build linux

package pulse

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
)

// daemon is a PulseAudio server of the test's own, with two null sinks, "one"
// (the default) and "two", and no other device: unlike the live tests, these
// can change its devices and end it.
type daemon struct {
	t        *testing.T
	exe, dir string
	cmd      *exec.Cmd
	modules  map[string]uint32 // of the sinks
}

const cmdSetDefaultSink = 44

// privateServer starts the server and points the driver to it. The test is
// skipped when pulseaudio is not installed.
func privateServer(t *testing.T) *daemon {
	t.Helper()
	exe, err := exec.LookPath("pulseaudio")
	if err != nil {
		t.Skip("pulseaudio is not installed; the tests against a real server need it")
	}
	// A short directory: socket paths are limited to 108 bytes.
	dir, err := os.MkdirTemp("", "tela-pulse")
	if err != nil {
		t.Fatal(err)
	}
	v := &daemon{t: t, exe: exe, dir: dir, modules: map[string]uint32{}}
	t.Setenv("PULSE_SERVER", "unix:"+filepath.Join(dir, "native"))
	t.Cleanup(func() {
		v.kill()
		os.RemoveAll(dir)
	})
	v.start()
	return v
}

// start runs the server and waits until it answers. It reads no
// configuration of the user's and loads no module but these: it never sees
// the machine's devices.
func (v *daemon) start() {
	v.t.Helper()
	v.cmd = exec.Command(v.exe, "-n", "--daemonize=no", "--use-pid-file=no", "--exit-idle-time=-1",
		"--disable-shm=yes", "--realtime=no", "--high-priority=no", "--log-target=stderr", "--log-level=error",
		"-L", "module-native-protocol-unix auth-anonymous=1 socket="+filepath.Join(v.dir, "native"))
	v.cmd.Env = append(os.Environ(), "HOME="+v.dir, "XDG_RUNTIME_DIR="+v.dir, "XDG_CONFIG_HOME="+v.dir,
		"XDG_STATE_HOME="+v.dir, "PULSE_RUNTIME_PATH="+v.dir, "PULSE_STATE_PATH="+v.dir,
		"DBUS_SESSION_BUS_ADDRESS=unix:path="+filepath.Join(v.dir, "none"))
	v.cmd.Stderr = os.Stderr
	if err := v.cmd.Start(); err != nil {
		v.t.Fatal(err)
	}
	var c *conn
	waitFor(v.t, "the server", func() (ok bool) {
		var err error
		c, err = dial("mixer", "")
		return err == nil
	})
	defer c.close(errLost)
	for _, name := range []string{"one", "two"} {
		module, err := loadNullSink(c, name)
		if err != nil {
			v.t.Fatal(err)
		}
		v.modules[name] = module
	}
	v.setDefault(c, "one")
}

// kill ends the server as a crash does.
func (v *daemon) kill() {
	if v.cmd.Process != nil {
		v.cmd.Process.Kill()
		v.cmd.Wait()
	}
}

// control is a connection for what a mixer does.
func (v *daemon) control() *conn {
	v.t.Helper()
	c, err := dial("mixer", "")
	if err != nil {
		v.t.Fatal(err)
	}
	return c
}

func (v *daemon) setDefault(c *conn, sink string) {
	v.t.Helper()
	if err := c.call(cmdSetDefaultSink, callTimeout, func(p *packet) { p.string(sink) }, nil); err != nil {
		v.t.Fatal(err)
	}
}

func openDaemon(t *testing.T) *Driver {
	t.Helper()
	d, err := Open("Tela tests", "dev.telaui.tests")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func TestDaemon(t *testing.T) {
	privateServer(t)
	d := openDaemon(t)
	t.Run("Play", func(t *testing.T) { checkPlay(t, d, "one", 200*time.Millisecond) }) // CI's machines stop for tens of milliseconds
	t.Run("Latency", func(t *testing.T) { checkLatency(t, d, "one") })
	t.Run("Cycle", func(t *testing.T) { checkCycle(t, d, "one") })
	t.Run("NoMicrophone", func(t *testing.T) {
		// The default source is the monitor of the default sink.
		if _, err := d.OpenInput(device.Config{Process: func([]float32) {}}); !errors.Is(err, device.ErrNoDevice) {
			t.Errorf("opening the default microphone: %v", err)
		}
	})
}

// advances waits until the stream's position moves on past where it is, and
// fails if it ever goes back.
func advances(t *testing.T, what string, s device.Stream) {
	t.Helper()
	from, _, _ := s.Position()
	last := from
	waitFor(t, what, func() bool {
		p, _, _ := s.Position()
		if p < last {
			t.Fatalf("%s: the position went back from %d to %d", what, last, p)
		}
		last = p
		return p > from+liveStereo.Frames(200*time.Millisecond)
	})
}

// TestDaemonDevices changes the default device under a stream that follows
// it, and then takes the devices away.
func TestDaemonDevices(t *testing.T) {
	v := privateServer(t)
	d := openDaemon(t)
	d.patience = 500 * time.Millisecond
	changed := make(chan struct{}, 20)
	if _, err := d.Watch(func() { changed <- struct{}{} }); err != nil {
		t.Fatal(err)
	}
	var src counter
	failed := make(chan error, 1)
	s, err := d.OpenOutput(device.Config{Latency: 50 * time.Millisecond, Process: src.process, Failed: func(err error) { failed <- err }})
	if err != nil {
		t.Fatal(err)
	}
	on := func() string { s := s.(*stream); s.mu.Lock(); defer s.mu.Unlock(); return s.device }
	s.Start()
	advances(t, "the sound", s)
	if on() != "one" {
		t.Fatalf("the stream is on %q", on())
	}
	c := v.control()
	defer c.close(errLost)

	v.setDefault(c, "two")
	waitFor(t, "the stream on the new default device", func() bool { return on() == "two" })
	advances(t, "the sound on the other device", s)
	<-changed
	if n := s.Stats().Moves; n != 1 {
		t.Errorf("%d moves, want 1", n)
	}
	if l := s.Latency(); l > 100*time.Millisecond {
		t.Errorf("latency %v after the move", l)
	}

	unload := func(sink string) {
		t.Helper()
		if err := c.call(cmdUnloadModule, callTimeout, func(p *packet) { p.u32(v.modules[sink]) }, nil); err != nil {
			t.Fatal(err)
		}
	}
	unload("two")
	waitFor(t, "the stream back on the first device", func() bool { return on() == "one" })
	advances(t, "the sound after its device left", s)

	unload("one")
	select {
	case err := <-failed:
		if !errors.Is(err, device.ErrNoDevice) {
			t.Errorf("without devices the stream failed with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("without devices the stream did not fail")
	}
}

// TestDaemonRestarts kills the server under a stream and starts another.
func TestDaemonRestarts(t *testing.T) {
	v := privateServer(t)
	d := openDaemon(t)
	var src counter
	s, err := d.OpenOutput(device.Config{Device: "two", Latency: 50 * time.Millisecond, Process: src.process, Failed: func(err error) { t.Error(err) }})
	if err != nil {
		t.Fatal(err)
	}
	s.Start()
	advances(t, "the sound", s)
	v.kill()
	waitFor(t, "the loss", func() bool { s := s.(*stream); s.mu.Lock(); defer s.mu.Unlock(); return s.conn == nil })
	v.start()
	advances(t, "the sound on the new server", s)
	if on := s.(*stream).device; on != "two" {
		t.Errorf("the stream is on %q", on)
	}
}
