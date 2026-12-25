//go:build linux

package freedesktop

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
)

// Media session (platform contract v20, ADR-340): an MPRIS 2.2 player
// (specifications.freedesktop.org/mpris-spec) at mprisPath, on a
// connection of its own under org.mpris.MediaPlayer2.<app ID>, or that
// and ".instance<pid>" while another process has the name, as the
// specification asks. The desktops watch the bus for such names: KDE's
// and GNOME's media controls, playerctl, and the daemons that own the
// media keys, which call the player active last. Closing the connection
// ends the session.
//
// What they do beyond the specification, and what Chromium and Firefox
// (the players they are tested with) give them:
//
//   - GNOME Shell shows a player only while CanPlay is true, also one that
//     plays; so CanPlay tells what the app handles, whatever its state.
//   - GNOME and KDE take the player's name and icon from the desktop entry
//     DesktopEntry names; Identity is for the rest.
//   - Position is never signaled as a property (the specification says
//     so): they read it and count on with Rate, from Seeked on after a
//     jump. Chromium emits Seeked for every position it is given; this
//     emits it for jumps only.
//   - mpris:artUrl is a file URL, as both browsers give it: not every
//     client decodes data: URLs. Each artwork is a new file, since clients
//     cache by URL, in $XDG_RUNTIME_DIR, which is the user's alone and is
//     emptied at logout; in a Flatpak sandbox in its cache folder, which
//     the host sees at the same path. What an app that crashed left there
//     goes with the next artwork.
//   - playerctl's "position <seconds>" sends SetPosition with the
//     mpris:trackid it read: it must be an object path and change with the
//     track. One of an earlier track is ignored, as the specification
//     says.
//   - Shuffle and LoopStatus are optional, and there only while the app
//     handles a change of them: a client offers its button for one that is
//     there. Fullscreen and the track list are left out, and Rate is
//     read-only: the contract has no such actions.

const (
	mprisPrefix = "org.mpris.MediaPlayer2."
	mprisPath   = dbus.ObjectPath("/org/mpris/MediaPlayer2")
	mprisRoot   = "org.mpris.MediaPlayer2"
	mprisPlayer = "org.mpris.MediaPlayer2.Player"
	mprisTracks = "/dev/telaui/track/"
)

// mediaPlayer is the MPRIS player of the app's session.
type mediaPlayer struct {
	d    *Desktop
	conn *dbus.Conn
	name string

	mu    sync.Mutex // guards the rest, read by godbus goroutines
	s     *platform.MediaSession
	track int      // counts the tracks, for mpris:trackid
	art   *artwork // nil without one
}

// SetMediaSession exports an MPRIS player with s, updates it, or closes it.
func (d *Desktop) SetMediaSession(s *platform.MediaSession) error {
	platform.CheckMediaSession(s)
	m := d.media
	if m != nil && (s == nil || !m.conn.Connected()) {
		m.close()
		m, d.media = nil, nil
	}
	switch {
	case s == nil:
		return nil
	case d.isClosed():
		return errClosed
	}
	c := *s
	if m != nil {
		m.update(&c)
		return nil
	}
	m, err := d.startMedia(&c)
	if err != nil {
		return err
	}
	d.media = m
	return nil
}

// startMedia exports a player with s and takes its name.
func (d *Desktop) startMedia(s *platform.MediaSession) (*mediaPlayer, error) {
	conn, err := d.dial()
	if err != nil {
		return nil, err
	}
	m := &mediaPlayer{d: d, conn: conn, s: s, track: 1, art: artFile(s.Artwork)}
	if err = m.export(); err == nil {
		err = m.own()
	}
	if err != nil {
		m.close()
		return nil, fmt.Errorf("freedesktop: cannot export the media player: %w", err)
	}
	return m, nil
}

// own takes the player's bus name, the one of this process's alone when
// another has the app's.
func (m *mediaPlayer) own() error {
	base := mprisName(m.d.appID())
	for _, name := range [...]string{base, fmt.Sprintf("%s.instance%d", base, os.Getpid())} {
		reply, err := requestName(m.conn, name)
		if err != nil {
			return err
		}
		if reply == dbus.RequestNameReplyPrimaryOwner {
			m.name = name
			return nil
		}
	}
	return fmt.Errorf("the name %s is taken", base)
}

