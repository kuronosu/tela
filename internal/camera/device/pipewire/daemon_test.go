//go:build linux

package pipewire

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/camera/device"
)

// daemonConfig is a server of the test's alone: it knows no session bus, no session
// manager and no hardware. Its cameras are pictures that it draws.
const daemonConfig = `
context.properties = { core.daemon = true core.name = pipewire-0 support.dbus = false mem.allow-mlock = false }
context.spa-libs = { videotestsrc = videotestsrc/libspa-videotestsrc support.* = support/libspa-support }
context.modules = [
  { name = libpipewire-module-protocol-native }
  { name = libpipewire-module-client-node }
  { name = libpipewire-module-spa-node-factory }
  { name = libpipewire-module-link-factory }
  { name = libpipewire-module-access args = { access.socket = { pipewire-0 = "unrestricted" } } }
]
context.objects = [
  { factory = spa-node-factory
    args = { factory.name = videotestsrc node.name = cam-back node.description = "Back camera"
             media.class = Video/Source media.role = Camera device.api = libcamera
             api.libcamera.location = back "Spa:Pod:Object:Param:Props" = { live = true patternType = Snow } } }
  { factory = spa-node-factory
    args = { factory.name = videotestsrc node.name = cam-front node.description = "Front camera"
             media.class = Video/Source media.role = Camera device.api = libcamera priority.session = 100
             api.libcamera.location = front "Spa:Pod:Object:Param:Props" = { live = true patternType = SMPTESnow } } }
  { factory = spa-node-factory
    args = { factory.name = videotestsrc node.name = screen node.description = "Not a camera" media.class = Video/Source
             "Spa:Pod:Object:Param:Props" = { live = true } } }
  { factory = spa-node-factory
    args = { factory.name = videotestsrc node.name = usb node.description = "A camera of V4L2"
             media.class = Video/Source media.role = Camera device.api = v4l2 api.v4l2.path = /dev/video0
             "Spa:Pod:Object:Param:Props" = { live = true } } }
]
`

// daemon starts a private PipeWire, never the one of the user, and returns what ends it.
// The test skips without the program or the plugin of its cameras.
func daemon(t *testing.T) (kill func()) {
	t.Helper()
	exe, err := exec.LookPath("pipewire")
	if err != nil {
		t.Skip("there is no pipewire")
	}
	if found, _ := filepath.Glob("/usr/lib*/spa-0.2/videotestsrc/*.so"); len(found) == 0 {
		if found, _ = filepath.Glob("/usr/lib/*/spa-0.2/videotestsrc/*.so"); len(found) == 0 {
			t.Skip("PipeWire has no videotestsrc")
		}
	}
	dir, err := os.MkdirTemp("", "tela-pw") // the path of a socket is short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	conf := filepath.Join(dir, "test.conf")
	if err := os.WriteFile(conf, []byte(daemonConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	var says bytes.Buffer
	cmd := exec.Command(exe, "-c", conf)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "XDG_RUNTIME_DIR=" + dir, "XDG_CONFIG_HOME=" + dir, "XDG_STATE_HOME=" + dir,
		"DBUS_SESSION_BUS_ADDRESS=unix:path=" + filepath.Join(dir, "none"), "PIPEWIRE_DEBUG=2",
	}
	cmd.Stdout, cmd.Stderr = &says, &says
	if err := cmd.Start(); err != nil {
		t.Skipf("pipewire does not start: %v", err)
	}
	kill = sync.OnceFunc(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if t.Failed() {
			t.Logf("pipewire says:\n%s", &says)
		}
	})
	t.Cleanup(kill)
	home(t, dir)
	waitFor(t, "the socket", func() bool {
		_, err := os.Stat(filepath.Join(dir, "pipewire-0"))
		return err == nil
	})
	return kill
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}
	}
}

// manager does what the session manager does for a stream: when it has its port, it
// links the camera that it asks for.
type manager struct {
	c       *conn
	of      uint32
	serials map[string]uint32 // the nodes by their serial numbers
	wants   map[uint32]string // the serial number that a stream asks for
	ports   map[uint32]uint32 // of each node
	linked  map[uint32]bool
}

func manage(t *testing.T) *manager {
	t.Helper()
	c, err := dial(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.close()
		<-c.done
	})
	m := &manager{c: c, serials: map[string]uint32{}, wants: map[uint32]string{}, ports: map[uint32]uint32{}, linked: map[uint32]bool{}}
	c.create(idCore, coreGetRegistry, m, func(w *builder) { w.int(3) })
	return m
}

func (*manager) refused(*remoteError) {}

