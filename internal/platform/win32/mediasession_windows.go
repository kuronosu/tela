package win32

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// Media session (platform contract v20, ADR-340): the System Media
// Transport Controls, WinRT over the toasts' plumbing (toast_windows.go).
//
//   - Window. A desktop app has the controls of a window, which the
//     interop factory's GetForWindow gives: the backend's hidden top-level
//     one (trayWindow), as Chromium's and Firefox's are of a hidden window
//     of theirs, so that the session outlives any window of the app. A
//     message-only window has none.
//   - App. Windows names the player after the process's AppUserModelID
//     (SetAppID); an app with no Start menu shortcut or package of that ID
//     shows as unknown, or under the ID.
//   - Threads. The handlers are agile and called on WinRT's threads: they
//     read the arguments and push to the inbox, and the UI thread makes
//     the event.
//   - Position. Windows counts on from the last timeline by itself
//     (GlobalSystemMediaTransportControlsSession gives the time it was
//     set), so it is sent at a change only. The timeline can be dragged
//     when the position event has a handler, which is there while the app
//     can seek. The shuffle and repeat controls are offered the same way,
//     by the handlers of their events.
//   - Rate. put_PlaybackRate takes a double, which Go's syscalls pass in a
//     register on amd64 and on the stack on 386, and cannot on ARM64: the
//     rate stays at 1 there.
//   - Errors. Windows before 10 and Wine have no controls for a window:
//     ErrUnsupported.
//
// The loop reaches this code through the two functions of desktopState, so
// that the linker leaves it out of an app that never sets a session.

// wmTelaMedia is posted to the message-only window when a handler queued a
// request.
const wmTelaMedia = 0x8000 + 0x44

// Vtable indices (windows.media.h); the buttons' are in mediaButtons.
const (
	vtInteropGetForWindow = 6 + 0 // ISystemMediaTransportControlsInterop

	vtControlsPutPlaybackStatus   = 6 + 1 // ISystemMediaTransportControls
	vtControlsDisplayUpdater      = 6 + 2
	vtControlsPutIsEnabled        = 6 + 5
	vtControlsAddButtonPressed    = 6 + 26
	vtControlsRemoveButtonPressed = 6 + 27

	vtControls2PutRepeatMode   = 6 + 1 // ISystemMediaTransportControls2
	vtControls2PutShuffle      = 6 + 3
	vtControls2PutPlaybackRate = 6 + 5
	vtControls2UpdateTimeline  = 6 + 6
	vtControls2AddPosition     = 6 + 7
	vtControls2RemovePosition  = 6 + 8
	vtControls2AddShuffle      = 6 + 11
	vtControls2RemoveShuffle   = 6 + 12
	vtControls2AddRepeat       = 6 + 13
	vtControls2RemoveRepeat    = 6 + 14

	vtUpdaterPutType         = 6 + 1 // ISystemMediaTransportControlsDisplayUpdater
	vtUpdaterPutThumbnail    = 6 + 5
	vtUpdaterMusicProperties = 6 + 6
	vtUpdaterClearAll        = 6 + 10
	vtUpdaterUpdate          = 6 + 11

	vtMusicPutTitle       = 6 + 1 // IMusicDisplayProperties
	vtMusicPutArtist      = 6 + 5
	vtMusic2PutAlbumTitle = 6 + 1 // IMusicDisplayProperties2

	vtTimelinePutEndTime     = 6 + 3 // the timeline's properties; the start and MinSeekTime are 0
	vtTimelinePutMaxSeekTime = 6 + 7
	vtTimelinePutPosition    = 6 + 9

	vtMediaArgsValue = 6 + 0 // get_Button, get_RequestedPlaybackPosition, get_RequestedShuffleEnabled, get_RequestedAutoRepeatMode

	vtStreamRefCreateFromStream = 6 + 2 // IRandomAccessStreamReferenceStatics

	mediaPlaybackTypeMusic = 1
)