// mprisName returns the bus name of the player of appID: the elements of
// the ID made valid ones (letters, digits, '_' and '-', not starting with
// a digit), cut to leave room for ".instance<pid>".
func mprisName(appID string) string {
	elems := strings.Split(appID, ".")
	for i, e := range elems {
		e = strings.Map(func(r rune) rune {
			if r < 0x80 && isBusNameChar(byte(r)) {
				return r
			}
			return '_'
		}, e)
		if e == "" || e[0] >= '0' && e[0] <= '9' {
			e = "_" + e
		}
		elems[i] = e
	}
	name := mprisPrefix + strings.Join(elems, ".")
	return strings.TrimRight(name[:min(len(name), 230)], ".")
}

// close drops the name and deletes the artwork's file.
func (m *mediaPlayer) close() {
	m.conn.Close()
	m.art.remove()
}

// update replaces the session with s and signals what changed. UI thread,
// the only one that writes the fields.
func (m *mediaPlayer) update(s *platform.MediaSession) {
	now := m.now()
	c := s.Changes(m.s, now)
	if c == 0 {
		return // keeping m.s, so that a slow drift ends as a jump
	}
	art, oldArt := m.art, (*artwork)(nil)
	if c&platform.MediaArtwork != 0 {
		art, oldArt = artFile(s.Artwork), m.art
	}
	before := m.snapshot()
	m.mu.Lock()
	m.s, m.art = s, art
	if c&platform.MediaTrack != 0 {
		m.track++
	}
	m.mu.Unlock()
	after := m.snapshot()

	for _, iface := range [...]struct {
		name string
		get  func(mediaSnapshot) map[string]dbus.Variant
	}{{mprisRoot, mediaSnapshot.root}, {mprisPlayer, mediaSnapshot.player}} {
		old, changed := iface.get(before), iface.get(after)
		gone := []string{} // an optional one
		for k := range old {
			if _, ok := changed[k]; !ok {
				gone = append(gone, k)
			}
		}
		maps.DeleteFunc(changed, func(k string, v dbus.Variant) bool { return k == "Position" || reflect.DeepEqual(v, old[k]) })
		if len(changed)+len(gone) > 0 {
			m.conn.Emit(mprisPath, propsIface+".PropertiesChanged", iface.name, changed, gone)
		}
	}
	if c&platform.MediaJump != 0 {
		m.conn.Emit(mprisPath, mprisPlayer+".Seeked", s.PositionAt(now).Microseconds())
	}
	oldArt.remove()
}

func (m *mediaPlayer) now() time.Duration {
	if m.d.opts.Now == nil {
		return 0
	}
	return m.d.opts.Now()
}

// artwork is the file of an artwork. It stays open and locked, which tells
// the next session of any app that its app did not crash (removeOldArt).
type artwork struct{ f *os.File }

func (a *artwork) path() string {
	if a == nil {
		return ""
	}
	return a.f.Name()
}

func (a *artwork) remove() {
	if a != nil {
		os.Remove(a.f.Name())
		a.f.Close()
	}
}

const artPrefix = "tela-artwork-"

// removeOldArt deletes the artworks of dir that no running app shows: they
// tell what the user played. One that was just written may not be locked yet.
func removeOldArt(dir string) {
	files, _ := filepath.Glob(filepath.Join(dir, artPrefix+"*"))
	for _, name := range files {
		if i, err := os.Lstat(name); err != nil || !i.Mode().IsRegular() || time.Since(i.ModTime()) < time.Minute {
			continue
		}
		f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			continue // another user's, in /tmp
		}
		if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
			os.Remove(name)
		}
		f.Close()
	}
}

// artFile writes an artwork to a new file; nil for none (a session without a
// picture beats none, when it cannot be written).
func artFile(p []byte) *artwork {
	if len(p) == 0 {
		return nil
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if inFlatpak() {
		dir, _ = os.UserCacheDir()
	}
	if dir == "" {
		dir = os.TempDir()
	}
	removeOldArt(dir)
	f, err := os.CreateTemp(dir, artPrefix+"*."+strings.TrimPrefix(platform.MediaArtworkType(p), "image/"))
	if err != nil {
		return nil
	}
	a := &artwork{f}
	syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) // without it the file only lasts less
	if _, err = f.Write(p); err != nil {
		a.remove()
		return nil
	}
	return a
}

