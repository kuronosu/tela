//go:build linux

package pipewire

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/camera/device"
)

// privateBus starts a session bus of the test's own and returns how to connect to it. The
// test skips without dbus-daemon.
func privateBus(t *testing.T) func() (*dbus.Conn, error) {
	t.Helper()
	exe, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("there is no dbus-daemon")
	}
	dir, err := os.MkdirTemp("", "tela-dbus") // the path of a socket is short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	conf := filepath.Join(dir, "bus.conf")
	if err := os.WriteFile(conf, fmt.Appendf(nil, `<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <listen>unix:dir=%s</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*"/>
    <allow receive_sender="*"/>
    <allow own="*"/>
  </policy>
</busconfig>`, dir), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "--config-file="+conf, "--nofork", "--print-address=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skipf("dbus-daemon does not start: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	address, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	address = strings.TrimSpace(address)
	return func() (*dbus.Conn, error) { return dbus.Connect(address) }
}

// fakePortal is a desktop's, with a user.
type fakePortal struct {
	t    *testing.T
	c    *dbus.Conn
	pw   *server
	user chan uint32 // their answers: 0 is yes

	mu      sync.Mutex
	present bool
	stored  bool // the user said yes before
	policy  bool // of the owner of the computer: no
	asked   int
	closed  int
}

func newFakePortal(t *testing.T, bus func() (*dbus.Conn, error), pw *server) *fakePortal {
	t.Helper()
	c, err := bus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	p := &fakePortal{t: t, c: c, pw: pw, user: make(chan uint32, 1), present: true}
	for name, v := range map[string]any{portalCamera: cameraMethods{p}, "org.freedesktop.DBus.Properties": propertyMethods{p}} {
		if err := c.Export(v, portalPath, name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.RequestName(portalName, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	return p
}

type propertyMethods struct{ p *fakePortal }

func (m propertyMethods) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	m.p.mu.Lock()
	defer m.p.mu.Unlock()
	if iface != portalCamera || name != portalPresent {
		m.p.t.Errorf("the property %s of %s", name, iface)
	}
	return dbus.MakeVariant(m.p.present), nil
}

type cameraMethods struct{ p *fakePortal }

func (m cameraMethods) AccessCamera(sender dbus.Sender, options map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	p := m.p
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked++
	if p.policy {
		return "", dbus.NewError(portalNotAllowed, []any{"no cameras here"})
	}
	token, _ := options["handle_token"].Value().(string)
	path := dbus.ObjectPath(portalPath + "/request/" + strings.ReplaceAll(strings.TrimPrefix(string(sender), ":"), ".", "_") + "/" + token)
	_ = p.c.Export(requestMethods(m), path, portalRequest)
	say := func(code uint32) { _ = p.c.Emit(path, portalRequest+".Response", code, map[string]dbus.Variant{}) }
	// One of another app.
	_ = p.c.Emit(portalPath+"/request/other/tela", portalRequest+".Response", uint32(1), map[string]dbus.Variant{})
	if p.stored {
		say(0) // before the path
		return path, nil
	}
	go func() {
		code := <-p.user
		p.mu.Lock()
		p.stored = code == 0
		p.mu.Unlock()
		say(code)
	}()
	return path, nil
}

func (m cameraMethods) OpenPipeWireRemote(options map[string]dbus.Variant) (dbus.UnixFD, *dbus.Error) {
	m.p.mu.Lock()
	defer m.p.mu.Unlock()
	if !m.p.stored || m.p.policy {
		return -1, dbus.NewError(portalNotAllowed, []any{"Permission denied"})
	}
	app, server := pair(m.p.t)
	m.p.pw.accept(server)
	f, err := app.File()
	if err != nil {
		m.p.t.Error(err)
	}
	time.AfterFunc(time.Second, func() { // the message has its own by then
		f.Close()
		app.Close()
	})
	return dbus.UnixFD(f.Fd()), nil
}

type requestMethods struct{ p *fakePortal }

func (m requestMethods) Close() *dbus.Error {
	m.p.mu.Lock()
	defer m.p.mu.Unlock()
	m.p.closed++
	return nil
}

func TestPortal(t *testing.T) {
	bus := privateBus(t)
	pw := newServer(t, map[uint32]*cam{40: front()})
	pw.link = func(a *app) {
		linked(small, 16)(a)
		go shot0(a)
	}
	p := newFakePortal(t, bus, pw)
	home(t, t.TempDir()) // only the portal has the server
	d := newPortal(bus)
	changed := make(chan struct{}, 100)
	defer d.Watch(func() { changed <- struct{}{} })()
	told := func(what string) {
		t.Helper()
		select {
		case <-changed:
		case <-time.After(5 * time.Second):
			t.Fatal("not told of " + what)
		}
	}
	devices := func(want ...device.Info) {
		t.Helper()
		if list, err := d.Devices(); err != nil || fmt.Sprint(list) != fmt.Sprint(want) {
			t.Errorf("the cameras %+v, %v, want %+v", list, err, want)
		}
	}
	devices(device.Info{})

	got := newShots()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := d.Open(ctx, got.config()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("without an answer: %v", err)
	}
	waitFor(t, "the question to go", func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.closed == 1
	})
	p.user <- 1 // the first question's
	for code := range uint32(2) {
		p.user <- code + 1
		var advice device.Advice
		if _, err := d.Open(t.Context(), got.config()); !errors.Is(err, device.ErrPermission) || !errors.As(err, &advice) || !strings.Contains(advice.Do, "permission-reset") {
			t.Errorf("the user's no: %v", err)
		}
	}
	devices(device.Info{})

	open := func() {
		t.Helper()
		s, err := d.Open(t.Context(), got.config())
		if err != nil {
			t.Fatal(err)
		}
		got.next(t).Done()
		s.Close()
	}
	p.user <- 0
	open()
	told("the names")
	devices(device.Info{ID: "pipewire:cam", Name: "A camera", Side: device.Front})
	open() // without a question

	// The session manager lets it see the camera later.
	c := pw.cams[40]
	pw.remove(40)
	time.AfterFunc(100*time.Millisecond, func() { pw.add(40, c) })
	devices(device.Info{ID: "pipewire:cam", Name: "A camera", Side: device.Front})

	for len(changed) > 0 {
		<-changed
	}
	p.mu.Lock()
	p.present = false
	p.mu.Unlock()
	_ = p.c.Emit(portalPath, propertiesChanged, portalCamera, map[string]dbus.Variant{portalPresent: dbus.MakeVariant(false)}, []string{})
	told("the last camera going")
	devices()
	if _, err := d.Open(t.Context(), got.config()); !errors.Is(err, device.ErrNoCamera) {
		t.Errorf("without cameras: %v", err)
	}

	p.mu.Lock()
	p.present, p.policy = true, true
	p.mu.Unlock()
	if _, err := d.Open(t.Context(), got.config()); !errors.Is(err, device.ErrPermission) {
		t.Errorf("the no of the owner of the computer: %v", err)
	}

	p.c.Close()
	var advice device.Advice
	if _, err := d.Open(t.Context(), got.config()); !errors.Is(err, device.ErrUnsupported) || !errors.As(err, &advice) {
		t.Errorf("without a portal: %v", err)
	}
	if _, err := d.Devices(); !errors.Is(err, device.ErrUnsupported) {
		t.Errorf("without a portal: %v", err)
	}
	d = newPortal(func() (*dbus.Conn, error) { return nil, errors.New("no bus") })
	if _, err := d.Open(t.Context(), got.config()); !errors.Is(err, device.ErrUnsupported) {
		t.Errorf("without a bus: %v", err)
	}
}
