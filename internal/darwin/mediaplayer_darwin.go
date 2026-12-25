//go:build darwin

package darwin

import (
	"sync"

	"github.com/ebitengine/purego/objc"
)

// The MediaPlayer framework, for the media session of the cocoa backend
// (platform contract v20, ADR-340). Its API exists on macOS since 10.12.2.

const frameworkMediaPlayer = "/System/Library/Frameworks/MediaPlayer.framework/MediaPlayer"

// MPNowPlayingPlaybackState values (MPNowPlayingInfoCenter.h).
const (
	MPNowPlayingPlaybackStatePlaying = 1
	MPNowPlayingPlaybackStatePaused  = 2
	MPNowPlayingPlaybackStateStopped = 3
)

// MPShuffleType and MPRepeatType values, NSIntegers (MPRemoteControlTypes.h).
const (
	MPShuffleTypeOff   = 0
	MPShuffleTypeItems = 1

	MPRepeatTypeOff = 0
	MPRepeatTypeOne = 1
	MPRepeatTypeAll = 2
)

// MPRemoteCommandHandlerStatusSuccess is what a command's handler returns
// (an NSInteger, MPRemoteCommand.h).
const MPRemoteCommandHandlerStatusSuccess = 0

// MediaPlayerKeys are the keys of MPNowPlayingInfoCenter's nowPlayingInfo
// (MPMediaItem.h, MPNowPlayingInfoCenter.h), NSString constants of the
// framework.
type MediaPlayerKeys struct {
	Title, Artist, AlbumTitle, Artwork         ID // MPMediaItemProperty...
	Duration                                   ID // MPMediaItemPropertyPlaybackDuration
	ElapsedTime, PlaybackRate, DefaultPlayRate ID // MPNowPlayingInfoProperty...
}

var (
	mpOnce sync.Once
	mpKeys MediaPlayerKeys
	mpErr  error
)

// LoadMediaPlayer opens the framework once and returns its keys; an error
// means macOS lacks it. Call it on the main thread, after Load.
func LoadMediaPlayer() (MediaPlayerKeys, error) {
	mpOnce.Do(func() {
		mpErr = loadOptional(frameworkMediaPlayer, func(lib uintptr) {
			for name, p := range map[string]*ID{
				"MPMediaItemPropertyTitle":                    &mpKeys.Title,
				"MPMediaItemPropertyArtist":                   &mpKeys.Artist,
				"MPMediaItemPropertyAlbumTitle":               &mpKeys.AlbumTitle,
				"MPMediaItemPropertyArtwork":                  &mpKeys.Artwork,
				"MPMediaItemPropertyPlaybackDuration":         &mpKeys.Duration,
				"MPNowPlayingInfoPropertyElapsedPlaybackTime": &mpKeys.ElapsedTime,
				"MPNowPlayingInfoPropertyPlaybackRate":        &mpKeys.PlaybackRate,
				"MPNowPlayingInfoPropertyDefaultPlaybackRate": &mpKeys.DefaultPlayRate,
			} {
				*p = ID(symbolValue(lib, name))
			}
			for _, class := range [...]string{"MPNowPlayingInfoCenter", "MPRemoteCommandCenter", "MPMediaItemArtwork"} {
				if objc.GetClass(class) == 0 {
					panic("no class " + class)
				}
			}
		})
	})
	return mpKeys, mpErr
}