// mediaSnapshot is what the D-Bus methods read.
type mediaSnapshot struct {
	s          *platform.MediaSession
	appID, art string
	track      int
	now        time.Duration
}

func (m *mediaPlayer) snapshot() mediaSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return mediaSnapshot{s: m.s, appID: m.d.appID(), art: m.art.path(), track: m.track, now: m.now()}
}

func (p mediaSnapshot) trackID() dbus.ObjectPath {
	return dbus.ObjectPath(fmt.Sprint(mprisTracks, p.track))
}

// busText makes s a valid D-Bus string: tags of files are not always
// UTF-8, and the bus disconnects who sends another.
func busText(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\x00", "")
}

// root returns the properties of org.mpris.MediaPlayer2.
func (p mediaSnapshot) root() map[string]dbus.Variant {
	name := p.s.AppName
	if name == "" {
		name = p.appID
	}
	return map[string]dbus.Variant{
		"CanQuit":             dbus.MakeVariant(false),
		"CanRaise":            dbus.MakeVariant(p.s.Can(platform.MediaRaise)),
		"HasTrackList":        dbus.MakeVariant(false),
		"Identity":            dbus.MakeVariant(busText(name)),
		"DesktopEntry":        dbus.MakeVariant(busText(p.appID)),
		"SupportedUriSchemes": dbus.MakeVariant([]string{}),
		"SupportedMimeTypes":  dbus.MakeVariant([]string{}),
	}
}

// player returns the properties of org.mpris.MediaPlayer2.Player.
func (p mediaSnapshot) player() map[string]dbus.Variant {
	s := p.s
	meta := map[string]dbus.Variant{"mpris:trackid": dbus.MakeVariant(p.trackID())}
	if s.Title != "" {
		meta["xesam:title"] = dbus.MakeVariant(busText(s.Title))
	}
	if s.Artist != "" {
		meta["xesam:artist"] = dbus.MakeVariant([]string{busText(s.Artist)})
	}
	if s.Album != "" {
		meta["xesam:album"] = dbus.MakeVariant(busText(s.Album))
	}
	if s.Duration > 0 {
		meta["mpris:length"] = dbus.MakeVariant(s.Duration.Microseconds())
	}
	if p.art != "" {
		if uri, err := platform.FileURI(p.art); err == nil {
			meta["mpris:artUrl"] = dbus.MakeVariant(uri)
		}
	}
	volume := 1.0
	if s.HasVolume {
		volume = s.Volume
	}
	props := map[string]dbus.Variant{
		"PlaybackStatus": dbus.MakeVariant([...]string{"Stopped", "Paused", "Playing"}[s.State]),
		"Rate":           dbus.MakeVariant(s.Speed()),
		"MinimumRate":    dbus.MakeVariant(min(s.Speed(), 1)),
		"MaximumRate":    dbus.MakeVariant(max(s.Speed(), 1)),
		"Metadata":       dbus.MakeVariant(meta),
		"Volume":         dbus.MakeVariant(volume),
		"Position":       dbus.MakeVariant(s.PositionAt(p.now).Microseconds()),
		"CanGoNext":      dbus.MakeVariant(s.Can(platform.MediaNext)),
		"CanGoPrevious":  dbus.MakeVariant(s.Can(platform.MediaPrevious)),
		"CanPlay":        dbus.MakeVariant(s.Can(platform.MediaPlay | platform.MediaToggle)),
		"CanPause":       dbus.MakeVariant(s.Can(platform.MediaPause | platform.MediaToggle)),
		"CanSeek":        dbus.MakeVariant(s.Can(platform.MediaSeekTo | platform.MediaSeekForward | platform.MediaSeekBackward)),
		"CanControl":     dbus.MakeVariant(true),
	}
	if s.Can(platform.MediaSetShuffle) {
		props["Shuffle"] = dbus.MakeVariant(s.Shuffle)
	}
	if s.Can(platform.MediaSetRepeat) {
		props["LoopStatus"] = dbus.MakeVariant(mprisLoop[s.Repeat])
	}
	return props
}

