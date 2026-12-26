//go:build linux

package freedesktop

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/assoc"
)

func pngFile(t *testing.T, side int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, side, side))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// mediaHarness is a harness with a clock the test moves, and the artworks
// in a folder of its own.
func mediaHarness(t *testing.T, addr string) (*harness, *atomic.Int64, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	h := newHarness(t, addr)
	clock := &atomic.Int64{}
	h.d.opts.Now = func() time.Duration { return time.Duration(clock.Load()) }
	h.d.SetAppID("com.example.My-Player")
	return h, clock, dir
}

// mprisClient is a desktop's media control: the player's object and its
// signals.
type mprisClient struct {
	t    *testing.T
	obj  dbus.BusObject
	sigs chan *dbus.Signal
}

func newMprisClient(t *testing.T, addr, name string) *mprisClient {
	t.Helper()
	conn := connect(t, addr)
	c := &mprisClient{t: t, obj: conn.Object(name, mprisPath), sigs: make(chan *dbus.Signal, 16)}
	if err := conn.AddMatchSignal(dbus.WithMatchObjectPath(mprisPath)); err != nil {
		t.Fatal(err)
	}
	conn.Signal(c.sigs)
	return c
}

func (c *mprisClient) all(iface string) map[string]any {
	c.t.Helper()
	var m map[string]dbus.Variant
	if err := c.obj.Call(propsIface+".GetAll", 0, iface).Store(&m); err != nil {
		c.t.Fatal(err)
	}
	out := map[string]any{}
	for k, v := range m {
		out[k] = v.Value()
	}
	return out
}

func (c *mprisClient) call(method string, args ...any) {
	c.t.Helper()
	if err := c.obj.Call(method, 0, args...).Err; err != nil {
		c.t.Fatalf("%s: %v", method, err)
	}
}

func (c *mprisClient) signal(what string) *dbus.Signal {
	c.t.Helper()
	select {
	case s := <-c.sigs:
		return s
	case <-time.After(10 * time.Second):
		c.t.Fatalf("no signal: %s", what)
		return nil
	}
}

func (c *mprisClient) quiet(what string) {
	c.t.Helper()
	select {
	case s := <-c.sigs:
		c.t.Errorf("%s signaled %s %v", what, s.Name, s.Body)
	case <-time.After(100 * time.Millisecond):
	}
}

