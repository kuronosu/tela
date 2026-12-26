//go:build linux

package pipewire

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/convert"
)

func names(t *testing.T, d *Driver) []string {
	t.Helper()
	list, err := d.Devices()
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, c := range list {
		all = append(all, c.Name)
	}
	return all
}

func TestDevices(t *testing.T) {
	named := func(name string, more ...[2]string) *cam {
		c := front()
		c.props = append(c.props[:0:0], c.props...)
		c.props[1][1], c.props[2][1], c.more = name, name, more
		return c
	}
	other := named("a screen")
	other.props = other.props[:4] // without a role
	newServer(t, map[uint32]*cam{
		33: other,
		34: named("back", [2]string{"device.api", "libcamera"}, [2]string{"api.libcamera.location", "back"}),
		35: named("of V4L2", [2]string{"device.api", "v4l2"}, [2]string{"api.v4l2.path", "/dev/video7"}),
		36: named("first", [2]string{"priority.session", "900"}),
		37: named("the same as one of V4L2", [2]string{"device.api", "libcamera"}, [2]string{"api.v4l2.path", "/dev/video3"}),
	})
	asked := 0
	d := New(func() func(string) bool {
		asked++
		return func(node string) bool { return node == "video3" }
	})
	if got := names(t, d); !slices.Equal(got, []string{"first", "back"}) {
		t.Errorf("the cameras %q", got)
	}
	if asked != 1 {
		t.Errorf("the other driver was asked %d times", asked)
	}
	if got := names(t, New(nil)); !slices.Equal(got, []string{"first", "back", "of V4L2", "the same as one of V4L2"}) {
		t.Errorf("the cameras without another driver %q", got)
	}
}

func TestInfo(t *testing.T) {
	for _, c := range []struct {
		props map[string]string
		want  device.Info
	}{
		{map[string]string{"node.name": "libcamera_input.x", "node.description": " Built-in ", "api.libcamera.location": "front"}, device.Info{ID: "pipewire:libcamera_input.x", Name: "Built-in", Side: device.Front}},
		{map[string]string{"node.name": "n", "node.nick": "Nick", "api.libcamera.location": "external"}, device.Info{ID: "pipewire:n", Name: "Nick"}},
		{map[string]string{"object.path": "libcamera:0"}, device.Info{ID: "pipewire:libcamera:0", Name: "Camera"}},
	} {
		if got := (&node{props: c.props}).info(); got != c.want {
			t.Errorf("%v: %+v, want %+v", c.props, got, c.want)
		}
	}
	// The null device has the numbers 1:3, and is no node of video.
	n := &node{props: map[string]string{"api.v4l2.path": "/dev/video2", "device.devids": "[ 259 4294967295 x ]"}}
	if got := n.videoNodes(); len(got) != 2 || got[0] != "video2" || got[1] != "null" {
		t.Errorf("the nodes %q", got)
	}
}

func TestWatch(t *testing.T) {
	cams := map[uint32]*cam{40: front()}
	s := newServer(t, cams)
	d := New(noNodes)
	d.redial = 5 * time.Millisecond
	changed := make(chan struct{}, 100)
	stop := d.Watch(func() { changed <- struct{}{} })
	wait := func(what string) {
		t.Helper()
		select {
		case <-changed:
		case <-time.After(5 * time.Second):
			t.Fatal("not told of " + what)
		}
	}
	quiet := func(what string) {
		t.Helper()
		select {
		case <-changed:
			t.Error("told of " + what)
		case <-time.After(30 * time.Millisecond):
		}
	}
	quiet("what there was")
	s.add(41, front())
	wait("a camera that came")
	for len(names(t, d)) != 2 {
		wait("a camera that came")
	}
	quiet("nothing")
	s.remove(41)
	wait("a camera that went")

	// Its server goes, and comes back.
	s.stop()
	s.each(func(a *app) { a.nc.Close() })
	wait("the end of the server")
	quiet("nothing")
	serve(t, s.dir, s.accept)
	wait("the new server")
	if got := names(t, d); len(got) != 1 {
		t.Errorf("the cameras of the new server %q", got)
	}
	stop()
	waitFor(t, "the watch to leave", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.clients) == 0
	})
	s.add(41, front())
	quiet("a camera that nobody waits for")
}

func TestWatchNoServer(t *testing.T) {
	home(t, t.TempDir())
	d := New(noNodes)
	d.redial = time.Millisecond
	stop := d.Watch(func() { t.Error("told of nothing") })
	time.Sleep(20 * time.Millisecond)
	stop()
}