// mprisLoop is the LoopStatus of each MediaRepeat.
var mprisLoop = [...]string{platform.MediaRepeatOff: "None", platform.MediaRepeatOne: "Track", platform.MediaRepeatAll: "Playlist"}

// setEvent returns the event of a write of a property of the player: of the
// ones that can be written, with a value that it takes.
func setEvent(name string, v any) (e platform.MediaSessionEvent, ok bool) {
	switch name {
	case "Volume":
		e.Action = platform.MediaSetVolume
		e.Volume, ok = v.(float64)
		ok = ok && e.Volume == e.Volume
		e.Volume = max(0, min(e.Volume, 1))
	case "Shuffle":
		e.Action = platform.MediaSetShuffle
		e.Shuffle, ok = v.(bool)
	case "LoopStatus":
		e.Action = platform.MediaSetRepeat
		status, _ := v.(string)
		i := slices.Index(mprisLoop[:], status)
		e.Repeat, ok = platform.MediaRepeat(max(i, 0)), i >= 0
	}
	return e, ok
}

// send queues the event f returns for the session, if any: a method of an
// action the app does not handle has no effect. Nor has one that the session
// cannot do any more, or that outlived it, when the loop gets to it.
func (m *mediaPlayer) send(f func(mediaSnapshot) (platform.MediaSessionEvent, bool)) *dbus.Error {
	if e, ok := f(m.snapshot()); ok {
		m.d.push(item{ev: e, ok: func() bool { return m.d.media == m && m.s.Can(e.Action) }})
	}
	return nil
}

// micros converts an MPRIS time, in microseconds, without overflow.
func micros(us int64) time.Duration {
	const limit = int64(1<<63-1) / int64(time.Microsecond)
	return time.Duration(max(-limit, min(us, limit))) * time.Microsecond
}

// export exports the player's interfaces.
func (m *mediaPlayer) export() error {
	action := func(a platform.MediaAction) func() *dbus.Error {
		return func() *dbus.Error {
			return m.send(func(p mediaSnapshot) (platform.MediaSessionEvent, bool) { return p.s.Event(a) })
		}
	}
	props := func(iface string) map[string]dbus.Variant {
		switch iface {
		case mprisRoot:
			return m.snapshot().root()
		case mprisPlayer:
			return m.snapshot().player()
		}
		return nil
	}
	unknown := func(iface string) *dbus.Error {
		e := dbus.MakeUnknownInterfaceError(iface)
		return &e
	}
	tables := map[string]map[string]any{
		mprisRoot: {
			"Raise": action(platform.MediaRaise),
			"Quit":  func() *dbus.Error { return nil },
		},
		mprisPlayer: {
			"Next":      action(platform.MediaNext),
			"Previous":  action(platform.MediaPrevious),
			"Pause":     action(platform.MediaPause),
			"PlayPause": action(platform.MediaToggle),
			"Stop":      action(platform.MediaStop),
			"Play":      action(platform.MediaPlay),
			"Seek": func(offset int64) *dbus.Error {
				return m.send(func(p mediaSnapshot) (platform.MediaSessionEvent, bool) { return p.s.SeekBy(micros(offset), p.now) })
			},
			"SetPosition": func(track dbus.ObjectPath, position int64) *dbus.Error {
				return m.send(func(p mediaSnapshot) (platform.MediaSessionEvent, bool) {
					pos := micros(position)
					if track != p.trackID() || pos < 0 || p.s.Duration > 0 && pos > p.s.Duration {
						return platform.MediaSessionEvent{}, false // as the specification says
					}
					return p.s.SeekTo(pos, p.now)
				})
			},
			"OpenUri": func(string) *dbus.Error {
				return dbus.NewError("org.freedesktop.DBus.Error.NotSupported", []any{"the player opens no URIs"})
			},
		},
		propsIface: {
			"Get": func(iface, name string) (dbus.Variant, *dbus.Error) {
				all := props(iface)
				if all == nil {
					return dbus.Variant{}, unknown(iface)
				}
				v, ok := all[name]
				if !ok {
					return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.UnknownProperty", []any{"no property " + name})
				}
				return v, nil
			},
			"GetAll": func(iface string) (map[string]dbus.Variant, *dbus.Error) {
				all := props(iface)
				if all == nil {
					return nil, unknown(iface)
				}
				return all, nil
			},
			"Set": func(iface, name string, v dbus.Variant) *dbus.Error {
				e, ok := setEvent(name, v.Value())
				if iface != mprisPlayer || !ok || !m.snapshot().s.Can(e.Action) {
					return dbus.NewError("org.freedesktop.DBus.Error.PropertyReadOnly", []any{name + " is read-only, or does not take this value"})
				}
				return m.send(func(mediaSnapshot) (platform.MediaSessionEvent, bool) { return e, true })
			},
		},
	}
	for _, iface := range slices.Sorted(maps.Keys(tables)) {
		if err := m.conn.ExportMethodTable(tables[iface], mprisPath, iface); err != nil {
			return err
		}
	}
	return exportIntrospection(m.conn, mprisPath, mprisIntrospection)
}