// mediaControls is the app's session in Windows, on the UI thread.
type mediaControls struct {
	b        *Backend
	s        *platform.MediaSession // what Windows has; nil before the first update
	controls comObject              // ISystemMediaTransportControls
	extra    comObject              // ISystemMediaTransportControls2
	updater  comObject              // its display updater
	inbox    uiInbox[mediaRequest]
	button   mediaHandler
	position mediaHandler
	shuffle  mediaHandler
	repeat   mediaHandler
	err      error // the first error of an update
}

// mediaRequest is what the controls ask for: a button, a position in 100 ns
// units when seek is set, or a mode, MediaSetShuffle or MediaSetRepeat, with
// its value in Windows.
type mediaRequest struct {
	button   int32
	seek     bool
	position int64
	mode     platform.MediaAction
	value    int32
}

// mediaRepeatMode is the MediaPlaybackAutoRepeatMode of each MediaRepeat.
var mediaRepeatMode = [...]int32{platform.MediaRepeatOff: 0, platform.MediaRepeatOne: 1, platform.MediaRepeatAll: 2}

// mediaHandler is a delegate added to an event.
type mediaHandler struct {
	server *comServer
	token  int64
}

// SetMediaSession shows s in the system's media controls, updates it, or
// takes it away.
func (d desktop) SetMediaSession(s *platform.MediaSession) error {
	platform.CheckMediaSession(s)
	desk := &d.b.desk
	switch {
	case s == nil:
		if desk.mediaEnd != nil {
			desk.mediaEnd()
		}
		return nil
	case d.b.closed:
		return errClosed
	case desk.mediaErr != nil:
		return desk.mediaErr
	}
	if desk.media == nil {
		m, err := d.b.openMedia()
		if err != nil {
			desk.mediaErr = fmt.Errorf("win32: SetMediaSession: %w: %w", err, platform.ErrUnsupported)
			return desk.mediaErr
		}
		desk.media, desk.mediaRequests, desk.mediaEnd = m, m.requests, m.end
	}
	c := *s
	return desk.media.update(&c)
}

// openMedia gets the controls of the hidden window, with nothing on them.
func (b *Backend) openMedia() (_ *mediaControls, err error) {
	if windowsBuild() < 10240 {
		return nil, fmt.Errorf("the media controls need Windows 10")
	}
	hwnd, err := b.trayWindow()
	if err != nil {
		return nil, err
	}
	if err := b.desk.joinWinRT(); err != nil {
		return nil, err
	}
	m := &mediaControls{b: b}
	m.inbox.hwnd, m.inbox.msg = b.msgHwnd, wmTelaMedia
	defer func() {
		if err != nil {
			m.end()
		}
	}()
	iid := guidOf(iidStrMediaControlsInterop)
	interop, err := activationFactory(mediaControlsRuntimeClass, &iid)
	if err != nil {
		return nil, err
	}
	defer interop.release()
	iid = guidOf(iidStrMediaControls)
	if hr := interop.call(vtInteropGetForWindow, hwnd, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&m.controls))); hr < 0 || m.controls == 0 {
		return nil, hresultError("SystemMediaTransportControls.GetForWindow", hr)
	}
	iid = guidOf(iidStrMediaControls2)
	var hr int32
	if m.extra, hr = m.controls.query(&iid); hr < 0 {
		return nil, hresultError("ISystemMediaTransportControls2", hr)
	}
	if hr := m.controls.call(vtControlsDisplayUpdater, uintptr(unsafe.Pointer(&m.updater))); hr < 0 || m.updater == 0 {
		return nil, hresultError("DisplayUpdater", hr)
	}
	if hr := m.button.add(m, m.controls, vtControlsAddButtonPressed, iidStrMediaButtonHandler); hr < 0 {
		return nil, hresultError("ButtonPressed", hr)
	}
	return m, nil
}

