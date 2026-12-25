package win32

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

func mediaTestSession(t *testing.T) platform.MediaSession {
	t.Helper()
	var art bytes.Buffer
	if err := png.Encode(&art, testIcon()[0]); err != nil {
		t.Fatal(err)
	}
	return platform.MediaSession{
		AppName: "Tela test", Title: "Canción de prueba", Artist: "An artist", Album: "An album", Artwork: art.Bytes(),
		State: platform.MediaPlaying, Duration: 3 * time.Minute, Position: 30 * time.Second, Rate: 1.5,
		Actions: platform.MediaPlay | platform.MediaPause | platform.MediaStop | platform.MediaNext | platform.MediaSeekTo | platform.MediaSetShuffle | platform.MediaSetRepeat,
		Repeat:  platform.MediaRepeatAll,
	}
}

// TestMediaSessionRequests sends the handlers requests as Windows would,
// with no controls.
func TestMediaSessionRequests(t *testing.T) {
	s := mediaTestSession(t)
	b, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		b.Quit()
		_ = b.Run(platform.HandlerFunc(func(platform.Window, platform.Event) {}))
	}()
	m := &mediaControls{b: b, s: &s}
	for _, tc := range []struct {
		r    mediaRequest
		want platform.MediaSessionEvent
		ok   bool
	}{
		{mediaRequest{button: 1}, platform.MediaSessionEvent{Action: platform.MediaPause}, true},
		{mediaRequest{button: 6}, platform.MediaSessionEvent{Action: platform.MediaNext}, true},
		{mediaRequest{button: 7}, platform.MediaSessionEvent{}, false},
		{mediaRequest{button: 3}, platform.MediaSessionEvent{}, false},
		{mediaRequest{seek: true, position: 600_000_000}, platform.MediaSessionEvent{Action: platform.MediaSeekTo, Position: time.Minute}, true},
		{mediaRequest{seek: true, position: 1 << 62}, platform.MediaSessionEvent{Action: platform.MediaSeekTo, Position: 3 * time.Minute}, true},
		{mediaRequest{seek: true, position: -5}, platform.MediaSessionEvent{Action: platform.MediaSeekTo}, true},
		{mediaRequest{mode: platform.MediaSetShuffle, value: 1}, platform.MediaSessionEvent{Action: platform.MediaSetShuffle, Shuffle: true}, true},
		{mediaRequest{mode: platform.MediaSetRepeat, value: 1}, platform.MediaSessionEvent{Action: platform.MediaSetRepeat, Repeat: platform.MediaRepeatOne}, true},
		{mediaRequest{mode: platform.MediaSetRepeat}, platform.MediaSessionEvent{Action: platform.MediaSetRepeat}, true},
		{mediaRequest{mode: platform.MediaSetRepeat, value: 7}, platform.MediaSessionEvent{}, false},
	} {
		if got, ok := m.event(tc.r); ok != tc.ok || ok && got != tc.want {
			t.Errorf("%+v gave %+v, %v, want %+v, %v", tc.r, got, ok, tc.want, tc.ok)
		}
	}
	m.s = nil
	if _, ok := m.event(mediaRequest{button: 1}); ok {
		t.Error("an ended session gave an event")
	}
}

// TestMediaSessionHandlers calls the handler of each event as Windows would.
func TestMediaSessionHandlers(t *testing.T) {
	for _, tc := range []struct {
		iid  string
		read func(comObject, *mediaRequest) int32
		arg  any
		want []mediaRequest
	}{
		{iidStrMediaButtonHandler, buttonAsked, int32(6), []mediaRequest{{button: 6}}},
		{iidStrMediaPositionHandler, positionAsked, int64(600_000_000), []mediaRequest{{seek: true, position: 600_000_000}}},
		{iidStrMediaShuffleHandler, shuffleAsked, byte(1), []mediaRequest{{mode: platform.MediaSetShuffle, value: 1}}},
		{iidStrMediaRepeatHandler, repeatAsked, int32(2), []mediaRequest{{mode: platform.MediaSetRepeat, value: 2}}},
		{iidStrMediaButtonHandler, buttonAsked, syscall.Errno(eNotImpl), nil},
	} {
		m := &mediaControls{}
		m.inbox.posted = true // there is no window to tell
		h, args := newDelegate(tc.iid, m.asked(tc.read), nil), newFakeObject(tc.arg)
		delegateInvoke(h.ptr(), 0, args.ptr())
		delegateInvoke(h.ptr(), 0, 0)
		if got := m.inbox.take(); !slices.Equal(got, tc.want) {
			t.Errorf("%v gave %+v, want %+v", tc.arg, got, tc.want)
		}
		if n := args.refs.Load(); n != 1 {
			t.Errorf("%v: the arguments have %d references, want 1", tc.arg, n)
		}
		h.release()
		args.release()
	}
}

