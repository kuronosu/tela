package video

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/pcm"
	"github.com/kuronosu/tela/internal/video/media"
	_ "github.com/kuronosu/tela/video/av1"
	_ "github.com/kuronosu/tela/video/vp9"
)

// The ramps of testdata are 2 s of 64x48 at 10 frames per second whose luma
// tells the frame (16 + 10*n), and a beep of 1 kHz from 0.5 to 0.6 s and from
// 1.5 to 1.6 s, silence elsewhere:
//
//	V="color=c=black:s=64x48:r=10:d=2,format=yuv420p,geq=lum='16+10*N':cb=128:cr=128"
//	A="aevalsrc='if(between(mod(t\,1)\,0.5\,0.6)\,0.5*sin(2*PI*1000*t)\,0)':s=48000:d=2"
//	ffmpeg -f lavfi -i "$V" -f lavfi -i "$A" -c:v libvpx-vp9 -crf 4 -b:v 0 -g 10 -c:a libopus -b:a 32k ramp-vp9-opus.webm
//	ffmpeg -f lavfi -i "$V" -f lavfi -i "$A" -c:v libaom-av1 -crf 4 -cpu-used 8 -g 10 -c:a libopus -b:a 32k ramp-av1-opus.mp4
//	ffmpeg -f lavfi -i "$V" -f lavfi -i "$A" -c:v libvpx-vp9 -crf 4 -b:v 0 -g 10 -c:a libvorbis -q:a 2 ramp-vp9-vorbis.mkv
//	ffmpeg -f lavfi -i "$V" -f lavfi -i "$A" -c:v libvpx-vp9 -crf 4 -b:v 0 -g 10 -c:a aac -b:a 32k ramp-vp9-aac.mp4
//	ffmpeg -f lavfi -i "$V" -c:v libx264 -crf 30 -g 10 h264.mp4
var ramps = []string{"testdata/ramp-vp9-opus.webm", "testdata/ramp-av1-opus.mp4", "testdata/ramp-vp9-vorbis.mkv"}