// end takes the session away and releases the controls.
func (m *mediaControls) end() {
	m.inbox.close()
	m.button.remove(m.controls, vtControlsRemoveButtonPressed)
	m.position.remove(m.extra, vtControls2RemovePosition)
	m.shuffle.remove(m.extra, vtControls2RemoveShuffle)
	m.repeat.remove(m.extra, vtControls2RemoveRepeat)
	if m.updater != 0 {
		m.updater.call(vtUpdaterClearAll)
		m.updater.call(vtUpdaterUpdate)
	}
	if m.controls != 0 {
		m.controls.call(vtControlsPutPlaybackStatus, 0) // Closed
		m.controls.call(vtControlsPutIsEnabled, 0)
	}
	m.updater.release()
	m.extra.release()
	m.controls.release()
	procRoUninitialize.Call()
	if d := &m.b.desk; d.media == m {
		d.media, d.mediaRequests, d.mediaEnd = nil, nil, nil
	}
}

// do keeps the first error of an update.
func (m *mediaControls) do(what string, hr int32) {
	if hr < 0 && m.err == nil {
		m.err = fmt.Errorf("win32: SetMediaSession: %w", hresultError(what, hr))
	}
}

// update sends what changed in s.
func (m *mediaControls) update(s *platform.MediaSession) error {
	now := m.b.Now()
	c := s.Changes(m.s, now)
	if c == 0 {
		return nil // keeping m.s, so that a slow drift ends as a jump
	}
	first := m.s == nil
	m.s, m.err = s, nil
	if c&platform.MediaActions != 0 {
		for _, b := range mediaButtons {
			var on uintptr
			if s.Can(b.can) {
				on = 1
			}
			m.do("enabling a button", m.controls.call(b.vtPut, on))
		}
		for _, o := range []struct {
			h           *mediaHandler
			can         platform.MediaAction
			event       string
			add, remove int
			iid         string
		}{
			{&m.position, platform.MediaSeekTo | platform.MediaSeekForward | platform.MediaSeekBackward,
				"PlaybackPositionChangeRequested", vtControls2AddPosition, vtControls2RemovePosition, iidStrMediaPositionHandler},
			{&m.shuffle, platform.MediaSetShuffle, "ShuffleEnabledChangeRequested", vtControls2AddShuffle, vtControls2RemoveShuffle, iidStrMediaShuffleHandler},
			{&m.repeat, platform.MediaSetRepeat, "AutoRepeatModeChangeRequested", vtControls2AddRepeat, vtControls2RemoveRepeat, iidStrMediaRepeatHandler},
		} {
			if !s.Can(o.can) {
				o.h.remove(m.extra, o.remove)
			} else if o.h.server == nil {
				m.do(o.event, o.h.add(m, m.extra, o.add, o.iid))
			}
		}
	}
	if c&platform.MediaModes != 0 {
		var shuffle uintptr
		if s.Shuffle {
			shuffle = 1
		}
		m.do("ShuffleEnabled", m.extra.call(vtControls2PutShuffle, shuffle))
		m.do("AutoRepeatMode", m.extra.call(vtControls2PutRepeatMode, uintptr(mediaRepeatMode[s.Repeat])))
	}
	if c&(platform.MediaTrack|platform.MediaArtwork) != 0 {
		m.display(s, c&platform.MediaArtwork != 0)
	}
	if c&platform.MediaStateChange != 0 {
		m.do("PlaybackStatus", m.controls.call(vtControlsPutPlaybackStatus, mediaPlaybackStatus[s.State]))
	}
	if c&platform.MediaRate != 0 && runtime.GOARCH != "arm64" {
		m.do("PlaybackRate", m.extra.call(vtControls2PutPlaybackRate, tokenArgs(int64(math.Float64bits(s.Speed())))...))
	}
	if c&(platform.MediaTrack|platform.MediaStateChange|platform.MediaDuration|platform.MediaJump|platform.MediaRate|platform.MediaActions) != 0 {
		m.timeline(s, now)
	}
	if first {
		m.do("IsEnabled", m.controls.call(vtControlsPutIsEnabled, 1))
	}
	return m.err
}

