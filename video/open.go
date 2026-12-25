package video

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/container"
	"github.com/kuronosu/tela/internal/video/media"
)

// The errors of this package say what happened and to what; these are the
// ones to tell apart with errors.Is.
var (
	// ErrFormat: the data is not a video in a format this package reads
	// (WebM, Matroska, MP4, IVF), or is damaged.
	ErrFormat = media.ErrFormat
	// ErrUnsupported: the data is a video with a codec or a feature this
	// package does not have, such as H.264 where the system does not decode it, or
	// whose decoder the app did not import (video/vp8, video/vp9, video/av1,
	// or video/codecs for the three), or, in a browser that has none, a program
	// built without it (tela build -web -codecs).
	ErrUnsupported = media.ErrUnsupported
	// ErrNotSeekable: a [Stream] of a file that cannot be played without
	// going back, such as an MP4 whose index is at its end.
	ErrNotSeekable = media.ErrNoSeek
)

// sourceError is an error about a source: "video: <source>: <what>".
type sourceError struct {
	src string
	err error
}

func (e *sourceError) Error() string {
	return "video: " + e.src + ": " + strings.TrimPrefix(e.err.Error(), "video: ")
}

func (e *sourceError) Unwrap() error { return e.err }

// contents is what the player uses of a file: the video track, and the sound
// track it plays, each nil for none. why says why a sound track is not
// played, "" if none is left aside.
type contents struct {
	video, sound *media.Track
	why          string
}

// choose picks the tracks of a file: of each kind the default one, or the
// first. A video track of a codec that neither Tela nor the system decodes, or
// whose decoder the app did not import, is an error; a sound that neither
// decodes is left aside, and the video plays without it. It may block, not for
// the UI thread (media.Check).
func choose(tracks []media.Track) (contents, error) {
	var c contents
	var unplayed *media.Track
	var unplayedErr error
	for i := range tracks {
		t := &tracks[i]
		switch t.Kind {
		case media.KindVideo:
			if c.video == nil || t.Default && !c.video.Default {
				c.video = t
			}
		case media.KindAudio:
			if t.Codec != media.Opus && t.Codec != media.Vorbis {
				err := media.ErrUnsupported
				if t.Codec == media.AAC {
					err = aac.Check(*t)
				}
				if err != nil {
					if unplayed == nil {
						unplayed, unplayedErr = t, err
					}
					continue
				}
			}
			if c.sound == nil || t.Default && !c.sound.Default {
				c.sound = t
			}
		}
	}
	if v := c.video; v != nil {
		if err := media.Check(*v); err != nil {
			var missing media.ErrNotRegistered
			if errors.As(err, &missing) {
				return c, err
			}
			why := "Tela plays VP8, VP9 and AV1"
			var platform media.ErrPlatform
			if errors.As(err, &platform) {
				why = platform.Why
			}
			return c, fmt.Errorf("%w: %s is not supported: %s (convert it, as with ffmpeg -c:v libvpx-vp9 -c:a libopus out.webm)", ErrUnsupported, codecName(*v), why)
		}
	}
	if c.sound == nil && unplayed != nil {
		c.why = fmt.Sprintf("its sound is %s, which Tela does not decode (Opus and Vorbis it does)", codecName(*unplayed))
		var platform media.ErrPlatform
		if errors.As(unplayedErr, &platform) {
			c.why = fmt.Sprintf("its sound is %s: %s", codecName(*unplayed), platform.Why)
		}
	}
	if c.video == nil && c.sound == nil {
		if c.why != "" {
			return c, fmt.Errorf("%w: %s, and it has no video", ErrUnsupported, c.why)
		}
		return c, fmt.Errorf("%w: the file has no video and no sound", ErrFormat)
	}
	return c, nil
}

// codecName names the codec of a track for a message.
func codecName(t media.Track) string {
	if t.CodecName != "" {
		return t.CodecName
	}
	return t.Codec.String()
}

// openFile opens the container of the data of r, which it closes with the
// demuxer.
func openFile(r io.ReadCloser) (media.Demuxer, io.Closer, error) {
	var src media.Source
	if s, ok := r.(media.Source); ok {
		src = s
	} else {
		src = forward{r}
	}
	d, err := container.Open(src)
	if err != nil {
		r.Close()
		return nil, nil, err
	}
	return d, closers{d, r}, nil
}

// forward is the data of a stream, which cannot seek.
type forward struct{ io.Reader }

func (forward) Seek(int64, int) (int64, error) { return 0, errors.ErrUnsupported }

// closers closes a decoder or a demuxer, and what it reads.
type closers struct{ d, r io.Closer }

func (c closers) Close() error {
	err := c.d.Close()
	if e := c.r.Close(); err == nil {
		err = e
	}
	return err
}

// fromNow is the demuxer of a Live: its times count from its first packet, which
// may be anywhere in a stream that is joined in its middle.
type fromNow struct {
	media.Demuxer
	began bool
	from  time.Duration
}

func (d *fromNow) ReadPacket() (media.Packet, error) {
	p, err := d.Demuxer.ReadPacket()
	if err != nil {
		return p, err
	}
	if !d.began {
		d.began, d.from = true, max(p.DTS, 0)
	}
	if p.PTS != media.Hidden {
		p.PTS -= d.from
	}
	p.DTS -= d.from
	p.Place -= d.from
	return p, nil
}

// Duration is not that of what is left: 0, unknown.
func (d *fromNow) Duration() time.Duration { return 0 }

// feed takes the packets of the video of a stream, which the sound decoder
// reads, to the engine. Once no reel takes them (close), it drops them: the
// sound of a live stream goes on, and they would pile up.
type feed struct {
	track int
	poke  func()

	mu      sync.Mutex
	packets []media.Packet
	ended   bool
	closed  bool
}

func (f *feed) push(p media.Packet) {
	if p.Track != f.track {
		return
	}
	f.mu.Lock()
	closed := f.closed
	if !closed {
		f.packets = append(f.packets, p)
	}
	f.mu.Unlock()
	if !closed {
		f.poke()
	}
}

// close drops the packets, those there are and those that come: no reel
// takes them.
func (f *feed) close() {
	f.mu.Lock()
	f.closed, f.packets = true, nil
	f.mu.Unlock()
}

func (f *feed) end() {
	f.mu.Lock()
	f.ended = true
	f.mu.Unlock()
	f.poke()
}

// next returns the next packet; ok is false when there is none yet, and err is
// io.EOF at the end.
func (f *feed) next() (p media.Packet, ok bool, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.packets) == 0 {
		if f.ended {
			return p, false, io.EOF
		}
		return p, false, nil
	}
	p = f.packets[0]
	f.packets[0] = media.Packet{}
	f.packets = f.packets[1:]
	return p, true, nil
}
