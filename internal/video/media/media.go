// Package media holds the types that the pieces of video share (ADR-341):
// what a container says about its tracks, the packets it gives, the frames
// a decoder returns and the registry of decoders. It imports only a leaf package
// of Tela's, so containers, decoders and the player stay apart.
package media

import (
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/orient"
)

// Codec names what a track holds.
type Codec int

// The codecs of ADR-341, and those of the audio tracks that a video file
// carries (decoded by internal/audio).
const (
	CodecUnknown Codec = iota
	VP8
	VP9
	AV1
	Opus
	Vorbis
	// H264 and HEVC have no decoder of Tela's: they play where the platform
	// decodes them (Platform): a browser (ADR-367), Windows and macOS (ADR-415), and
	// Linux with ffmpeg (ADR-416).
	H264
	HEVC
	// AAC has none either: the same decode it (internal/video/aac).
	AAC
)

func (c Codec) String() string {
	switch c {
	case VP8:
		return "VP8"
	case VP9:
		return "VP9"
	case AV1:
		return "AV1"
	case Opus:
		return "Opus"
	case Vorbis:
		return "Vorbis"
	case H264:
		return "H.264"
	case HEVC:
		return "H.265"
	case AAC:
		return "AAC"
	}
	return "unknown"
}

// Kind is what a track carries.
type Kind int

const (
	KindOther Kind = iota
	KindVideo
	KindAudio
	KindSubtitle
)

// Track describes one stream of a file.
type Track struct {
	// ID is the track's number in the file, the Track of its packets.
	ID   int
	Kind Kind
	// Codec is CodecUnknown, with CodecName set, for a codec Tela does not know
	// (MPEG-4 Visual, AC-3): the player says which it is.
	Codec     Codec
	CodecName string
	// Language is a BCP 47 tag or "" when the file does not say.
	Language string
	Default  bool

	// Video: the coded size in pixels, the display size when the file says it
	// (0 means Width and Height), and the nominal frame rate (0 when unknown
	// or variable).
	Width, Height               int
	DisplayWidth, DisplayHeight int
	FrameRate                   float64
	// Turn is how the frames are turned to be shown, as a phone writes what it
	// films upright. The sizes above, and the frames of a decoder, are before it.
	Turn orient.Turn

	// Audio: the sample rate and the number of channels.
	SampleRate int
	Channels   int
	// PreSkip is the number of samples of an Opus track to drop at its start.
	PreSkip int

	// CodecPrivate is what the decoder needs before the first packet: the
	// Matroska CodecPrivate, the MP4 sample entry's configuration box
	// (av1C, vpcC, avcC, hvcC, dOps) as it is, without its header, the
	// AudioSpecificConfig of an AAC track, or the three headers of a Vorbis
	// track as Xiph lacing.
	CodecPrivate []byte
	// Duration is the track's length, 0 when the file does not say.
	Duration time.Duration
}

// Hidden is the PTS of a packet of video that is only decoded: what the edits
// of a file cut.
// It is far from any time, and from the limits of the arithmetic with others.
const Hidden time.Duration = -1 << 62

// Packet is one coded access unit: a frame of video or a packet of audio.
type Packet struct {
	Track int
	// PTS is when it is shown, DTS when it is decoded; they differ only for
	// codecs that reorder frames. Both count from the start of the file. A PTS
	// of Hidden is a frame that others need and that is not shown.
	PTS, DTS time.Duration
	// Place is where it goes among the other frames of its track, shown or not, in the
	// order of the pictures: the PTS that it would have without the edits since the
	// last jump in the file, and after a jump, which is to a key frame, it may go back.
	// Only the containers of codecs that reorder frames set it (MP4, Matroska).
	Place time.Duration
	// Duration is how long it lasts, 0 when unknown.
	Duration time.Duration
	// Key is whether it can be decoded alone.
	Key  bool
	Data []byte
}

// Demuxer reads the packets of a container, in the order of the file.
type Demuxer interface {
	// Tracks lists the tracks of the file, in its order.
	Tracks() []Track
	// Duration is how long the file lasts, 0 when it does not say.
	Duration() time.Duration
	// ReadPacket returns the next packet of any track, and io.EOF at the end.
	// Its Data belongs to the caller.
	ReadPacket() (Packet, error)
	// Seek positions the demuxer at the last key frame of the video track at
	// or before t (at t for a file with no video), and the audio from there
	// on, so that ReadPacket returns what follows: the caller decodes forward
	// and drops what comes before t. It returns the time it reached.
	Seek(t time.Duration) (time.Duration, error)
	// Tags is what the file says about itself: "title" and the like, in
	// lowercase keys.
	Tags() map[string]string
	Close() error
}

// Selector is a Demuxer that can leave tracks out: it reads neither their
// packets nor, where the container allows it, the file past the last packet of
// the ones it has. Seek then looks for key frames only if the video track is one
// of them.
type Selector interface {
	// Select is called before the first packet.
	Select(ids ...int)
}

// Select leaves the other tracks of d out, if it can.
func Select(d Demuxer, ids ...int) {
	if s, ok := d.(Selector); ok {
		s.Select(ids...)
	}
}