func wantProps(t *testing.T, got, want map[string]any) {
	t.Helper()
	for k, v := range want {
		if fmt.Sprint(got[k]) != fmt.Sprint(v) {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
}

func TestMediaSession(t *testing.T) {
	addr := privateBus(t)
	h, clock, dir := mediaHarness(t, addr)
	if err := h.d.SetMediaSession(nil); err != nil {
		t.Errorf("ending no session = %v", err)
	}
	if h.d.conn != nil || h.d.media != nil {
		t.Error("ending no session connected to the bus")
	}
	s := &platform.MediaSession{
		AppName: "My Player", Title: "Uno\xff\x00", Artist: "Ana", Album: "Discos", Artwork: pngFile(t, 8),
		State: platform.MediaPlaying, Duration: 3 * time.Minute, Position: 10 * time.Second,
		Actions:   platform.MediaPlay | platform.MediaPause | platform.MediaNext | platform.MediaSeekTo | platform.MediaSetVolume | platform.MediaRaise,
		HasVolume: true, Volume: 0.5,
	}
	if err := h.d.SetMediaSession(s); err != nil {
		t.Fatal(err)
	}
	const name = "org.mpris.MediaPlayer2.com.example.My-Player"
	c := newMprisClient(t, addr, name)

	root := c.all(mprisRoot)
	wantProps(t, root, map[string]any{"Identity": "My Player", "DesktopEntry": "com.example.My-Player", "CanRaise": true, "CanQuit": false, "HasTrackList": false})
	clock.Store(int64(5 * time.Second))
	p := c.all(mprisPlayer)
	wantProps(t, p, map[string]any{"PlaybackStatus": "Playing", "Position": int64(15e6), "Rate": 1.0, "Volume": 0.5,
		"CanPlay": true, "CanPause": true, "CanGoNext": true, "CanGoPrevious": false, "CanSeek": true, "CanControl": true})
	meta := p["Metadata"].(map[string]dbus.Variant)
	track, _ := meta["mpris:trackid"].Value().(dbus.ObjectPath)
	if !track.IsValid() || meta["xesam:title"].Value() != "Uno�" || meta["mpris:length"].Value() != int64(180e6) ||
		fmt.Sprint(meta["xesam:artist"].Value()) != "[Ana]" || meta["xesam:album"].Value() != "Discos" {
		t.Errorf("metadata %v", meta)
	}
	art := func(meta map[string]dbus.Variant) string {
		uri, _ := meta["mpris:artUrl"].Value().(string)
		path, err := platform.FilePath(uri)
		if err != nil || !strings.HasPrefix(path, dir) || !strings.HasSuffix(path, ".png") {
			t.Fatalf("artUrl %q: %v", uri, err)
		}
		return path
	}
	cover := art(meta)
	if got, err := os.ReadFile(cover); err != nil || !bytes.Equal(got, s.Artwork) {
		t.Errorf("the artwork's file: %d bytes, %v", len(got), err)
	}
	if err := c.obj.Call("org.freedesktop.DBus.Introspectable.Introspect", 0).Err; err != nil {
		t.Errorf("Introspect: %v", err)
	}

	// What the user asks.
	for _, x := range []struct {
		method string
		args   []any
		want   platform.MediaSessionEvent
	}{
		{mprisPlayer + ".PlayPause", nil, platform.MediaSessionEvent{Action: platform.MediaPause}},
		{mprisPlayer + ".Play", nil, platform.MediaSessionEvent{Action: platform.MediaPlay}},
		{mprisPlayer + ".Next", nil, platform.MediaSessionEvent{Action: platform.MediaNext}},
		{mprisRoot + ".Raise", nil, platform.MediaSessionEvent{Action: platform.MediaRaise}},
		{mprisPlayer + ".Seek", []any{int64(-5e6)}, platform.MediaSessionEvent{Action: platform.MediaSeekTo, Position: 10 * time.Second}},
		{mprisPlayer + ".SetPosition", []any{track, int64(60e6)}, platform.MediaSessionEvent{Action: platform.MediaSeekTo, Position: time.Minute}},
		{propsIface + ".Set", []any{mprisPlayer, "Volume", dbus.MakeVariant(1.5)}, platform.MediaSessionEvent{Action: platform.MediaSetVolume, Volume: 1}},
	} {
		// What the app does not handle, another track's position and one
		// beyond the end do nothing, so the event is the next call's.
		c.call(mprisPlayer + ".Previous")
		c.call(mprisPlayer+".SetPosition", dbus.ObjectPath("/other"), int64(1e6))
		c.call(mprisPlayer+".SetPosition", track, int64(600e6))
		c.call(x.method, x.args...)
		if e := h.event(x.method); e != x.want {
			t.Errorf("%s: event %+v, want %+v", x.method, e, x.want)
		}
	}
	if err := c.obj.Call(propsIface+".Set", 0, mprisPlayer, "Rate", dbus.MakeVariant(2.0)).Err; err == nil {
		t.Error("setting the Rate = nil, want an error")
	}

	// Playing on is no change; a seek is Seeked alone.
	on := *s
	on.Position, on.At = 15*time.Second+50*time.Millisecond, 5*time.Second
	h.d.SetMediaSession(&on)
	c.quiet("a tick")
	on.Position = time.Minute
	h.d.SetMediaSession(&on)
	if sig := c.signal("a seek"); sig.Name != mprisPlayer+".Seeked" || sig.Body[0] != int64(60e6) {
		t.Errorf("a seek signaled %s %v", sig.Name, sig.Body)
	}
	// A pause.
	on.State = platform.MediaPaused
	h.d.SetMediaSession(&on)
	sig := c.signal("a pause")
	changed := sig.Body[1].(map[string]dbus.Variant)
	if sig.Name != propsIface+".PropertiesChanged" || sig.Body[0] != mprisPlayer || len(changed) != 1 || changed["PlaybackStatus"].Value() != "Paused" {
		t.Errorf("a pause signaled %s %v", sig.Name, sig.Body)
	}
	c.quiet("a pause, again")
	// The next track: its metadata, whose ID is new, and Seeked.
	next := on
	next.Title, next.Artwork, next.Position, next.State = "Dos", pngFile(t, 16), 0, platform.MediaPlaying
	h.d.SetMediaSession(&next)
	sig = c.signal("the next track")
	changed = sig.Body[1].(map[string]dbus.Variant)
	meta, _ = changed["Metadata"].Value().(map[string]dbus.Variant)
	if len(changed) != 2 || meta["xesam:title"].Value() != "Dos" || meta["mpris:trackid"].Value() == track {
		t.Errorf("the next track signaled %v", sig.Body)
	}
	if sig := c.signal("the next track's position"); sig.Name != mprisPlayer+".Seeked" || sig.Body[0] != int64(0) {
		t.Errorf("the next track signaled %s %v", sig.Name, sig.Body)
	}
	cover2 := art(meta)
	if _, err := os.Stat(cover); cover2 == cover || err == nil {
		t.Errorf("the old artwork %s stays (%v), the new one is %s", cover, err, cover2)
	}

	// Another process of the app.
	h2, _, _ := mediaHarness(t, addr)
	if err := h2.d.SetMediaSession(&platform.MediaSession{Title: "x"}); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("%s.instance%d", name, os.Getpid()); h2.d.media.name != want {
		t.Errorf("the second player is %s, want %s", h2.d.media.name, want)
	}

	// The end.
	if err := h.d.SetMediaSession(nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the player to leave the bus", func() bool { return c.obj.Call(propsIface+".GetAll", 0, mprisRoot).Err != nil })
	if _, err := os.Stat(cover2); err == nil {
		t.Error("the artwork's file outlived the session")
	}
	if err := h.d.SetMediaSession(s); err != nil {
		t.Errorf("a session after another = %v", err)
	}
	h.d.Close()
	if err := h.d.SetMediaSession(s); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("after Close = %v, want ErrUnsupported", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("Close left %v", left)
	}
}

// TestMediaSessionModes: shuffle and repeat are properties while the app
// handles them, and a client writes them.
func TestMediaSessionModes(t *testing.T) {
	addr := privateBus(t)
	h, _, _ := mediaHarness(t, addr)
	s := platform.MediaSession{Title: "Uno", Actions: platform.MediaPlay | platform.MediaSetShuffle | platform.MediaSetRepeat, Repeat: platform.MediaRepeatAll}
	if err := h.d.SetMediaSession(&s); err != nil {
		t.Fatal(err)
	}
	c := newMprisClient(t, addr, "org.mpris.MediaPlayer2.com.example.My-Player")
	wantProps(t, c.all(mprisPlayer), map[string]any{"Shuffle": false, "LoopStatus": "Playlist"})
	set := func(name string, v any) error {
		return c.obj.Call(propsIface+".Set", 0, mprisPlayer, name, dbus.MakeVariant(v)).Err
	}
	for _, x := range []struct {
		name string
		v    any
		want platform.MediaSessionEvent
	}{
		{"Shuffle", true, platform.MediaSessionEvent{Action: platform.MediaSetShuffle, Shuffle: true}},
		{"Shuffle", false, platform.MediaSessionEvent{Action: platform.MediaSetShuffle}},
		{"LoopStatus", "Track", platform.MediaSessionEvent{Action: platform.MediaSetRepeat, Repeat: platform.MediaRepeatOne}},
		{"LoopStatus", "Playlist", platform.MediaSessionEvent{Action: platform.MediaSetRepeat, Repeat: platform.MediaRepeatAll}},
		{"LoopStatus", "None", platform.MediaSessionEvent{Action: platform.MediaSetRepeat}},
	} {
		if err := set(x.name, x.v); err != nil {
			t.Errorf("%s = %v: %v", x.name, x.v, err)
			continue
		}
		if e := h.event(x.name); e != x.want {
			t.Errorf("%s = %v: event %+v, want %+v", x.name, x.v, e, x.want)
		}
	}
	for _, x := range [][2]any{{"Shuffle", "true"}, {"LoopStatus", "Album"}, {"LoopStatus", 1.0}, {"Volume", 0.5}} {
		if set(x[0].(string), x[1]) == nil {
			t.Errorf("%v = %v was taken", x[0], x[1])
		}
	}

	on := s
	on.Shuffle, on.Repeat = true, platform.MediaRepeatOne
	h.d.SetMediaSession(&on)
	sig := c.signal("the modes")
	if changed := sig.Body[1].(map[string]dbus.Variant); len(changed) != 2 || changed["Shuffle"].Value() != true || changed["LoopStatus"].Value() != "Track" {
		t.Errorf("the modes signaled %v", sig.Body)
	}
	// The app stops offering one: the property is gone, and a client is told.
	on.Actions = platform.MediaPlay | platform.MediaSetRepeat
	h.d.SetMediaSession(&on)
	sig = c.signal("no shuffle")
	if changed := sig.Body[1].(map[string]dbus.Variant); len(changed) != 0 || !slices.Equal(sig.Body[2].([]string), []string{"Shuffle"}) {
		t.Errorf("no shuffle signaled %v", sig.Body)
	}
	if _, ok := c.all(mprisPlayer)["Shuffle"]; ok || set("Shuffle", true) == nil {
		t.Error("Shuffle is there without an app that handles it")
	}
}

func TestMediaSessionNoBus(t *testing.T) {
	h, _, dir := mediaHarness(t, "unix:path=/nonexistent/tela-test-bus")
	if err := h.d.SetMediaSession(&platform.MediaSession{Artwork: pngFile(t, 2)}); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("without a bus = %v, want ErrUnsupported", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("a failed session left %v", left)
	}
}

func TestMprisName(t *testing.T) {
	for id, want := range map[string]string{
		"hello":                  "org.mpris.MediaPlayer2.hello",
		"com.example.Notes":      "org.mpris.MediaPlayer2.com.example.Notes",
		"com.example.2048":       "org.mpris.MediaPlayer2.com.example._2048",
		"música":                 "org.mpris.MediaPlayer2.m_sica",
		strings.Repeat("a", 300): "org.mpris.MediaPlayer2." + strings.Repeat("a", 207),
	} {
		got := mprisName(id)
		if got != want || !assoc.ValidBusName(got) {
			t.Errorf("mprisName(%q) = %q, want %q", id, got, want)
		}
	}
}

// TestMediaSessionPlayerctl drives the session with playerctl, a client
// most Linux desktops bind the media keys to, on the private bus.
func TestMediaSessionPlayerctl(t *testing.T) {
	exe, err := exec.LookPath("playerctl")
	if err != nil {
		t.Skip("playerctl is not installed")
	}
	addr := privateBus(t)
	h, _, _ := mediaHarness(t, addr)
	if err := h.d.SetMediaSession(&platform.MediaSession{
		Title: "Uno", Artist: "Ana", State: platform.MediaPaused, Duration: 3 * time.Minute, Position: 83 * time.Second,
		Actions: platform.MediaPlay | platform.MediaPause | platform.MediaSeekTo | platform.MediaSetVolume | platform.MediaSetShuffle | platform.MediaSetRepeat, HasVolume: true, Volume: 0.25,
	}); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(exe, args...)
		cmd.Env = append(os.Environ(), "DBUS_SESSION_BUS_ADDRESS="+addr)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("playerctl %q: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if got := run("--list-all"); got != "com.example.My-Player" {
		t.Errorf("players %q", got)
	}
	if got := run("metadata", "--format", "{{status}}|{{title}}|{{artist}}|{{duration(mpris:length)}}|{{volume}}"); got != "Paused|Uno|Ana|3:00|0.25" {
		t.Errorf("metadata %q", got)
	}
	if got := run("position"); got != "83.000000" {
		t.Errorf("position %q", got)
	}
	for _, x := range []struct {
		args []string
		want platform.MediaSessionEvent
	}{
		{[]string{"play-pause"}, platform.MediaSessionEvent{Action: platform.MediaPlay}},
		{[]string{"position", "42"}, platform.MediaSessionEvent{Action: platform.MediaSeekTo, Position: 42 * time.Second}},
		{[]string{"position", "10+"}, platform.MediaSessionEvent{Action: platform.MediaSeekTo, Position: 93 * time.Second}},
		{[]string{"volume", "0.5"}, platform.MediaSessionEvent{Action: platform.MediaSetVolume, Volume: 0.5}},
		{[]string{"shuffle", "On"}, platform.MediaSessionEvent{Action: platform.MediaSetShuffle, Shuffle: true}},
		{[]string{"loop", "Playlist"}, platform.MediaSessionEvent{Action: platform.MediaSetRepeat, Repeat: platform.MediaRepeatAll}},
	} {
		run(x.args...)
		if e := h.event(x.args[0]); e != x.want {
			t.Errorf("playerctl %q: event %+v, want %+v", x.args, e, x.want)
		}
	}
}

// TestMediaSessionLate asks for actions that the session cannot do any more
// once the app's loop gets to them.
func TestMediaSessionLate(t *testing.T) {
	addr := privateBus(t)
	h, _, _ := mediaHarness(t, addr)
	s := platform.MediaSession{State: platform.MediaPlaying, Actions: platform.MediaPause | platform.MediaNext}
	if err := h.d.SetMediaSession(&s); err != nil {
		t.Fatal(err)
	}
	c := newMprisClient(t, addr, "org.mpris.MediaPlayer2.com.example.My-Player")
	c.call(mprisPlayer + ".Next")
	last := s
	last.Actions = platform.MediaPause // the last track
	h.d.SetMediaSession(&last)
	h.quiet("an action the session has no more")
	c.call(mprisPlayer + ".Pause")
	h.d.SetMediaSession(nil)
	h.quiet("an action of a session that ended")
}

// TestMediaArtworkLeftovers finds the artworks of apps that crashed.
func TestMediaArtworkLeftovers(t *testing.T) {
	h, _, dir := mediaHarness(t, privateBus(t))
	old := time.Now().Add(-time.Hour)
	file := func(name string, at time.Time) *os.File {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		if err := os.Chtimes(f.Name(), at, at); err != nil {
			t.Fatal(err)
		}
		return f
	}
	file("tela-artwork-1.png", old)
	shown := file("tela-artwork-2.png", old)
	if err := syscall.Flock(int(shown.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	file("tela-artwork-3.png", time.Now()) // another app is about to lock it
	file("other.png", old)
	if err := syscall.Mkfifo(filepath.Join(dir, "tela-artwork-4.png"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &platform.MediaSession{Artwork: pngFile(t, 2)}
	if err := h.d.SetMediaSession(s); err != nil {
		t.Fatal(err)
	}
	// The app's own is locked.
	list := func() (names []string) {
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			if f.Name() != filepath.Base(h.d.media.art.path()) {
				names = append(names, f.Name())
			}
		}
		return names
	}
	want := []string{"other.png", "tela-artwork-2.png", "tela-artwork-3.png", "tela-artwork-4.png"}
	if got := list(); !slices.Equal(got, want) {
		t.Errorf("left %v, want %v", got, want)
	}
	os.Chtimes(h.d.media.art.path(), old, old)
	removeOldArt(dir)
	if _, err := os.Stat(h.d.media.art.path()); err != nil {
		t.Errorf("a shown artwork was removed: %v", err)
	}
}
