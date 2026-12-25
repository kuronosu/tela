package win32

import "github.com/kuronosu/tela/internal/platform"

// The pure half of the media session (mediasession_windows.go, ADR-340):
// the runtime classes, the interface IDs (windows.media.h, SDK
// 10.0.26100) and the buttons.

const (
	mediaControlsRuntimeClass      = "Windows.Media.SystemMediaTransportControls"
	mediaTimelineRuntimeClass      = "Windows.Media.SystemMediaTransportControlsTimelineProperties"
	mediaButtonArgsRuntimeClass    = "Windows.Media.SystemMediaTransportControlsButtonPressedEventArgs"
	mediaPositionArgsRuntimeClass  = "Windows.Media.PlaybackPositionChangeRequestedEventArgs"
	mediaShuffleArgsRuntimeClass   = "Windows.Media.ShuffleEnabledChangeRequestedEventArgs"
	mediaRepeatArgsRuntimeClass    = "Windows.Media.AutoRepeatModeChangeRequestedEventArgs"
	randomAccessStreamRefRuntClass = "Windows.Storage.Streams.RandomAccessStreamReference"

	iidStrMediaControlsInterop     = "ddb0472d-c911-4a1f-86d9-dc3d71a95f5a" // ISystemMediaTransportControlsInterop
	iidStrMediaControls            = "99fa3ff4-1742-42a6-902e-087d41f965ec" // ISystemMediaTransportControls
	iidStrMediaControls2           = "ea98d2f6-7f3c-4af2-a586-72889808efb1" // ISystemMediaTransportControls2
	iidStrMusicProperties2         = "00368462-97d3-44b9-b00f-008afcefaf18" // IMusicDisplayProperties2
	iidStrMediaTimeline            = "5125316a-c3a2-475b-8507-93534dc88f15" // ISystemMediaTransportControlsTimelineProperties
	iidStrMediaButtonArgs          = "b7f47116-a56f-4dc8-9e11-92031f4a87c2" // ISystemMediaTransportControlsButtonPressedEventArgs
	iidStrMediaPositionArgs        = "b4493f88-eb28-4961-9c14-335e44f3e125" // IPlaybackPositionChangeRequestedEventArgs
	iidStrMediaShuffleArgs         = "49b593fe-4fd0-4666-a314-c0e01940d302" // IShuffleEnabledChangeRequestedEventArgs
	iidStrMediaRepeatArgs          = "ea137efa-d852-438e-882b-c990109a78f4" // IAutoRepeatModeChangeRequestedEventArgs
	iidStrRandomAccessStream       = "905a0fe1-bc53-11df-8c49-001e4fc686da" // IRandomAccessStream
	iidStrRandomAccessStreamRefNew = "857309dc-3fbf-4e7d-986f-ef3b1a07a964" // IRandomAccessStreamReferenceStatics
	iidStrMediaButtonHandler       = "0557e996-7b23-5bae-aa81-ea0d671143a4" // TypedEventHandler<SystemMediaTransportControls, ...ButtonPressedEventArgs>
	iidStrMediaPositionHandler     = "44e34f15-bdc0-50a7-ace4-39e91fb753f1" // TypedEventHandler<SystemMediaTransportControls, PlaybackPositionChangeRequestedEventArgs>
	iidStrMediaShuffleHandler      = "17ecea80-27e4-5dae-abb4-c858ad1c5307" // TypedEventHandler<SystemMediaTransportControls, ShuffleEnabledChangeRequestedEventArgs>
	iidStrMediaRepeatHandler       = "a6214bde-02d5-55b3-ab0d-c6031be70da1" // TypedEventHandler<SystemMediaTransportControls, AutoRepeatModeChangeRequestedEventArgs>
)

// mediaPlaybackStatus is the MediaPlaybackStatus of each MediaState: the
// controls have no "none", which is "stopped" as in Chromium and Firefox.
var mediaPlaybackStatus = [...]uintptr{platform.MediaNone: 2, platform.MediaPaused: 4, platform.MediaPlaying: 3}

// mediaButtons are the buttons of the controls the contract has an action
// for: the SystemMediaTransportControlsButton, the put_ method (in
// ISystemMediaTransportControls) that enables it, the action it asks for
// and the ones that make it useful. The play/pause key presses Play or
// Pause, after the playback status.
var mediaButtons = [...]struct {
	button      int32
	vtPut       int
	action, can platform.MediaAction
}{
	{0, 13, platform.MediaPlay, platform.MediaPlay | platform.MediaToggle},
	{1, 17, platform.MediaPause, platform.MediaPause | platform.MediaToggle},
	{2, 15, platform.MediaStop, platform.MediaStop},
	{4, 21, platform.MediaSeekForward, platform.MediaSeekForward},
	{5, 23, platform.MediaSeekBackward, platform.MediaSeekBackward},
	{6, 27, platform.MediaNext, platform.MediaNext},
	{7, 25, platform.MediaPrevious, platform.MediaPrevious},
}