// openSoundOf opens the sound of a file as the player does.
func openSoundOf(t *testing.T, path string) *sound {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	dmx, closer, err := openFile(f)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closer.Close() })
	c, err := choose(dmx.Tracks())
	if err != nil {
		t.Fatal(err)
	}
	s, err := newSound(context.Background(), dmx, c.sound, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// readAll reads a decoder to its end, in reads of odd sizes.
func readAll(t *testing.T, d pcm.Decoder) []float32 {
	t.Helper()
	var all []float32
	ch := d.Format().Channels
	buf := make([]float32, 777*ch)
	for {
		n, err := d.Read(buf)
		all = append(all, buf[:n*ch]...)
		if err == io.EOF {
			return all
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

// onsets returns the times at which the beeps start.
func onsets(s []float32, f pcm.Format) []time.Duration {
	var at []time.Duration
	quiet := 0
	for i := 0; i < len(s); i += f.Channels {
		if math.Abs(float64(s[i])) > 0.1 {
			if quiet > f.Rate/10 || len(at) == 0 && quiet == i/f.Channels {
				at = append(at, f.Duration(int64(i/f.Channels)))
			}
			quiet = 0
			continue
		}
		quiet++
	}
	return at
}

func within(got, want, tolerance time.Duration) bool {
	return got >= want-tolerance && got <= want+tolerance
}

func TestSoundOfContainers(t *testing.T) {
	for _, path := range ramps {
		t.Run(path, func(t *testing.T) {
			s := openSoundOf(t, path)
			f := s.Format()
			if f.Rate != 48000 && f.Rate != 44100 || f.Channels != 1 {
				t.Errorf("format %v", f)
			}
			all := readAll(t, s)
			n := int64(len(all) / f.Channels)
			if s.Length() >= 0 && n != s.Length() {
				t.Errorf("read %d frames, Length %d", n, s.Length())
			}
			if d := f.Duration(n); d < 2*time.Second || d > 2010*time.Millisecond {
				t.Errorf("lasts %v", d)
			}
			at := onsets(all, f)
			if len(at) != 2 || !within(at[0], 500*time.Millisecond, 3*time.Millisecond) || !within(at[1], 1500*time.Millisecond, 3*time.Millisecond) {
				t.Errorf("the beeps start at %v, want 0.5 s and 1.5 s", at)
			}

			// Exactly from a seek's place: the beep is 100 ms later.
			if err := s.SeekFrame(f.Frames(1400 * time.Millisecond)); err != nil {
				t.Fatal(err)
			}
			rest := readAll(t, s)
			if got := int64(len(rest) / f.Channels); got != n-f.Frames(1400*time.Millisecond) {
				t.Errorf("%d frames after the seek, want %d", got, n-f.Frames(1400*time.Millisecond))
			}
			if at := onsets(rest, f); len(at) != 1 || !within(at[0], 100*time.Millisecond, 3*time.Millisecond) {
				t.Errorf("after a seek to 1.4 s the beep starts at %v, want 0.1 s", at)
			}
			// What a seek gives is what reading from the start gives, but for
			// the codec's warm-up, and for where the file's times put it:
			// Matroska's are rounded to a millisecond.
			from := f.Frames(1450 * time.Millisecond)
			s.SeekFrame(from)
			again := readAll(t, s)
			if d := differ(again, all, from, f); d > 0.02 {
				t.Errorf("after a seek the samples differ by %v from those read from the start, 1 ms around", d)
			}
		})
	}
}

// differ is how much the samples of got, read from the frame from, differ at
// most from those of all, read from the start, where they match best within
// a millisecond.
func differ(got, all []float32, from int64, f pcm.Format) float64 {
	best := math.Inf(1)
	for shift := -f.Rate / 1000; shift <= f.Rate/1000; shift++ {
		var worst float64
		for i, v := range got {
			j := (int(from) + i/f.Channels + shift) * f.Channels
			if j >= 0 && j < len(all) {
				worst = max(worst, math.Abs(float64(v-all[j+i%f.Channels])))
			}
		}
		best = min(best, worst)
	}
	return best
}

// keyGrid is the demuxer of a file with a key frame every step: a seek goes
// to the last one at or before its time, and the packets of every track are
// read from there.
type keyGrid struct {
	media.Demuxer
	step, from time.Duration
}

func (k *keyGrid) Seek(t time.Duration) (time.Duration, error) {
	k.from = t / k.step * k.step
	if _, err := k.Demuxer.Seek(k.from); err != nil {
		return 0, err
	}
	return k.from, nil
}

func (k *keyGrid) ReadPacket() (media.Packet, error) {
	for {
		p, err := k.Demuxer.ReadPacket()
		if err != nil || p.PTS >= k.from {
			return p, err
		}
	}
}

// A seek gives the sound of its place wherever the demuxer lands before it:
// the first packet read primes the codec (Vorbis's gives nothing, and the
// next one overlaps with it), and decoding starts early enough for the packet
// before the one that has the place.
func TestSeekFromAnyKeyFrame(t *testing.T) {
	for _, path := range ramps {
		t.Run(path, func(t *testing.T) {
			s := openSoundOf(t, path)
			f := s.Format()
			all := readAll(t, s)
			s.dmx = &keyGrid{Demuxer: s.dmx, step: time.Millisecond}
			got := make([]float32, f.Frames(20*time.Millisecond)*int64(f.Channels))
			// In the first beep, from 0.5 to 0.6 s.
			for to := 500 * time.Millisecond; to < 580*time.Millisecond; to += 3 * time.Millisecond {
				from := f.Frames(to)
				if err := s.SeekFrame(from); err != nil {
					t.Fatal(err)
				}
				n, err := s.Read(got)
				if err != nil || n != len(got)/f.Channels {
					t.Fatalf("after a seek to %v: Read %d frames, %v", to, n, err)
				}
				if d := differ(got, all, from, f); d > 0.02 {
					zeros := 0
					for zeros < n && got[zeros*f.Channels] == 0 {
						zeros++
					}
					t.Errorf("after a seek to %v the samples differ by %v from those read from the start (%v of silence first)", to, d, f.Duration(int64(zeros)))
				}
			}
		})
	}
}

// reordered gives the packets of a list, in its order.
type reordered struct {
	media.Demuxer
	packets []media.Packet
}

func (r *reordered) ReadPacket() (media.Packet, error) {
	if len(r.packets) == 0 {
		return media.Packet{}, io.EOF
	}
	p := r.packets[0]
	r.packets = r.packets[1:]
	return p, nil
}

// packetsOf reads the packets of a ramp, times times one after the other: the
// video's and the sound's apart.
func packetsOf(t *testing.T, path string, times int) (dmx media.Demuxer, c contents, video, sound []media.Packet) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	dmx, closer, err := openFile(f)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closer.Close() })
	if c, err = choose(dmx.Tracks()); err != nil {
		t.Fatal(err)
	}
	for k := range times {
		if _, err := dmx.Seek(0); err != nil {
			t.Fatal(err)
		}
		for {
			p, err := dmx.ReadPacket()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			p.PTS += time.Duration(k) * 2 * time.Second
			if p.Track == c.video.ID {
				video = append(video, p)
			} else {
				sound = append(sound, p)
			}
		}
	}
	return dmx, c, video, sound
}

// The sound of a file that stores it far from its picture, as an MP4 may
// (the packets come in the order of their offsets): the picture of 3 s, then
// their sound, and so on, for 6 s (the ramp three times).
func TestSoundStoredApart(t *testing.T) {
	dmx, c, video, sound := packetsOf(t, ramps[0], 3)
	var order []media.Packet
	for _, end := range []time.Duration{3 * time.Second, 6 * time.Second} {
		for len(video) > 0 && video[0].PTS < end {
			order, video = append(order, video[0]), video[1:]
		}
		for len(sound) > 0 && sound[0].PTS < end {
			order, sound = append(order, sound[0]), sound[1:]
		}
	}
	track := *c.sound
	track.Duration = 6 * time.Second // as the file would say
	s, err := newSound(context.Background(), &reordered{dmx, order}, &track, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.length = s.frames(6 * time.Second)
	at := onsets(readAll(t, s), s.format)
	ok := len(at) == 6
	for k := 0; ok && k < 6; k++ {
		ok = within(at[k], time.Duration(k)*time.Second+500*time.Millisecond, 3*time.Millisecond)
	}
	if !ok {
		t.Errorf("the beeps start at %v, want 0.5 s, 1.5 s ... 5.5 s", at)
	}
}

// A file whose sound ends before its picture plays silence to its end,
// whether it says where its sound ends or not.
func TestSoundEndsBeforeThePicture(t *testing.T) {
	for _, stated := range []time.Duration{time.Second, 0} {
		dmx, c, video, sound := packetsOf(t, ramps[0], 1)
		var order []media.Packet
		for len(video) > 0 || len(sound) > 0 {
			if len(video) > 0 && (len(sound) == 0 || video[0].PTS <= sound[0].PTS) {
				order, video = append(order, video[0]), video[1:]
				continue
			}
			if sound[0].PTS < time.Second {
				order = append(order, sound[0])
			}
			sound = sound[1:]
		}
		track := *c.sound
		track.Duration = stated
		s, err := newSound(context.Background(), &reordered{dmx, order}, &track, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		all := readAll(t, s)
		if got := int64(len(all) / s.format.Channels); got != s.Length() {
			t.Errorf("stated %v: %d frames, want the %d of the file", stated, got, s.Length())
		}
		if at := onsets(all, s.format); len(at) != 1 || !within(at[0], 500*time.Millisecond, 3*time.Millisecond) {
			t.Errorf("stated %v: the beeps start at %v, want 0.5 s only", stated, at)
		}
	}
}

func TestSilentSound(t *testing.T) {
	f, err := os.Open("../internal/video/container/ivf/testdata/av1.ivf")
	if err != nil {
		t.Fatal(err)
	}
	dmx, closer, err := openFile(f)
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	s, err := newSound(context.Background(), dmx, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Nowhere() {
		t.Error("a video without sound plays somewhere")
	}
	all := readAll(t, s)
	if d := s.Format().Duration(int64(len(all))); d != 2*time.Second {
		t.Errorf("silence of %v, want the 2 s of the video", d)
	}
	for _, v := range all {
		if v != 0 {
			t.Fatal("the silence is not silent")
		}
	}
}

func TestChoose(t *testing.T) {
	vp8 := media.Track{ID: 1, Kind: media.KindVideo, Codec: media.VP8}
	vp9 := media.Track{ID: 1, Kind: media.KindVideo, Codec: media.VP9}
	av1 := media.Track{ID: 5, Kind: media.KindVideo, Codec: media.AV1, Default: true}
	h264 := media.Track{ID: 4, Kind: media.KindVideo, CodecName: "H.264"}
	aac := media.Track{ID: 2, Kind: media.KindAudio, CodecName: "AAC"}
	opus := media.Track{ID: 3, Kind: media.KindAudio, Codec: media.Opus}
	for _, c := range []struct {
		name         string
		tracks       []media.Track
		video, sound int // IDs, 0 for none
		why, err     string
		unsupported  bool
	}{
		{name: "both", tracks: []media.Track{vp9, opus}, video: 1, sound: 3},
		{name: "default video", tracks: []media.Track{vp9, av1}, video: 5},
		{name: "AAC", tracks: []media.Track{vp9, aac}, video: 1, why: "its sound is AAC, which Tela does not decode"},
		{name: "AAC and Opus", tracks: []media.Track{aac, vp9, opus}, video: 1, sound: 3},
		{name: "sound only", tracks: []media.Track{opus}, sound: 3},
		{name: "H.264", tracks: []media.Track{h264, opus}, err: "H.264 is not supported", unsupported: true},
		{name: "not imported", tracks: []media.Track{vp8}, err: `import _ "github.com/kuronosu/tela/video/vp8"`, unsupported: true},
		{name: "AAC alone", tracks: []media.Track{aac}, err: "AAC", unsupported: true},
		{name: "nothing", tracks: nil, err: "no video and no sound"},
	} {
		got, err := choose(c.tracks)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) || errors.Is(err, ErrUnsupported) != c.unsupported {
				t.Errorf("%s: error %v, want one with %q (unsupported %v)", c.name, err, c.err, c.unsupported)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		id := func(tr *media.Track) int {
			if tr == nil {
				return 0
			}
			return tr.ID
		}
		if id(got.video) != c.video || id(got.sound) != c.sound || !strings.HasPrefix(got.why, c.why) {
			t.Errorf("%s: video %d, sound %d, why %q; want %d, %d, %q", c.name, id(got.video), id(got.sound), got.why, c.video, c.sound, c.why)
		}
	}
}

// The sound of a file reads its own track only, and that of a stream all.
func TestSoundReadsItsTrack(t *testing.T) {
	for _, path := range ramps {
		dmx, c, video, sound := packetsOf(t, path, 1)
		if _, err := dmx.Seek(0); err != nil {
			t.Fatal(err)
		}
		count := func(sink sink, want int) {
			t.Helper()
			s, err := newSound(context.Background(), dmx, c.sound, sink, nil)
			if err != nil {
				t.Fatal(err)
			}
			n := 0
			for {
				if _, err := s.dmx.ReadPacket(); err != nil {
					break
				}
				n++
			}
			if n != want {
				t.Errorf("%s: %d packets, want %d", path, n, want)
			}
		}
		count(&feed{}, len(video)+len(sound))
		if _, err := dmx.Seek(0); err != nil {
			t.Fatal(err)
		}
		count(nil, len(sound))
	}
}