// TestSetMediaSession sets a session and ends it: where there are no
// controls for a window (Wine), that is ErrUnsupported and nothing else.
// TestLiveMediaSession checks what Windows shows.
func TestSetMediaSession(t *testing.T) {
	s := mediaTestSession(t)
	b := liveBackend(t)
	for range 2 {
		err := b.Desktop().SetMediaSession(&s)
		t.Logf("SetMediaSession: %v", err)
		if err != nil && !errors.Is(err, platform.ErrUnsupported) {
			t.Errorf("SetMediaSession = %v, want nil or ErrUnsupported", err)
		}
	}
	if err := b.Desktop().SetMediaSession(nil); err != nil {
		t.Errorf("SetMediaSession(nil) = %v", err)
	}
}

// mediaReader is the other side of TestLiveMediaSession: it finds the
// session of the app ID in the system's session manager, as the volume
// flyout does, says what it has, and asks it for things. Each line of its
// output is a JSON object.
const mediaReader = `
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$asTask = ([System.WindowsRuntimeSystemExtensions].GetMethods() | ? { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation` + "`" + `1' })[0]
function Await($op, $type) { $t = $asTask.MakeGenericMethod($type).Invoke($null, @($op)); if (-not $t.Wait(5000)) { throw 'timeout' }; $t.Result }
[Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager, Windows.Media.Control, ContentType=WindowsRuntime] | Out-Null
[Windows.Storage.Streams.IRandomAccessStreamWithContentType, Windows.Storage.Streams, ContentType=WindowsRuntime] | Out-Null
[Windows.Storage.Streams.IInputStream, Windows.Storage.Streams, ContentType=WindowsRuntime] | Out-Null
[Windows.Media.MediaPlaybackAutoRepeatMode, Windows.Media, ContentType=WindowsRuntime] | Out-Null
$asStream = [System.IO.WindowsRuntimeStreamExtensions].GetMethod('AsStreamForRead', [type[]]@([Windows.Storage.Streams.IInputStream]))
$man = Await ([Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager]::RequestAsync()) ([Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager])
function Find { foreach ($s in $man.GetSessions()) { if ($s.SourceAppUserModelId -eq $env:TELA_MEDIA_APP) { return $s } } }
function Say($step) {
	$s = Find
	if (-not $s) { @{step=$step; gone=$true} | ConvertTo-Json -Compress; return }
	$p = Await ($s.TryGetMediaPropertiesAsync()) ([Windows.Media.Control.GlobalSystemMediaTransportControlsSessionMediaProperties])
	$i = $s.GetPlaybackInfo(); $c = $i.Controls; $t = $s.GetTimelineProperties()
	$sum = ''
	if ($p.Thumbnail) {
		$r = Await ($p.Thumbnail.OpenReadAsync()) ([Windows.Storage.Streams.IRandomAccessStreamWithContentType])
		$in = $asStream.Invoke($null, @($r))
		$m = New-Object IO.MemoryStream; $in.CopyTo($m)
		$sum = [BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($m.ToArray())).Replace('-', '').ToLower()
	}
	@{step=$step; title=$p.Title; artist=$p.Artist; album=$p.AlbumTitle; art=$sum; status="$($i.PlaybackStatus)"; rate=$i.PlaybackRate
	  start=$t.StartTime.TotalSeconds; end=$t.EndTime.TotalSeconds; max=$t.MaxSeekTime.TotalSeconds; position=$t.Position.TotalSeconds
	  play=$c.IsPlayEnabled; pause=$c.IsPauseEnabled; stop=$c.IsStopEnabled; next=$c.IsNextEnabled; previous=$c.IsPreviousEnabled
	  forward=$c.IsFastForwardEnabled; seek=$c.IsPlaybackPositionEnabled
	  shuffle=[bool]$i.IsShuffleActive; repeat="$($i.AutoRepeatMode)"; canshuffle=$c.IsShuffleEnabled; canrepeat=$c.IsRepeatEnabled} | ConvertTo-Json -Compress
}
for ($n = 0; $n -lt 50 -and -not (Find); $n++) { Start-Sleep -Milliseconds 100 }
Start-Sleep -Milliseconds 500
Say 'first'
$steps = [ordered]@{
	pause = { (Find).TryPauseAsync() }; play = { (Find).TryPlayAsync() }; next = { (Find).TrySkipNextAsync() }
	seek = { (Find).TryChangePlaybackPositionAsync([TimeSpan]::FromSeconds(90).Ticks) }
	shuffle = { (Find).TryChangeShuffleActiveAsync($true) }; repeat = { (Find).TryChangeAutoRepeatModeAsync([Windows.Media.MediaPlaybackAutoRepeatMode]::Track) }
	stop = { (Find).TryStopAsync() }
}
foreach ($k in $steps.Keys) {
	if (-not (Await (& $steps[$k]) ([bool]))) { @{step=$k; refused=$true} | ConvertTo-Json -Compress; continue }
	Start-Sleep -Milliseconds 700
	Say $k
}
`

