package video

import "github.com/kuronosu/tela/audio"

// MediaSession is what the system shows of what an app plays, a video or a
// sound: that of package audio.
type MediaSession = audio.MediaSession

// RepeatMode is the Repeat of a [MediaSession].
type RepeatMode = audio.RepeatMode

const (
	// RepeatOff stops at the end of the list.
	RepeatOff = audio.RepeatOff
	// RepeatOne plays the same one again, with [Loop].
	RepeatOne = audio.RepeatOne
	// RepeatAll goes on with the start of the list.
	RepeatAll = audio.RepeatAll
)

// UseMediaSession puts what player plays in the system's media controls ("now
// playing"), and answers the media keys, for as long as the component is
// mounted and the player has a source:
//
//	func Clip(p ClipProps) tela.Node {
//	    v := video.UsePlayer(video.File(p.Path))
//	    video.UseMediaSession(v, video.MediaSession{Title: p.Title})
//	    ...
//	}
//
// It follows the rules of audio.UseMediaSession, and an app has one session for
// both: that of the player, of a sound or of a video, that was started last. An
// app that plays both can give the same MediaSession to the two hooks.
func UseMediaSession(player *Player, s MediaSession) {
	if player == nil {
		panic("video.UseMediaSession: the player is nil; pass that of video.UsePlayer, such as video.UseMediaSession(player, video.MediaSession{Title: \"Trailer\"})")
	}
	audio.UseMediaSession(player.sound, s)
}