// Errors of containers and decoders.
var (
	// ErrFormat is a file that is not what its format says, or is damaged.
	ErrFormat = errors.New("video: damaged or unsupported file")
	// ErrUnsupported is a codec or a feature Tela does not decode.
	ErrUnsupported = errors.New("video: unsupported")
	// ErrNoSeek is a source that cannot be sought (Seek needs an io.ReadSeeker).
	ErrNoSeek = errors.New("video: the source cannot be sought")
)

// Chroma is how the chroma samples of a Frame sit against the luma ones.
type Chroma int

// The chroma layouts of a Frame.
const (
	Chroma420  Chroma = iota // Cb and Cr at half the width and the height
	Chroma422                // half the width, the full height
	Chroma440                // the full width, half the height
	Chroma444                // the full size
	ChromaMono               // luma only
)

// Matrix is the matrix of the conversion from YCbCr to RGB, as the stream
// tells it (ITU-T H.273 matrix coefficients).
type Matrix int

const (
	MatrixUnspecified Matrix = iota
	MatrixBT601
	MatrixBT709
	MatrixBT2020
)

// Frame is a decoded picture in YCbCr: planes of 8-bit samples, or, above 8
// bits, of 16-bit samples in native endianness. Release gives its memory
// back to the decoder; nothing reads the frame after it.
type Frame struct {
	// Width and Height are the picture's size in luma samples, cropped.
	Width, Height int
	Chroma        Chroma
	// BitDepth is 8, 10 or 12.
	BitDepth int
	// Planes are Y, Cb and Cr (Cb and Cr nil for ChromaMono); Stride is the
	// distance between rows in bytes.
	Planes [3][]byte
	Stride [3]int
	Matrix Matrix
	// FullRange is whether the samples span the whole range of their depth
	// (JPEG style) instead of the studio range.
	FullRange bool
	// PTS is when the picture is shown, from the packet that made it.
	PTS time.Duration
	// Release may be nil.
	Release func()
}

// Done gives the frame's memory back.
func (f *Frame) Done() {
	if f != nil && f.Release != nil {
		f.Release()
		f.Release = nil
	}
}

// Decoder turns the packets of one video track into frames. It is not safe
// for concurrent use.
type Decoder interface {
	// Decode takes a packet and returns the frames that are ready, in the
	// order they are shown: none for a codec that holds frames back.
	Decode(p Packet) ([]Frame, error)
	// Flush returns the frames that the decoder holds back, at the end of the
	// stream.
	Flush() ([]Frame, error)
	// Reset forgets every frame and reference, for a seek: the next packet is
	// a key frame.
	Reset()
	Close() error
}

// NewDecoder makes the decoder of a track.
type NewDecoder func(Track) (Decoder, error)

var (
	mu       sync.RWMutex
	registry = map[Codec]NewDecoder{}
	leftOut  = map[Codec]bool{}
)

// Register adds the decoder of a codec; the packages video/vp8, video/vp9
// and video/av1 call it from init. A second registration of a codec panics.
func Register(c Codec, f NewDecoder) {
	mu.Lock()
	defer mu.Unlock()
	if _, ok := registry[c]; ok {
		panic(fmt.Sprintf("media: %v registered twice", c))
	}
	registry[c] = f
}

// Registered is whether the program has Tela's decoder of a codec.
func Registered(c Codec) bool {
	mu.RLock()
	defer mu.RUnlock()
	return registry[c] != nil
}

// LeftOut says that the app imports the decoder of a codec and that the
// program does not have it: one for a browser, without the build tag
// telacodecs (ADR-422). The packages of the codecs call it from init.
func LeftOut(c Codec) {
	mu.Lock()
	defer mu.Unlock()
	leftOut[c] = true
}

// ErrNotRegistered is a codec of Tela's whose decoder the program does not have.
// It names what it takes to have it: the import, and in a browser the build.
type ErrNotRegistered struct {
	Codec Codec
	// Browser is why the browser does not decode it either, "" elsewhere, and
	// LeftOut whether the app has the import.
	Browser string
	LeftOut bool
}

func (e ErrNotRegistered) Error() string {
	var pkg string
	switch e.Codec {
	case VP8:
		pkg = "video/vp8"
	case VP9:
		pkg = "video/vp9"
	case AV1:
		pkg = "video/av1"
	}
	if pkg == "" {
		return fmt.Sprintf("video: no decoder for %v", e.Codec)
	}
	add := fmt.Sprintf("import _ \"github.com/kuronosu/tela/%s\" (or video/codecs)", pkg)
	if e.Browser == "" {
		return fmt.Sprintf("video: no decoder for %v: %s", e.Codec, add)
	}
	build := "build it with tela build -web -codecs"
	if !e.LeftOut {
		build = add + " and " + build
	}
	return fmt.Sprintf("video: no decoder for %v: %s. Tela's own is not in this program: %s", e.Codec, e.Browser, build)
}

func (e ErrNotRegistered) Is(target error) bool { return target == ErrUnsupported }

// Source is what a container reads: a file or memory that can be sought.
type Source interface {
	io.Reader
	io.Seeker
}