func TestModes(t *testing.T) {
	wish := convert.Wish(1280, 720, 30)
	read := func(b []byte) object {
		r := reader{b: b}
		o := r.object()
		if r.err != nil {
			t.Fatal(r.err)
		}
		return o
	}
	format := func(more func(w *builder)) object {
		var w builder
		mark := w.open(typeObject, objectFormat, paramEnumFormat)
		w.prop(formatMediaType)
		w.id(mediaVideo)
		w.prop(formatMediaSubtype)
		w.id(subtypeRaw)
		more(&w)
		w.close(mark)
		return read(w.b)
	}
	for _, c := range []struct {
		name string
		o    object
		want string
	}{
		{"one", read(is(paramEnumFormat, 23, 640, 480)), "[NV12 640x480 30/1]"},
		{"MJPG", read(is(paramEnumFormat, 0, 640, 480)), "[MJPEG 640x480 30/1]"},
		{"one that is not read", read(is(paramEnumFormat, 99, 640, 480)), "[]"},
		{"lists", format(func(w *builder) {
			w.prop(formatVideo)
			w.choice(choiceEnum, typeID, []uint32{4}, []uint32{4}, []uint32{99}, []uint32{8})
			w.prop(formatSize)
			w.pair(typeRectangle, 320, 240)
			w.prop(formatRate)
			w.choice(choiceEnum, typeFraction, []uint32{30, 1}, []uint32{30, 1}, []uint32{15, 2})
		}), "[YUYV 320x240 30/1 YUYV 320x240 15/2 BGRx 320x240 30/1 BGRx 320x240 15/2]"},
		{"ranges, and no rate, as of libcamera", format(func(w *builder) {
			w.prop(formatVideo)
			w.id(23)
			w.prop(formatSize)
			w.choice(choiceStep, typeRectangle, []uint32{640, 480}, []uint32{32, 32}, []uint32{1900, 1000}, []uint32{16, 32})
		}), "[NV12 1280x704 0/0]"},
		{"a range of rates", format(func(w *builder) {
			w.prop(formatVideo)
			w.id(23)
			w.prop(formatSize)
			w.pair(typeRectangle, 320, 240)
			w.prop(formatRate)
			w.choice(choiceRange, typeFraction, []uint32{5, 1}, []uint32{0, 1}, []uint32{24, 1})
		}), "[NV12 320x240 24/1]"},
		{"in tiles", format(func(w *builder) {
			w.prop(formatVideo)
			w.id(23)
			w.prop(formatModifier)
			w.long(1 << 56)
			w.prop(formatSize)
			w.pair(typeRectangle, 320, 240)
		}), "[]"},
		{"no size", format(func(w *builder) {
			w.prop(formatVideo)
			w.id(23)
		}), "[]"},
		{"nothing", object{}, "[]"},
	} {
		var all []string
		for _, m := range modes(nil, c.o, wish) {
			all = append(all, fmt.Sprintf("%v %dx%d %d/%d", m.format, m.width, m.height, m.rate.num, m.rate.den))
		}
		if got := fmt.Sprint(all); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	list := []mode{{4, convert.YUYV, 1280, 720, fraction{5, 1}}, {0, convert.MJPEG, 1280, 720, fraction{30, 1}}, {4, convert.YUYV, 640, 480, fraction{30, 1}}}
	if m, ok := best(list, wish); !ok || m != list[1] {
		t.Errorf("the best is %v", m)
	}
	if _, ok := best(nil, wish); ok {
		t.Error("the best of none")
	}
}

// A format far longer than a camera's is not kept.
func TestLongFormat(t *testing.T) {
	n := &node{r: &registry{}}
	for _, size := range []int{4, maxFormat} {
		var w builder
		w.int(1)
		w.id(paramEnumFormat)
		w.int(0, 1)
		mark := w.open(typeObject, objectFormat, paramEnumFormat)
		w.prop(formatVideo)
		w.choice(choiceEnum, typeID, slices.Repeat([][]uint32{{4}}, size/4)...)
		w.close(mark)
		if err := n.event(&message{op: nodeParam, reader: reader{b: w.b}}); err != nil {
			t.Fatal(err)
		}
	}
	if len(n.formats) != 1 {
		t.Errorf("%d formats kept, want the first", len(n.formats))
	}
}

// A camera that comes while the app lists them is not in the list before it can be asked
// for what it gives.
func TestListWhileOneComes(t *testing.T) {
	c, s := connect(t)
	r := newRegistry(c, nil)
	of := s.next()
	of.int()
	registry := of.int()
	c.wmu.Lock() // the call that binds it waits
	s.send(registry, registryGlobal, func(w *builder) {
		w.int(40, 0)
		w.string(interfaceNode)
		w.int(3)
		mark := w.open(typeStruct)
		w.dict([][2]string{{"media.class", "Video/Source"}, {"media.role", "Camera"}})
		w.close(mark)
	})
	for end := time.Now().Add(100 * time.Millisecond); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if list := r.list(); len(list) > 0 {
			t.Errorf("a camera whose object is %d", list[0].proxy)
			break
		}
	}
	c.wmu.Unlock()
	bind := s.next()
	bind.int()
	bind.string()
	bind.int()
	want := bind.int()
	done := make(chan error)
	go func() { done <- c.sync(context.Background()) }()
	s.answer(s.next())
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if list := r.list(); len(list) != 1 || list[0].proxy != want || want == 0 {
		t.Errorf("the cameras %+v, want one with the object %d", list, want)
	}
}