// display sends the texts and, when it changed, the artwork.
func (m *mediaControls) display(s *platform.MediaSession, artwork bool) {
	m.do("Type", m.updater.call(vtUpdaterPutType, mediaPlaybackTypeMusic)) // what MusicProperties needs
	var p comObject
	if hr := m.updater.call(vtUpdaterMusicProperties, uintptr(unsafe.Pointer(&p))); hr < 0 || p == 0 {
		m.do("MusicProperties", hr)
		return
	}
	setHStringProperty(p, vtMusicPutTitle, s.Title)
	setHStringProperty(p, vtMusicPutArtist, s.Artist)
	iid := guidOf(iidStrMusicProperties2)
	if p2, hr := p.query(&iid); hr >= 0 {
		setHStringProperty(p2, vtMusic2PutAlbumTitle, s.Album)
		p2.release()
	}
	p.release()
	if artwork {
		ref, err := streamReference(s.Artwork)
		if err != nil && m.err == nil {
			m.err = fmt.Errorf("win32: SetMediaSession: the artwork: %w", err)
		}
		m.do("Thumbnail", m.updater.call(vtUpdaterPutThumbnail, uintptr(ref)))
		ref.release()
	}
	m.do("Update", m.updater.call(vtUpdaterUpdate))
}

// timeline sends the duration and the position; an unknown duration is a
// timeline of no length, which Windows does not show.
func (m *mediaControls) timeline(s *platform.MediaSession, now time.Duration) {
	inst, err := activateInstance(mediaTimelineRuntimeClass)
	if err != nil {
		m.err = err
		return
	}
	defer inst.release()
	iid := guidOf(iidStrMediaTimeline)
	p, hr := inst.query(&iid)
	if hr < 0 {
		m.do("the timeline", hr)
		return
	}
	defer p.release()
	put := func(vt int, d time.Duration) { p.call(vt, tokenArgs(int64(d/100))...) } // a TimeSpan counts 100 ns
	put(vtTimelinePutEndTime, s.Duration)
	if s.Duration > 0 {
		if m.position.server != nil {
			put(vtTimelinePutMaxSeekTime, s.Duration)
		}
		put(vtTimelinePutPosition, s.PositionAt(now))
	}
	m.do("UpdateTimelineProperties", m.extra.call(vtControls2UpdateTimeline, uintptr(p)))
}

// requests turns what the handlers queued into events.
func (m *mediaControls) requests() {
	for _, r := range m.inbox.take() {
		if e, ok := m.event(r); ok {
			m.b.enqueue(nil, e)
			m.b.notify()
		}
	}
}

func (m *mediaControls) event(r mediaRequest) (platform.MediaSessionEvent, bool) {
	if m.s == nil {
		return platform.MediaSessionEvent{}, false
	}
	if r.seek {
		return m.s.SeekTo(time.Duration(min(max(r.position, 0), math.MaxInt64/100))*100, m.b.Now())
	}
	if r.mode != 0 {
		e, ok := m.s.Event(r.mode)
		if r.mode == platform.MediaSetShuffle {
			e.Shuffle = r.value != 0
			return e, ok
		}
		i := slices.Index(mediaRepeatMode[:], r.value)
		e.Repeat = platform.MediaRepeat(max(i, 0))
		return e, ok && i >= 0
	}
	for _, b := range mediaButtons {
		if b.button == r.button {
			return m.s.Event(b.action)
		}
	}
	return platform.MediaSessionEvent{}, false
}

// --- the handlers ---

var mediaHandlerVtbl = struct {
	sync.Once
	fns [4]uintptr // IUnknown + Invoke
}{}

// add adds a handler of m to the event whose add_ method is vt.
func (h *mediaHandler) add(m *mediaControls, o comObject, vt int, iid string) int32 {
	mediaHandlerVtbl.Do(func() {
		mediaHandlerVtbl.fns = [4]uintptr{
			syscall.NewCallback(comQueryInterface),
			syscall.NewCallback(comAddRef),
			syscall.NewCallback(comRelease),
			syscall.NewCallback(mediaInvoke),
		}
	})
	h.server = newComServer(&mediaHandlerVtbl.fns[0], []guid{guidOf(iid), iidAgileObject}, m, nil)
	hr := o.call(vt, h.server.ptr(), uintptr(unsafe.Pointer(&h.token)))
	if hr < 0 {
		h.server.release()
		h.server = nil
	}
	return hr
}