// TestLiveMediaSession shows a session in the system's media controls for
// a few seconds, reads it back with the session manager and drives it
// from there: no key or focus is needed, and no sound plays.
func TestLiveMediaSession(t *testing.T) {
	requireLiveShell(t)
	const appID = "dev.telaui.tela-live-media"
	script := filepath.Join(t.TempDir(), "reader.ps1")
	if err := os.WriteFile(script, append([]byte("\xef\xbb\xbf"), mediaReader...), 0o600); err != nil {
		t.Fatal(err)
	}
	b := liveBackend(t)
	d := b.Desktop()
	d.SetAppID(appID)
	s := mediaTestSession(t)
	artSum := fmt.Sprintf("%x", sha256.Sum256(s.Artwork))

	set := func(p *platform.MediaSession) {
		if p != nil {
			p.At = b.Now()
		}
		if err := d.SetMediaSession(p); err != nil {
			t.Errorf("SetMediaSession: %v", err)
			b.Quit()
		}
	}
	var (
		started bool
		events  []platform.MediaSessionEvent
		out     []byte
		outErr  error
	)
	runLive(t, b, openWindow(t, b), func(w platform.Window, e platform.Event) {
		switch e := e.(type) {
		case platform.FrameEvent:
			presentSolid(t, w, color.RGBA{R: 255, G: 255, A: 255})
			if started {
				return
			}
			started = true
			set(&s)
			go func() {
				cmd := exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script)
				cmd.Env = append(os.Environ(), "TELA_MEDIA_APP="+appID)
				out, outErr = cmd.CombinedOutput()
				b.Quit()
			}()
		case platform.MediaSessionEvent:
			if w != nil {
				t.Errorf("%+v came with a window", e)
			}
			events = append(events, e)
			s.Position = s.PositionAt(b.Now())
			switch e.Action {
			case platform.MediaPause:
				s.State = platform.MediaPaused
			case platform.MediaPlay:
				s.State = platform.MediaPlaying
			case platform.MediaNext:
				s.Title, s.Artwork, s.Position = "The next one", nil, 0
				s.Actions |= platform.MediaPrevious
			case platform.MediaSeekTo:
				s.Position = e.Position
			case platform.MediaSetShuffle:
				s.Shuffle = e.Shuffle
			case platform.MediaSetRepeat:
				s.Repeat = e.Repeat
			case platform.MediaStop:
				set(nil)
				return
			}
			set(&s)
		}
	})
	t.Logf("the reader (%v):\n%s", outErr, out)
	t.Logf("events: %+v", events)
	if outErr != nil {
		t.Fatal("the reader failed")
	}

	type seen struct {
		Step, Title, Artist, Album, Art, Status                string
		Rate, End, Max, Position                               float64
		Play, Pause, Stop, Next, Previous, Forward, Seek, Gone bool
		Refused, Shuffle, CanShuffle, CanRepeat                bool
		Repeat                                                 string
	}
	got := map[string]seen{}
	for line := range strings.Lines(string(out)) {
		var v seen
		if json.Unmarshal([]byte(line), &v) == nil {
			got[v.Step] = v
		}
	}
	check := func(step string, want seen, position float64) {
		v := got[step]
		if d := v.Position - position; d < -1 || d > 5 {
			t.Errorf("%s: the position is %v s, want about %v", step, v.Position, position)
		}
		v.Position, want.Step = 0, step
		want.Play, want.Pause = want.Status == "Paused", want.Status == "Playing" // the manager offers one
		if v != want {
			t.Errorf("%s:\n got %+v\nwant %+v", step, v, want)
		}
	}
	want := seen{Title: "Canción de prueba", Artist: "An artist", Album: "An album", Art: artSum, Status: "Playing", Rate: 1.5,
		End: 180, Max: 180, Stop: true, Next: true, Seek: true, CanShuffle: true, CanRepeat: true, Repeat: "List"}
	check("first", want, 30)
	want.Status = "Paused"
	check("pause", want, 31)
	want.Status = "Playing"
	check("play", want, 31)
	want.Title, want.Art, want.Previous = "The next one", "", true
	check("next", want, 0)
	check("seek", want, 90)
	want.Shuffle = true
	check("shuffle", want, 90)
	want.Repeat = "Track"
	check("repeat", want, 90)
	if v := got["stop"]; !v.Gone {
		t.Errorf("after the end the session is still there: %+v", v)
	}
	asked := []platform.MediaAction{}
	for _, e := range events {
		asked = append(asked, e.Action)
		if e.Action == platform.MediaSeekTo && e.Position != 90*time.Second {
			t.Errorf("the seek asked for %v, want 1m30s", e.Position)
		}
	}
	if !slices.Equal(asked, []platform.MediaAction{platform.MediaPause, platform.MediaPlay, platform.MediaNext, platform.MediaSeekTo,
		platform.MediaSetShuffle, platform.MediaSetRepeat, platform.MediaStop}) {
		t.Errorf("the events were %v", asked)
	}
}