func (g *manager) event(m *message) error {
	if m.op != registryGlobal {
		return nil
	}
	id, _, kind, _ := m.int(), m.int(), m.string(), m.int()
	props := m.dict()
	switch kind {
	case interfaceNode:
		g.serials[props["object.serial"]] = id
		if props["media.class"] == "Stream/Input/Video" {
			// What it asks for is in its info.
			g.c.create(m.of, registryBind, &wish{g, id}, func(w *builder) {
				w.int(id)
				w.string(interfaceNode)
				w.int(3)
			})
		}
	case typeInterface + "Port":
		node, _ := strconv.Atoi(props["node.id"])
		g.ports[uint32(node)] = id
	}
	g.link()
	return nil
}

type wish struct {
	*manager
	id uint32
}

func (w *wish) event(m *message) error {
	if m.op != nodeInfo {
		return nil
	}
	m.int()
	m.int()
	m.int()
	m.long()
	m.int()
	m.int()
	m.id()
	_ = m.string()
	if to := m.dict()["target.object"]; to != "" {
		w.wants[w.id] = to
	}
	w.link()
	return m.err
}

func (g *manager) link() {
	for id, serial := range g.wants {
		from, ok := g.serials[serial]
		if !ok || g.ports[id] == 0 || g.linked[id] {
			continue
		}
		g.linked[id] = true
		g.c.create(idCore, coreCreateObject, own(func() {}), func(w *builder) {
			w.string("link-factory")
			w.string(typeInterface + "Link")
			w.int(3)
			mark := w.open(typeStruct)
			w.dict([][2]string{
				{"link.output.node", fmt.Sprint(from)}, {"link.output.port", fmt.Sprint(g.ports[from])},
				{"link.input.node", fmt.Sprint(id)}, {"link.input.port", fmt.Sprint(g.ports[id])},
			})
			w.close(mark)
		})
	}
}

// noNodes is a computer without the cameras of V4L2.
func noNodes() func(string) bool { return func(string) bool { return false } }

func TestDaemonDevices(t *testing.T) {
	daemon(t)
	d := New(noNodes)
	list, err := d.Devices()
	if err != nil {
		t.Fatal(err)
	}
	want := []device.Info{
		{ID: "pipewire:cam-front", Name: "Front camera", Side: device.Front},
		{ID: "pipewire:cam-back", Name: "Back camera", Side: device.Back},
	}
	if fmt.Sprint(list) != fmt.Sprint(want) {
		t.Errorf("the cameras %v, want %v", list, want)
	}
	d = New(nil)
	if list, err := d.Devices(); err != nil || len(list) != 3 {
		t.Errorf("where there is no other driver: %v, %v", list, err)
	}
}

func TestDaemonStream(t *testing.T) {
	kill := daemon(t)
	manage(t)
	d := New(noNodes)
	frames, failed := make(chan device.Frame, 100), make(chan error, 1)
	cfg := device.Config{
		Device: "pipewire:cam-back", Width: 320, Height: 240, Rate: 30,
		Frame: func(f device.Frame) {
			select {
			case frames <- f:
			default:
				f.Done()
			}
		},
		Failed: func(err error) { failed <- err },
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	s, err := d.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if i := s.Info(); i.Name != "Back camera" {
		t.Errorf("the camera %+v", i)
	}
	sums := map[int]bool{}
	start := time.Now()
	for range 10 {
		select {
		case f := <-frames:
			if w, h := f.Size(); w != 320 || h != 240 || len(f.Planes[0]) != 320*240 {
				t.Fatalf("a picture of %dx%d with %d bytes", w, h, len(f.Planes[0]))
			}
			sum := 0
			for _, v := range f.Planes[0] {
				sum += int(v)
			}
			sums[sum] = true
			f.Done()
		case err := <-failed:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal("no pictures")
		}
	}
	if len(sums) < 5 {
		t.Errorf("only %d different pictures of 10: it is snow", len(sums))
	}
	t.Logf("10 pictures in %v", time.Since(start))

	// Another app, with the camera that is on, in the format that it has.
	other := cfg
	seen := make(chan device.Frame, 1)
	other.Width, other.Height = 640, 480
	other.Frame = func(f device.Frame) {
		select {
		case seen <- f:
		default:
		}
	}
	s2, err := d.Open(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	if f := <-seen; f.Width != 320 {
		t.Errorf("the second one has %dx%d", f.Width, f.Height)
	}
	s2.Close()
	s2.Close()

	// The first goes on.
	for len(frames) > 0 {
		<-frames
	}
	select {
	case <-frames:
	case err := <-failed:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal("no pictures after the other one was closed")
	}

	kill()
	select {
	case err := <-failed:
		t.Logf("the end of the server: %v", err)
	case <-ctx.Done():
		t.Error("the end of the server was not told")
	}
	s.Close()
	if _, err := d.Open(ctx, cfg); !errors.Is(err, device.ErrNoCamera) {
		t.Errorf("without a server: %v", err)
	}
	if list, err := d.Devices(); len(list) != 0 || err != nil {
		t.Errorf("without a server: %v, %v", list, err)
	}
}