func (h *mediaHandler) remove(o comObject, vt int) {
	if h.server != nil {
		o.call(vt, tokenArgs(h.token)...)
		h.server.release()
		h.server = nil
	}
}

// mediaInvoke is ITypedEventHandler::Invoke(sender, args) of every event,
// on any thread. args is an IInspectable: the interface it answers says
// which event it is.
func mediaInvoke(this, sender, args uintptr) uintptr {
	s := comServerOf(this)
	if s == nil || args == 0 {
		return sOK
	}
	m := s.impl.(*mediaControls)
	iid := guidOf(iidStrMediaButtonArgs)
	if a, hr := comObject(args).query(&iid); hr >= 0 {
		var r mediaRequest
		if a.call(vtMediaArgsValue, uintptr(unsafe.Pointer(&r.button))) >= 0 {
			m.inbox.push(r)
		}
		a.release()
		return sOK
	}
	iid = guidOf(iidStrMediaPositionArgs)
	if a, hr := comObject(args).query(&iid); hr >= 0 {
		r := mediaRequest{seek: true}
		if a.call(vtMediaArgsValue, uintptr(unsafe.Pointer(&r.position))) >= 0 {
			m.inbox.push(r)
		}
		a.release()
		return sOK
	}
	iid = guidOf(iidStrMediaShuffleArgs)
	if a, hr := comObject(args).query(&iid); hr >= 0 {
		var on byte // a WinRT boolean
		if a.call(vtMediaArgsValue, uintptr(unsafe.Pointer(&on))) >= 0 {
			m.inbox.push(mediaRequest{mode: platform.MediaSetShuffle, value: int32(on)})
		}
		a.release()
		return sOK
	}
	iid = guidOf(iidStrMediaRepeatArgs)
	if a, hr := comObject(args).query(&iid); hr >= 0 {
		r := mediaRequest{mode: platform.MediaSetRepeat}
		if a.call(vtMediaArgsValue, uintptr(unsafe.Pointer(&r.value))) >= 0 {
			m.inbox.push(r)
		}
		a.release()
	}
	return sOK
}

// streamReference returns an IRandomAccessStreamReference of p, held in
// memory, which the caller releases; 0 for an empty one.
func streamReference(p []byte) (comObject, error) {
	if len(p) == 0 {
		return 0, nil
	}
	mem, err := globalFromBytes(p)
	if err != nil {
		return 0, err
	}
	var stream, random, ref comObject
	const deleteOnRelease = 1
	r, _, _ := ole32.NewProc("CreateStreamOnHGlobal").Call(mem, deleteOnRelease, uintptr(unsafe.Pointer(&stream)))
	if hr := int32(uint32(r)); hr < 0 {
		procGlobalFree.Call(mem)
		return 0, hresultError("CreateStreamOnHGlobal", hr)
	}
	defer stream.release()
	create := shcore.NewProc("CreateRandomAccessStreamOverStream")
	if !available(create) {
		return 0, platform.ErrUnsupported
	}
	iid := guidOf(iidStrRandomAccessStream)
	const bsosDefault = 0
	r, _, _ = create.Call(uintptr(stream), bsosDefault, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&random)))
	if hr := int32(uint32(r)); hr < 0 {
		return 0, hresultError("CreateRandomAccessStreamOverStream", hr)
	}
	defer random.release()
	iid = guidOf(iidStrRandomAccessStreamRefNew)
	statics, err := activationFactory(randomAccessStreamRefRuntClass, &iid)
	if err != nil {
		return 0, err
	}
	defer statics.release()
	if hr := statics.call(vtStreamRefCreateFromStream, uintptr(random), uintptr(unsafe.Pointer(&ref))); hr < 0 {
		return 0, hresultError("RandomAccessStreamReference.CreateFromStream", hr)
	}
	return ref, nil
}