const mprisIntrospection = `<!DOCTYPE node PUBLIC "-//freedesktop//DTD D-BUS Object Introspection 1.0//EN" "http://www.freedesktop.org/standards/dbus/1.0/introspect.dtd">
<node>
 <interface name="org.mpris.MediaPlayer2">
  <method name="Raise"/>
  <method name="Quit"/>
  <property name="CanQuit" type="b" access="read"/>
  <property name="CanRaise" type="b" access="read"/>
  <property name="HasTrackList" type="b" access="read"/>
  <property name="Identity" type="s" access="read"/>
  <property name="DesktopEntry" type="s" access="read"/>
  <property name="SupportedUriSchemes" type="as" access="read"/>
  <property name="SupportedMimeTypes" type="as" access="read"/>
 </interface>
 <interface name="org.mpris.MediaPlayer2.Player">
  <method name="Next"/>
  <method name="Previous"/>
  <method name="Pause"/>
  <method name="PlayPause"/>
  <method name="Stop"/>
  <method name="Play"/>
  <method name="Seek"><arg name="Offset" type="x" direction="in"/></method>
  <method name="SetPosition"><arg name="TrackId" type="o" direction="in"/><arg name="Position" type="x" direction="in"/></method>
  <method name="OpenUri"><arg name="Uri" type="s" direction="in"/></method>
  <signal name="Seeked"><arg name="Position" type="x"/></signal>
  <property name="PlaybackStatus" type="s" access="read"/>
  <property name="Rate" type="d" access="read"/>
  <property name="MinimumRate" type="d" access="read"/>
  <property name="MaximumRate" type="d" access="read"/>
  <property name="Metadata" type="a{sv}" access="read"/>
  <property name="Volume" type="d" access="readwrite"/>
  <property name="Shuffle" type="b" access="readwrite"/>
  <property name="LoopStatus" type="s" access="readwrite"/>
  <property name="Position" type="x" access="read"><annotation name="org.freedesktop.DBus.Property.EmitsChangedSignal" value="false"/></property>
  <property name="CanGoNext" type="b" access="read"/>
  <property name="CanGoPrevious" type="b" access="read"/>
  <property name="CanPlay" type="b" access="read"/>
  <property name="CanPause" type="b" access="read"/>
  <property name="CanSeek" type="b" access="read"/>
  <property name="CanControl" type="b" access="read"><annotation name="org.freedesktop.DBus.Property.EmitsChangedSignal" value="false"/></property>
 </interface>
 <interface name="org.freedesktop.DBus.Properties">
  <method name="Get"><arg name="interface" type="s" direction="in"/><arg name="name" type="s" direction="in"/><arg name="value" type="v" direction="out"/></method>
  <method name="GetAll"><arg name="interface" type="s" direction="in"/><arg name="properties" type="a{sv}" direction="out"/></method>
  <method name="Set"><arg name="interface" type="s" direction="in"/><arg name="name" type="s" direction="in"/><arg name="value" type="v" direction="in"/></method>
  <signal name="PropertiesChanged"><arg name="interface" type="s"/><arg name="changed" type="a{sv}"/><arg name="invalidated" type="as"/></signal>
 </interface>
 <interface name="org.freedesktop.DBus.Introspectable">
  <method name="Introspect"><arg name="data" type="s" direction="out"/></method>
 </interface>
</node>`
