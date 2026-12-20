package main

import (
	"bytes"
	"embed"
	"errors"
	"image"
	"image/color"
	"image/png"
	"path"
	"path/filepath"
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

// look is a pair of colors for the gradient of a cover: Tailwind classes for
// the cover in the window, and the same colors for the picture that the system
// shows.
type look struct {
	From, To   string
	FromC, ToC color.RGBA
}

// The colors of the covers: Tailwind's violet-500 and fuchsia-600, and so on.
var looks = []look{
	{"from-violet-500", "to-fuchsia-600", rgb(0x8b5cf6), rgb(0xc026d3)},
	{"from-sky-400", "to-indigo-600", rgb(0x38bdf8), rgb(0x4f46e5)},
	{"from-teal-400", "to-emerald-700", rgb(0x2dd4bf), rgb(0x047857)},
	{"from-amber-400", "to-rose-600", rgb(0xfbbf24), rgb(0xe11d48)},
	{"from-rose-400", "to-purple-700", rgb(0xfb7185), rgb(0x7e22ce)},
	{"from-cyan-400", "to-slate-700", rgb(0x22d3ee), rgb(0x334155)},
}

func rgb(c uint32) color.RGBA { return color.RGBA{uint8(c >> 16), uint8(c >> 8), uint8(c), 255} }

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

// probeFile makes a track of a file of the user's: music, or a video. A
// container that the audio package does not decode (Matroska, WebM, MP4: it
// says ErrUnsupported) is a video, which plays on a video.Player; it shows its
// picture, and says why in the player if its codec is not one that Tela
// plays. A video's length is not known before it plays (see Learn).
func probeFile(p string) *Track {
	t, err := probe(audio.File(p), filepath.Base(p))
	if errors.Is(err, audio.ErrUnsupported) {
		return &Track{Video: true, VSource: video.File(p), Title: t.Title, Artist: "Video"}
	}
	return t
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Artwork is the picture that the system's media controls show: the file's
// cover, else the gradient of the cover art, drawn as a PNG.
func (t *Track) Artwork() []byte {
	if len(t.Cover) > 0 {
		return t.Cover // audio.MediaSession leaves out a type it cannot show
	}
	t.artOnce.Do(func() {
		const n = 256
		img := image.NewRGBA(image.Rect(0, 0, n, n))
		for y := range n {
			for x := range n {
				f := float64(x+y) / (2 * n)
				img.SetRGBA(x, y, mix(t.Look.FromC, t.Look.ToC, f))
			}
		}
		var b bytes.Buffer
		if png.Encode(&b, img) == nil {
			t.art = b.Bytes()
		}
	})
	return t.art
}

func mix(a, b color.RGBA, f float64) color.RGBA {
	m := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*f + .5) }
	return color.RGBA{m(a.R, b.R), m(a.G, b.G), m(a.B, b.B), 255}
}
