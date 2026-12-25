package main

import (
	"embed"
	"errors"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/kuronosu/tela/audio"
	"github.com/kuronosu/tela/video"
	_ "github.com/kuronosu/tela/video/codecs" // VP8, VP9 and AV1: the files of the user's can be any
)

// The music is six short pieces of our own, made by gen/ and embedded in four
// formats, so that the example plays them all: Opus, Ogg Vorbis, MP3 and FLAC.
// Their titles and artists are in their tags. clips/ has one video, a twelve
// seconds' piece of one of them with a picture (gen/video.sh makes it).
//
//go:embed music clips
var music embed.FS

// Track is a song of the queue. A *Track is its identity: the queue holds
// pointers, which are comparable and stable.
type Track struct {
	// ID is unique in the queue.
	ID            int
	Title, Artist string
	// Length is how long it lasts, in seconds: 0 if it is not known.
	Length float64
	Source audio.Source
	// Video says that the file has a picture: it plays on a video.Player,
	// from VSource, and Source is empty.
	Video   bool
	VSource video.Source
	// Cover is the picture of the file, nil if it has none: the cover is then
	// a gradient.
	Cover []byte
	// Look is the gradient of its cover art.
	Look look

	artOnce sync.Once
	art     []byte
}

// bundled are the files of music/, in the order of the queue.
var bundled = []string{"midnight-drive.opus", "paper-planes.mp3", "slow-tide.flac",
	"golden-hour.ogg", "static-bloom.opus", "low-orbit.ogg"}

// bundledClips are the videos of clips/, which follow the music in the queue:
// their title, artist and length are known, as a video's tags are not read
// before it plays.
var bundledClips = []struct {
	file, title, artist string
	length              float64
}{
	{"golden-hour.webm", "Twelve Bars", "Aster & Pine", 12},
}

// bundledTracks reads the tags of the embedded pieces. It is cheap: a decoder
// reads the header, not the sound.
func bundledTracks() []*Track {
	var out []*Track
	for i, name := range bundled {
		t, _ := probe(audio.FS(music, path.Join("music", name)), name)
		t.ID, t.Look = i, looks[i%len(looks)]
		out = append(out, t)
	}
	for _, c := range bundledClips {
		i := len(out)
		out = append(out, &Track{ID: i, Look: looks[i%len(looks)], Video: true, VSource: video.FS(music, path.Join("clips", c.file)),
			Title: c.title, Artist: c.artist, Length: c.length})
	}
	return out
}

// probe makes a track of a source from what the file says about itself: its
// title, artist, cover and length. A file that cannot be opened is still a
// track, called by its name: it says why when it is played. The error is why
// it could not be opened.
func probe(src audio.Source, name string) (*Track, error) {
	t := &Track{Source: src, Title: strings.TrimSuffix(path.Base(name), path.Ext(name)), Artist: "Unknown artist"}
	d, err := audio.Open(src)
	if err != nil {
		return t, err
	}
	defer d.Close()
	tags := d.Tags()
	t.Title, t.Artist, t.Cover = first(tags.Title, t.Title), first(tags.Artist, t.Artist), tags.Cover
	t.Length = d.Duration()
	return t, nil
}

// probeFile makes a track of a file of the user's: music, or a video, by its
// name, since the audio package also plays the sound of an MP4 video, or because
// audio does not decode it. A video plays on a video.Player, which says why if
// its codec is not one that Tela plays. Its length is not known before it plays
// (see Learn).
func probeFile(p string) *Track {
	t, err := probe(audio.File(p), filepath.Base(p))
	if isVideo(p) || errors.Is(err, audio.ErrUnsupported) {
		return &Track{Video: true, VSource: video.File(p), Title: t.Title, Artist: "Video"}
	}
	return t
}

func isVideo(p string) bool {
	return slices.Contains([]string{".mp4", ".m4v", ".mov", ".mkv", ".webm", ".ivf"}, strings.ToLower(filepath.Ext(p)))
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
